// Package db — queries de acceso a datos para usuarios, wishlist y alertas.
package db

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ─── MODELOS DE USUARIO / AUTH ───────────────────────────────────────────────

// User representa un usuario registrado.
type User struct {
	ID           uuid.UUID  `json:"id"`
	Email        string     `json:"email"`
	PasswordHash string     `json:"-"` // nunca serializar al cliente
	PushToken    *string    `json:"push_token,omitempty"`
	Locale       string     `json:"locale"`
	CreatedAt    time.Time  `json:"created_at"`
	LastLogin    *time.Time `json:"last_login,omitempty"`
}

// CreateUser inserta un nuevo usuario en la base de datos.
func (p *Pool) CreateUser(ctx context.Context, email, passwordHash string) (*User, error) {
	sql := `
		INSERT INTO users (email, password_hash)
		VALUES ($1, $2)
		RETURNING id, email, push_token, locale, created_at, last_login
	`

	var u User
	err := p.Pool.QueryRow(ctx, sql, email, passwordHash).Scan(
		&u.ID, &u.Email, &u.PushToken, &u.Locale, &u.CreatedAt, &u.LastLogin,
	)
	if err != nil {
		return nil, fmt.Errorf("crear usuario: %w", err)
	}

	return &u, nil
}

// GetUserByEmail obtiene un usuario por email (incluye password_hash para verificación).
func (p *Pool) GetUserByEmail(ctx context.Context, email string) (*User, error) {
	sql := `
		SELECT id, email, password_hash, push_token, locale, created_at, last_login
		FROM users WHERE email = $1
	`

	var u User
	err := p.Pool.QueryRow(ctx, sql, email).Scan(
		&u.ID, &u.Email, &u.PasswordHash, &u.PushToken, &u.Locale, &u.CreatedAt, &u.LastLogin,
	)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("obtener usuario por email: %w", err)
	}

	return &u, nil
}

// GetUserByID obtiene un usuario por UUID.
func (p *Pool) GetUserByID(ctx context.Context, id uuid.UUID) (*User, error) {
	sql := `
		SELECT id, email, password_hash, push_token, locale, created_at, last_login
		FROM users WHERE id = $1
	`

	var u User
	err := p.Pool.QueryRow(ctx, sql, id).Scan(
		&u.ID, &u.Email, &u.PasswordHash, &u.PushToken, &u.Locale, &u.CreatedAt, &u.LastLogin,
	)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("obtener usuario por ID: %w", err)
	}

	return &u, nil
}

// UpdatePushToken actualiza el token FCM de un usuario.
func (p *Pool) UpdatePushToken(ctx context.Context, userID uuid.UUID, token string) error {
	_, err := p.Pool.Exec(ctx,
		`UPDATE users SET push_token = $1 WHERE id = $2`,
		token, userID,
	)
	return err
}

// UpdateLastLogin actualiza el timestamp del último login.
func (p *Pool) UpdateLastLogin(ctx context.Context, userID uuid.UUID) error {
	_, err := p.Pool.Exec(ctx,
		`UPDATE users SET last_login = NOW() WHERE id = $1`,
		userID,
	)
	return err
}

// ─── MODELOS DE WISHLIST ─────────────────────────────────────────────────────

// WishlistItem representa un item de la lista de deseados con datos del producto.
type WishlistItem struct {
	ID                  uuid.UUID  `json:"id"`
	WishlistID          uuid.UUID  `json:"wishlist_id"`
	ProductID           uuid.UUID  `json:"product_id"`
	ProductName         string     `json:"product_name"`
	ProductImageURL     *string    `json:"product_image_url,omitempty"`
	ProductBrand        *string    `json:"product_brand,omitempty"`
	TargetPrice         *float64   `json:"target_price,omitempty"`
	NotifyAnyDrop       bool       `json:"notify_any_drop"`
	NotifyBackInStock   bool       `json:"notify_back_in_stock"`
	AddedAt             time.Time  `json:"added_at"`
	CurrentBestPrice    *float64   `json:"current_best_price,omitempty"`
	CurrentBestCurrency string     `json:"current_best_currency,omitempty"`
	CurrentBestStore    string     `json:"current_best_store,omitempty"`
	InStock             bool       `json:"in_stock"`
}

