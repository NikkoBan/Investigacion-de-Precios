// Package db — queries de acceso a datos para productos y precios.
package db

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ─── MODELOS ────────────────────────────────────────────────────────────────

// Product representa un producto unificado en el catálogo.
type Product struct {
	ID          uuid.UUID      `json:"id"`
	GTIN        *string        `json:"gtin,omitempty"`
	Name        string         `json:"name"`
	Brand       *string        `json:"brand,omitempty"`
	Category    *string        `json:"category,omitempty"`
	Description *string        `json:"description,omitempty"`
	ImageURL    *string        `json:"image_url,omitempty"`
	Specs       map[string]any `json:"specs,omitempty"`
	CreatedAt   time.Time      `json:"created_at"`
	UpdatedAt   time.Time      `json:"updated_at"`
}

// Listing representa el listado de un producto en una tienda específica.
type Listing struct {
	ID          uuid.UUID `json:"id"`
	ProductID   uuid.UUID `json:"product_id"`
	StoreID     string    `json:"store_id"`
	StoreName   string    `json:"store_name"`
	ExternalURL *string   `json:"external_url,omitempty"`
	ExternalID  *string   `json:"external_id,omitempty"`
	InStock     bool      `json:"in_stock"`
	LastChecked time.Time `json:"last_checked"`
}

// PriceRecord almacena un cambio de precio (solo cuando el precio varía).
type PriceRecord struct {
	ID            int64     `json:"id"`
	ListingID     uuid.UUID `json:"listing_id"`
	Price         float64   `json:"price"`
	Currency      string    `json:"currency"`
	OriginalPrice *float64  `json:"original_price,omitempty"`
	DiscountLabel *string   `json:"discount_label,omitempty"`
	RecordedAt    time.Time `json:"recorded_at"`
	Granularity   string    `json:"granularity"`
}

// CurrentPrice combina listing + precio más reciente (desde la vista v_current_prices).
type CurrentPrice struct {
	ListingID     uuid.UUID `json:"listing_id"`
	ProductID     uuid.UUID `json:"product_id"`
	StoreID       string    `json:"store_id"`
	StoreName     string    `json:"store_name"`
	StoreLogoURL  *string   `json:"store_logo_url,omitempty"`
	ExternalURL   *string   `json:"external_url,omitempty"`
	InStock       bool      `json:"in_stock"`
	Price         float64   `json:"price"`
	Currency      string    `json:"currency"`
	OriginalPrice *float64  `json:"original_price,omitempty"`
	DiscountLabel *string   `json:"discount_label,omitempty"`
	RecordedAt    time.Time `json:"recorded_at"`
}

// SearchResult es el resultado de búsqueda enriquecido con mejor precio.
type SearchResult struct {
	Product
	BestPrice    *float64 `json:"best_price,omitempty"`
	BestCurrency string   `json:"best_currency,omitempty"`
	BestStore    string   `json:"best_store,omitempty"`
	InStock      bool     `json:"in_stock"`
	PriceDropPct *float64 `json:"price_drop_pct,omitempty"` // vs. precio original
	TrackedBy    int      `json:"tracked_by"`               // cuántos usuarios siguen este producto
}

// PriceUpdate describes the state change observed for a listing.
type PriceUpdate struct {
	Changed         bool
	PreviousPrice   float64
	PreviousInStock bool
	HasPrevious     bool
}

// ─── QUERIES DE PRODUCTOS ────────────────────────────────────────────────────

