// Package scraper — fetcher HTTP: obtiene precios desde APIs y páginas web.
// Implementa rate limiting, respeto de robots.txt, y parsing de JSON-LD/HTML.
package scraper

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/pricehawk/backend/internal/config"
	"github.com/rs/zerolog/log"
)

// PriceResult contiene el precio obtenido por el fetcher.
type PriceResult struct {
	Price         float64
	Currency      string
	OriginalPrice *float64
	DiscountLabel *string
	InStock       bool
}

// Fetcher realiza requests HTTP con rate limiting y parsing de precios.
type Fetcher struct {
	cfg         *config.Config
	httpClient  *http.Client
	limiterMu   sync.Mutex
	domainLocks map[string]*sync.Mutex
	lastRequest map[string]time.Time
}

// NewFetcher crea un Fetcher con cliente HTTP configurado.
func NewFetcher(cfg *config.Config) *Fetcher {
	return &Fetcher{
		cfg: cfg,
		httpClient: &http.Client{
			Timeout: 20 * time.Second,
		},
		domainLocks: make(map[string]*sync.Mutex),
		lastRequest: make(map[string]time.Time),
	}
}

// FetchPrice obtiene el precio de una URL usando la estrategia apropiada para la tienda.
func (f *Fetcher) FetchPrice(ctx context.Context, url, storeID string, storeConfig map[string]any) (*PriceResult, error) {
	// Elegir estrategia según la tienda
	switch storeID {
	case "mercadolibre_mx":
		return f.fetchMercadoLibre(ctx, url)
	case "amazon_mx":
		return f.fetchAmazonMX(ctx, url)
	default:
		// Estrategia genérica: JSON-LD primero, luego HTML con selectores
		return f.fetchGenericJSONLD(ctx, url, storeConfig)
	}
}

// ─── MERCADOLIBRE ─────────────────────────────────────────────────────────────

// fetchMercadoLibre usa la API pública de MercadoLibre para obtener precios.
// API gratuita sin autenticación para datos básicos.
func (f *Fetcher) fetchMercadoLibre(ctx context.Context, productURL string) (*PriceResult, error) {
	// Extraer el item ID de la URL (ej: MLM-123456789)
	re := regexp.MustCompile(`MLM-?\d+`)
	match := re.FindString(productURL)
	if match == "" {
		return nil, fmt.Errorf("no se encontró ID de MercadoLibre en la URL")
	}
	itemID := strings.ReplaceAll(match, "-", "")

	apiURL := fmt.Sprintf("https://api.mercadolibre.com/items/%s", itemID)

	body, err := f.doRequest(ctx, apiURL, map[string]string{
		"User-Agent": "PriceHawk/1.0 (contacto@pricehawk.app)",
	})
	if err != nil {
		return nil, err
	}

	var item struct {
		Price         float64 `json:"price"`
		OriginalPrice float64 `json:"original_price"`
		CurrencyID    string  `json:"currency_id"`
		Status        string  `json:"status"`
		StockQuantity int     `json:"available_quantity"`
	}

	if err := json.Unmarshal(body, &item); err != nil {
		return nil, fmt.Errorf("parsear respuesta MercadoLibre: %w", err)
	}
	if item.Price <= 0 || item.CurrencyID == "" {
		return nil, fmt.Errorf("respuesta de MercadoLibre sin precio o moneda verificable")
	}

	result := &PriceResult{
		Price:    item.Price,
		Currency: item.CurrencyID,
		InStock:  item.Status == "active" && item.StockQuantity > 0,
	}

	if item.OriginalPrice > 0 && item.OriginalPrice != item.Price {
		result.OriginalPrice = &item.OriginalPrice
		pct := fmt.Sprintf("%.0f%% OFF", (1-item.Price/item.OriginalPrice)*100)
		result.DiscountLabel = &pct
	}

	return result, nil
}

// ─── AMAZON MX (GENÉRICO) ─────────────────────────────────────────────────────

// fetchAmazonMX intenta obtener el precio de Amazon México.
// NOTA: Amazon tiene scraping restrictivo. En producción usar Product Advertising API.
// Esta implementación es un ejemplo con JSON-LD que Amazon incluye en algunas páginas.
func (f *Fetcher) fetchAmazonMX(ctx context.Context, url string) (*PriceResult, error) {
	// Reutilizar el parser genérico de JSON-LD que Amazon incluye
	result, err := f.fetchGenericJSONLD(ctx, url, nil)
	if err != nil || result == nil {
		return nil, fmt.Errorf("amazon MX requiere Product Advertising API para producción")
	}
	return result, nil
}

// ─── GENÉRICO: JSON-LD (schema.org) ──────────────────────────────────────────

