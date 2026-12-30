package repository

import (
	"context"
	"sync"
	"time"

	"github.com/rs/zerolog/log"
)

const (
	DefaultCleanupInterval  = 1 * time.Hour
	DefaultRevokedRetention = 7 * 24 * time.Hour
)

// TokenCleaner runs a lightweight background goroutine using time.NewTicker to periodically purge
// expired and old revoked refresh tokens from PostgreSQL—eliminating the need for heavy external
// job schedulers (like Temporal or OS cron jobs) while keeping table/index sizes bounded.
type TokenCleaner struct {
	repo             *AuthRepository
	interval         time.Duration
	revokedRetention time.Duration
	wg               sync.WaitGroup
}

func NewTokenCleaner(repo *AuthRepository, interval, revokedRetention time.Duration) *TokenCleaner {
	if interval <= 0 {
		interval = DefaultCleanupInterval
	}
	if revokedRetention <= 0 {
		revokedRetention = DefaultRevokedRetention
	}
	return &TokenCleaner{
		repo:             repo,
		interval:         interval,
		revokedRetention: revokedRetention,
	}
}

// Start launches the periodic cleanup goroutine. Cancel ctx and call Stop() during server shutdown
// to wait for any active cleanup cycle to finish cleanly.
func (c *TokenCleaner) Start(ctx context.Context) {
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()

		ticker := time.NewTicker(c.interval)
		defer ticker.Stop()

		log.Info().
			Dur("interval", c.interval).
			Dur("revoked_retention", c.revokedRetention).
			Msg("started background refresh_tokens cleanup worker")

		for {
			select {
			case <-ctx.Done():
				log.Info().Msg("stopped background refresh_tokens cleanup worker")
				return
			case <-ticker.C:
				deleted, err := c.repo.DeleteExpiredOrRevokedTokens(ctx, c.revokedRetention)
				if err != nil {
					if ctx.Err() != nil {
						return
					}
					log.Error().Err(err).Msg("failed to clean up expired refresh tokens")
					continue
				}
				if deleted > 0 {
					log.Info().Int64("deleted_count", deleted).Msg("purged expired/revoked refresh tokens")
				}
			}
		}
	}()
}

// Stop blocks until the background cleanup goroutine exits after ctx cancellation.
func (c *TokenCleaner) Stop() {
	c.wg.Wait()
}

// Background Worker with Graceful Shutdown:
// Using a dedicated TokenCleaner struct with a context.Context and sync.WaitGroup ensures the cleanup goroutine stops cleanly on SIGINT/SIGTERM
// without leaking goroutines or interrupting in-flight SQL queries.
