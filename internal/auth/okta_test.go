package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"restapiwithpaginationv2/internal/config"
	"restapiwithpaginationv2/internal/models"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Note:
// 	This test suite stands up a real local httptest.Server serving an OIDC discovery document (/.well-known/openid-configuration)
// 	and an RSA-2048 JWKS endpoint (/v1/keys), so it tests real RS256 cryptographic signature verification, audience validation,
// 	group mapping, JIT user sync, and CompositeVerifier fallback with zero external network calls

type fakeUserSyncer struct {
	upsertFn func(ctx context.Context, email, firstName, lastName, role string) (*models.User, error)
}

func (f *fakeUserSyncer) UpsertSSOUser(ctx context.Context, email, firstName, lastName, role string) (*models.User, error) {
	return f.upsertFn(ctx, email, firstName, lastName, role)
}

// setupMockOktaServer spins up a local OIDC discovery + JWKS server backed by an RSA-2048 keypair.
func setupMockOktaServer(t *testing.T) (*httptest.Server, *rsa.PrivateKey, string) {
	t.Helper()

	privKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	const kid = "test-okta-key-1"
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issuer":   srv.URL,
				"jwks_uri": srv.URL + "/v1/keys",
			})
		case "/v1/keys":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"keys": []map[string]any{
					{
						"kty": "RSA",
						"alg": "RS256",
						"use": "sig",
						"kid": kid,
						"n":   base64.RawURLEncoding.EncodeToString(privKey.PublicKey.N.Bytes()),
						"e":   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(privKey.PublicKey.E)).Bytes()),
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	return srv, privKey, kid
}

func signOktaToken(t *testing.T, privKey *rsa.PrivateKey, kid string, claims jwt.MapClaims) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	tok.Header["kid"] = kid
	signed, err := tok.SignedString(privKey)
	require.NoError(t, err)
	return signed
}

func TestOktaVerifier_ParseAccessToken_SuccessAndJITSync(t *testing.T) {
	srv, privKey, kid := setupMockOktaServer(t)

	var syncedEmail, syncedFirst, syncedLast, syncedRole string
	syncer := &fakeUserSyncer{
		upsertFn: func(_ context.Context, email, firstName, lastName, role string) (*models.User, error) {
			syncedEmail = email
			syncedFirst = firstName
			syncedLast = lastName
			syncedRole = role
			return &models.User{
				ID:         "local-pg-uuid-999",
				Email:      email,
				FirstName:  firstName,
				LastName:   lastName,
				Role:       role,
				UserActive: true,
			}, nil
		},
	}

	verifier, err := NewOktaVerifier(context.Background(), config.OktaConfig{
		Issuer:      srv.URL,
		Audience:    "api://default",
		AdminGroup:  "app-admins",
		ViewerGroup: "app-viewers",
	}, syncer)
	require.NoError(t, err)

	now := time.Now().UTC()
	rawToken := signOktaToken(t, privKey, kid, jwt.MapClaims{
		"iss":         srv.URL,
		"aud":         "api://default",
		"sub":         "00u1externalOktaID",
		"email":       "Alice.Admin@Example.com",
		"given_name":  "Alice",
		"family_name": "Admin",
		"groups":      []string{"Everyone", "app-viewers", "app-admins"},
		"iat":         now.Unix(),
		"exp":         now.Add(15 * time.Minute).Unix(),
	})

	claims, err := verifier.ParseAccessToken(rawToken)
	require.NoError(t, err)
	assert.Equal(t, "local-pg-uuid-999", claims.Subject)
	assert.Equal(t, "alice.admin@example.com", claims.Email)
	assert.Equal(t, RoleAdmin, claims.Role)

	assert.Equal(t, "alice.admin@example.com", syncedEmail)
	assert.Equal(t, "Alice", syncedFirst)
	assert.Equal(t, "Admin", syncedLast)
	assert.Equal(t, RoleAdmin, syncedRole)
}

