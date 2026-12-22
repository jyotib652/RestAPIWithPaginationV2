package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"restapiwithpaginationv2/internal/auth"
	"restapiwithpaginationv2/internal/models"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgerrcode"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/rs/zerolog/log"
)

// UserStore defines the minimal persistence contract required by UserHandler.
// *models.UserRepository satisfies this interface implicitly.
type UserStore interface {
	ListPaginated(ctx context.Context, cursor string, limit int) ([]models.User, string, error)
	Create(ctx context.Context, email, firstName, lastName, password, role string, active bool) (*models.User, error)
	GetByID(ctx context.Context, id string) (*models.User, error)
	Delete(ctx context.Context, id string) error
}

type UserHandler struct {
	repo UserStore
}

func NewUserHandler(repo UserStore) *UserHandler {
	return &UserHandler{repo: repo}
}

type listResponse struct {
	Items      []models.User `json:"items"`
	NextCursor string        `json:"next_cursor,omitempty"`
}

type createUserRequest struct {
	Email      string `json:"email"`
	FirstName  string `json:"first_name"`
	LastName   string `json:"last_name"`
	Password   string `json:"password"`
	Role       string `json:"role"`
	UserActive *bool  `json:"user_active"`
}

func (req *createUserRequest) validate() string {
	req.Email = strings.TrimSpace(strings.ToLower(req.Email))
	if req.Email == "" || !strings.Contains(req.Email, "@") {
		return "valid email is required"
	}
	if len(req.Password) < 8 {
		return "password must be at least 8 characters"
	}
	if strings.TrimSpace(req.FirstName) == "" || strings.TrimSpace(req.LastName) == "" {
		return "first_name and last_name are required"
	}

	req.Role = strings.TrimSpace(strings.ToLower(req.Role))
	if req.Role == "" {
		req.Role = auth.RoleUser
	}
	switch req.Role {
	case auth.RoleAdmin, auth.RoleViewer, auth.RoleUser:
	default:
		return "role must be one of: admin, viewer, user"
	}

	return ""
}

func (h *UserHandler) List(w http.ResponseWriter, r *http.Request) {
	limit := 20
	if rawLimit := r.URL.Query().Get("limit"); rawLimit != "" {
		parsed, err := strconv.Atoi(rawLimit)
		if err != nil || parsed < 1 || parsed > 100 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "limit must be between 1 and 100"})
			return
		}
		limit = parsed
	}

	users, nextCursor, err := h.repo.ListPaginated(r.Context(), r.URL.Query().Get("cursor"), limit)
	if err != nil {
		h.handleError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, listResponse{
		Items:      users,
		NextCursor: nextCursor,
	})
}

func (h *UserHandler) Create(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)

	var req createUserRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON payload"})
		return
	}

	if msg := req.validate(); msg != "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": msg})
		return
	}

	active := true
	if req.UserActive != nil {
		active = *req.UserActive
	}

	user, err := h.repo.Create(r.Context(), req.Email, req.FirstName, req.LastName, req.Password, req.Role, active)
	if err != nil {
		h.handleError(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, user)
}

func (h *UserHandler) Get(w http.ResponseWriter, r *http.Request) {
	user, err := h.repo.GetByID(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		h.handleError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, user)
}

func (h *UserHandler) Delete(w http.ResponseWriter, r *http.Request) {
	if err := h.repo.Delete(r.Context(), chi.URLParam(r, "id")); err != nil {
		h.handleError(w, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (h *UserHandler) handleError(w http.ResponseWriter, err error) {
	if errors.Is(err, models.ErrUserNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "user not found"})
		return
	}
	if errors.Is(err, models.ErrInvalidCursor) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid cursor"})
		return
	}

	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case pgerrcode.UniqueViolation:
			writeJSON(w, http.StatusConflict, map[string]string{"error": "email already exists"})
			return
		case pgerrcode.InvalidTextRepresentation, pgerrcode.CheckViolation:
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid input value"})
			return
		}
	}

	// pgerrcode.UniqueViolation -> SQLSTATE 23505 -> Meaning: A UNIQUE constraint was violated (e.g. duplicate email) -> HTTP response: 409 Conflict
	// pgerrcode.InvalidTextRepresentation -> SQLSTATE 22P02 -> Meaning: A value couldn't be cast to the expected type (e.g. passing "abc" where a UUID is expected)
	//  -> HTTP response: 400 Bad Request

	log.Error().Err(err).Msg("unhandled request error")
	writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal server error"})
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}
