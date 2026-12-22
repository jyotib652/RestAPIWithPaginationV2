package auth

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
)

const testJWTSecret = "a9f3e7c2b1d8406e5f2a9c8d7b6e1f043a2c9d8e7f6b5a4c3d2e1f0987654321"

func TestNewTokenManager(t *testing.T) {
	_, err := NewTokenManager("too-short")
	require.Error(t, err)

	tm, err := NewTokenManager(testJWTSecret)
	require.NoError(t, err)
	require.NotNil(t, tm)
}

func TestTokenManager_AccessAndRefreshTokens(t *testing.T) {
	tm, err := NewTokenManager(testJWTSecret)
	require.NoError(t, err)

	tokenStr, err := tm.GenerateAccessToken("user-123", "admin@example.com", RoleAdmin)
	require.NoError(t, err)

	claims, err := tm.ParseAccessToken(tokenStr)
	require.NoError(t, err)
	assert.Equal(t, "user-123", claims.Subject)
	assert.Equal(t, "admin@example.com", claims.Email)
	assert.Equal(t, RoleAdmin, claims.Role)

	// Reject wrong signing algorithm (none)
	unsigned := jwt.NewWithClaims(jwt.SigningMethodNone, AuthClaims{Email: "x@y.com", Role: RoleAdmin})
	unsignedStr, err := unsigned.SignedString(jwt.UnsafeAllowNoneSignatureType)
	require.NoError(t, err)
	_, err = tm.ParseAccessToken(unsignedStr)
	require.Error(t, err)

	// Reject token signed with another secret
	otherTM, _ := NewTokenManager("1111111111111111111111111111111111111111111111111111111111111111")
	otherToken, _ := otherTM.GenerateAccessToken("u1", "a@b.com", RoleUser)
	_, err = tm.ParseAccessToken(otherToken)
	require.Error(t, err)

	// Refresh token & SHA-256 hash consistency
	raw, hash, exp, err := tm.GenerateRefreshToken()
	require.NoError(t, err)
	assert.Len(t, raw, 64)
	assert.Equal(t, HashToken(raw), hash)
	assert.WithinDuration(t, time.Now().UTC().Add(RefreshTokenTTL), exp, 5*time.Second)
}

func TestCheckPassword(t *testing.T) {
	hashed, err := bcrypt.GenerateFromPassword([]byte("secret123"), bcrypt.MinCost)
	require.NoError(t, err)

	assert.NoError(t, CheckPassword(string(hashed), "secret123"))
	assert.Error(t, CheckPassword(string(hashed), "wrong"))
}
