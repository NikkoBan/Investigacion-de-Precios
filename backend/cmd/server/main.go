// main.go — Punto de entrada del servidor API de PriceHawk.
// Inicializa todas las dependencias y registra las rutas HTTP.
package main

import (
	"context"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"github.com/go-chi/httprate"
	"github.com/pricehawk/backend/internal/alerts"
	"github.com/pricehawk/backend/internal/api"
	"github.com/pricehawk/backend/internal/auth"
	"github.com/pricehawk/backend/internal/cache"
	"github.com/pricehawk/backend/internal/config"
	"github.com/pricehawk/backend/internal/db"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
)

func main() {
	// ─── CONFIGURACIÓN Y LOGGING ──────────────────────────────────────────────
	cfg := config.Load()

	// Configurar zerolog: JSON en producción, pretty en desarrollo
	if cfg.Environment == "development" {
		log.Logger = log.Output(zerolog.ConsoleWriter{Out: os.Stderr})
	} else {
		zerolog.TimeFieldFormat = zerolog.TimeFormatUnix
	}

	level, err := zerolog.ParseLevel(cfg.LogLevel)
	if err != nil {
		level = zerolog.InfoLevel
	}
	zerolog.SetGlobalLevel(level)

	log.Info().
		Str("version", "1.0.0-mvp").
		Str("env", cfg.Environment).
		Msg("Iniciando PriceHawk API")

	// ─── CONTEXTO CON CANCELACIÓN ─────────────────────────────────────────────
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// ─── BASE DE DATOS ────────────────────────────────────────────────────────
	database, err := db.New(ctx, cfg)
	if err != nil {
		log.Fatal().Err(err).Msg("No se pudo conectar a PostgreSQL")
	}
	defer database.Close()

	// ─── CACHÉ (VALKEY) ───────────────────────────────────────────────────────
	cacheClient, err := cache.New(cfg)
	if err != nil {
		log.Fatal().Err(err).Msg("No se pudo conectar a Valkey")
	}
	defer cacheClient.Close()

	// ─── SERVICIOS ────────────────────────────────────────────────────────────
	authManager := auth.NewManager(cfg)
	pushSvc := alerts.NewPushService(cfg)
	alertDetector := alerts.NewDetector(database, cacheClient, pushSvc)

	// ─── HANDLERS HTTP ────────────────────────────────────────────────────────
	authHandler := api.NewAuthHandler(database, authManager)
	productHandler := api.NewProductHandler(database, cacheClient)
	wishlistHandler := api.NewWishlistHandler(database)
	notifHandler := api.NewNotificationHandler(database)

	// ─── ROUTER (CHI) ─────────────────────────────────────────────────────────
	r := chi.NewRouter()

	// Middlewares globales
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Recoverer)
	r.Use(middleware.Compress(5)) // gzip compresión
	r.Use(api.ZerologMiddleware(log.Logger))
	r.Use(middleware.Timeout(30 * time.Second))

	// CORS: en producción restringir a tu dominio
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   []string{"https://pricehawk.app", "http://localhost:*"},
		AllowedMethods:   []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type"},
		ExposedHeaders:   []string{"Link"},
		AllowCredentials: true,
		MaxAge:           300,
	}))

	// Rate limiting global: 60 requests por minuto por IP
	r.Use(httprate.LimitByIP(60, 1*time.Minute))

	// ─── RUTAS DE SALUD ───────────────────────────────────────────────────────
	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"ok","service":"pricehawk-api"}`))
	})

	r.Get("/metrics", func(w http.ResponseWriter, r *http.Request) {
		// En producción exponer métricas Prometheus aquí
		stats := database.Stat()
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"db_connections":` + string(rune(stats.TotalConns())) + `}`))
	})

	// ─── API v1 ───────────────────────────────────────────────────────────────
	r.Route("/api/v1", func(r chi.Router) {

		// Autenticación (pública)
		r.Route("/auth", func(r chi.Router) {
			// Rate limit especial para auth: 10 req/minuto por IP (anti-brute-force)
			r.Use(httprate.LimitByIP(10, 1*time.Minute))
			r.Post("/register", authHandler.Register)
			r.Post("/login", authHandler.Login)
			r.Post("/refresh", authHandler.Refresh)
		})

		// Productos (pública para búsqueda)
		r.Route("/products", func(r chi.Router) {
			r.Get("/search", productHandler.Search)
			r.Get("/barcode/{gtin}", productHandler.GetByBarcode)
			r.Get("/{id}", productHandler.GetByID)
			r.Get("/{id}/prices", productHandler.GetCurrentPrices)
			r.Get("/{id}/history", productHandler.GetPriceHistory)
		})

		// Rutas autenticadas
		r.Group(func(r chi.Router) {
			r.Use(api.AuthMiddleware(authManager))

			// Wishlist
			r.Route("/wishlist", func(r chi.Router) {
				r.Get("/", wishlistHandler.GetWishlist)
				r.Post("/items", wishlistHandler.AddItem)
				r.Delete("/items/{id}", wishlistHandler.RemoveItem)
				r.Patch("/items/{id}", wishlistHandler.UpdateItem)
			})

			// Perfil y notificaciones
			r.Route("/profile", func(r chi.Router) {
				r.Patch("/push-token", notifHandler.UpdatePushToken)
				r.Get("/notifications", notifHandler.GetNotificationHistory)
			})
		})
	})

	// ─── SERVIDOR HTTP ────────────────────────────────────────────────────────
	server := &http.Server{
		Addr:         cfg.ServerHost + ":" + cfg.ServerPort,
		Handler:      r,
		ReadTimeout:  cfg.ReadTimeout,
		WriteTimeout: cfg.WriteTimeout,
		IdleTimeout:  60 * time.Second,
	}

	// Iniciar servidor en goroutine para escuchar señales de shutdown
	go func() {
		log.Info().
			Str("addr", server.Addr).
			Msg("Servidor HTTP escuchando")

		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatal().Err(err).Msg("Error en servidor HTTP")
		}
	}()

	// ─── GRACEFUL SHUTDOWN ────────────────────────────────────────────────────
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Info().Msg("Señal de shutdown recibida, cerrando servidor...")

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer shutdownCancel()

	if err := server.Shutdown(shutdownCtx); err != nil {
		log.Error().Err(err).Msg("Error en graceful shutdown")
	}

	log.Info().Msg("PriceHawk API cerrado correctamente")
	_ = alertDetector // referencia para que el compilador no se queje
}

