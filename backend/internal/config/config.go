// Package config carga la configuración desde variables de entorno.
// Todas las variables tienen valores por defecto seguros para desarrollo.
package config

import (
	"os"
	"strconv"
	"time"

	"github.com/joho/godotenv"
	"github.com/rs/zerolog/log"
)

// Config contiene toda la configuración de la aplicación.
type Config struct {
	// Servidor HTTP
	ServerPort    string
	ServerHost    string
	ReadTimeout   time.Duration
	WriteTimeout  time.Duration

	// Base de datos
	DatabaseURL    string
	DBMaxOpenConns int
	DBMaxIdleConns int

	// Valkey / Redis
	RedisURL string

	// JWT
	JWTSecret          string
	JWTAccessExpiry    time.Duration
	JWTRefreshExpiry   time.Duration

	// FCM (Firebase Cloud Messaging)
	FCMServerKey    string
	FCMProjectID    string
	FCMCredentials  string // ruta al JSON de cuenta de servicio

	// Scraper
	ScraperWorkers     int
	ScraperRateLimitMs int // ms entre requests al mismo dominio

	// Entorno
	Environment string
	LogLevel    string
}

// Load carga la configuración desde .env (si existe) y variables de entorno del sistema.
func Load() *Config {
	// Cargar .env si existe (ignorar error en producción)
	if err := godotenv.Load(); err != nil {
		log.Debug().Msg("No se encontró archivo .env, usando variables del sistema")
	}

	cfg := &Config{
		ServerPort:         getEnv("SERVER_PORT", "8080"),
		ServerHost:         getEnv("SERVER_HOST", "0.0.0.0"),
		ReadTimeout:        getDurationEnv("READ_TIMEOUT", 30*time.Second),
		WriteTimeout:       getDurationEnv("WRITE_TIMEOUT", 30*time.Second),
		DatabaseURL:        getEnv("DATABASE_URL", "postgres://pricehawk:pricehawk@localhost:5432/pricehawk?sslmode=disable"),
		DBMaxOpenConns:     getIntEnv("DB_MAX_OPEN_CONNS", 25),
		DBMaxIdleConns:     getIntEnv("DB_MAX_IDLE_CONNS", 5),
		RedisURL:           getEnv("REDIS_URL", "redis://localhost:6379"),
		JWTSecret:          getEnv("JWT_SECRET", "cambiar-esto-en-produccion-con-secreto-largo"),
		JWTAccessExpiry:    getDurationEnv("JWT_ACCESS_EXPIRY", 15*time.Minute),
		JWTRefreshExpiry:   getDurationEnv("JWT_REFRESH_EXPIRY", 7*24*time.Hour),
		FCMServerKey:       getEnv("FCM_SERVER_KEY", ""),
		FCMProjectID:       getEnv("FCM_PROJECT_ID", ""),
		FCMCredentials:     getEnv("FCM_CREDENTIALS_PATH", ""),
		ScraperWorkers:     getIntEnv("SCRAPER_WORKERS", 10),
		ScraperRateLimitMs: getIntEnv("SCRAPER_RATE_LIMIT_MS", 2000),
		Environment:        getEnv("ENVIRONMENT", "development"),
		LogLevel:           getEnv("LOG_LEVEL", "debug"),
	}

	return cfg
}

func getEnv(key, defaultVal string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return defaultVal
}

func getIntEnv(key string, defaultVal int) int {
	if val := os.Getenv(key); val != "" {
		if i, err := strconv.Atoi(val); err == nil {
			return i
		}
	}
	return defaultVal
}

func getDurationEnv(key string, defaultVal time.Duration) time.Duration {
	if val := os.Getenv(key); val != "" {
		if d, err := time.ParseDuration(val); err == nil {
			return d
		}
	}
	return defaultVal
}

