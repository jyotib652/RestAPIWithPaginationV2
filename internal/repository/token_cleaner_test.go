package repository

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewTokenCleaner_Defaults(t *testing.T) {
	cleaner := NewTokenCleaner(nil, 0, -5*time.Minute)
	assert.Equal(t, DefaultCleanupInterval, cleaner.interval)
	assert.Equal(t, DefaultRevokedRetention, cleaner.revokedRetention)
}

func TestTokenCleaner_DeleteExpiredOrRevokedTokensAndLifecycle(t *testing.T) {
	dsn := os.Getenv("TEST_DSN")
	if dsn == "" {
		t.Skip("TEST_DSN not set; skipping PostgreSQL integration test")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, dsn)
	require.NoError(t, err)
	defer pool.Close()

	_, err = pool.Exec(ctx, `TRUNCATE TABLE refresh_tokens, users CASCADE`)
	require.NoError(t, err)

	repo := NewAuthRepository(pool)

	var userID string
	err = pool.QueryRow(ctx, `
		INSERT INTO users (email, first_name, last_name, password, role, user_active)
		VALUES ('cleanup@example.com', 'Clean', 'Up', 'hashed', 'user', TRUE)
		RETURNING id
	`).Scan(&userID)
	require.NoError(t, err)

	now := time.Now().UTC()

	// 1. Active valid token (must NOT be deleted)
	require.NoError(t, repo.StoreRefreshToken(ctx, userID, "fam-1", "valid-active-hash", now.Add(24*time.Hour)))

	// 2. Recently revoked token within 7-day replay window (must NOT be deleted)
	require.NoError(t, repo.StoreRefreshToken(ctx, userID, "fam-2", "recent-revoked-hash", now.Add(24*time.Hour)))
	require.NoError(t, repo.RevokeRefreshToken(ctx, "recent-revoked-hash"))

	// 3. Expired token (MUST be deleted)
	require.NoError(t, repo.StoreRefreshToken(ctx, userID, "fam-3", "expired-hash", now.Add(-1*time.Minute)))

	// 4. Old revoked token beyond 7-day retention (MUST be deleted)
	_, err = pool.Exec(ctx, `
		INSERT INTO refresh_tokens (user_id, family_id, token_hash, expires_at, revoked, created_at)
		VALUES ($1, 'fam-4', 'old-revoked-hash', $2, TRUE, $3)
	`, userID, now.Add(24*time.Hour), now.Add(-8*24*time.Hour))
	require.NoError(t, err)

	// Start TokenCleaner with a short 25ms tick to verify background purging and graceful shutdown
	cleanerCtx, cancelCleaner := context.WithCancel(context.Background())
	cleaner := NewTokenCleaner(repo, 25*time.Millisecond, DefaultRevokedRetention)
	cleaner.Start(cleanerCtx)

	require.Eventually(t, func() bool {
		var remaining int
		err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM refresh_tokens`).Scan(&remaining)
		return err == nil && remaining == 2
	}, time.Second, 15*time.Millisecond)

	cancelCleaner()
	cleaner.Stop()

	// Verify the exact 2 expected rows survived
	var count int
	err = pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM refresh_tokens
		WHERE token_hash IN ('valid-active-hash', 'recent-revoked-hash')
	`).Scan(&count)
	require.NoError(t, err)
	assert.Equal(t, 2, count)
}
