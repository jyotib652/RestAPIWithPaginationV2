package auth

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeVerifier struct {
	fn func(tokenStr string) (*AuthClaims, error)
}

func (f *fakeVerifier) ParseAccessToken(tokenStr string) (*AuthClaims, error) {
	return f.fn(tokenStr)
}

func TestAuthenticateAndRequireRole(t *testing.T) {
	tm, _ := NewTokenManager(testJWTSecret)
	adminToken, _ := tm.GenerateAccessToken("u1", "admin@example.com", RoleAdmin)
	viewerToken, _ := tm.GenerateAccessToken("u2", "viewer@example.com", RoleViewer)

	protected := Authenticate(tm)(RequireRole(RoleAdmin)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claims, ok := ClaimsFromContext(r.Context())
		require.True(t, ok)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(claims.Subject))
	})))

	tests := []struct {
		name       string
		authHeader string
		wantStatus int
	}{
		{name: "missing header", authHeader: "", wantStatus: http.StatusUnauthorized},
		{name: "malformed header", authHeader: "Basic abc", wantStatus: http.StatusUnauthorized},
		{name: "invalid token", authHeader: "Bearer invalid.jwt.token", wantStatus: http.StatusUnauthorized},
		{name: "viewer forbidden on admin route", authHeader: "Bearer " + viewerToken, wantStatus: http.StatusForbidden},
		{name: "admin allowed", authHeader: "Bearer " + adminToken, wantStatus: http.StatusOK},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodDelete, "/api/v1/users/1", nil)
			if tc.authHeader != "" {
				req.Header.Set("Authorization", tc.authHeader)
			}
			rec := httptest.NewRecorder()
			protected.ServeHTTP(rec, req)
			assert.Equal(t, tc.wantStatus, rec.Code)
		})
	}

	t.Run("RequireRole without Authenticate returns 401", func(t *testing.T) {
		h := RequireRole(RoleAdmin)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		assert.Equal(t, http.StatusUnauthorized, rec.Code)
	})

	t.Run("Authenticate works with custom TokenVerifier fake", func(t *testing.T) {
		fv := &fakeVerifier{fn: func(string) (*AuthClaims, error) { return nil, errors.New("okta error") }}
		h := Authenticate(fv)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("Authorization", "Bearer some-token")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		assert.Equal(t, http.StatusUnauthorized, rec.Code)
	})
}
