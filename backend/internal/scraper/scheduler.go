// Package scraper — motor de rastreo de precios con workers concurrentes.
// Usa Asynq para la cola de tareas y Colly para el scraping HTTP.
package scraper

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/hibiken/asynq"
	"github.com/pricehawk/backend/internal/alerts"
	"github.com/pricehawk/backend/internal/config"
	"github.com/pricehawk/backend/internal/db"
	"github.com/rs/zerolog/log"
)

// Tipos de tareas en la cola
const (
	TaskTypeScrapePrice  = "scraper:price"
	TaskTypeEnqueueBatch = "scraper:enqueue_batch"
)

// ScrapePricePayload es el payload de un job individual de scraping.
type ScrapePricePayload struct {
	ListingID   string `json:"listing_id"`
	StoreID     string `json:"store_id"`
	ExternalURL string `json:"external_url"`
	ProductID   string `json:"product_id"`
}

// Scheduler encola los listings que necesitan ser revisados.
type Scheduler struct {
	db     *db.Pool
	client *asynq.Client
	cfg    *config.Config
}

// NewScheduler crea un Scheduler.
func NewScheduler(database *db.Pool, asynqClient *asynq.Client, cfg *config.Config) *Scheduler {
	return &Scheduler{
		db:     database,
		client: asynqClient,
		cfg:    cfg,
	}
}

// EnqueuePendingListings consulta la DB y encola los listings que necesitan revisión.
// Este método se llama desde un cron job cada minuto.
func (s *Scheduler) EnqueuePendingListings(ctx context.Context) error {
	listings, err := s.db.GetListingsToCheck(ctx, 100) // batch de hasta 100
	if err != nil {
		return fmt.Errorf("obtener listings pendientes: %w", err)
	}

	if len(listings) == 0 {
		return nil
	}

	log.Info().Int("count", len(listings)).Msg("Encolando listings para rastreo")

	for _, listing := range listings {
		if listing.ExternalURL == nil {
			continue
		}

		payload := ScrapePricePayload{
			ListingID:   listing.ID.String(),
			StoreID:     listing.StoreID,
			ExternalURL: *listing.ExternalURL,
			ProductID:   listing.ProductID.String(),
		}

		payloadBytes, err := json.Marshal(payload)
		if err != nil {
			log.Error().Err(err).Msg("Error serializando payload")
			continue
		}

		task := asynq.NewTask(TaskTypeScrapePrice, payloadBytes,
			asynq.MaxRetry(3),
			asynq.Timeout(30*time.Second),
			asynq.Unique(24*time.Hour), // evitar duplicados en la cola
		)

		// Encolar con prioridad según el store
		_, err = s.client.EnqueueContext(ctx, task)
		if err != nil && err != asynq.ErrDuplicateTask {
			log.Error().Err(err).Str("listing_id", listing.ID.String()).Msg("Error encolando tarea")
		}
	}

	return nil
}

// ─── WORKER ───────────────────────────────────────────────────────────────────

// Worker procesa las tareas de scraping de la cola.
type Worker struct {
	db       *db.Pool
	detector *alerts.Detector
	cfg      *config.Config
	fetcher  *Fetcher
}

// NewWorker crea un Worker con sus dependencias.
func NewWorker(database *db.Pool, detector *alerts.Detector, cfg *config.Config) *Worker {
	return &Worker{
		db:       database,
		detector: detector,
		cfg:      cfg,
		fetcher:  NewFetcher(cfg),
	}
}

// HandleScrapePrice es el handler de Asynq para tareas de tipo TaskTypeScrapePrice.
func (w *Worker) HandleScrapePrice(ctx context.Context, task *asynq.Task) error {
	var payload ScrapePricePayload
	if err := json.Unmarshal(task.Payload(), &payload); err != nil {
		return fmt.Errorf("deserializar payload: %w", err)
	}

	log.Debug().
		Str("listing_id", payload.ListingID).
		Str("store_id", payload.StoreID).
		Str("url", payload.ExternalURL).
		Msg("Iniciando scraping de precio")

	// Obtener la configuración del scraper para esta tienda
	storeConfig, err := w.db.GetStoreConfig(ctx, payload.StoreID)
	if err != nil {
		return fmt.Errorf("obtener config de tienda: %w", err)
	}

	// Scraping del precio
	result, err := w.fetcher.FetchPrice(ctx, payload.ExternalURL, payload.StoreID, storeConfig)
	if err != nil {
		log.Warn().Err(err).
			Str("url", payload.ExternalURL).
			Str("store", payload.StoreID).
			Msg("Error obteniendo precio")
		return fmt.Errorf("scraping fallido: %w", err)
	}

	log.Debug().
		Str("listing_id", payload.ListingID).
		Float64("price", result.Price).
		Str("currency", result.Currency).
		Bool("in_stock", result.InStock).
		Msg("Precio obtenido")

	// Registrar el precio SI cambió (lógica core del sistema)
	listingID := mustParseUUID(payload.ListingID)
	update, err := w.db.RecordPriceIfChanged(
		ctx, listingID,
		result.Price, result.Currency,
		result.OriginalPrice, result.DiscountLabel,
		result.InStock,
	)
	if err != nil {
		return fmt.Errorf("registrar precio: %w", err)
	}

	if update.Changed {
		log.Info().
			Str("listing_id", payload.ListingID).
			Float64("price", result.Price).
			Msg("Precio o disponibilidad cambió — evaluando alertas")

		// Disparar evaluación de alertas de forma asíncrona
		go func() {
			productID := mustParseUUID(payload.ProductID)
			change := alerts.PriceChange{
				ProductID:  productID,
				ListingID:  listingID,
				StoreID:    payload.StoreID,
				OldPrice:   update.PreviousPrice,
				NewPrice:   result.Price,
				Currency:   result.Currency,
				InStock:    result.InStock,
				OldInStock: update.PreviousInStock,
			}
			if err := w.detector.EvaluateAlerts(context.Background(), change); err != nil {
				log.Error().Err(err).Msg("Error evaluando alertas")
			}
		}()
	}

	return nil
}