// GetWishlistItems obtiene todos los items de la wishlist de un usuario con precios actuales.
func (p *Pool) GetWishlistItems(ctx context.Context, userID uuid.UUID) ([]WishlistItem, error) {
	sql := `
		SELECT
			wi.id, wi.wishlist_id, wi.product_id,
			pr.name AS product_name, pr.image_url AS product_image_url,
			pr.brand AS product_brand,
			wi.target_price, wi.notify_any_drop, wi.notify_back_in_stock, wi.added_at,
			cp.price AS current_best_price, cp.currency AS current_best_currency,
			cp.store_id AS current_best_store,
			COALESCE(cp.in_stock, FALSE) AS in_stock
		FROM wishlist_items wi
		JOIN wishlists wl ON wl.id = wi.wishlist_id
		JOIN products pr ON pr.id = wi.product_id
		LEFT JOIN LATERAL (
			SELECT vcp.price, vcp.currency, vcp.store_id, vcp.in_stock
			FROM v_current_prices vcp
			WHERE vcp.product_id = wi.product_id
			ORDER BY vcp.price ASC
			LIMIT 1
		) cp ON true
		WHERE wl.user_id = $1
		ORDER BY wi.added_at DESC
	`

	rows, err := p.Pool.Query(ctx, sql, userID)
	if err != nil {
		return nil, fmt.Errorf("obtener wishlist items: %w", err)
	}
	defer rows.Close()

	var items []WishlistItem
	for rows.Next() {
		var item WishlistItem
		err := rows.Scan(
			&item.ID, &item.WishlistID, &item.ProductID,
			&item.ProductName, &item.ProductImageURL, &item.ProductBrand,
			&item.TargetPrice, &item.NotifyAnyDrop, &item.NotifyBackInStock, &item.AddedAt,
			&item.CurrentBestPrice, &item.CurrentBestCurrency, &item.CurrentBestStore,
			&item.InStock,
		)
		if err != nil {
			return nil, fmt.Errorf("scanear wishlist item: %w", err)
		}
		items = append(items, item)
	}

	return items, rows.Err()
}

// AddToWishlist añade un producto a la wishlist del usuario (crea la wishlist por defecto si no existe).
func (p *Pool) AddToWishlist(ctx context.Context, userID, productID uuid.UUID, targetPrice *float64, notifyAnyDrop, notifyBackInStock bool) (*WishlistItem, error) {
	// Obtener o crear la wishlist por defecto del usuario
	var wishlistID uuid.UUID
	err := p.Pool.QueryRow(ctx,
		`INSERT INTO wishlists (user_id, name) VALUES ($1, 'Mi Lista')
		 ON CONFLICT DO NOTHING RETURNING id`,
		userID,
	).Scan(&wishlistID)

	if wishlistID == uuid.Nil {
		// Ya existía, buscarla
		err = p.Pool.QueryRow(ctx,
			`SELECT id FROM wishlists WHERE user_id = $1 ORDER BY created_at LIMIT 1`,
			userID,
		).Scan(&wishlistID)
		if err != nil {
			return nil, fmt.Errorf("obtener wishlist: %w", err)
		}
	}
	_ = err

	// Insertar el item
	var item WishlistItem
	err = p.Pool.QueryRow(ctx,
		`INSERT INTO wishlist_items (wishlist_id, product_id, target_price, notify_any_drop, notify_back_in_stock)
		 VALUES ($1, $2, $3, $4, $5)
		 ON CONFLICT (wishlist_id, product_id) DO UPDATE SET
		 	target_price = COALESCE($3, wishlist_items.target_price),
		 	notify_any_drop = $4,
		 	notify_back_in_stock = $5
		 RETURNING id, wishlist_id, product_id, target_price, notify_any_drop, notify_back_in_stock, added_at`,
		wishlistID, productID, targetPrice, notifyAnyDrop, notifyBackInStock,
	).Scan(
		&item.ID, &item.WishlistID, &item.ProductID,
		&item.TargetPrice, &item.NotifyAnyDrop, &item.NotifyBackInStock, &item.AddedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("añadir a wishlist: %w", err)
	}

	// Crear reglas de alerta automáticamente
	if notifyAnyDrop {
		p.createAlertRule(ctx, item.ID, "price_drop", nil)
	}
	if notifyBackInStock {
		p.createAlertRule(ctx, item.ID, "back_in_stock", nil)
	}
	if targetPrice != nil {
		p.createAlertRule(ctx, item.ID, "target_price", targetPrice)
	}

	return &item, nil
}

// createAlertRule crea una regla de alerta asociada a un wishlist item.
func (p *Pool) createAlertRule(ctx context.Context, wishlistItemID uuid.UUID, triggerType string, threshold *float64) {
	_, _ = p.Pool.Exec(ctx,
		`INSERT INTO alert_rules (wishlist_item_id, trigger_type, threshold_value)
		 VALUES ($1, $2, $3)
		 ON CONFLICT DO NOTHING`,
		wishlistItemID, triggerType, threshold,
	)
}

