// Package cache gestiona el cliente de Valkey/Redis.
// Se usa para: caché de respuestas, sesiones, deduplicación de alertas.
package cache

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/pricehawk/backend/internal/config"
	"github.com/rs/zerolog/log"
)

// Client es el wrapper del cliente Valkey.
type Client struct {
	rdb *redis.Client
}

// New crea y verifica la conexión a Valkey/Redis.
func New(cfg *config.Config) (*Client, error) {
	opts, err := redis.ParseURL(cfg.RedisURL)
	if err != nil {
		return nil, fmt.Errorf("parsear REDIS_URL: %w", err)
	}

	rdb := redis.NewClient(opts)

	// Verificar conexión
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := rdb.Ping(ctx).Err(); err != nil {
		return nil, fmt.Errorf("ping a Valkey fallido: %w", err)
	}

	log.Info().Str("addr", opts.Addr).Msg("Conectado a Valkey")
	return &Client{rdb: rdb}, nil
}

// Close cierra la conexión al cliente.
func (c *Client) Close() error {
	return c.rdb.Close()
}

// Raw retorna el cliente raw (para Asynq).
func (c *Client) Raw() *redis.Client {
	return c.rdb
}

// ─── OPERACIONES DE CACHÉ ────────────────────────────────────────────────────

// SetJSON serializa un valor a JSON y lo guarda con TTL.
func (c *Client) SetJSON(ctx context.Context, key string, value any, ttl time.Duration) error {
	data, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("serializar valor para caché: %w", err)
	}
	return c.rdb.Set(ctx, key, data, ttl).Err()
}

// GetJSON obtiene un valor del caché y lo deserializa. Retorna false si no existe.
func (c *Client) GetJSON(ctx context.Context, key string, dest any) (bool, error) {
	data, err := c.rdb.Get(ctx, key).Bytes()
	if err == redis.Nil {
		return false, nil // cache miss
	}
	if err != nil {
		return false, fmt.Errorf("obtener del caché: %w", err)
	}

	if err := json.Unmarshal(data, dest); err != nil {
		return false, fmt.Errorf("deserializar valor del caché: %w", err)
	}

	return true, nil
}

// Delete elimina una clave del caché.
func (c *Client) Delete(ctx context.Context, keys ...string) error {
	return c.rdb.Del(ctx, keys...).Err()
}

// Exists verifica si una clave existe (para deduplicación).
func (c *Client) Exists(ctx context.Context, key string) (bool, error) {
	n, err := c.rdb.Exists(ctx, key).Result()
	return n > 0, err
}

// SetNX establece una clave solo si NO existe (mutex distribuido simple).
// Retorna true si se estableció (clave era nueva), false si ya existía.
func (c *Client) SetNX(ctx context.Context, key string, value string, ttl time.Duration) (bool, error) {
	return c.rdb.SetNX(ctx, key, value, ttl).Result()
}

// ─── CLAVES PREDEFINIDAS ─────────────────────────────────────────────────────

const (
	// TTLSearch es el tiempo de vida de los resultados de búsqueda en caché.
	TTLSearch = 5 * time.Minute

	// TTLProduct es el TTL del detalle de un producto.
	TTLProduct = 10 * time.Minute

	// TTLCurrentPrices es el TTL de los precios actuales de un producto.
	TTLCurrentPrices = 2 * time.Minute

	// TTLNotifDedup es el TTL de deduplicación de notificaciones (1 día).
	TTLNotifDedup = 24 * time.Hour
)

// KeySearch genera la clave de caché para resultados de búsqueda.
func KeySearch(query, category string, cursor string) string {
	return fmt.Sprintf("search:%s:%s:%s", query, category, cursor)
}

// KeyProduct genera la clave de caché para un producto.
func KeyProduct(productID string) string {
	return fmt.Sprintf("product:%s", productID)
}

// KeyCurrentPrices genera la clave para precios actuales de un producto.
func KeyCurrentPrices(productID string) string {
	return fmt.Sprintf("prices:%s", productID)
}

// KeyNotifDedup genera la clave de deduplicación para una notificación.
// Previene enviar la misma alerta más de una vez por día por usuario+producto+tipo.
func KeyNotifDedup(userID, productID, alertType string) string {
	today := time.Now().Format("2006-01-02")
	return fmt.Sprintf("notif_dedup:%s:%s:%s:%s", userID, productID, alertType, today)
}

