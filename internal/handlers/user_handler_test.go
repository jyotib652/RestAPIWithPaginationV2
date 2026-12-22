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
	"restapiwithpaginationv2/internal/models"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgerrcode"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeUserStore struct {
	listFn   func(ctx context.Context, cursor string, limit int) ([]models.User, string, error)
	createFn func(ctx context.Context, email, firstName, lastName, password, role string, active bool) (*models.User, error)
	getFn    func(ctx context.Context, id string) (*models.User, error)
	deleteFn func(ctx context.Context, id string) error
}

func (f *fakeUserStore) ListPaginated(ctx context.Context, cursor string, limit int) ([]models.User, string, error) {
	return f.listFn(ctx, cursor, limit)
}

func (f *fakeUserStore) Create(ctx context.Context, email, firstName, lastName, password, role string, active bool) (*models.User, error) {
	return f.createFn(ctx, email, firstName, lastName, password, role, active)
}

func (f *fakeUserStore) GetByID(ctx context.Context, id string) (*models.User, error) {
	return f.getFn(ctx, id)
}

func (f *fakeUserStore) Delete(ctx context.Context, id string) error {
	return f.deleteFn(ctx, id)
}

func withChiURLParam(r *http.Request, key, val string) *http.Request {
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add(key, val)
	return r.WithContext(context.WithValue(r.Context(), chi.RouteCtxKey, rctx))
}

func TestUserHandler_List(t *testing.T) {
	now := time.Now().UTC()

	tests := []struct {
		name           string
		target         string
		listFn         func(ctx context.Context, cursor string, limit int) ([]models.User, string, error)
		wantStatus     int
		wantItemCount  int
		wantNextCursor string
		wantError      string
	}{
		{
			name:   "default limit and empty cursor",
			target: "/api/v1/users",
			listFn: func(ctx context.Context, cursor string, limit int) ([]models.User, string, error) {
				assert.Equal(t, "", cursor)
				assert.Equal(t, 20, limit)
				return []models.User{
					{ID: "u-1", Email: "a@example.com", Role: auth.RoleAdmin, UserActive: true, CreatedAt: now},
				}, "next-cur-1", nil
			},
			wantStatus:     http.StatusOK,
			wantItemCount:  1,
			wantNextCursor: "next-cur-1",
		},
		{
			name:   "custom limit and cursor passed through",
			target: "/api/v1/users?limit=5&cursor=abc123",
			listFn: func(ctx context.Context, cursor string, limit int) ([]models.User, string, error) {
				assert.Equal(t, "abc123", cursor)
				assert.Equal(t, 5, limit)
				return []models.User{}, "", nil
			},
			wantStatus:    http.StatusOK,
			wantItemCount: 0,
		},
		{
			name:       "non-numeric limit returns 400",
			target:     "/api/v1/users?limit=abc",
			wantStatus: http.StatusBadRequest,
			wantError:  "limit must be between 1 and 100",
		},
		{
			name:       "limit below 1 returns 400",
			target:     "/api/v1/users?limit=0",
			wantStatus: http.StatusBadRequest,
			wantError:  "limit must be between 1 and 100",
		},
		{
			name:       "limit above 100 returns 400",
			target:     "/api/v1/users?limit=101",
			wantStatus: http.StatusBadRequest,
			wantError:  "limit must be between 1 and 100",
		},
		{
			name:   "invalid cursor maps to 400",
			target: "/api/v1/users?cursor=bad-cursor",
			listFn: func(context.Context, string, int) ([]models.User, string, error) {
				return nil, "", models.ErrInvalidCursor
			},
			wantStatus: http.StatusBadRequest,
			wantError:  "invalid cursor",
		},
		{
			name:   "unexpected db error maps to 500",
			target: "/api/v1/users",
			listFn: func(context.Context, string, int) ([]models.User, string, error) {
				return nil, "", errors.New("connection reset")
			},
			wantStatus: http.StatusInternalServerError,
			wantError:  "internal server error",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := NewUserHandler(&fakeUserStore{listFn: tc.listFn})
			req := httptest.NewRequest(http.MethodGet, tc.target, nil)
			rec := httptest.NewRecorder()

			h.List(rec, req)

			assert.Equal(t, tc.wantStatus, rec.Code)
			if tc.wantError != "" {
				var errBody map[string]string
				require.NoError(t, json.NewDecoder(rec.Body).Decode(&errBody))
				assert.Equal(t, tc.wantError, errBody["error"])
				return
			}

			var resp listResponse
			require.NoError(t, json.NewDecoder(rec.Body).Decode(&resp))
			assert.Len(t, resp.Items, tc.wantItemCount)
			assert.Equal(t, tc.wantNextCursor, resp.NextCursor)
		})
	}
}

