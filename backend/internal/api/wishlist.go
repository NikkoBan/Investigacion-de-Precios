// Package api — handlers de wishlist y notificaciones.
package api

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/pricehawk/backend/internal/db"
	"github.com/rs/zerolog/log"
)

// WishlistHandler gestiona la lista de deseados del usuario.
type WishlistHandler struct {
	db *db.Pool
}

// NewWishlistHandler crea un WishlistHandler.
func NewWishlistHandler(database *db.Pool) *WishlistHandler {
	return &WishlistHandler{db: database}
}

// ─── GET WISHLIST ─────────────────────────────────────────────────────────────

// GetWishlist retorna todos los items de la wishlist del usuario autenticado.
// GET /api/v1/wishlist
func (h *WishlistHandler) GetWishlist(w http.ResponseWriter, r *http.Request) {
	userID, ok := getUserIDFromContext(r)
	if !ok {
		respondError(w, http.StatusUnauthorized, "no autenticado")
		return
	}

	items, err := h.db.GetWishlistItems(r.Context(), userID)
	if err != nil {
		log.Error().Err(err).Str("user_id", userID.String()).Msg("Error obteniendo wishlist")
		respondError(w, http.StatusInternalServerError, "error obteniendo la lista")
		return
	}

	if items == nil {
		items = []db.WishlistItem{} // retornar array vacío, no null
	}

	respondJSON(w, http.StatusOK, map[string]any{
		"data":  items,
		"count": len(items),
	})
}

// ─── ADD TO WISHLIST ──────────────────────────────────────────────────────────

type addToWishlistRequest struct {
	ProductID           string   `json:"product_id"`
	TargetPrice         *float64 `json:"target_price,omitempty"`
	NotifyAnyDrop       bool     `json:"notify_any_drop"`
	NotifyBackInStock   bool     `json:"notify_back_in_stock"`
}

// AddItem añade un producto a la wishlist del usuario.
// POST /api/v1/wishlist/items
func (h *WishlistHandler) AddItem(w http.ResponseWriter, r *http.Request) {
	userID, ok := getUserIDFromContext(r)
	if !ok {
		respondError(w, http.StatusUnauthorized, "no autenticado")
		return
	}

	var req addToWishlistRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "cuerpo inválido")
		return
	}

	productID, err := uuid.Parse(req.ProductID)
	if err != nil {
		respondError(w, http.StatusBadRequest, "product_id inválido")
		return
	}

	// Verificar que el producto existe
	product, err := h.db.GetProductByID(r.Context(), productID)
	if err != nil || product == nil {
		respondError(w, http.StatusNotFound, "producto no encontrado")
		return
	}

	item, err := h.db.AddToWishlist(
		r.Context(), userID, productID,
		req.TargetPrice, req.NotifyAnyDrop, req.NotifyBackInStock,
	)
	if err != nil {
		log.Error().Err(err).Str("user_id", userID.String()).Msg("Error añadiendo a wishlist")
		respondError(w, http.StatusInternalServerError, "no se pudo añadir el producto")
		return
	}

	respondJSON(w, http.StatusCreated, map[string]any{"data": item})
}

// ─── REMOVE FROM WISHLIST ─────────────────────────────────────────────────────

// RemoveItem elimina un item de la wishlist.
// DELETE /api/v1/wishlist/items/{id}
func (h *WishlistHandler) RemoveItem(w http.ResponseWriter, r *http.Request) {
	userID, ok := getUserIDFromContext(r)
	if !ok {
		respondError(w, http.StatusUnauthorized, "no autenticado")
		return
	}

	itemIDStr := chi.URLParam(r, "id")
	itemID, err := uuid.Parse(itemIDStr)
	if err != nil {
		respondError(w, http.StatusBadRequest, "ID de item inválido")
		return
	}

	if err := h.db.RemoveFromWishlist(r.Context(), userID, itemID); err != nil {
		respondError(w, http.StatusNotFound, "item no encontrado")
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// ─── UPDATE WISHLIST ITEM ─────────────────────────────────────────────────────

type updateWishlistItemRequest struct {
	TargetPrice         *float64 `json:"target_price"`
	NotifyAnyDrop       bool     `json:"notify_any_drop"`
	NotifyBackInStock   bool     `json:"notify_back_in_stock"`
}

// UpdateItem actualiza las preferencias de un item de la wishlist.
// PATCH /api/v1/wishlist/items/{id}
func (h *WishlistHandler) UpdateItem(w http.ResponseWriter, r *http.Request) {
	userID, ok := getUserIDFromContext(r)
	if !ok {
		respondError(w, http.StatusUnauthorized, "no autenticado")
		return
	}

	itemIDStr := chi.URLParam(r, "id")
	itemID, err := uuid.Parse(itemIDStr)
	if err != nil {
		respondError(w, http.StatusBadRequest, "ID inválido")
		return
	}

	var req updateWishlistItemRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "cuerpo inválido")
		return
	}

	if err := h.db.UpdateWishlistItem(r.Context(), userID, itemID, req.TargetPrice, req.NotifyAnyDrop, req.NotifyBackInStock); err != nil {
		respondError(w, http.StatusNotFound, "item no encontrado")
		return
	}

	respondJSON(w, http.StatusOK, map[string]string{"message": "actualizado correctamente"})
}

// ─── NOTIFICATION HANDLER ─────────────────────────────────────────────────────

// NotificationHandler gestiona endpoints de notificaciones y perfil.
type NotificationHandler struct {
	db *db.Pool
}

// NewNotificationHandler crea un NotificationHandler.
func NewNotificationHandler(database *db.Pool) *NotificationHandler {
	return &NotificationHandler{db: database}
}

// UpdatePushToken registra o actualiza el token FCM del dispositivo del usuario.
// PATCH /api/v1/profile/push-token
func (h *NotificationHandler) UpdatePushToken(w http.ResponseWriter, r *http.Request) {
	userID, ok := getUserIDFromContext(r)
	if !ok {
		respondError(w, http.StatusUnauthorized, "no autenticado")
		return
	}

	var req struct {
		PushToken string `json:"push_token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.PushToken == "" {
		respondError(w, http.StatusBadRequest, "push_token requerido")
		return
	}

	if err := h.db.UpdatePushToken(r.Context(), userID, req.PushToken); err != nil {
		log.Error().Err(err).Msg("Error actualizando push token")
		respondError(w, http.StatusInternalServerError, "error interno")
		return
	}

	respondJSON(w, http.StatusOK, map[string]string{"message": "token actualizado"})
}

// GetNotificationHistory retorna las últimas notificaciones recibidas.
// GET /api/v1/profile/notifications?limit=20
func (h *NotificationHandler) GetNotificationHistory(w http.ResponseWriter, r *http.Request) {
	userID, ok := getUserIDFromContext(r)
	if !ok {
		respondError(w, http.StatusUnauthorized, "no autenticado")
		return
	}

	limitStr := r.URL.Query().Get("limit")
	limit := 20
	if l, err := strconv.Atoi(limitStr); err == nil && l > 0 && l <= 100 {
		limit = l
	}

	notifications, err := h.db.GetNotificationHistory(r.Context(), userID, limit)
	if err != nil {
		log.Error().Err(err).Msg("Error obteniendo historial de notificaciones")
		respondError(w, http.StatusInternalServerError, "error interno")
		return
	}

	if notifications == nil {
		notifications = []map[string]any{}
	}

	respondJSON(w, http.StatusOK, map[string]any{
		"data":  notifications,
		"count": len(notifications),
	})
}

