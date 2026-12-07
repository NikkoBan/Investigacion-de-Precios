// Package db gestiona el pool de conexiones a PostgreSQL usando pgx v5.
// Proporciona helpers para transacciones y queries frecuentes.
package db

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pricehawk/backend/internal/config"
	"github.com/rs/zerolog/log"
)

// Pool es el pool de conexiones global compartido por toda la aplicación.
type Pool struct {
	*pgxpool.Pool
}

// New crea y verifica el pool de conexiones a PostgreSQL.
func New(ctx context.Context, cfg *config.Config) (*Pool, error) {
	poolCfg, err := pgxpool.ParseConfig(cfg.DatabaseURL)
	if err != nil {
		return nil, fmt.Errorf("parsear DATABASE_URL: %w", err)
	}

	// Configuración del pool
	poolCfg.MaxConns = int32(cfg.DBMaxOpenConns)
	poolCfg.MinConns = int32(cfg.DBMaxIdleConns)
	poolCfg.MaxConnLifetime = 30 * time.Minute
	poolCfg.MaxConnIdleTime = 5 * time.Minute
	poolCfg.HealthCheckPeriod = 1 * time.Minute

	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, fmt.Errorf("crear pool de conexiones: %w", err)
	}

	// Verificar que la conexión funciona
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping a PostgreSQL fallido: %w", err)
	}

	log.Info().
		Str("host", poolCfg.ConnConfig.Host).
		Str("database", poolCfg.ConnConfig.Database).
		Int32("max_conns", poolCfg.MaxConns).
		Msg("Conectado a PostgreSQL")

	return &Pool{pool}, nil
}

// Close cierra el pool de forma limpia.
func (p *Pool) Close() {
	p.Pool.Close()
	log.Info().Msg("Pool de PostgreSQL cerrado")
}

