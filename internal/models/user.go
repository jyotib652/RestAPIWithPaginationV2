package models

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

// var (
// 	ErrUserNotFound  = errors.New("user not found")
// 	ErrInvalidCursor = errors.New("invalid cursor")
// )

// type User struct {
// 	ID           string    `json:"id"`
// 	Email        string    `json:"email"`
// 	FirstName    string    `json:"first_name"`
// 	LastName     string    `json:"last_name"`
// 	PasswordHash string    `json:"-"`
// 	UserActive   bool      `json:"user_active"`
// 	CreatedAt    time.Time `json:"created_at"`
// 	UpdatedAt    time.Time `json:"updated_at"`
// }

// type UserRepository struct {
// 	db *pgxpool.Pool
// }

// func NewUserRepository(db *pgxpool.Pool) *UserRepository {
// 	return &UserRepository{db: db}
// }

// func EncodeCursor(createdAt time.Time, id string) string {
// 	raw := fmt.Sprintf("%s|%s", createdAt.UTC().Format(time.RFC3339Nano), id)
// 	return base64.URLEncoding.EncodeToString([]byte(raw))
// }

// func DecodeCursor(cursor string) (time.Time, string, error) {
// 	decoded, err := base64.URLEncoding.DecodeString(cursor)
// 	if err != nil {
// 		return time.Time{}, "", ErrInvalidCursor
// 	}

// 	parts := strings.SplitN(string(decoded), "|", 2)
// 	if len(parts) != 2 || parts[1] == "" {
// 		return time.Time{}, "", ErrInvalidCursor
// 	}

// 	ts, err := time.Parse(time.RFC3339Nano, parts[0])
// 	if err != nil {
// 		return time.Time{}, "", ErrInvalidCursor
// 	}

// 	return ts, parts[1], nil
// }

// func (r *UserRepository) ListPaginated(ctx context.Context, cursor string, limit int) ([]User, string, error) {
// 	var (
// 		cursorTime *time.Time
// 		cursorID   *string
// 	)

// 	if cursor != "" {
// 		ts, id, err := DecodeCursor(cursor)
// 		if err != nil {
// 			return nil, "", err
// 		}
// 		cursorTime = &ts
// 		cursorID = &id
// 	}

// 	query := `
// 		SELECT id, email, first_name, last_name, user_active, created_at, updated_at
// 		FROM users
// 		WHERE ($1::timestamptz IS NULL OR (created_at, id) < ($1, $2))
// 		ORDER BY created_at DESC, id DESC
// 		LIMIT $3
// 	`

// 	rows, err := r.db.Query(ctx, query, cursorTime, cursorID, limit+1)
// 	if err != nil {
// 		return nil, "", err
// 	}
// 	defer rows.Close()

// 	users := make([]User, 0, limit)
// 	for rows.Next() {
// 		var u User
// 		if err := rows.Scan(
// 			&u.ID,
// 			&u.Email,
// 			&u.FirstName,
// 			&u.LastName,
// 			&u.UserActive,
// 			&u.CreatedAt,
// 			&u.UpdatedAt,
// 		); err != nil {
// 			return nil, "", err
// 		}
// 		users = append(users, u)
// 	}

// 	if err := rows.Err(); err != nil {
// 		return nil, "", err
// 	}

// 	var nextCursor string
// 	if len(users) > limit {
// 		users = users[:limit]
// 		last := users[len(users)-1]
// 		nextCursor = EncodeCursor(last.CreatedAt, last.ID)
// 	}

// 	return users, nextCursor, nil
// }

// #############################################################################################################

var (
	ErrUserNotFound  = errors.New("user not found")
	ErrInvalidCursor = errors.New("invalid cursor")
)

