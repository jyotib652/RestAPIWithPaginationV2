package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"restapiwithpaginationv2/internal/auth"
	"restapiwithpaginationv2/internal/repository"

	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
)

// AuthStore defines the minimal session and credential contract required by AuthHandler.
// *repository.AuthRepository satisfies this interface implicitly.
type AuthStore interface {
	GetUserByEmail(ctx context.Context, email string) (*repository.AuthUser, error)
	StoreRefreshToken(ctx context.Context, userID, familyID, tokenHash string, expiresAt time.Time) error
	RotateRefreshToken(ctx context.Context, oldHash, newHash string, newExpiresAt time.Time) (*repository.AuthUser, error)
	RevokeRefreshToken(ctx context.Context, tokenHash string) error
}

type AuthHandler struct {
	repo   AuthStore
	tokens *auth.TokenManager
}

func NewAuthHandler(repo AuthStore, tokens *auth.TokenManager) *AuthHandler {
	return &AuthHandler{repo: repo, tokens: tokens}
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
}

func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	reqID := middleware.GetReqID(r.Context())

	var req loginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request payload"})
		return
	}

	user, err := h.repo.GetUserByEmail(r.Context(), req.Email)
	if err != nil {
		log.Warn().
			Str("request_id", reqID).
			Str("client_ip", r.RemoteAddr).
			Str("email", req.Email).
			Msg("failed login attempt: unknown user")
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid credentials"})
		return
	}

	if !user.UserActive {
		log.Warn().
			Str("request_id", reqID).
			Str("client_ip", r.RemoteAddr).
			Str("user_id", user.ID).
			Str("email", req.Email).
			Msg("failed login attempt: inactive user")
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid credentials"})
		return
	}

	if err := auth.CheckPassword(user.Password, req.Password); err != nil {
		log.Warn().
			Str("request_id", reqID).
			Str("client_ip", r.RemoteAddr).
			Str("user_id", user.ID).
			Str("email", req.Email).
			Msg("failed login attempt: invalid password")
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid credentials"})
		return
	}

	accessToken, err := h.tokens.GenerateAccessToken(user.ID, user.Email, user.Role)
	if err != nil {
		log.Error().Err(err).Str("request_id", reqID).Str("user_id", user.ID).Msg("failed to generate access token")
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to issue token"})
		return
	}

	rawRefresh, refreshHash, expiresAt, err := h.tokens.GenerateRefreshToken()
	if err != nil {
		log.Error().Err(err).Str("request_id", reqID).Str("user_id", user.ID).Msg("failed to generate refresh token")
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to issue refresh token"})
		return
	}

	familyID := uuid.NewString()
	if err := h.repo.StoreRefreshToken(r.Context(), user.ID, familyID, refreshHash, expiresAt); err != nil {
		log.Error().Err(err).Str("request_id", reqID).Str("user_id", user.ID).Msg("failed to store refresh token")
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to save session"})
		return
	}

	log.Info().
		Str("request_id", reqID).
		Str("client_ip", r.RemoteAddr).
		Str("user_id", user.ID).
		Str("family_id", familyID).
		Msg("user logged in")

	writeJSON(w, http.StatusOK, tokenResponse{
		AccessToken:  accessToken,
		RefreshToken: rawRefresh,
		TokenType:    "Bearer",
		ExpiresIn:    int(auth.AccessTokenTTL.Seconds()),
	})
}

type refreshRequest struct {
	RefreshToken string `json:"refresh_token"`
}

func (h *AuthHandler) Refresh(w http.ResponseWriter, r *http.Request) {
	reqID := middleware.GetReqID(r.Context())

	var req refreshRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.RefreshToken == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "refresh_token is required"})
		return
	}

	newRaw, newHash, newExp, err := h.tokens.GenerateRefreshToken()
	if err != nil {
		log.Error().Err(err).Str("request_id", reqID).Msg("failed to generate replacement refresh token")
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to generate token"})
		return
	}

	user, err := h.repo.RotateRefreshToken(r.Context(), auth.HashToken(req.RefreshToken), newHash, newExp)
	if err != nil {
		switch {
		case errors.Is(err, repository.ErrTokenReuseDetected):
			log.Warn().
				Str("request_id", reqID).
				Str("client_ip", r.RemoteAddr).
				Msg("SECURITY ALERT: refresh token reuse detected; entire session family revoked")
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "refresh token reuse detected; please log in again"})
		case errors.Is(err, repository.ErrInvalidRefreshToken), errors.Is(err, repository.ErrUserInactive):
			log.Warn().
				Err(err).
				Str("request_id", reqID).
				Str("client_ip", r.RemoteAddr).
				Msg("rejected refresh token")
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid or expired refresh token"})
		default:
			log.Error().Err(err).Str("request_id", reqID).Msg("database error during refresh token rotation")
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to rotate refresh token"})
		}
		return
	}

	accessToken, err := h.tokens.GenerateAccessToken(user.ID, user.Email, user.Role)
	if err != nil {
		log.Error().Err(err).Str("request_id", reqID).Str("user_id", user.ID).Msg("failed to issue access token on refresh")
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to issue access token"})
		return
	}

	writeJSON(w, http.StatusOK, tokenResponse{
		AccessToken:  accessToken,
		RefreshToken: newRaw,
		TokenType:    "Bearer",
		ExpiresIn:    int(auth.AccessTokenTTL.Seconds()),
	})
}

func (h *AuthHandler) Logout(w http.ResponseWriter, r *http.Request) {
	reqID := middleware.GetReqID(r.Context())

	var req refreshRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.RefreshToken == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "refresh_token is required"})
		return
	}

	if err := h.repo.RevokeRefreshToken(r.Context(), auth.HashToken(req.RefreshToken)); err != nil {
		log.Error().Err(err).Str("request_id", reqID).Msg("failed to revoke refresh token on logout")
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to revoke session"})
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"message": "logged out"})
}

// Keep writeJSON here only if you do not already define it in another file inside package handlers.
// func writeJSON(w http.ResponseWriter, status int, payload any) {
// 	w.Header().Set("Content-Type", "application/json")
// 	w.WriteHeader(status)
// 	_ = json.NewEncoder(w).Encode(payload)
// }

// Note:
// (Notice we never log raw passwords or raw refresh tokens—only request_id, client_ip, user_id, email, and family_id.)
// Improvement done on the previous code base:
// Generates familyID := uuid.NewString() on Login and handles ErrTokenReuseDetected cleanly on Refresh
