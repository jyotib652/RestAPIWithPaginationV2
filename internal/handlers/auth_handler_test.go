package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"restapiwithpaginationv2/internal/auth"
	"restapiwithpaginationv2/internal/repository"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
)

const handlerTestSecret = "a9f3e7c2b1d8406e5f2a9c8d7b6e1f043a2c9d8e7f6b5a4c3d2e1f0987654321"

type fakeAuthStore struct {
	getByEmailFn func(ctx context.Context, email string) (*repository.AuthUser, error)
	storeFn      func(ctx context.Context, userID, familyID, tokenHash string, expiresAt time.Time) error
	rotateFn     func(ctx context.Context, oldHash, newHash string, newExpiresAt time.Time) (*repository.AuthUser, error)
	revokeFn     func(ctx context.Context, tokenHash string) error
}

func (f *fakeAuthStore) GetUserByEmail(ctx context.Context, email string) (*repository.AuthUser, error) {
	return f.getByEmailFn(ctx, email)
}

func (f *fakeAuthStore) StoreRefreshToken(ctx context.Context, userID, familyID, tokenHash string, expiresAt time.Time) error {
	return f.storeFn(ctx, userID, familyID, tokenHash, expiresAt)
}

func (f *fakeAuthStore) RotateRefreshToken(ctx context.Context, oldHash, newHash string, newExpiresAt time.Time) (*repository.AuthUser, error) {
	return f.rotateFn(ctx, oldHash, newHash, newExpiresAt)
}

func (f *fakeAuthStore) RevokeRefreshToken(ctx context.Context, tokenHash string) error {
	return f.revokeFn(ctx, tokenHash)
}

func TestAuthHandler_Login(t *testing.T) {
	tm, err := auth.NewTokenManager(handlerTestSecret)
	require.NoError(t, err)

	hashedSecret, err := bcrypt.GenerateFromPassword([]byte("secret"), bcrypt.MinCost)
	require.NoError(t, err)

	tests := []struct {
		name       string
		body       string
		store      *fakeAuthStore
		wantStatus int
		wantError  string
	}{
		{
			name:       "malformed JSON returns 400",
			body:       `{"email":`,
			store:      &fakeAuthStore{},
			wantStatus: http.StatusBadRequest,
			wantError:  "invalid request payload",
		},
		{
			name: "unknown user returns 401",
			body: `{"email":"nobody@example.com","password":"secret"}`,
			store: &fakeAuthStore{
				getByEmailFn: func(context.Context, string) (*repository.AuthUser, error) {
					return nil, errors.New("no rows")
				},
			},
			wantStatus: http.StatusUnauthorized,
			wantError:  "invalid credentials",
		},
		{
			name: "inactive user returns 401",
			body: `{"email":"inactive@example.com","password":"secret"}`,
			store: &fakeAuthStore{
				getByEmailFn: func(context.Context, string) (*repository.AuthUser, error) {
					return &repository.AuthUser{
						ID:         "u-inactive",
						Email:      "inactive@example.com",
						Password:   string(hashedSecret),
						Role:       auth.RoleUser,
						UserActive: false,
					}, nil
				},
			},
			wantStatus: http.StatusUnauthorized,
			wantError:  "invalid credentials",
		},
		{
			name: "wrong password returns 401",
			body: `{"email":"admin@example.com","password":"wrong-password"}`,
			store: &fakeAuthStore{
				getByEmailFn: func(context.Context, string) (*repository.AuthUser, error) {
					return &repository.AuthUser{
						ID:         "u-1",
						Email:      "admin@example.com",
						Password:   string(hashedSecret),
						Role:       auth.RoleAdmin,
						UserActive: true,
					}, nil
				},
			},
			wantStatus: http.StatusUnauthorized,
			wantError:  "invalid credentials",
		},
		{
			name: "store refresh token failure returns 500",
			body: `{"email":"admin@example.com","password":"secret"}`,
			store: &fakeAuthStore{
				getByEmailFn: func(context.Context, string) (*repository.AuthUser, error) {
					return &repository.AuthUser{
						ID:         "u-1",
						Email:      "admin@example.com",
						Password:   string(hashedSecret),
						Role:       auth.RoleAdmin,
						UserActive: true,
					}, nil
				},
				storeFn: func(context.Context, string, string, string, time.Time) error {
					return errors.New("db insert failed")
				},
			},
			wantStatus: http.StatusInternalServerError,
			wantError:  "failed to save session",
		},
		{
			name: "valid credentials return access and refresh tokens",
			body: `{"email":"admin@example.com","password":"secret"}`,
			store: &fakeAuthStore{
				getByEmailFn: func(context.Context, string) (*repository.AuthUser, error) {
					return &repository.AuthUser{
						ID:         "u-1",
						Email:      "admin@example.com",
						Password:   string(hashedSecret),
						Role:       auth.RoleAdmin,
						UserActive: true,
					}, nil
				},
				storeFn: func(ctx context.Context, userID, familyID, tokenHash string, expiresAt time.Time) error {
					assert.Equal(t, "u-1", userID)
					assert.NotEmpty(t, familyID)
					assert.Len(t, tokenHash, 64)
					return nil
				},
			},
			wantStatus: http.StatusOK,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := NewAuthHandler(tc.store, tm)
			req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewBufferString(tc.body))
			rec := httptest.NewRecorder()

			h.Login(rec, req)

			assert.Equal(t, tc.wantStatus, rec.Code)
			if tc.wantError != "" {
				var errBody map[string]string
				require.NoError(t, json.NewDecoder(rec.Body).Decode(&errBody))
				assert.Equal(t, tc.wantError, errBody["error"])
				return
			}

			var resp tokenResponse
			require.NoError(t, json.NewDecoder(rec.Body).Decode(&resp))
			assert.NotEmpty(t, resp.AccessToken)
			assert.NotEmpty(t, resp.RefreshToken)
			assert.Equal(t, "Bearer", resp.TokenType)
			assert.Equal(t, int(auth.AccessTokenTTL.Seconds()), resp.ExpiresIn)
		})
	}
}