// SearchProducts busca productos usando FTS + trigramas, con paginación por cursor.
func (p *Pool) SearchProducts(ctx context.Context, query string, category string, cursorID *uuid.UUID, limit int) ([]SearchResult, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}

	// Query base con FTS + trigram como fallback
	// Se usa DISTINCT para evitar duplicados por múltiples listings
	sql := `
		SELECT
			pr.id, pr.gtin, pr.name, pr.brand, pr.category,
			pr.image_url, pr.created_at, pr.updated_at,
			cp.price AS best_price, cp.currency AS best_currency, cp.store_id AS best_store,
			cp.in_stock,
			CASE
				WHEN cp.original_price IS NOT NULL AND cp.original_price > cp.price
				THEN ROUND(((cp.price - cp.original_price) / cp.original_price * 100)::numeric, 1)
				ELSE NULL
			END AS price_drop_pct,
			COALESCE(wc.watcher_count, 0) AS tracked_by
		FROM products pr
		LEFT JOIN LATERAL (
			SELECT vcp.price, vcp.currency, vcp.store_id, vcp.in_stock,
			       vcp.original_price, vcp.recorded_at
			FROM v_current_prices vcp
			WHERE vcp.product_id = pr.id
			ORDER BY vcp.price ASC
			LIMIT 1
		) cp ON true
		LEFT JOIN LATERAL (
			SELECT COUNT(DISTINCT wi.id) AS watcher_count
			FROM wishlist_items wi
			WHERE wi.product_id = pr.id
		) wc ON true
		WHERE (
			$1 = '' OR
			pr.search_vector @@ plainto_tsquery('spanish', $1) OR
			similarity(pr.name, $1) > 0.3
		)
		AND ($2 = '' OR pr.category = $2)
		AND ($3::uuid IS NULL OR pr.id > $3)
		ORDER BY
			CASE WHEN $1 != '' THEN ts_rank(pr.search_vector, plainto_tsquery('spanish', $1)) ELSE 1 END DESC,
			pr.id ASC
		LIMIT $4
	`

	var cursorStr *string
	if cursorID != nil {
		s := cursorID.String()
		cursorStr = &s
	}

	rows, err := p.Pool.Query(ctx, sql, query, category, cursorStr, limit)
	if err != nil {
		return nil, fmt.Errorf("buscar productos: %w", err)
	}
	defer rows.Close()

	var results []SearchResult
	for rows.Next() {
		var r SearchResult
		err := rows.Scan(
			&r.ID, &r.GTIN, &r.Name, &r.Brand, &r.Category,
			&r.ImageURL, &r.CreatedAt, &r.UpdatedAt,
			&r.BestPrice, &r.BestCurrency, &r.BestStore,
			&r.InStock, &r.PriceDropPct, &r.TrackedBy,
		)
		if err != nil {
			return nil, fmt.Errorf("scanear resultado: %w", err)
		}
		results = append(results, r)
	}

	return results, rows.Err()
}

// GetProductByID obtiene un producto por su UUID.
func (p *Pool) GetProductByID(ctx context.Context, id uuid.UUID) (*Product, error) {
	sql := `
		SELECT id, gtin, name, brand, category, description, image_url,
		       specs, created_at, updated_at
		FROM products WHERE id = $1
	`

	var prod Product
	var specs []byte
	err := p.Pool.QueryRow(ctx, sql, id).Scan(
		&prod.ID, &prod.GTIN, &prod.Name, &prod.Brand, &prod.Category,
		&prod.Description, &prod.ImageURL, &specs, &prod.CreatedAt, &prod.UpdatedAt,
	)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("obtener producto %s: %w", id, err)
	}

	return &prod, nil
}

// GetProductByGTIN busca un producto por código de barras (GTIN/EAN/UPC).
func (p *Pool) GetProductByGTIN(ctx context.Context, gtin string) (*Product, error) {
	sql := `
		SELECT id, gtin, name, brand, category, description, image_url,
		       specs, created_at, updated_at
		FROM products WHERE gtin = $1
	`

	var prod Product
	var specs []byte
	err := p.Pool.QueryRow(ctx, sql, gtin).Scan(
		&prod.ID, &prod.GTIN, &prod.Name, &prod.Brand, &prod.Category,
		&prod.Description, &prod.ImageURL, &specs, &prod.CreatedAt, &prod.UpdatedAt,
	)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("obtener producto por GTIN %s: %w", gtin, err)
	}

	return &prod, nil
}

// GetCurrentPrices obtiene todos los precios actuales de un producto (uno por tienda).
func (p *Pool) GetCurrentPrices(ctx context.Context, productID uuid.UUID) ([]CurrentPrice, error) {
	sql := `
		SELECT
			vcp.listing_id, vcp.product_id, vcp.store_id,
			s.name AS store_name, s.logo_url AS store_logo_url,
			l.external_url,
			vcp.in_stock, vcp.price, vcp.currency,
			vcp.original_price, vcp.discount_label, vcp.recorded_at
		FROM v_current_prices vcp
		JOIN stores s ON s.id = vcp.store_id
		JOIN listings l ON l.id = vcp.listing_id
		WHERE vcp.product_id = $1
		ORDER BY vcp.price ASC
	`

	rows, err := p.Pool.Query(ctx, sql, productID)
	if err != nil {
		return nil, fmt.Errorf("obtener precios actuales: %w", err)
	}
	defer rows.Close()

	var prices []CurrentPrice
	for rows.Next() {
		var cp CurrentPrice
		err := rows.Scan(
			&cp.ListingID, &cp.ProductID, &cp.StoreID,
			&cp.StoreName, &cp.StoreLogoURL, &cp.ExternalURL,
			&cp.InStock, &cp.Price, &cp.Currency,
			&cp.OriginalPrice, &cp.DiscountLabel, &cp.RecordedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("scanear precio: %w", err)
		}
		prices = append(prices, cp)
	}

	return prices, rows.Err()
}

