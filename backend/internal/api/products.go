// Package api — handlers de productos: búsqueda, detalle, historial de precios.
package api

import (
	"encoding/base64"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/pricehawk/backend/internal/cache"
	"github.com/pricehawk/backend/internal/db"
	"github.com/rs/zerolog/log"
)

// ProductHandler gestiona endpoints relacionados con productos.
type ProductHandler struct {
	db    *db.Pool
	cache *cache.Client
}

// NewProductHandler crea un ProductHandler.
func NewProductHandler(database *db.Pool, cacheClient *cache.Client) *ProductHandler {
	return &ProductHandler{db: database, cache: cacheClient}
}

// ─── BÚSQUEDA ─────────────────────────────────────────────────────────────────

// Search busca productos por texto, categoría o código de barras.
// GET /api/v1/products/search?q={query}&category={cat}&limit={n}&cursor={base64}
func (h *ProductHandler) Search(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	category := r.URL.Query().Get("category")
	cursorB64 := r.URL.Query().Get("cursor")
	limitStr := r.URL.Query().Get("limit")

	limit := 20
	if l, err := strconv.Atoi(limitStr); err == nil && l > 0 && l <= 100 {
		limit = l
	}

	// Decodificar cursor (UUID en base64)
	var cursorID *uuid.UUID
	if cursorB64 != "" {
		cursorBytes, err := base64.StdEncoding.DecodeString(cursorB64)
		if err == nil {
			id, err := uuid.ParseBytes(cursorBytes)
			if err == nil {
				cursorID = &id
			}
		}
	}

	// Intentar desde caché
	cacheKey := cache.KeySearch(q, category, cursorB64)
	var cached any
	if hit, _ := h.cache.GetJSON(r.Context(), cacheKey, &cached); hit {
		respondJSON(w, http.StatusOK, cached)
		return
	}

	results, err := h.db.SearchProducts(r.Context(), q, category, cursorID, limit+1)
	if err != nil {
		log.Error().Err(err).Str("query", q).Msg("Error en búsqueda de productos")
		respondError(w, http.StatusInternalServerError, "error en la búsqueda")
		return
	}

	// Calcular cursor para la siguiente página
	var nextCursor *string
	hasMore := len(results) > limit
	if hasMore {
		results = results[:limit]
		lastID := results[len(results)-1].ID
		cursorStr := base64.StdEncoding.EncodeToString([]byte(lastID.String()))
		nextCursor = &cursorStr
	}

	response := map[string]any{
		"data": results,
		"meta": map[string]any{
			"next_cursor": nextCursor,
			"has_more":    hasMore,
			"count":       len(results),
		},
	}

	// Guardar en caché
	_ = h.cache.SetJSON(r.Context(), cacheKey, response, cache.TTLSearch)

	respondJSON(w, http.StatusOK, response)
}

// ─── BÚSQUEDA POR CÓDIGO DE BARRAS ───────────────────────────────────────────

// GetByBarcode busca un producto por GTIN/EAN/UPC.
// GET /api/v1/products/barcode/{gtin}
func (h *ProductHandler) GetByBarcode(w http.ResponseWriter, r *http.Request) {
	gtin := chi.URLParam(r, "gtin")

	// Limpiar el GTIN (solo dígitos)
	cleanGTIN := ""
	for _, c := range gtin {
		if c >= '0' && c <= '9' {
			cleanGTIN += string(c)
		}
	}

	if len(cleanGTIN) < 8 || len(cleanGTIN) > 14 {
		respondError(w, http.StatusBadRequest, "GTIN inválido (debe tener 8–14 dígitos)")
		return
	}

	product, err := h.db.GetProductByGTIN(r.Context(), cleanGTIN)
	if err != nil {
		log.Error().Err(err).Str("gtin", cleanGTIN).Msg("Error buscando por GTIN")
		respondError(w, http.StatusInternalServerError, "error interno")
		return
	}
	if product == nil {
		respondError(w, http.StatusNotFound, "producto no encontrado en la base de datos")
		return
	}

	respondJSON(w, http.StatusOK, map[string]any{"data": product})
}

// ─── DETALLE DE PRODUCTO ──────────────────────────────────────────────────────

// GetByID retorna el detalle completo de un producto.
// GET /api/v1/products/{id}
func (h *ProductHandler) GetByID(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	productID, err := uuid.Parse(idStr)
	if err != nil {
		respondError(w, http.StatusBadRequest, "ID de producto inválido")
		return
	}

	// Intentar desde caché
	cacheKey := cache.KeyProduct(idStr)
	var cached any
	if hit, _ := h.cache.GetJSON(r.Context(), cacheKey, &cached); hit {
		respondJSON(w, http.StatusOK, cached)
		return
	}

	product, err := h.db.GetProductByID(r.Context(), productID)
	if err != nil {
		log.Error().Err(err).Str("product_id", idStr).Msg("Error obteniendo producto")
		respondError(w, http.StatusInternalServerError, "error interno")
		return
	}
	if product == nil {
		respondError(w, http.StatusNotFound, "producto no encontrado")
		return
	}

	response := map[string]any{"data": product}
	_ = h.cache.SetJSON(r.Context(), cacheKey, response, cache.TTLProduct)
	respondJSON(w, http.StatusOK, response)
}

// ─── PRECIOS ACTUALES ─────────────────────────────────────────────────────────

// GetCurrentPrices retorna los precios actuales del producto en todas las tiendas.
// GET /api/v1/products/{id}/prices
func (h *ProductHandler) GetCurrentPrices(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	productID, err := uuid.Parse(idStr)
	if err != nil {
		respondError(w, http.StatusBadRequest, "ID de producto inválido")
		return
	}

	// Caché de precios (TTL corto: 2 min)
	cacheKey := cache.KeyCurrentPrices(idStr)
	var cached any
	if hit, _ := h.cache.GetJSON(r.Context(), cacheKey, &cached); hit {
		respondJSON(w, http.StatusOK, cached)
		return
	}

	prices, err := h.db.GetCurrentPrices(r.Context(), productID)
	if err != nil {
		log.Error().Err(err).Str("product_id", idStr).Msg("Error obteniendo precios")
		respondError(w, http.StatusInternalServerError, "error interno")
		return
	}

	response := map[string]any{
		"product_id": idStr,
		"prices":     prices,
		"count":      len(prices),
	}

	_ = h.cache.SetJSON(r.Context(), cacheKey, response, cache.TTLCurrentPrices)
	respondJSON(w, http.StatusOK, response)
}

// ─── HISTORIAL DE PRECIOS ─────────────────────────────────────────────────────

// GetPriceHistory retorna el historial de precios para graficar.
// GET /api/v1/products/{id}/history?days=30
func (h *ProductHandler) GetPriceHistory(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	productID, err := uuid.Parse(idStr)
	if err != nil {
		respondError(w, http.StatusBadRequest, "ID de producto inválido")
		return
	}

	daysStr := r.URL.Query().Get("days")
	days := 30
	if d, err := strconv.Atoi(daysStr); err == nil && d > 0 && d <= 365 {
		days = d
	}

	history, err := h.db.GetPriceHistory(r.Context(), productID, days)
	if err != nil {
		log.Error().Err(err).Str("product_id", idStr).Msg("Error obteniendo historial")
		respondError(w, http.StatusInternalServerError, "error interno")
		return
	}

	respondJSON(w, http.StatusOK, map[string]any{
		"product_id": idStr,
		"days":       days,
		"history":    history,
	})
}