func TestOktaVerifier_GroupMappingAndAudienceValidation(t *testing.T) {
	srv, privKey, kid := setupMockOktaServer(t)

	verifier, err := NewOktaVerifier(context.Background(), config.OktaConfig{
		Issuer:      srv.URL,
		Audience:    "api://default",
		AdminGroup:  "app-admins",
		ViewerGroup: "app-viewers",
	}, nil)
	require.NoError(t, err)

	now := time.Now().UTC()

	t.Run("viewer group maps to viewer role and falls back to sub email", func(t *testing.T) {
		tok := signOktaToken(t, privKey, kid, jwt.MapClaims{
			"iss":    srv.URL,
			"aud":    "api://default",
			"sub":    "bob.viewer@example.com",
			"name":   "Bob Viewer",
			"groups": []string{"app-viewers"},
			"exp":    now.Add(10 * time.Minute).Unix(),
		})
		claims, err := verifier.ParseAccessToken(tok)
		require.NoError(t, err)
		assert.Equal(t, "bob.viewer@example.com", claims.Email)
		assert.Equal(t, RoleViewer, claims.Role)
	})

	t.Run("unmatched groups default to user role", func(t *testing.T) {
		tok := signOktaToken(t, privKey, kid, jwt.MapClaims{
			"iss":    srv.URL,
			"aud":    "api://default",
			"sub":    "00u999",
			"email":  "regular@example.com",
			"groups": []string{"Everyone"},
			"exp":    now.Add(10 * time.Minute).Unix(),
		})
		claims, err := verifier.ParseAccessToken(tok)
		require.NoError(t, err)
		assert.Equal(t, RoleUser, claims.Role)
	})

	t.Run("wrong audience is rejected", func(t *testing.T) {
		tok := signOktaToken(t, privKey, kid, jwt.MapClaims{
			"iss":   srv.URL,
			"aud":   "wrong-frontend-client-id",
			"sub":   "00u999",
			"email": "regular@example.com",
			"exp":   now.Add(10 * time.Minute).Unix(),
		})
		_, err := verifier.ParseAccessToken(tok)
		require.Error(t, err)
	})

	t.Run("missing email and non-email sub is rejected", func(t *testing.T) {
		tok := signOktaToken(t, privKey, kid, jwt.MapClaims{
			"iss": srv.URL,
			"aud": "api://default",
			"sub": "00u999withoutEmail",
			"exp": now.Add(10 * time.Minute).Unix(),
		})
		_, err := verifier.ParseAccessToken(tok)
		require.ErrorContains(t, err, "missing email/sub claim")
	})
}

func TestCompositeVerifier_DualModeAndInactiveSSOUser(t *testing.T) {
	srv, privKey, kid := setupMockOktaServer(t)

	tm, err := NewTokenManager("a9f3e7c2b1d8406e5f2a9c8d7b6e1f043a2c9d8e7f6b5a4c3d2e1f0987654321")
	require.NoError(t, err)

	oktaVerifier, err := NewOktaVerifier(context.Background(), config.OktaConfig{
		Issuer:   srv.URL,
		Audience: "api://default",
	}, nil)
	require.NoError(t, err)

	composite := NewCompositeVerifier(oktaVerifier, tm)

	t.Run("accepts Okta RS256 access token", func(t *testing.T) {
		oktaTok := signOktaToken(t, privKey, kid, jwt.MapClaims{
			"iss":    srv.URL,
			"aud":    "api://default",
			"sub":    "00u123",
			"email":  "sso@example.com",
			"groups": []string{"app-admins"},
			"exp":    time.Now().UTC().Add(10 * time.Minute).Unix(),
		})
		claims, err := composite.ParseAccessToken(oktaTok)
		require.NoError(t, err)
		assert.Equal(t, "sso@example.com", claims.Email)
		assert.Equal(t, RoleAdmin, claims.Role)
	})

	t.Run("falls back to local HS256 JWT seamlessly", func(t *testing.T) {
		localTok, err := tm.GenerateAccessToken("local-user-1", "local@example.com", RoleViewer)
		require.NoError(t, err)

		claims, err := composite.ParseAccessToken(localTok)
		require.NoError(t, err)
		assert.Equal(t, "local-user-1", claims.Subject)
		assert.Equal(t, "local@example.com", claims.Email)
		assert.Equal(t, RoleViewer, claims.Role)
	})

	t.Run("blocks deactivated SSO user immediately without fallback", func(t *testing.T) {
		inactiveSyncer := &fakeUserSyncer{
			upsertFn: func(_ context.Context, _, _, _, _ string) (*models.User, error) {
				return nil, models.ErrSSOUserInactive
			},
		}
		inactiveOkta, err := NewOktaVerifier(context.Background(), config.OktaConfig{
			Issuer:   srv.URL,
			Audience: "api://default",
		}, inactiveSyncer)
		require.NoError(t, err)

		strictComposite := NewCompositeVerifier(inactiveOkta, tm)
		oktaTok := signOktaToken(t, privKey, kid, jwt.MapClaims{
			"iss":   srv.URL,
			"aud":   "api://default",
			"sub":   "00u123",
			"email": "disabled@example.com",
			"exp":   time.Now().UTC().Add(10 * time.Minute).Unix(),
		})
		_, err = strictComposite.ParseAccessToken(oktaTok)
		require.Error(t, err)
		assert.True(t, errors.Is(err, models.ErrSSOUserInactive))
	})
}

func TestNewOktaVerifier_Validation(t *testing.T) {
	_, err := NewOktaVerifier(context.Background(), config.OktaConfig{}, nil)
	require.ErrorContains(t, err, "OKTA_ISSUER is required")
}