func TestAuthHandler_Refresh(t *testing.T) {
	tm, err := auth.NewTokenManager(handlerTestSecret)
	require.NoError(t, err)

	tests := []struct {
		name       string
		body       string
		rotateFn   func(ctx context.Context, oldHash, newHash string, newExpiresAt time.Time) (*repository.AuthUser, error)
		wantStatus int
		wantError  string
	}{
		{
			name:       "missing refresh_token returns 400",
			body:       `{}`,
			wantStatus: http.StatusBadRequest,
			wantError:  "refresh_token is required",
		},
		{
			name: "replay reuse detected returns 401 security alert",
			body: `{"refresh_token":"reused-raw-token"}`,
			rotateFn: func(ctx context.Context, oldHash, newHash string, newExpiresAt time.Time) (*repository.AuthUser, error) {
				assert.Equal(t, auth.HashToken("reused-raw-token"), oldHash)
				return nil, repository.ErrTokenReuseDetected
			},
			wantStatus: http.StatusUnauthorized,
			wantError:  "refresh token reuse detected; please log in again",
		},
		{
			name: "expired or invalid refresh token returns 401",
			body: `{"refresh_token":"expired-raw-token"}`,
			rotateFn: func(context.Context, string, string, time.Time) (*repository.AuthUser, error) {
				return nil, repository.ErrInvalidRefreshToken
			},
			wantStatus: http.StatusUnauthorized,
			wantError:  "invalid or expired refresh token",
		},
		{
			name: "inactive user returns 401",
			body: `{"refresh_token":"inactive-user-token"}`,
			rotateFn: func(context.Context, string, string, time.Time) (*repository.AuthUser, error) {
				return nil, repository.ErrUserInactive
			},
			wantStatus: http.StatusUnauthorized,
			wantError:  "invalid or expired refresh token",
		},
		{
			name: "unexpected db error returns 500",
			body: `{"refresh_token":"valid-token"}`,
			rotateFn: func(context.Context, string, string, time.Time) (*repository.AuthUser, error) {
				return nil, errors.New("tx deadlock")
			},
			wantStatus: http.StatusInternalServerError,
			wantError:  "failed to rotate refresh token",
		},
		{
			name: "valid refresh token returns rotated pair",
			body: `{"refresh_token":"valid-raw-token"}`,
			rotateFn: func(ctx context.Context, oldHash, newHash string, newExpiresAt time.Time) (*repository.AuthUser, error) {
				assert.Equal(t, auth.HashToken("valid-raw-token"), oldHash)
				assert.NotEqual(t, oldHash, newHash)
				return &repository.AuthUser{
					ID:         "u-1",
					Email:      "admin@example.com",
					Role:       auth.RoleAdmin,
					UserActive: true,
				}, nil
			},
			wantStatus: http.StatusOK,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := NewAuthHandler(&fakeAuthStore{rotateFn: tc.rotateFn}, tm)
			req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/refresh", bytes.NewBufferString(tc.body))
			rec := httptest.NewRecorder()

			h.Refresh(rec, req)

			assert.Equal(t, tc.wantStatus, rec.Code)
			if tc.wantError != "" {
				var errBody map[string]string
				require.NoError(t, json.NewDecoder(rec.Body).Decode(&errBody))
				assert.Equal(t, tc.wantError, errBody["error"])
				return
			}

			var resp tokenResponse
			require.NoError(t, json.NewDecoder(rec.Body).Decode(&resp))
			assert.NotEmpty(t, resp.AccessToken)
			assert.NotEmpty(t, resp.RefreshToken)
			assert.NotEqual(t, "valid-raw-token", resp.RefreshToken)
		})
	}
}

func TestAuthHandler_Logout(t *testing.T) {
	tm, _ := auth.NewTokenManager(handlerTestSecret)

	tests := []struct {
		name       string
		body       string
		revokeFn   func(ctx context.Context, tokenHash string) error
		wantStatus int
		wantError  string
	}{
		{
			name:       "missing refresh_token returns 400",
			body:       `{}`,
			wantStatus: http.StatusBadRequest,
			wantError:  "refresh_token is required",
		},
		{
			name: "db failure returns 500",
			body: `{"refresh_token":"raw-tok"}`,
			revokeFn: func(context.Context, string) error {
				return errors.New("db error")
			},
			wantStatus: http.StatusInternalServerError,
			wantError:  "failed to revoke session",
		},
		{
			name: "valid logout revokes hashed token and returns 200",
			body: `{"refresh_token":"raw-tok"}`,
			revokeFn: func(ctx context.Context, tokenHash string) error {
				assert.Equal(t, auth.HashToken("raw-tok"), tokenHash)
				return nil
			},
			wantStatus: http.StatusOK,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := NewAuthHandler(&fakeAuthStore{revokeFn: tc.revokeFn}, tm)
			req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", bytes.NewBufferString(tc.body))
			rec := httptest.NewRecorder()

			h.Logout(rec, req)

			assert.Equal(t, tc.wantStatus, rec.Code)
			if tc.wantError != "" {
				var errBody map[string]string
				require.NoError(t, json.NewDecoder(rec.Body).Decode(&errBody))
				assert.Equal(t, tc.wantError, errBody["error"])
			}
		})
	}
}
