// Package api — handlers de autenticación (registro, login, refresh, logout).
package api

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/pricehawk/backend/internal/auth"
	"github.com/pricehawk/backend/internal/db"
	"github.com/rs/zerolog/log"
)

// AuthHandler gestiona los endpoints de autenticación.
type AuthHandler struct {
	db          *db.Pool
	authManager *auth.Manager
}

// NewAuthHandler crea un AuthHandler con sus dependencias.
func NewAuthHandler(database *db.Pool, authManager *auth.Manager) *AuthHandler {
	return &AuthHandler{db: database, authManager: authManager}
}

// ─── REGISTER ────────────────────────────────────────────────────────────────

type registerRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type authResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	TokenType    string `json:"token_type"`
	UserID       string `json:"user_id"`
	Email        string `json:"email"`
}

// Register crea una nueva cuenta de usuario.
// POST /api/v1/auth/register
func (h *AuthHandler) Register(w http.ResponseWriter, r *http.Request) {
	var req registerRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "cuerpo de la petición inválido")
		return
	}

	// Validaciones básicas
	req.Email = strings.ToLower(strings.TrimSpace(req.Email))
	if !isValidEmail(req.Email) {
		respondError(w, http.StatusBadRequest, "email inválido")
		return
	}
	if len(req.Password) < 8 {
		respondError(w, http.StatusBadRequest, "la contraseña debe tener al menos 8 caracteres")
		return
	}

	// Verificar si ya existe
	existing, err := h.db.GetUserByEmail(r.Context(), req.Email)
	if err != nil {
		log.Error().Err(err).Str("email", req.Email).Msg("Error verificando email")
		respondError(w, http.StatusInternalServerError, "error interno del servidor")
		return
	}
	if existing != nil {
		respondError(w, http.StatusConflict, "ya existe una cuenta con ese email")
		return
	}

	// Hashear contraseña
	hash, err := h.authManager.HashPassword(req.Password)
	if err != nil {
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}

	// Crear usuario
	user, err := h.db.CreateUser(r.Context(), req.Email, hash)
	if err != nil {
		log.Error().Err(err).Str("email", req.Email).Msg("Error creando usuario")
		respondError(w, http.StatusInternalServerError, "no se pudo crear el usuario")
		return
	}

	// Generar tokens
	accessToken, err := h.authManager.GenerateAccessToken(user.ID, user.Email)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "error generando token")
		return
	}
	refreshToken, err := h.authManager.GenerateRefreshToken(user.ID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "error generando refresh token")
		return
	}

	log.Info().Str("user_id", user.ID.String()).Str("email", user.Email).Msg("Usuario registrado")

	respondJSON(w, http.StatusCreated, authResponse{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		TokenType:    "Bearer",
		UserID:       user.ID.String(),
		Email:        user.Email,
	})
}

// ─── LOGIN ────────────────────────────────────────────────────────────────────

// Login autentica al usuario y devuelve tokens JWT.
// POST /api/v1/auth/login
func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	var req registerRequest // misma estructura: email + password
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "cuerpo de la petición inválido")
		return
	}

	req.Email = strings.ToLower(strings.TrimSpace(req.Email))

	user, err := h.db.GetUserByEmail(r.Context(), req.Email)
	if err != nil {
		log.Error().Err(err).Msg("Error en login")
		respondError(w, http.StatusInternalServerError, "error interno")
		return
	}

	// Respuesta genérica para no revelar si el email existe (seguridad)
	if user == nil || !h.authManager.VerifyPassword(user.PasswordHash, req.Password) {
		respondError(w, http.StatusUnauthorized, "credenciales incorrectas")
		return
	}

	// Actualizar último login (best-effort, no falla el request)
	go func() {
		_ = h.db.UpdateLastLogin(r.Context(), user.ID)
	}()

	accessToken, err := h.authManager.GenerateAccessToken(user.ID, user.Email)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "error generando token")
		return
	}
	refreshToken, err := h.authManager.GenerateRefreshToken(user.ID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "error generando refresh token")
		return
	}

	respondJSON(w, http.StatusOK, authResponse{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		TokenType:    "Bearer",
		UserID:       user.ID.String(),
		Email:        user.Email,
	})
}

// ─── REFRESH TOKEN ────────────────────────────────────────────────────────────

type refreshRequest struct {
	RefreshToken string `json:"refresh_token"`
}

// Refresh emite un nuevo access token usando el refresh token.
// POST /api/v1/auth/refresh
func (h *AuthHandler) Refresh(w http.ResponseWriter, r *http.Request) {
	var req refreshRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "cuerpo inválido")
		return
	}

	userID, err := h.authManager.ParseRefreshToken(req.RefreshToken)
	if err != nil {
		respondError(w, http.StatusUnauthorized, "refresh token inválido o expirado")
		return
	}

	user, err := h.db.GetUserByID(r.Context(), userID)
	if err != nil || user == nil {
		respondError(w, http.StatusUnauthorized, "usuario no encontrado")
		return
	}

	newAccessToken, err := h.authManager.GenerateAccessToken(user.ID, user.Email)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "error generando token")
		return
	}

	respondJSON(w, http.StatusOK, map[string]string{
		"access_token": newAccessToken,
		"token_type":   "Bearer",
	})
}

// ─── HELPERS ─────────────────────────────────────────────────────────────────

// isValidEmail valida formato básico de email (sin librerías externas).
func isValidEmail(email string) bool {
	parts := strings.Split(email, "@")
	if len(parts) != 2 {
		return false
	}
	local, domain := parts[0], parts[1]
	if len(local) == 0 || len(domain) == 0 {
		return false
	}
	domainParts := strings.Split(domain, ".")
	return len(domainParts) >= 2 && len(domainParts[len(domainParts)-1]) >= 2
}

// getUserIDFromContext extrae el UserID del contexto (inyectado por AuthMiddleware).
func getUserIDFromContext(r *http.Request) (uuid.UUID, bool) {
	userID, ok := r.Context().Value(contextKeyUserID).(uuid.UUID)
	return userID, ok
}

