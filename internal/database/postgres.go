package database

import (
	"context"
	"fmt"
	"time"

	"restapiwithpaginationv2/internal/config"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rs/zerolog/log"
)

// func NewPostgresPool(dsn string) (*pgxpool.Pool, error) {
// 	poolCfg, err := pgxpool.ParseConfig(dsn)
// 	if err != nil {
// 		return nil, fmt.Errorf("parsing DSN: %w", err)
// 	}

// 	poolCfg.MaxConns = 25
// 	poolCfg.MinConns = 5
// 	poolCfg.MaxConnLifetime = 30 * time.Minute
// 	poolCfg.MaxConnIdleTime = 5 * time.Minute

// 	for i := 1; i <= 10; i++ {
// 		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
// 		pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
// 		if err == nil {
// 			if pingErr := pool.Ping(ctx); pingErr == nil {
// 				cancel()
// 				log.Info().Msg("connected to PostgreSQL pool")
// 				return pool, nil
// 			}
// 			pool.Close()
// 		}
// 		cancel()

// 		log.Warn().Int("attempt", i).Msg("waiting for Postgres...")
// 		time.Sleep(2 * time.Second)
// 	}

// 	return nil, errors.New("could not connect to Postgres after retries")
// }

// Refactoring due to introduction of new config module
func NewPostgresPool(cfg config.DatabaseConfig) (*pgxpool.Pool, error) {
	poolCfg, err := pgxpool.ParseConfig(cfg.DSN)
	if err != nil {
		return nil, fmt.Errorf("parsing DSN: %w", err)
	}

	poolCfg.MaxConns = cfg.MaxConns
	poolCfg.MinConns = cfg.MinConns
	poolCfg.MaxConnLifetime = cfg.MaxConnLifetime
	poolCfg.MaxConnIdleTime = cfg.MaxConnIdleTime

	const maxAttempts = 10
	var lastErr error

	// inside a retry loop, you do not want to return immediately on an error- you want to retry up to 10 times,
	// and only exit early when the connection succeeds (err == nil). That is why if err == nil was used there.
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		pool, err := tryConnect(poolCfg)
		if err == nil {
			log.Info().Msg("connected to PostgreSQL pool")
			return pool, nil
		}

		lastErr = err
		log.Warn().
			Err(err).
			Int("attempt", attempt).
			Int("max_attempts", maxAttempts).
			Msg("waiting for Postgres...")

		time.Sleep(2 * time.Second)
	}

	return nil, fmt.Errorf("could not connect to Postgres after %d attempts: %w", maxAttempts, lastErr)
}

// tryConnect performs a single connection + ping attempt using standard early returns.
func tryConnect(poolCfg *pgxpool.Config) (*pgxpool.Pool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, err
	}

	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}

	return pool, nil
}
