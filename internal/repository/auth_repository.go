package repository

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// var (
// 	ErrInvalidRefreshToken = errors.New("invalid or expired refresh token")
// 	ErrTokenReuseDetected  = errors.New("refresh token reuse detected")
// 	ErrUserInactive        = errors.New("user account is inactive")
// )

// type AuthUser struct {
// 	ID         string
// 	Email      string
// 	Password   string
// 	UserActive bool
// }

// type AuthRepository struct {
// 	db *pgxpool.Pool
// }

// func NewAuthRepository(db *pgxpool.Pool) *AuthRepository {
// 	return &AuthRepository{db: db}
// }

// func (r *AuthRepository) GetUserByEmail(ctx context.Context, email string) (*AuthUser, error) {
// 	const q = `
// 		SELECT id, email, password, user_active
// 		FROM users
// 		WHERE email = $1
// 	`
// 	var u AuthUser
// 	err := r.db.QueryRow(ctx, q, email).Scan(&u.ID, &u.Email, &u.Password, &u.UserActive)
// 	if err != nil {
// 		return nil, err
// 	}
// 	return &u, nil
// }

// // StoreRefreshToken inserts the initial refresh token with a Go-generated session familyID.
// func (r *AuthRepository) StoreRefreshToken(ctx context.Context, userID, familyID, tokenHash string, expiresAt time.Time) error {
// 	const q = `
// 		INSERT INTO refresh_tokens (user_id, family_id, token_hash, expires_at)
// 		VALUES ($1, $2, $3, $4)
// 	`
// 	_, err := r.db.Exec(ctx, q, userID, familyID, tokenHash, expiresAt)
// 	return err
// }

// // RotateRefreshToken atomically rotates the token, checks user_active, and revokes the family on replay.
// func (r *AuthRepository) RotateRefreshToken(ctx context.Context, oldHash, newHash string, newExpiresAt time.Time) (*AuthUser, error) {
// 	tx, err := r.db.Begin(ctx)
// 	if err != nil {
// 		return nil, err
// 	}
// 	defer tx.Rollback(ctx)

// 	const selectQ = `
// 		SELECT u.id, u.email, u.user_active, rt.family_id, rt.revoked, rt.expires_at
// 		FROM refresh_tokens rt
// 		JOIN users u ON u.id = rt.user_id
// 		WHERE rt.token_hash = $1
// 		FOR UPDATE OF rt
// 	`
// 	var (
// 		u         AuthUser
// 		familyID  string
// 		revoked   bool
// 		expiresAt time.Time
// 	)

// 	err = tx.QueryRow(ctx, selectQ, oldHash).Scan(&u.ID, &u.Email, &u.UserActive, &familyID, &revoked, &expiresAt)
// 	if err != nil {
// 		if errors.Is(err, pgx.ErrNoRows) {
// 			return nil, ErrInvalidRefreshToken
// 		}
// 		return nil, err
// 	}

// 	// 1. Reuse detection: token was already rotated or revoked -> kill the entire session family.
// 	if revoked {
// 		if _, err := tx.Exec(ctx, `UPDATE refresh_tokens SET revoked = TRUE WHERE family_id = $1`, familyID); err != nil {
// 			return nil, err
// 		}
// 		if err := tx.Commit(ctx); err != nil {
// 			return nil, err
// 		}
// 		return nil, ErrTokenReuseDetected
// 	}

// 	// 2. Expiry check
// 	if time.Now().UTC().After(expiresAt) {
// 		return nil, ErrInvalidRefreshToken
// 	}

// 	// 3. Revoke old token
// 	if _, err := tx.Exec(ctx, `UPDATE refresh_tokens SET revoked = TRUE WHERE token_hash = $1`, oldHash); err != nil {
// 		return nil, err
// 	}

// 	// 4. Block inactive users cleanly
// 	if !u.UserActive {
// 		if err := tx.Commit(ctx); err != nil {
// 			return nil, err
// 		}
// 		return nil, ErrUserInactive
// 	}

// 	// 5. Issue replacement token in the same family
// 	const insertQ = `
// 		INSERT INTO refresh_tokens (user_id, family_id, token_hash, expires_at)
// 		VALUES ($1, $2, $3, $4)
// 	`
// 	if _, err := tx.Exec(ctx, insertQ, u.ID, familyID, newHash, newExpiresAt); err != nil {
// 		return nil, err
// 	}

// 	if err := tx.Commit(ctx); err != nil {
// 		return nil, err
// 	}
// 	return &u, nil
// }

// // RevokeRefreshToken revokes the entire session family on logout.
//
//	func (r *AuthRepository) RevokeRefreshToken(ctx context.Context, tokenHash string) error {
//		_, err := r.db.Exec(ctx, `
//			UPDATE refresh_tokens
//			SET revoked = TRUE
//			WHERE family_id = (SELECT family_id FROM refresh_tokens WHERE token_hash = $1)
//		`, tokenHash)
//		return err
//	}
const txTimeout = 3 * time.Second

var (
	ErrInvalidRefreshToken = errors.New("invalid or expired refresh token")
	ErrTokenReuseDetected  = errors.New("refresh token reuse detected")
	ErrUserInactive        = errors.New("user account is inactive")
)

