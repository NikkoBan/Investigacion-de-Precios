// Package alerts — cliente de FCM para enviar Web Push notifications.
// Exclusivo para navegadores web (Web Push vía FCM HTTP v1).
package alerts

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/pricehawk/backend/internal/config"
	"github.com/rs/zerolog/log"
)

// PushService gestiona el envío de push notifications vía FCM HTTP v1 API.
type PushService struct {
	cfg        *config.Config
	httpClient *http.Client
	projectID  string
	serverKey  string
}

// NewPushService crea un PushService con el cliente HTTP configurado.
func NewPushService(cfg *config.Config) *PushService {
	return &PushService{
		cfg:       cfg,
		projectID: cfg.FCMProjectID,
		serverKey: cfg.FCMServerKey,
		httpClient: &http.Client{
			Timeout: 10 * time.Second,
		},
	}
}

// fcmMessage es el payload para la FCM HTTP v1 API.
type fcmMessage struct {
	Message fcmMessageBody `json:"message"`
}

type fcmMessageBody struct {
	Token        string            `json:"token"`
	Notification fcmNotification   `json:"notification"`
	Data         map[string]string `json:"data,omitempty"`
	Webpush      *fcmWebpush       `json:"webpush,omitempty"`
}

type fcmNotification struct {
	Title    string `json:"title"`
	Body     string `json:"body"`
	ImageURL string `json:"image,omitempty"`
}

type fcmWebpush struct {
	Headers      map[string]string `json:"headers,omitempty"`
	Notification map[string]any    `json:"notification,omitempty"`
}

// Send envía una push notification al token FCM especificado.
// Si FCMServerKey no está configurado, solo loguea (modo desarrollo).
func (p *PushService) Send(ctx context.Context, token string, notif PushNotification) error {
	if p.serverKey == "" {
		log.Info().
			Str("token_prefix", safeTokenPrefix(token)).
			Str("title", notif.Title).
			Str("body", notif.Body).
			Msg("[DEV] Push notification simulada (FCM_SERVER_KEY no configurado)")
		return nil
	}

	// Convertir data map[string]any → map[string]string (FCM requiere strings)
	dataStr := make(map[string]string)
	for k, v := range notif.Data {
		dataStr[k] = fmt.Sprintf("%v", v)
	}

	msg := fcmMessage{
		Message: fcmMessageBody{
			Token: token,
			Notification: fcmNotification{
				Title:    notif.Title,
				Body:     notif.Body,
				ImageURL: notif.ImageURL,
			},
			Data: dataStr,
			Webpush: &fcmWebpush{
				Headers: map[string]string{
					"Urgency": "high",
				},
			},
		},
	}

	payload, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("serializar mensaje FCM: %w", err)
	}

	url := fmt.Sprintf("https://fcm.googleapis.com/v1/projects/%s/messages:send", p.projectID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("crear request FCM: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.serverKey)

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("enviar request FCM: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("FCM respondió con status %d", resp.StatusCode)
	}

	log.Debug().
		Str("token_prefix", safeTokenPrefix(token)).
		Str("title", notif.Title).
		Msg("Push notification enviada exitosamente")

	return nil
}

// safeTokenPrefix retorna los primeros 10 caracteres del token para logs (sin exponer el token completo).
func safeTokenPrefix(token string) string {
	if len(token) > 10 {
		return token[:10] + "..."
	}
	return token
}

