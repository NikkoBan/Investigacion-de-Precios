// Package alerts — detector de cambios de precio y sistema de push notifications.
// Pipeline: cambio detectado → evaluar reglas → verificar cooldown → push FCM/APNs.
package alerts

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/pricehawk/backend/internal/cache"
	"github.com/pricehawk/backend/internal/db"
	"github.com/rs/zerolog/log"
)

// Detector evalúa alertas y envía notificaciones push cuando se detecta un cambio de precio.
type Detector struct {
	db       *db.Pool
	cache    *cache.Client
	pushSvc  *PushService
}

// NewDetector crea un Detector con sus dependencias.
func NewDetector(database *db.Pool, cacheClient *cache.Client, pushSvc *PushService) *Detector {
	return &Detector{
		db:      database,
		cache:   cacheClient,
		pushSvc: pushSvc,
	}
}

// PriceChange contiene la información del cambio de precio detectado.
type PriceChange struct {
	ProductID    uuid.UUID
	ListingID    uuid.UUID
	StoreID      string
	OldPrice     float64
	NewPrice     float64
	Currency     string
	InStock      bool
	OldInStock   bool
}

// EvaluateAlerts se llama cuando el scraper detecta un cambio de precio.
// Evalúa todas las reglas activas para ese producto y envía push notifications.
func (d *Detector) EvaluateAlerts(ctx context.Context, change PriceChange) error {
	alerts, err := d.db.GetActiveAlertsForProduct(ctx, change.ProductID)
	if err != nil {
		return fmt.Errorf("obtener alertas activas: %w", err)
	}

	if len(alerts) == 0 {
		return nil
	}

	log.Info().
		Str("product_id", change.ProductID.String()).
		Int("alert_count", len(alerts)).
		Float64("old_price", change.OldPrice).
		Float64("new_price", change.NewPrice).
		Msg("Evaluando alertas tras cambio de precio")

	for _, alert := range alerts {
		if err := d.processAlert(ctx, alert, change); err != nil {
			// Log error pero continúa con las demás alertas
			log.Error().Err(err).
				Str("alert_id", alert.AlertID.String()).
				Str("user_id", alert.UserID.String()).
				Msg("Error procesando alerta")
		}
	}

	return nil
}

// processAlert evalúa una alerta individual y envía push si corresponde.
func (d *Detector) processAlert(ctx context.Context, alert db.AlertWithContext, change PriceChange) error {
	// 1. Verificar cooldown (evita spam)
	if alert.LastTriggered != nil {
		cooldown := time.Duration(alert.CooldownMinutes) * time.Minute
		if time.Since(*alert.LastTriggered) < cooldown {
			log.Debug().
				Str("alert_id", alert.AlertID.String()).
				Msg("Alerta en cooldown, se omite")
			return nil
		}
	}

	// 2. Verificar deduplicación diaria en caché
	dedupKey := cache.KeyNotifDedup(
		alert.UserID.String(),
		change.ProductID.String(),
		alert.TriggerType,
	)
	alreadySent, err := d.cache.Exists(ctx, dedupKey)
	if err != nil {
		log.Warn().Err(err).Msg("Error verificando deduplicación")
	}
	if alreadySent {
		return nil
	}

	// 3. Evaluar si se cumple la condición de la alerta
	shouldNotify, notification := d.evaluateCondition(alert, change)
	if !shouldNotify {
		return nil
	}

	// 4. Enviar push notification
	if alert.PushToken == nil || *alert.PushToken == "" {
		return nil
	}

	if err := d.pushSvc.Send(ctx, *alert.PushToken, notification); err != nil {
		return fmt.Errorf("enviar push: %w", err)
	}

	// 5. Marcar cooldown y deduplicación
	_, _ = d.cache.SetNX(ctx, dedupKey, "1", cache.TTLNotifDedup)
	_ = d.db.UpdateAlertLastTriggered(ctx, alert.AlertID)

	// 6. Registrar en el log de notificaciones
	oldPrice := change.OldPrice
	newPrice := change.NewPrice
	_ = d.db.LogNotification(ctx, alert.UserID, change.ProductID, alert.TriggerType, &oldPrice, &newPrice)

	log.Info().
		Str("user_id", alert.UserID.String()).
		Str("product_id", change.ProductID.String()).
		Str("type", alert.TriggerType).
		Float64("old_price", change.OldPrice).
		Float64("new_price", change.NewPrice).
		Msg("Push notification enviada")

	return nil
}

// PushNotification contiene el payload de la notificación push.
type PushNotification struct {
	Title    string         `json:"title"`
	Body     string         `json:"body"`
	Data     map[string]any `json:"data"`
	ImageURL string         `json:"image_url,omitempty"`
}

// evaluateCondition evalúa si la condición de la alerta se cumple.
// Retorna (shouldNotify bool, notification PushNotification).
func (d *Detector) evaluateCondition(alert db.AlertWithContext, change PriceChange) (bool, PushNotification) {
	switch alert.TriggerType {
	case "price_drop":
		// Solo notificar si el precio bajó
		if change.NewPrice >= change.OldPrice {
			return false, PushNotification{}
		}

		dropAmount := change.OldPrice - change.NewPrice
		dropPct := (dropAmount / change.OldPrice) * 100

		// Solo notificar si bajó al menos 1% (evitar ruido por variaciones de centavos)
		if dropPct < 1.0 {
			return false, PushNotification{}
		}

		return true, PushNotification{
			Title: fmt.Sprintf("📉 Bajó de precio: %s", alert.ProductName),
			Body: fmt.Sprintf(
				"Ahora $%.2f %s (antes $%.2f, -%.1f%%)",
				change.NewPrice, change.Currency, change.OldPrice, dropPct,
			),
			Data: map[string]any{
				"type":       "price_drop",
				"product_id": change.ProductID.String(),
				"new_price":  change.NewPrice,
				"old_price":  change.OldPrice,
				"store_id":   change.StoreID,
			},
		}

	case "target_price":
		// Solo notificar si el precio alcanzó o bajó del objetivo
		if alert.ThresholdValue == nil {
			return false, PushNotification{}
		}
		if change.NewPrice > *alert.ThresholdValue {
			return false, PushNotification{}
		}

		return true, PushNotification{
			Title: fmt.Sprintf("🎯 ¡Precio objetivo alcanzado! %s", alert.ProductName),
			Body: fmt.Sprintf(
				"$%.2f %s (tu meta: $%.2f)",
				change.NewPrice, change.Currency, *alert.ThresholdValue,
			),
			Data: map[string]any{
				"type":         "target_price",
				"product_id":   change.ProductID.String(),
				"new_price":    change.NewPrice,
				"target_price": *alert.ThresholdValue,
			},
		}

	case "back_in_stock":
		// Solo notificar si el producto volvió a estar disponible
		if change.InStock && !change.OldInStock {
			return true, PushNotification{
				Title: fmt.Sprintf("✅ Volvió al stock: %s", alert.ProductName),
				Body:  fmt.Sprintf("Ya disponible por $%.2f %s", change.NewPrice, change.Currency),
				Data: map[string]any{
					"type":       "back_in_stock",
					"product_id": change.ProductID.String(),
					"new_price":  change.NewPrice,
					"store_id":   change.StoreID,
				},
			}
		}
		return false, PushNotification{}

	default:
		return false, PushNotification{}
	}
}

