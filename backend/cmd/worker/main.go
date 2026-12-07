// main.go — Worker del scraper de PriceHawk.
// Puede ejecutarse como proceso separado o junto al API server.
// Usa Asynq para consumir jobs de la cola Valkey y un cron para encolar listings.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/hibiken/asynq"
	"github.com/pricehawk/backend/internal/alerts"
	"github.com/pricehawk/backend/internal/cache"
	"github.com/pricehawk/backend/internal/config"
	"github.com/pricehawk/backend/internal/db"
	"github.com/pricehawk/backend/internal/scraper"
	"github.com/robfig/cron/v3"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
)

func main() {
	cfg := config.Load()

	if cfg.Environment == "development" {
		log.Logger = log.Output(zerolog.ConsoleWriter{Out: os.Stderr})
	}

	level, _ := zerolog.ParseLevel(cfg.LogLevel)
	zerolog.SetGlobalLevel(level)

	log.Info().Msg("Iniciando PriceHawk Scraper Worker")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// ─── DEPENDENCIAS ─────────────────────────────────────────────────────────
	database, err := db.New(ctx, cfg)
	if err != nil {
		log.Fatal().Err(err).Msg("No se pudo conectar a PostgreSQL")
	}
	defer database.Close()

	cacheClient, err := cache.New(cfg)
	if err != nil {
		log.Fatal().Err(err).Msg("No se pudo conectar a Valkey")
	}
	defer cacheClient.Close()

	pushSvc := alerts.NewPushService(cfg)
	alertDetector := alerts.NewDetector(database, cacheClient, pushSvc)
	worker := scraper.NewWorker(database, alertDetector, cfg)

	// ─── ASYNQ SERVER (consume jobs) ──────────────────────────────────────────
	redisOpts, err := asynq.ParseRedisURI(cfg.RedisURL)
	if err != nil {
		log.Fatal().Err(err).Msg("URL de Redis inválida")
	}

	asynqSrv := asynq.NewServer(
		redisOpts,
		asynq.Config{
			Concurrency: cfg.ScraperWorkers,
			Queues: map[string]int{
				"critical": 6, // para productos muy seguidos
				"default":  3,
				"low":      1,
			},
			ErrorHandler: asynq.ErrorHandlerFunc(func(ctx context.Context, task *asynq.Task, err error) {
				log.Error().
					Err(err).
					Str("task_type", task.Type()).
					Msg("Error procesando tarea")
			}),
			Logger: &asynqLogger{},
		},
	)

	mux := asynq.NewServeMux()
	mux.HandleFunc(scraper.TaskTypeScrapePrice, worker.HandleScrapePrice)

	// ─── CRON SCHEDULER (encola listings pendientes cada minuto) ──────────────
	asynqClient := asynq.NewClient(redisOpts)
	defer asynqClient.Close()

	scheduler := scraper.NewScheduler(database, asynqClient, cfg)

	cronScheduler := cron.New()
	cronScheduler.AddFunc("* * * * *", func() { // cada minuto
		if err := scheduler.EnqueuePendingListings(ctx); err != nil {
			log.Error().Err(err).Msg("Error encolando listings pendientes")
		}
	})

	// Cron de compactación de historial: ejecutar diario a las 3 AM
	cronScheduler.AddFunc("0 3 * * *", func() {
		log.Info().Msg("Ejecutando compactación de historial de precios")
		_, err := database.Pool.Exec(ctx, "SELECT compact_price_history()")
		if err != nil {
			log.Error().Err(err).Msg("Error en compactación")
		} else {
			log.Info().Msg("Compactación completada")
		}
	})

	cronScheduler.Start()
	defer cronScheduler.Stop()

	// ─── INICIO ───────────────────────────────────────────────────────────────
	go func() {
		log.Info().
			Int("workers", cfg.ScraperWorkers).
			Msg("Scraper worker iniciado")

		if err := asynqSrv.Run(mux); err != nil {
			log.Fatal().Err(err).Msg("Error en Asynq server")
		}
	}()

	// Encolar listings inmediatamente al inicio (sin esperar el primer minuto)
	time.Sleep(2 * time.Second) // dar tiempo a que todo inicie
	if err := scheduler.EnqueuePendingListings(ctx); err != nil {
		log.Warn().Err(err).Msg("Error en encolado inicial")
	}

	// ─── GRACEFUL SHUTDOWN ────────────────────────────────────────────────────
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Info().Msg("Cerrando scraper worker...")
	asynqSrv.Shutdown()
	log.Info().Msg("Scraper worker cerrado")
}

// asynqLogger adapta zerolog al interface de logger de Asynq.
type asynqLogger struct{}

func (l *asynqLogger) Debug(args ...any) {
	log.Debug().Msgf("%v", args)
}
func (l *asynqLogger) Info(args ...any) {
	log.Info().Msgf("%v", args)
}
func (l *asynqLogger) Warn(args ...any) {
	log.Warn().Msgf("%v", args)
}
func (l *asynqLogger) Error(args ...any) {
	log.Error().Msgf("%v", args)
}
func (l *asynqLogger) Fatal(args ...any) {
	log.Fatal().Msgf("%v", args)
}

