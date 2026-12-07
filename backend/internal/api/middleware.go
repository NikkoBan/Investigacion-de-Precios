// Package api — middleware HTTP: autenticación JWT, logging, rate limiting.
package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5/middleware"
	"github.com/pricehawk/backend/internal/auth"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
)

// contextKey tipo para evitar colisiones en el contexto HTTP.
type contextKey string

const (
	contextKeyUserID contextKey = "user_id"
	contextKeyEmail  contextKey = "email"
)

// ─── RESPUESTAS JSON ─────────────────────────────────────────────────────────

// respondJSON escribe una respuesta JSON con el status code dado.
func respondJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(data); err != nil {
		log.Error().Err(err).Msg("Error al serializar respuesta JSON")
	}
}

// respondError escribe una respuesta de error JSON estructurada.
func respondError(w http.ResponseWriter, status int, message string) {
	respondJSON(w, status, map[string]string{
		"error": message,
	})
}

// ─── MIDDLEWARE DE LOGGING ───────────────────────────────────────────────────

// ZerologMiddleware registra cada request HTTP con zerolog (JSON structurado).
func ZerologMiddleware(logger zerolog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()

			// Wrapper para capturar el status code
			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)

			next.ServeHTTP(ww, r)

			duration := time.Since(start)

			// Log estructurado por nivel según status code
			event := logger.Info()
			if ww.Status() >= 500 {
				event = logger.Error()
			} else if ww.Status() >= 400 {
				event = logger.Warn()
			}

			event.
				Str("method", r.Method).
				Str("path", r.URL.Path).
				Int("status", ww.Status()).
				Dur("duration_ms", duration).
				Str("ip", r.RemoteAddr).
				Int("bytes", ww.BytesWritten()).
				Msg("HTTP request")
		})
	}
}

// ─── MIDDLEWARE JWT ──────────────────────────────────────────────────────────

// AuthMiddleware valida el JWT Bearer en el header Authorization.
// En caso de éxito, inyecta user_id y email en el contexto.
func AuthMiddleware(authManager *auth.Manager) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			authHeader := r.Header.Get("Authorization")
			if authHeader == "" {
				respondError(w, http.StatusUnauthorized, "token de autenticación requerido")
				return
			}

			parts := strings.SplitN(authHeader, " ", 2)
			if len(parts) != 2 || !strings.EqualFold(parts[0], "bearer") {
				respondError(w, http.StatusUnauthorized, "formato de token inválido (use 'Bearer <token>')")
				return
			}

			claims, err := authManager.ParseToken(parts[1])
			if err != nil {
				respondError(w, http.StatusUnauthorized, "token inválido o expirado")
				return
			}

			// Inyectar claims en el contexto
			ctx := context.WithValue(r.Context(), contextKeyUserID, claims.UserID)
			ctx = context.WithValue(ctx, contextKeyEmail, claims.Email)

			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

