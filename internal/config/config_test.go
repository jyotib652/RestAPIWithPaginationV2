package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const validTestSecret = "a9f3e7c2b1d8406e5f2a9c8d7b6e1f043a2c9d8e7f6b5a4c3d2e1f0987654321"

// isolateWorkingDir runs Load() inside a temporary directory without a .env file
// so local developer .env values do not leak into unit tests.
func isolateWorkingDir(t *testing.T) {
	t.Helper()
	origDir, err := os.Getwd()
	require.NoError(t, err)

	tmpDir := t.TempDir()
	require.NoError(t, os.Chdir(tmpDir))
	t.Cleanup(func() {
		_ = os.Chdir(origDir)
	})
}

func TestLoad_ValidationErrors(t *testing.T) {
	isolateWorkingDir(t)

	tests := []struct {
		name      string
		dsn       string
		jwtSecret string
		wantErr   string
	}{
		{
			name:      "missing DSN returns error",
			dsn:       "",
			jwtSecret: validTestSecret,
			wantErr:   "DSN environment variable is required",
		},
		{
			name:      "missing JWT_SECRET returns error",
			dsn:       "postgres://postgres:postgres@localhost:5432/users?sslmode=disable",
			jwtSecret: "",
			wantErr:   "JWT_SECRET environment variable is required and must be at least 32 characters",
		},
		{
			name:      "short JWT_SECRET returns error",
			dsn:       "postgres://postgres:postgres@localhost:5432/users?sslmode=disable",
			jwtSecret: "short-secret",
			wantErr:   "JWT_SECRET environment variable is required and must be at least 32 characters",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("DSN", tc.dsn)
			t.Setenv("JWT_SECRET", tc.jwtSecret)

			cfg, err := Load()
			require.Error(t, err)
			assert.Nil(t, cfg)
			assert.Contains(t, err.Error(), tc.wantErr)
		})
	}
}