// RemoveFromWishlist elimina un item de la wishlist del usuario.
func (p *Pool) RemoveFromWishlist(ctx context.Context, userID, itemID uuid.UUID) error {
	result, err := p.Pool.Exec(ctx,
		`DELETE FROM wishlist_items wi
		 USING wishlists wl
		 WHERE wi.id = $1 AND wi.wishlist_id = wl.id AND wl.user_id = $2`,
		itemID, userID,
	)
	if err != nil {
		return fmt.Errorf("eliminar de wishlist: %w", err)
	}
	if result.RowsAffected() == 0 {
		return fmt.Errorf("item no encontrado o no pertenece al usuario")
	}
	return nil
}

// UpdateWishlistItem actualiza el precio objetivo y preferencias de notificación.
func (p *Pool) UpdateWishlistItem(ctx context.Context, userID, itemID uuid.UUID, targetPrice *float64, notifyAnyDrop, notifyBackInStock bool) error {
	result, err := p.Pool.Exec(ctx,
		`UPDATE wishlist_items wi
		 SET target_price = $1, notify_any_drop = $2, notify_back_in_stock = $3
		 FROM wishlists wl
		 WHERE wi.id = $4 AND wi.wishlist_id = wl.id AND wl.user_id = $5`,
		targetPrice, notifyAnyDrop, notifyBackInStock, itemID, userID,
	)
	if err != nil {
		return fmt.Errorf("actualizar wishlist item: %w", err)
	}
	if result.RowsAffected() == 0 {
		return fmt.Errorf("item no encontrado")
	}
	return nil
}

// ─── ALERTAS ─────────────────────────────────────────────────────────────────

// AlertWithContext contiene toda la información necesaria para evaluar y enviar una alerta.
type AlertWithContext struct {
	AlertID         uuid.UUID
	WishlistItemID  uuid.UUID
	UserID          uuid.UUID
	ProductID       uuid.UUID
	ProductName     string
	PushToken       *string
	TriggerType     string
	ThresholdValue  *float64
	LastTriggered   *time.Time
	CooldownMinutes int
}

// GetActiveAlertsForProduct retorna todas las alertas activas de usuarios que siguen un producto.
// Se usa después de detectar un cambio de precio para saber a quién notificar.
func (p *Pool) GetActiveAlertsForProduct(ctx context.Context, productID uuid.UUID) ([]AlertWithContext, error) {
	sql := `
		SELECT
			ar.id AS alert_id,
			ar.wishlist_item_id,
			wl.user_id,
			wi.product_id,
			pr.name AS product_name,
			u.push_token,
			ar.trigger_type,
			ar.threshold_value,
			ar.last_triggered,
			ar.cooldown_minutes
		FROM alert_rules ar
		JOIN wishlist_items wi ON wi.id = ar.wishlist_item_id
		JOIN wishlists wl ON wl.id = wi.wishlist_id
		JOIN users u ON u.id = wl.user_id
		JOIN products pr ON pr.id = wi.product_id
		WHERE wi.product_id = $1
		  AND ar.is_active = TRUE
		  AND u.push_token IS NOT NULL
	`

	rows, err := p.Pool.Query(ctx, sql, productID)
	if err != nil {
		return nil, fmt.Errorf("obtener alertas activas: %w", err)
	}
	defer rows.Close()

	var alerts []AlertWithContext
	for rows.Next() {
		var a AlertWithContext
		err := rows.Scan(
			&a.AlertID, &a.WishlistItemID, &a.UserID, &a.ProductID,
			&a.ProductName, &a.PushToken, &a.TriggerType,
			&a.ThresholdValue, &a.LastTriggered, &a.CooldownMinutes,
		)
		if err != nil {
			return nil, fmt.Errorf("scanear alerta: %w", err)
		}
		alerts = append(alerts, a)
	}

	return alerts, rows.Err()
}

// UpdateAlertLastTriggered marca que una alerta fue disparada.
func (p *Pool) UpdateAlertLastTriggered(ctx context.Context, alertID uuid.UUID) error {
	_, err := p.Pool.Exec(ctx,
		`UPDATE alert_rules SET last_triggered = NOW() WHERE id = $1`,
		alertID,
	)
	return err
}

