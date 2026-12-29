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

func setupRepoTestDB(t *testing.T) *pgxpool.Pool {
	t.Helper()

	dsn := os.Getenv("TEST_DSN")
	if dsn == "" {
		t.Skip("TEST_DSN not set; skipping PostgreSQL integration test")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, dsn)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	require.NoError(t, pool.Ping(ctx))

	_, err = pool.Exec(ctx, `TRUNCATE TABLE refresh_tokens, users CASCADE`)
	require.NoError(t, err)

	return pool
}

func seedTestUser(t *testing.T, pool *pgxpool.Pool, id, email, role string, active bool) {
	t.Helper()
	_, err := pool.Exec(context.Background(),
		`INSERT INTO users (id, email, first_name, last_name, password, role, user_active)
		 VALUES ($1, $2, 'Test', 'User', '$2a$12$uIPy9UwEajgu.ogOhic.AePPA/R3bSyPVylUkG07ICEhwgo.Z4Le2', $3, $4)`,
		id, email, role, active,
	)
	require.NoError(t, err)
}

func TestAuthRepository_Integration(t *testing.T) {
	pool := setupRepoTestDB(t)
	repo := NewAuthRepository(pool)
	ctx := context.Background()

	t.Run("GetUserByEmail returns role and active flag", func(t *testing.T) {
		seedTestUser(t, pool, "user-1", "viewer@example.com", "viewer", true)

		u, err := repo.GetUserByEmail(ctx, "viewer@example.com")
		require.NoError(t, err)
		assert.Equal(t, "user-1", u.ID)
		assert.Equal(t, "viewer", u.Role)
		assert.True(t, u.UserActive)
	})

	t.Run("RotateRefreshToken rotates valid token and revokes entire family on replay", func(t *testing.T) {
		_, err := pool.Exec(ctx, `TRUNCATE TABLE refresh_tokens, users CASCADE`)
		require.NoError(t, err)

		seedTestUser(t, pool, "user-rot", "rot@example.com", "admin", true)

		exp := time.Now().UTC().Add(24 * time.Hour)
		require.NoError(t, repo.StoreRefreshToken(ctx, "user-rot", "fam-1", "hash-token-1", exp))

		rotatedUser, err := repo.RotateRefreshToken(ctx, "hash-token-1", "hash-token-2", exp)
		require.NoError(t, err)
		assert.Equal(t, "user-rot", rotatedUser.ID)
		assert.Equal(t, "admin", rotatedUser.Role)

		_, err = repo.RotateRefreshToken(ctx, "hash-token-1", "hash-token-attacker", exp)
		assert.ErrorIs(t, err, ErrTokenReuseDetected)

		var activeCount int
		err = pool.QueryRow(ctx, `SELECT COUNT(*) FROM refresh_tokens WHERE family_id = 'fam-1' AND revoked = FALSE`).Scan(&activeCount)
		require.NoError(t, err)
		assert.Equal(t, 0, activeCount)

		_, err = repo.RotateRefreshToken(ctx, "hash-token-2", "hash-token-3", exp)
		assert.ErrorIs(t, err, ErrTokenReuseDetected)
	})

	t.Run("RotateRefreshToken rejects expired tokens and inactive users", func(t *testing.T) {
		_, err := pool.Exec(ctx, `TRUNCATE TABLE refresh_tokens, users CASCADE`)
		require.NoError(t, err)

		seedTestUser(t, pool, "user-exp", "exp@example.com", "user", true)
		past := time.Now().UTC().Add(-1 * time.Hour)
		future := time.Now().UTC().Add(1 * time.Hour)

		require.NoError(t, repo.StoreRefreshToken(ctx, "user-exp", "fam-exp", "hash-expired", past))
		_, err = repo.RotateRefreshToken(ctx, "hash-expired", "hash-new", future)
		assert.ErrorIs(t, err, ErrInvalidRefreshToken)

		_, err = repo.RotateRefreshToken(ctx, "does-not-exist", "hash-new", future)
		assert.ErrorIs(t, err, ErrInvalidRefreshToken)

		seedTestUser(t, pool, "user-deact", "deact@example.com", "user", false)
		require.NoError(t, repo.StoreRefreshToken(ctx, "user-deact", "fam-deact", "hash-deact", future))
		_, err = repo.RotateRefreshToken(ctx, "hash-deact", "hash-deact-2", future)
		assert.ErrorIs(t, err, ErrUserInactive)
	})

	t.Run("RevokeRefreshToken revokes entire session family on logout", func(t *testing.T) {
		_, err := pool.Exec(ctx, `TRUNCATE TABLE refresh_tokens, users CASCADE`)
		require.NoError(t, err)

		seedTestUser(t, pool, "user-out", "out@example.com", "user", true)
		future := time.Now().UTC().Add(24 * time.Hour)

		require.NoError(t, repo.StoreRefreshToken(ctx, "user-out", "fam-logout", "hash-out-1", future))
		_, err = repo.RotateRefreshToken(ctx, "hash-out-1", "hash-out-2", future)
		require.NoError(t, err)

		require.NoError(t, repo.RevokeRefreshToken(ctx, "hash-out-2"))

		var unrevoked int
		err = pool.QueryRow(ctx, `SELECT COUNT(*) FROM refresh_tokens WHERE family_id = 'fam-logout' AND revoked = FALSE`).Scan(&unrevoked)
		require.NoError(t, err)
		assert.Equal(t, 0, unrevoked)
	})
}