type User struct {
	ID           string    `json:"id"`
	Email        string    `json:"email"`
	FirstName    string    `json:"first_name"`
	LastName     string    `json:"last_name"`
	PasswordHash string    `json:"-"`
	Role         string    `json:"role"`
	UserActive   bool      `json:"user_active"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type UserRepository struct {
	db *pgxpool.Pool
}

func NewUserRepository(db *pgxpool.Pool) *UserRepository {
	return &UserRepository{db: db}
}

func EncodeCursor(createdAt time.Time, id string) string {
	raw := fmt.Sprintf("%s|%s", createdAt.UTC().Format(time.RFC3339Nano), id)
	return base64.URLEncoding.EncodeToString([]byte(raw))
}

func DecodeCursor(cursor string) (time.Time, string, error) {
	decoded, err := base64.URLEncoding.DecodeString(cursor)
	if err != nil {
		return time.Time{}, "", ErrInvalidCursor
	}

	parts := strings.SplitN(string(decoded), "|", 2)
	if len(parts) != 2 || parts[1] == "" {
		return time.Time{}, "", ErrInvalidCursor
	}

	ts, err := time.Parse(time.RFC3339Nano, parts[0])
	if err != nil {
		return time.Time{}, "", ErrInvalidCursor
	}

	return ts, parts[1], nil
}

const (
	defaultPageLimit = 20
	maxPageLimit     = 100
)

func (r *UserRepository) ListPaginated(ctx context.Context, cursor string, limit int) ([]User, string, error) {
	if limit <= 0 {
		limit = defaultPageLimit
	} else if limit > maxPageLimit {
		limit = maxPageLimit
	}

	var (
		rows pgx.Rows
		err  error
	)

	if cursor == "" {
		query := `
			SELECT id, email, first_name, last_name, role, user_active, created_at, updated_at
			FROM users
			ORDER BY created_at DESC, id DESC
			LIMIT $1
		`
		rows, err = r.db.Query(ctx, query, limit+1)
	} else {
		ts, id, decodeErr := DecodeCursor(cursor)
		if decodeErr != nil {
			return nil, "", decodeErr
		}

		query := `
			SELECT id, email, first_name, last_name, role, user_active, created_at, updated_at
			FROM users
			WHERE (created_at, id) < ($1, $2)
			ORDER BY created_at DESC, id DESC
			LIMIT $3
		`
		rows, err = r.db.Query(ctx, query, ts, id, limit+1)
	}

	if err != nil {
		return nil, "", err
	}
	defer rows.Close()

	users := make([]User, 0, limit)
	for rows.Next() {
		var u User
		if err := rows.Scan(
			&u.ID,
			&u.Email,
			&u.FirstName,
			&u.LastName,
			&u.Role,
			&u.UserActive,
			&u.CreatedAt,
			&u.UpdatedAt,
		); err != nil {
			return nil, "", err
		}
		users = append(users, u)
	}

	if err := rows.Err(); err != nil {
		return nil, "", err
	}

	var nextCursor string
	if len(users) > limit {
		users = users[:limit]
		last := users[len(users)-1]
		nextCursor = EncodeCursor(last.CreatedAt, last.ID)
	}

	return users, nextCursor, nil
}

func (r *UserRepository) Create(ctx context.Context, email, firstName, lastName, password, role string, active bool) (*User, error) {
	hashed, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}

	if role == "" {
		role = "user"
	}

	query := `
		INSERT INTO users (email, first_name, last_name, password, role, user_active)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, email, first_name, last_name, role, user_active, created_at, updated_at
	`

	var u User
	err = r.db.QueryRow(ctx, query, email, firstName, lastName, string(hashed), role, active).Scan(
		&u.ID, &u.Email, &u.FirstName, &u.LastName, &u.Role, &u.UserActive, &u.CreatedAt, &u.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}

	return &u, nil
}

func (r *UserRepository) GetByID(ctx context.Context, id string) (*User, error) {
	query := `
		SELECT id, email, first_name, last_name, role, user_active, created_at, updated_at
		FROM users
		WHERE id = $1
	`

	var u User
	err := r.db.QueryRow(ctx, query, id).Scan(
		&u.ID, &u.Email, &u.FirstName, &u.LastName, &u.Role, &u.UserActive, &u.CreatedAt, &u.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrUserNotFound
	}
	if err != nil {
		return nil, err
	}

	return &u, nil
}

func (r *UserRepository) Delete(ctx context.Context, id string) error {
	cmd, err := r.db.Exec(ctx, `DELETE FROM users WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if cmd.RowsAffected() == 0 {
		return ErrUserNotFound
	}
	return nil
}