// LogNotification registra una notificación enviada (para deduplicación y auditoría).
func (p *Pool) LogNotification(ctx context.Context, userID, productID uuid.UUID, notifType string, oldPrice, newPrice *float64) error {
	_, err := p.Pool.Exec(ctx,
		`INSERT INTO notification_log (user_id, product_id, type, old_price, new_price)
		 VALUES ($1, $2, $3, $4, $5)`,
		userID, productID, notifType, oldPrice, newPrice,
	)
	return err
}

// GetNotificationHistory obtiene las últimas notificaciones de un usuario.
func (p *Pool) GetNotificationHistory(ctx context.Context, userID uuid.UUID, limit int) ([]map[string]any, error) {
	sql := `
		SELECT nl.id, nl.type, nl.old_price, nl.new_price, nl.sent_at,
		       p.name AS product_name, p.image_url AS product_image_url
		FROM notification_log nl
		JOIN products p ON p.id = nl.product_id
		WHERE nl.user_id = $1
		ORDER BY nl.sent_at DESC
		LIMIT $2
	`

	rows, err := p.Pool.Query(ctx, sql, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var notifications []map[string]any
	for rows.Next() {
		var id uuid.UUID
		var notifType, productName string
		var oldPrice, newPrice *float64
		var sentAt time.Time
		var productImageURL *string

		if err := rows.Scan(&id, &notifType, &oldPrice, &newPrice, &sentAt, &productName, &productImageURL); err != nil {
			return nil, err
		}

		notifications = append(notifications, map[string]any{
			"id":                id,
			"type":              notifType,
			"old_price":         oldPrice,
			"new_price":         newPrice,
			"sent_at":           sentAt,
			"product_name":      productName,
			"product_image_url": productImageURL,
		})
	}

	return notifications, rows.Err()
}

// GetListingsToCheck retorna los listings que deben rastrearse (last_checked < threshold).
// La frecuencia es adaptativa: más watchers = threshold más corto.
func (p *Pool) GetListingsToCheck(ctx context.Context, limit int) ([]Listing, error) {
	sql := `
		SELECT l.id, l.product_id, l.store_id, s.name, l.external_url, l.external_id,
		       l.in_stock, l.last_checked
		FROM listings l
		JOIN stores s ON s.id = l.store_id
		WHERE s.is_active = TRUE
		  AND (
		  	-- Productos con > 100 watchers: revisar cada 30 min
		  	(l.watcher_count > 100 AND l.last_checked < NOW() - INTERVAL '30 minutes') OR
		  	-- Productos con 10–100 watchers: cada 2 h
		  	(l.watcher_count BETWEEN 10 AND 100 AND l.last_checked < NOW() - INTERVAL '2 hours') OR
		  	-- Productos con 1–9 watchers: cada 6 h
		  	(l.watcher_count BETWEEN 1 AND 9 AND l.last_checked < NOW() - INTERVAL '6 hours') OR
		  	-- Sin watchers: cada 24 h
		  	(l.watcher_count = 0 AND l.last_checked < NOW() - INTERVAL '24 hours')
		  )
		ORDER BY l.last_checked ASC
		LIMIT $1
	`
	// Nota: watcher_count es una columna calculada que agregamos como materialized view
	// En MVP simplificado usamos una subquery inline
	sqlSimple := `
		SELECT l.id, l.product_id, l.store_id, s.name, l.external_url, l.external_id,
		       l.in_stock, l.last_checked
		FROM listings l
		JOIN stores s ON s.id = l.store_id
		WHERE s.is_active = TRUE
		  AND l.last_checked < NOW() - INTERVAL '1 hour'
		ORDER BY l.last_checked ASC
		LIMIT $1
	`
	_ = sql // usar versión simple en MVP

	rows, err := p.Pool.Query(ctx, sqlSimple, limit)
	if err != nil {
		return nil, fmt.Errorf("obtener listings a rastrear: %w", err)
	}
	defer rows.Close()

	var listings []Listing
	for rows.Next() {
		var l Listing
		err := rows.Scan(
			&l.ID, &l.ProductID, &l.StoreID, &l.StoreName,
			&l.ExternalURL, &l.ExternalID, &l.InStock, &l.LastChecked,
		)
		if err != nil {
			return nil, err
		}
		listings = append(listings, l)
	}

	return listings, rows.Err()
}

// GetStoreConfig retorna la configuración del scraper para una tienda.
func (p *Pool) GetStoreConfig(ctx context.Context, storeID string) (map[string]any, error) {
	var config map[string]any
	err := p.Pool.QueryRow(ctx,
		`SELECT scrape_config FROM stores WHERE id = $1`,
		storeID,
	).Scan(&config)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	return config, err
}