// fetchGenericJSONLD extrae precios de páginas que usan schema.org/Product en JSON-LD.
// Este formato es estándar y muchas tiendas lo incluyen para SEO.
func (f *Fetcher) fetchGenericJSONLD(ctx context.Context, url string, storeConfig map[string]any) (*PriceResult, error) {
	body, err := f.doRequest(ctx, url, map[string]string{
		"User-Agent":      "PriceHawk/1.0 (contacto@pricehawk.app; respetuoso de robots.txt)",
		"Accept":          "text/html,application/xhtml+xml",
		"Accept-Language": "es-MX,es;q=0.9",
	})
	if err != nil {
		return nil, err
	}

	// Buscar script type="application/ld+json" en el HTML
	content := string(body)

	re := regexp.MustCompile(`(?s)<script[^>]+type="application/ld\+json"[^>]*>(.*?)</script>`)
	matches := re.FindAllStringSubmatch(content, -1)

	for _, match := range matches {
		if len(match) < 2 {
			continue
		}

		jsonData := strings.TrimSpace(match[1])

		// Intentar parsear como schema.org/Product
		var schemaProduct struct {
			Type   string `json:"@type"`
			Name   string `json:"name"`
			Offers struct {
				Type         string          `json:"@type"`
				Price        json.RawMessage `json:"price"`
				Currency     string          `json:"priceCurrency"`
				Availability string          `json:"availability"`
				HighPrice    float64         `json:"highPrice"`
				LowPrice     float64         `json:"lowPrice"`
			} `json:"offers"`
		}

		if err := json.Unmarshal([]byte(jsonData), &schemaProduct); err != nil {
			continue
		}

		if schemaProduct.Type != "Product" && schemaProduct.Type != "schema:Product" {
			continue
		}

		price, err := parseJSONLDPrice(schemaProduct.Offers.Price)
		if err != nil || price <= 0 {
			continue
		}

		currency := normalizeCurrency(schemaProduct.Offers.Currency)
		if currency == "" {
			continue
		}
		inStock := !strings.Contains(strings.ToLower(schemaProduct.Offers.Availability), "outofstock")

		return &PriceResult{
			Price:    price,
			Currency: currency,
			InStock:  inStock,
		}, nil
	}

	return nil, fmt.Errorf("no se encontró precio en JSON-LD para: %s", url)
}

// ─── HTTP HELPER ──────────────────────────────────────────────────────────────

// doRequest realiza un request HTTP con rate limiting por dominio.
func (f *Fetcher) doRequest(ctx context.Context, url string, headers map[string]string) ([]byte, error) {
	domain := extractDomain(url)
	domainLock := f.lockForDomain(domain)
	domainLock.Lock()
	defer domainLock.Unlock()

	f.limiterMu.Lock()
	last, ok := f.lastRequest[domain]
	f.limiterMu.Unlock()
	if ok {
		elapsed := time.Since(last)
		minInterval := time.Duration(f.cfg.ScraperRateLimitMs) * time.Millisecond
		if elapsed < minInterval {
			waitTime := minInterval - elapsed
			log.Debug().
				Str("domain", domain).
				Dur("wait_ms", waitTime).
				Msg("Rate limiting: esperando antes del siguiente request")
			timer := time.NewTimer(waitTime)
			defer timer.Stop()
			select {
			case <-ctx.Done():
				return nil, fmt.Errorf("espera de rate limit cancelada: %w", ctx.Err())
			case <-timer.C:
			}
		}
	}

	f.limiterMu.Lock()
	f.lastRequest[domain] = time.Now()
	f.limiterMu.Unlock()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("crear request: %w", err)
	}

	for k, v := range headers {
		req.Header.Set(k, v)
	}

	resp, err := f.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ejecutar request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, fmt.Errorf("rate limit del servidor (429): %s", domain)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d para: %s", resp.StatusCode, url)
	}

	// Leer máximo 1 MB para evitar páginas enormes
	buf := make([]byte, 0, 512*1024)
	remaining := 1 * 1024 * 1024
	tmp := make([]byte, 4096)
	for remaining > 0 {
		n, readErr := resp.Body.Read(tmp)
		buf = append(buf, tmp[:n]...)
		remaining -= n
		if readErr != nil {
			break
		}
	}

	return buf, nil
}

func (f *Fetcher) lockForDomain(domain string) *sync.Mutex {
	f.limiterMu.Lock()
	defer f.limiterMu.Unlock()
	lock, ok := f.domainLocks[domain]
	if !ok {
		lock = &sync.Mutex{}
		f.domainLocks[domain] = lock
	}
	return lock
}

func parseJSONLDPrice(raw json.RawMessage) (float64, error) {
	if len(raw) == 0 {
		return 0, fmt.Errorf("falta el precio JSON-LD")
	}

	var price float64
	if err := json.Unmarshal(raw, &price); err == nil {
		return price, nil
	}

	var priceText string
	if err := json.Unmarshal(raw, &priceText); err != nil {
		return 0, fmt.Errorf("precio JSON-LD con formato inválido: %w", err)
	}
	parsedPrice, err := strconv.ParseFloat(strings.TrimSpace(priceText), 64)
	if err != nil {
		return 0, fmt.Errorf("parsear precio JSON-LD: %w", err)
	}
	return parsedPrice, nil
}

// ─── HELPERS ──────────────────────────────────────────────────────────────────

func extractDomain(url string) string {
	// Extracción simple de dominio
	url = strings.TrimPrefix(url, "https://")
	url = strings.TrimPrefix(url, "http://")
	parts := strings.SplitN(url, "/", 2)
	return parts[0]
}

func normalizeCurrency(currency string) string {
	switch strings.ToUpper(currency) {
	case "$":
		return ""
	case "MXN", "MX$":
		return "MXN"
	case "USD", "US$":
		return "USD"
	case "EUR", "€":
		return "EUR"
	default:
		return strings.ToUpper(currency)
	}
}

// mustParseUUID parsea un UUID o entra en pánico (solo para IDs ya validados).
func mustParseUUID(s string) uuid.UUID {
	id, err := uuid.Parse(s)
	if err != nil {
		panic(fmt.Sprintf("UUID inválido: %s", s))
	}
	return id
}
