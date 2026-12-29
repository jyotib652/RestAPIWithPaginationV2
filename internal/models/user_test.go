package models

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
)

func TestEncodeDecodeCursor(t *testing.T) {
	now := time.Date(2026, 12, 21, 6, 30, 0, 123456789, time.UTC)
	encoded := EncodeCursor(now, "user-abc-123")

	gotTS, gotID, err := DecodeCursor(encoded)
	require.NoError(t, err)
	assert.True(t, now.Equal(gotTS))
	assert.Equal(t, "user-abc-123", gotID)

	invalidCursors := []struct {
		name   string
		cursor string
	}{
		{name: "not base64", cursor: "%%%invalid%%%"},
		{name: "missing separator", cursor: "MjAyNi0xMi0yMVQwNjozMDowMFo="},
		{name: "empty id", cursor: "MjAyNi0xMi0yMVQwNjozMDowMFp8"},
		{name: "invalid timestamp", cursor: "bm90LWEtdGltZXN0YW1wfHVzZXItMQ=="},
	}

	for _, tc := range invalidCursors {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := DecodeCursor(tc.cursor)
			assert.ErrorIs(t, err, ErrInvalidCursor)
		})
	}
}

func setupModelsTestDB(t *testing.T) *pgxpool.Pool {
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

func TestUserRepository_Integration(t *testing.T) {
	pool := setupModelsTestDB(t)
	repo := NewUserRepository(pool)
	ctx := context.Background()

	t.Run("Create, GetByID, and Delete lifecycle", func(t *testing.T) {
		created, err := repo.Create(ctx, "alice@example.com", "Alice", "Smith", "supersecret", "admin", true)
		require.NoError(t, err)
		assert.NotEmpty(t, created.ID)
		assert.Equal(t, "alice@example.com", created.Email)
		assert.Equal(t, "admin", created.Role)
		assert.True(t, created.UserActive)

		var storedHash string
		err = pool.QueryRow(ctx, `SELECT password FROM users WHERE id = $1`, created.ID).Scan(&storedHash)
		require.NoError(t, err)
		assert.NoError(t, bcrypt.CompareHashAndPassword([]byte(storedHash), []byte("supersecret")))

		fetched, err := repo.GetByID(ctx, created.ID)
		require.NoError(t, err)
		assert.Equal(t, created.Email, fetched.Email)
		assert.Equal(t, "admin", fetched.Role)

		_, err = repo.Create(ctx, "badrole@example.com", "Bad", "Role", "supersecret", "invalid_role", true)
		require.Error(t, err)

		require.NoError(t, repo.Delete(ctx, created.ID))

		_, err = repo.GetByID(ctx, created.ID)
		assert.ErrorIs(t, err, ErrUserNotFound)

		err = repo.Delete(ctx, created.ID)
		assert.ErrorIs(t, err, ErrUserNotFound)
	})

	t.Run("ListPaginated keyset ordering, tie-breaker, and limit+1 cursor", func(t *testing.T) {
		_, err := pool.Exec(ctx, `TRUNCATE TABLE refresh_tokens, users CASCADE`)
		require.NoError(t, err)

		t1 := time.Date(2026, 12, 21, 10, 0, 1, 0, time.UTC)
		t2 := time.Date(2026, 12, 21, 10, 0, 2, 0, time.UTC)
		t3 := time.Date(2026, 12, 21, 10, 0, 3, 0, time.UTC)

		insertSQL := `INSERT INTO users (id, email, first_name, last_name, password, role, user_active, created_at, updated_at)
		              VALUES ($1, $2, 'First', 'Last', 'hash', 'user', TRUE, $3, $3)`
		_, err = pool.Exec(ctx, insertSQL, "id-1", "u1@example.com", t1)
		require.NoError(t, err)
		_, err = pool.Exec(ctx, insertSQL, "id-2a", "u2a@example.com", t2)
		require.NoError(t, err)
		_, err = pool.Exec(ctx, insertSQL, "id-2b", "u2b@example.com", t2)
		require.NoError(t, err)
		_, err = pool.Exec(ctx, insertSQL, "id-3", "u3@example.com", t3)
		require.NoError(t, err)

		page1, cur1, err := repo.ListPaginated(ctx, "", 2)
		require.NoError(t, err)
		require.Len(t, page1, 2)
		assert.Equal(t, "id-3", page1[0].ID)
		assert.Equal(t, "id-2b", page1[1].ID)
		assert.NotEmpty(t, cur1)

		page2, cur2, err := repo.ListPaginated(ctx, cur1, 2)
		require.NoError(t, err)
		require.Len(t, page2, 2)
		assert.Equal(t, "id-2a", page2[0].ID)
		assert.Equal(t, "id-1", page2[1].ID)
		assert.Empty(t, cur2)

		_, _, err = repo.ListPaginated(ctx, "corrupt-cursor", 2)
		assert.ErrorIs(t, err, ErrInvalidCursor)
	})
}

func TestUserRepository_UpsertSSOUser(t *testing.T) {
	pool := setupModelsTestDB(t)
	repo := NewUserRepository(pool)
	ctx := context.Background()

	// 1. First SSO login creates user with fallback names and non-loginable password sentinel
	created, err := repo.UpsertSSOUser(ctx, "Jane.SSO@Example.com", "", "", "viewer")
	require.NoError(t, err)
	assert.NotEmpty(t, created.ID)
	assert.Equal(t, "jane.sso@example.com", created.Email)
	assert.Equal(t, "jane.sso", created.FirstName)
	assert.Equal(t, "SSO", created.LastName)
	assert.Equal(t, "viewer", created.Role)
	assert.True(t, created.UserActive)

	// Verify password sentinel cannot pass bcrypt verification
	var storedHash string
	err = pool.QueryRow(ctx, `SELECT password FROM users WHERE id = $1`, created.ID).Scan(&storedHash)
	require.NoError(t, err)
	assert.Equal(t, ssoManagedPasswordSentinel, storedHash)
	assert.Error(t, bcrypt.CompareHashAndPassword([]byte(storedHash), []byte(ssoManagedPasswordSentinel)))

	// 2. Subsequent SSO login updates role while keeping the same PostgreSQL ID
	updated, err := repo.UpsertSSOUser(ctx, "jane.sso@example.com", "Jane", "Doe", "admin")
	require.NoError(t, err)
	assert.Equal(t, created.ID, updated.ID)
	assert.Equal(t, "admin", updated.Role)

	// 3. Deactivating the user in PostgreSQL blocks subsequent SSO requests
	_, err = pool.Exec(ctx, `UPDATE users SET user_active = FALSE WHERE id = $1`, created.ID)
	require.NoError(t, err)

	_, err = repo.UpsertSSOUser(ctx, "jane.sso@example.com", "Jane", "Doe", "admin")
	assert.ErrorIs(t, err, ErrSSOUserInactive)
}