func TestUserHandler_Create(t *testing.T) {
	tests := []struct {
		name       string
		body       string
		createFn   func(ctx context.Context, email, firstName, lastName, password, role string, active bool) (*models.User, error)
		wantStatus int
		wantError  string
	}{
		{
			name:       "malformed JSON returns 400",
			body:       `{"email":`,
			wantStatus: http.StatusBadRequest,
			wantError:  "invalid JSON payload",
		},
		{
			name:       "missing valid email returns 400",
			body:       `{"email":"not-an-email","first_name":"Jane","last_name":"Doe","password":"password123"}`,
			wantStatus: http.StatusBadRequest,
			wantError:  "valid email is required",
		},
		{
			name:       "short password returns 400",
			body:       `{"email":"jane@example.com","first_name":"Jane","last_name":"Doe","password":"short"}`,
			wantStatus: http.StatusBadRequest,
			wantError:  "password must be at least 8 characters",
		},
		{
			name:       "missing name returns 400",
			body:       `{"email":"jane@example.com","first_name":"","last_name":"Doe","password":"password123"}`,
			wantStatus: http.StatusBadRequest,
			wantError:  "first_name and last_name are required",
		},
		{
			name:       "invalid role returns 400",
			body:       `{"email":"jane@example.com","first_name":"Jane","last_name":"Doe","password":"password123","role":"superadmin"}`,
			wantStatus: http.StatusBadRequest,
			wantError:  "role must be one of: admin, viewer, user",
		},
		{
			name: "valid payload defaults role to user and active to true",
			body: `{"email":"  JANE@Example.com ","first_name":"Jane","last_name":"Doe","password":"password123"}`,
			createFn: func(ctx context.Context, email, firstName, lastName, password, role string, active bool) (*models.User, error) {
				assert.Equal(t, "jane@example.com", email)
				assert.Equal(t, auth.RoleUser, role)
				assert.True(t, active)
				return &models.User{
					ID:         "u-new",
					Email:      email,
					FirstName:  firstName,
					LastName:   lastName,
					Role:       role,
					UserActive: active,
				}, nil
			},
			wantStatus: http.StatusCreated,
		},
		{
			name: "explicit viewer role and inactive flag",
			body: `{"email":"viewer@example.com","first_name":"Sam","last_name":"Lee","password":"password123","role":"VIEWER","user_active":false}`,
			createFn: func(ctx context.Context, email, firstName, lastName, password, role string, active bool) (*models.User, error) {
				assert.Equal(t, auth.RoleViewer, role)
				assert.False(t, active)
				return &models.User{ID: "u-v", Email: email, Role: role, UserActive: active}, nil
			},
			wantStatus: http.StatusCreated,
		},
		{
			name: "duplicate email maps PgError UniqueViolation to 409",
			body: `{"email":"dup@example.com","first_name":"Jane","last_name":"Doe","password":"password123"}`,
			createFn: func(context.Context, string, string, string, string, string, bool) (*models.User, error) {
				return nil, &pgconn.PgError{Code: pgerrcode.UniqueViolation}
			},
			wantStatus: http.StatusConflict,
			wantError:  "email already exists",
		},
		{
			name: "database check violation maps to 400",
			body: `{"email":"bad@example.com","first_name":"Jane","last_name":"Doe","password":"password123"}`,
			createFn: func(context.Context, string, string, string, string, string, bool) (*models.User, error) {
				return nil, &pgconn.PgError{Code: pgerrcode.CheckViolation}
			},
			wantStatus: http.StatusBadRequest,
			wantError:  "invalid input value",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := NewUserHandler(&fakeUserStore{createFn: tc.createFn})
			req := httptest.NewRequest(http.MethodPost, "/api/v1/users", bytes.NewBufferString(tc.body))
			rec := httptest.NewRecorder()

			h.Create(rec, req)

			assert.Equal(t, tc.wantStatus, rec.Code)
			if tc.wantError != "" {
				var errBody map[string]string
				require.NoError(t, json.NewDecoder(rec.Body).Decode(&errBody))
				assert.Equal(t, tc.wantError, errBody["error"])
			}
		})
	}
}

func TestUserHandler_GetAndDelete(t *testing.T) {
	t.Run("Get returns 200 when user exists", func(t *testing.T) {
		h := NewUserHandler(&fakeUserStore{
			getFn: func(ctx context.Context, id string) (*models.User, error) {
				assert.Equal(t, "u-42", id)
				return &models.User{ID: "u-42", Email: "u42@example.com", Role: auth.RoleUser}, nil
			},
		})
		req := withChiURLParam(httptest.NewRequest(http.MethodGet, "/api/v1/users/u-42", nil), "id", "u-42")
		rec := httptest.NewRecorder()

		h.Get(rec, req)

		assert.Equal(t, http.StatusOK, rec.Code)
	})

	t.Run("Get returns 404 when user not found", func(t *testing.T) {
		h := NewUserHandler(&fakeUserStore{
			getFn: func(context.Context, string) (*models.User, error) {
				return nil, models.ErrUserNotFound
			},
		})
		req := withChiURLParam(httptest.NewRequest(http.MethodGet, "/api/v1/users/missing", nil), "id", "missing")
		rec := httptest.NewRecorder()

		h.Get(rec, req)

		assert.Equal(t, http.StatusNotFound, rec.Code)
	})

	t.Run("Delete returns 204 when deleted", func(t *testing.T) {
		h := NewUserHandler(&fakeUserStore{
			deleteFn: func(ctx context.Context, id string) error {
				assert.Equal(t, "u-42", id)
				return nil
			},
		})
		req := withChiURLParam(httptest.NewRequest(http.MethodDelete, "/api/v1/users/u-42", nil), "id", "u-42")
		rec := httptest.NewRecorder()

		h.Delete(rec, req)

		assert.Equal(t, http.StatusNoContent, rec.Code)
	})

	t.Run("Delete returns 404 when user not found", func(t *testing.T) {
		h := NewUserHandler(&fakeUserStore{
			deleteFn: func(context.Context, string) error {
				return models.ErrUserNotFound
			},
		})
		req := withChiURLParam(httptest.NewRequest(http.MethodDelete, "/api/v1/users/missing", nil), "id", "missing")
		rec := httptest.NewRecorder()

		h.Delete(rec, req)

		assert.Equal(t, http.StatusNotFound, rec.Code)
	})
}