// GetPriceHistory obtiene el historial de precios de un listing en los últimos N días.
func (p *Pool) GetPriceHistory(ctx context.Context, productID uuid.UUID, days int) ([]PriceRecord, error) {
	sql := `
		SELECT pr.id, pr.listing_id, pr.price, pr.currency,
		       pr.original_price, pr.discount_label, pr.recorded_at, pr.granularity
		FROM price_records pr
		JOIN listings l ON l.id = pr.listing_id
		WHERE l.product_id = $1
		  AND pr.recorded_at >= NOW() - ($2 || ' days')::interval
		ORDER BY pr.listing_id, pr.recorded_at ASC
	`

	rows, err := p.Pool.Query(ctx, sql, productID, days)
	if err != nil {
		return nil, fmt.Errorf("obtener historial de precios: %w", err)
	}
	defer rows.Close()

	var records []PriceRecord
	for rows.Next() {
		var r PriceRecord
		err := rows.Scan(
			&r.ID, &r.ListingID, &r.Price, &r.Currency,
			&r.OriginalPrice, &r.DiscountLabel, &r.RecordedAt, &r.Granularity,
		)
		if err != nil {
			return nil, fmt.Errorf("scanear price record: %w", err)
		}
		records = append(records, r)
	}

	return records, rows.Err()
}

// UpsertProduct inserta un producto o actualiza si ya existe (por GTIN).
// Retorna el UUID del producto (nuevo o existente).
func (p *Pool) UpsertProduct(ctx context.Context, prod Product) (uuid.UUID, error) {
	sql := `
		INSERT INTO products (id, gtin, name, brand, category, description, image_url, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, NOW())
		ON CONFLICT (gtin) DO UPDATE SET
			name        = EXCLUDED.name,
			brand       = EXCLUDED.brand,
			category    = EXCLUDED.category,
			description = COALESCE(EXCLUDED.description, products.description),
			image_url   = COALESCE(EXCLUDED.image_url, products.image_url),
			updated_at  = NOW()
		RETURNING id
	`

	if prod.ID == uuid.Nil {
		prod.ID = uuid.New()
	}

	var returnedID uuid.UUID
	err := p.Pool.QueryRow(ctx, sql,
		prod.ID, prod.GTIN, prod.Name, prod.Brand, prod.Category,
		prod.Description, prod.ImageURL,
	).Scan(&returnedID)

	if err != nil {
		return uuid.Nil, fmt.Errorf("upsert producto: %w", err)
	}

	return returnedID, nil
}

// RecordPriceIfChanged atomically records price changes and updates listing availability.
func (p *Pool) RecordPriceIfChanged(ctx context.Context, listingID uuid.UUID, price float64, currency string, originalPrice *float64, discountLabel *string, inStock bool) (PriceUpdate, error) {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return PriceUpdate{}, fmt.Errorf("iniciar transacción de precio: %w", err)
	}
	defer tx.Rollback(ctx)

	var previousInStock bool
	if err := tx.QueryRow(ctx,
		`SELECT in_stock FROM listings WHERE id = $1 FOR UPDATE`,
		listingID,
	).Scan(&previousInStock); err != nil {
		return PriceUpdate{}, fmt.Errorf("obtener listing para actualizar precio: %w", err)
	}

	var previousPrice float64
	var previousCurrency string
	err = tx.QueryRow(ctx,
		`SELECT price, currency
		 FROM price_records
		 WHERE listing_id = $1
		 ORDER BY recorded_at DESC, id DESC
		 LIMIT 1`,
		listingID,
	).Scan(&previousPrice, &previousCurrency)

	hasPrevious := err == nil
	if err != nil && err != pgx.ErrNoRows {
		return PriceUpdate{}, fmt.Errorf("verificar último precio: %w", err)
	}

	priceChanged := !hasPrevious || previousPrice != price || previousCurrency != currency
	update := PriceUpdate{
		Changed:         priceOrAvailabilityChanged(hasPrevious, previousPrice, previousCurrency, previousInStock, price, currency, inStock),
		PreviousPrice:   previousPrice,
		PreviousInStock: previousInStock,
		HasPrevious:     hasPrevious,
	}

	if priceChanged {
		_, err = tx.Exec(ctx,
			`INSERT INTO price_records (listing_id, price, currency, original_price, discount_label, granularity)
			 VALUES ($1, $2, $3, $4, $5, 'D')`,
			listingID, price, currency, originalPrice, discountLabel,
		)
		if err != nil {
			return PriceUpdate{}, fmt.Errorf("insertar price record: %w", err)
		}
	}

	if _, err := tx.Exec(ctx,
		`UPDATE listings SET last_checked = NOW(), in_stock = $1 WHERE id = $2`,
		inStock, listingID,
	); err != nil {
		return PriceUpdate{}, fmt.Errorf("actualizar listing: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return PriceUpdate{}, fmt.Errorf("confirmar actualización de precio: %w", err)
	}
	return update, nil
}

func priceOrAvailabilityChanged(hasPrevious bool, previousPrice float64, previousCurrency string, previousInStock bool, price float64, currency string, inStock bool) bool {
	return !hasPrevious || previousPrice != price || previousCurrency != currency || previousInStock != inStock
}