func TestAuthRepository_EdgeCases(t *testing.T) {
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

	// Seed one active user
	var userID string
	err = pool.QueryRow(ctx, `
		INSERT INTO users (email, first_name, last_name, password, role, user_active)
		VALUES ('edge@example.com', 'Edge', 'Case', 'hashed', 'user', TRUE)
		RETURNING id
	`).Scan(&userID)
	require.NoError(t, err)

	t.Run("GetUserByEmail returns error for unknown email", func(t *testing.T) {
		_, err := repo.GetUserByEmail(ctx, "missing@example.com")
		require.Error(t, err)
	})

	t.Run("StoreRefreshToken fails on nonexistent user_id", func(t *testing.T) {
		err := repo.StoreRefreshToken(ctx, "nonexistent-user", "fam-err", "hash-err", time.Now().UTC().Add(time.Hour))
		require.Error(t, err)
	})

	t.Run("RotateRefreshToken rejects unknown and expired tokens", func(t *testing.T) {
		_, err := repo.RotateRefreshToken(ctx, "unknown-hash", "new-hash", time.Now().UTC().Add(time.Hour))
		assert.ErrorIs(t, err, ErrInvalidRefreshToken)

		require.NoError(t, repo.StoreRefreshToken(ctx, userID, "fam-exp", "expired-hash", time.Now().UTC().Add(-1*time.Minute)))
		_, err = repo.RotateRefreshToken(ctx, "expired-hash", "new-hash-2", time.Now().UTC().Add(time.Hour))
		assert.ErrorIs(t, err, ErrInvalidRefreshToken)
	})

	t.Run("RotateRefreshToken blocks inactive user and revokes old token", func(t *testing.T) {
		require.NoError(t, repo.StoreRefreshToken(ctx, userID, "fam-inactive", "active-hash-1", time.Now().UTC().Add(time.Hour)))

		_, err := pool.Exec(ctx, `UPDATE users SET user_active = FALSE WHERE id = $1`, userID)
		require.NoError(t, err)

		_, err = repo.RotateRefreshToken(ctx, "active-hash-1", "active-hash-2", time.Now().UTC().Add(time.Hour))
		assert.ErrorIs(t, err, ErrUserInactive)

		// Replaying active-hash-1 now triggers replay detection across the family
		_, err = repo.RotateRefreshToken(ctx, "active-hash-1", "active-hash-3", time.Now().UTC().Add(time.Hour))
		assert.ErrorIs(t, err, ErrTokenReuseDetected)
	})
}