type AuthUser struct {
	ID         string
	Email      string
	Password   string
	Role       string
	UserActive bool
}

type AuthRepository struct {
	db *pgxpool.Pool
}

func NewAuthRepository(db *pgxpool.Pool) *AuthRepository {
	return &AuthRepository{db: db}
}

func (r *AuthRepository) GetUserByEmail(ctx context.Context, email string) (*AuthUser, error) {
	const q = `
		SELECT id, email, password, role, user_active
		FROM users
		WHERE email = $1
	`
	var u AuthUser
	err := r.db.QueryRow(ctx, q, email).Scan(&u.ID, &u.Email, &u.Password, &u.Role, &u.UserActive)
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (r *AuthRepository) StoreRefreshToken(ctx context.Context, userID, familyID, tokenHash string, expiresAt time.Time) error {
	const q = `
		INSERT INTO refresh_tokens (user_id, family_id, token_hash, expires_at)
		VALUES ($1, $2, $3, $4)
	`
	_, err := r.db.Exec(ctx, q, userID, familyID, tokenHash, expiresAt)
	return err
}

func (r *AuthRepository) RotateRefreshToken(ctx context.Context, oldHash, newHash string, newExpiresAt time.Time) (*AuthUser, error) {
	ctx, cancel := context.WithTimeout(ctx, txTimeout)
	defer cancel()

	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	const selectQ = `
		SELECT u.id, u.email, u.role, u.user_active, rt.family_id, rt.revoked, rt.expires_at
		FROM refresh_tokens rt
		JOIN users u ON u.id = rt.user_id
		WHERE rt.token_hash = $1
		FOR UPDATE OF rt
	`
	var (
		u         AuthUser
		familyID  string
		revoked   bool
		expiresAt time.Time
	)

	err = tx.QueryRow(ctx, selectQ, oldHash).Scan(&u.ID, &u.Email, &u.Role, &u.UserActive, &familyID, &revoked, &expiresAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrInvalidRefreshToken
		}
		return nil, err
	}

	if revoked {
		if _, err := tx.Exec(ctx, `UPDATE refresh_tokens SET revoked = TRUE WHERE family_id = $1`, familyID); err != nil {
			return nil, err
		}
		if err := tx.Commit(ctx); err != nil {
			return nil, err
		}
		return nil, ErrTokenReuseDetected
	}

	if time.Now().UTC().After(expiresAt) {
		return nil, ErrInvalidRefreshToken
	}

	if _, err := tx.Exec(ctx, `UPDATE refresh_tokens SET revoked = TRUE WHERE token_hash = $1`, oldHash); err != nil {
		return nil, err
	}

	if !u.UserActive {
		if err := tx.Commit(ctx); err != nil {
			return nil, err
		}
		return nil, ErrUserInactive
	}

	const insertQ = `
		INSERT INTO refresh_tokens (user_id, family_id, token_hash, expires_at)
		VALUES ($1, $2, $3, $4)
	`
	if _, err := tx.Exec(ctx, insertQ, u.ID, familyID, newHash, newExpiresAt); err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &u, nil
}

func (r *AuthRepository) RevokeRefreshToken(ctx context.Context, tokenHash string) error {
	_, err := r.db.Exec(ctx, `
		UPDATE refresh_tokens
		SET revoked = TRUE
		WHERE family_id = (SELECT family_id FROM refresh_tokens WHERE token_hash = $1)
	`, tokenHash)
	return err
}

// DeleteExpiredOrRevokedTokens purges dead refresh_tokens rows to prevent unbounded table and index bloat.
//
// Why this is needed despite existing revocation/expiry checks:
//   - RotateRefreshToken marks old tokens `revoked = TRUE` and inserts a replacement row on every refresh,
//     while Logout and replay detection also set `revoked = TRUE` without deleting rows.
//   - Without periodic physical deletion, `refresh_tokens` accumulates millions of dead rows over time,
//     degrading PostgreSQL B-tree index write throughput and vacuum performance.
//   - Retaining recently revoked tokens for `revokedRetention` (e.g., 7 days) ensures replay-attack
//     detection (`ErrTokenReuseDetected`) still catches stolen tokens replayed shortly after rotation,
//     while expired tokens (`expires_at <= NOW()`) are safe to delete immediately.
func (r *AuthRepository) DeleteExpiredOrRevokedTokens(ctx context.Context, revokedRetention time.Duration) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, txTimeout)
	defer cancel()

	cutoff := time.Now().UTC().Add(-revokedRetention)
	const q = `
		DELETE FROM refresh_tokens
		WHERE expires_at <= NOW()
		   OR (revoked = TRUE AND created_at < $1)
	`
	cmd, err := r.db.Exec(ctx, q, cutoff)
	if err != nil {
		return 0, err
	}
	return cmd.RowsAffected(), nil
}

// Note:
// This auth_repository.go
// Stores family_id explicitly on login and preserves it across rotations while revoking the entire family if a revoked token is replayed.
// Later RBAC was also introduced through role field in AuthClaims