func TestLoad_DefaultsAndOverrides(t *testing.T) {
	isolateWorkingDir(t)

	t.Run("applies defaults and falls back on malformed int/duration/slice values", func(t *testing.T) {
		t.Setenv("DSN", "postgres://postgres:postgres@localhost:5432/users?sslmode=disable")
		t.Setenv("JWT_SECRET", validTestSecret)
		t.Setenv("ENV", "")
		t.Setenv("LOG_LEVEL", "")
		t.Setenv("PORT", "")
		t.Setenv("DB_MAX_CONNS", "not-an-int")
		t.Setenv("SERVER_READ_TIMEOUT", "bad-duration")
		t.Setenv("ALLOWED_ORIGINS", " , , ")

		cfg, err := Load()
		require.NoError(t, err)
		assert.Equal(t, "production", cfg.Env)
		assert.Equal(t, "info", cfg.LogLevel)
		assert.Equal(t, "80", cfg.Server.Port)
		assert.Equal(t, 10*time.Second, cfg.Server.ReadTimeout)
		assert.Equal(t, 15*time.Second, cfg.Server.WriteTimeout)
		assert.Equal(t, 60*time.Second, cfg.Server.IdleTimeout)
		assert.Equal(t, int32(25), cfg.Database.MaxConns)
		assert.Equal(t, int32(5), cfg.Database.MinConns)
		assert.Equal(t, 30*time.Minute, cfg.Database.MaxConnLifetime)
		assert.Equal(t, 5*time.Minute, cfg.Database.MaxConnIdleTime)
		assert.Equal(t, []string{"http://localhost:3000"}, cfg.CORS.AllowedOrigins)
		assert.Equal(t, validTestSecret, cfg.JWT.Secret)
	})

	t.Run("parses custom overrides cleanly", func(t *testing.T) {
		t.Setenv("DSN", "postgres://user:pass@db:5432/app")
		t.Setenv("JWT_SECRET", validTestSecret)
		t.Setenv("ENV", "development")
		t.Setenv("LOG_LEVEL", "debug")
		t.Setenv("PORT", "8080")
		t.Setenv("SERVER_READ_TIMEOUT", "5s")
		t.Setenv("SERVER_WRITE_TIMEOUT", "20s")
		t.Setenv("SERVER_IDLE_TIMEOUT", "90s")
		t.Setenv("DB_MAX_CONNS", "50")
		t.Setenv("DB_MIN_CONNS", "10")
		t.Setenv("DB_MAX_CONN_LIFETIME", "45m")
		t.Setenv("DB_MAX_CONN_IDLE_TIME", "2m")
		t.Setenv("ALLOWED_ORIGINS", "http://localhost:3000, https://app.example.com ")

		cfg, err := Load()
		require.NoError(t, err)
		assert.Equal(t, "development", cfg.Env)
		assert.Equal(t, "debug", cfg.LogLevel)
		assert.Equal(t, "8080", cfg.Server.Port)
		assert.Equal(t, 5*time.Second, cfg.Server.ReadTimeout)
		assert.Equal(t, 20*time.Second, cfg.Server.WriteTimeout)
		assert.Equal(t, 90*time.Second, cfg.Server.IdleTimeout)
		assert.Equal(t, int32(50), cfg.Database.MaxConns)
		assert.Equal(t, int32(10), cfg.Database.MinConns)
		assert.Equal(t, 45*time.Minute, cfg.Database.MaxConnLifetime)
		assert.Equal(t, 2*time.Minute, cfg.Database.MaxConnIdleTime)
		assert.Equal(t, []string{"http://localhost:3000", "https://app.example.com"}, cfg.CORS.AllowedOrigins)
	})

	// t.Run("loads variables from .env file when present", func(t *testing.T) {
	// 	origDir, err := os.Getwd()
	// 	require.NoError(t, err)
	// 	tmpDir := t.TempDir()
	// 	require.NoError(t, os.Chdir(tmpDir))
	// 	t.Cleanup(func() { _ = os.Chdir(origDir) })

	// 	t.Setenv("DSN", "")
	// 	t.Setenv("JWT_SECRET", "")

	// 	envContent := "DSN=postgres://fromdotenv:5432/db\nJWT_SECRET=" + validTestSecret + "\nPORT=9090\n"
	// 	require.NoError(t, os.WriteFile(filepath.Join(tmpDir, ".env"), []byte(envContent), 0o600))

	// 	cfg, err := Load()
	// 	require.NoError(t, err)
	// 	assert.Equal(t, "postgres://fromdotenv:5432/db", cfg.Database.DSN)
	// 	assert.Equal(t, "9090", cfg.Server.Port)
	// })

	t.Run("loads variables from .env file when present", func(t *testing.T) {
		origDir, err := os.Getwd()
		require.NoError(t, err)
		tmpDir := t.TempDir()
		require.NoError(t, os.Chdir(tmpDir))
		t.Cleanup(func() { _ = os.Chdir(origDir) })

		// Unset (not Setenv("")) so godotenv.Load() populates them from .env
		require.NoError(t, os.Unsetenv("DSN"))
		require.NoError(t, os.Unsetenv("JWT_SECRET"))
		require.NoError(t, os.Unsetenv("PORT"))

		envContent := "DSN=postgres://fromdotenv:5432/db\nJWT_SECRET=" + validTestSecret + "\nPORT=9090\n"
		require.NoError(t, os.WriteFile(filepath.Join(tmpDir, ".env"), []byte(envContent), 0o600))

		cfg, err := Load()
		require.NoError(t, err)
		assert.Equal(t, "postgres://fromdotenv:5432/db", cfg.Database.DSN)
		assert.Equal(t, "9090", cfg.Server.Port)
	})

}

func TestLoad_OktaConfigDefaultsAndOverrides(t *testing.T) {
	t.Setenv("DSN", "postgres://postgres:postgres@localhost:5432/users?sslmode=disable")
	t.Setenv("JWT_SECRET", "a9f3e7c2b1d8406e5f2a9c8d7b6e1f043a2c9d8e7f6b5a4c3d2e1f0987654321")
	t.Setenv("OKTA_ISSUER", "https://okta.com")
	t.Setenv("OKTA_AUDIENCE", "")
	t.Setenv("OKTA_ADMIN_GROUP", "")
	t.Setenv("OKTA_VIEWER_GROUP", "")

	cfg, err := Load()
	require.NoError(t, err)
	assert.Equal(t, "https://okta.com", cfg.Okta.Issuer)
	assert.Equal(t, "api://default", cfg.Okta.Audience)
	assert.Equal(t, "app-admins", cfg.Okta.AdminGroup)
	assert.Equal(t, "app-viewers", cfg.Okta.ViewerGroup)

	t.Setenv("OKTA_AUDIENCE", "https://example.com")
	t.Setenv("OKTA_ADMIN_GROUP", "custom-admins")
	t.Setenv("OKTA_VIEWER_GROUP", "custom-viewers")

	cfg, err = Load()
	require.NoError(t, err)
	assert.Equal(t, "https://example.com", cfg.Okta.Audience)
	assert.Equal(t, "custom-admins", cfg.Okta.AdminGroup)
	assert.Equal(t, "custom-viewers", cfg.Okta.ViewerGroup)
}
