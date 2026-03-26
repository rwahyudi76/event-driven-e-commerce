package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"gitlab.com/w11ga/event-driven-ecommerce/user/internal/models"
)

// ErrUserNotFound is returned when a user lookup yields no rows.
var ErrUserNotFound = errors.New("user not found")

// ErrEmailTaken is returned when a duplicate email is detected on insert.
var ErrEmailTaken = errors.New("email already registered")

// UserRepo handles all persistence operations for the users table.
type UserRepo struct {
	db *pgxpool.Pool
}

// NewUserRepo returns a ready UserRepo backed by the given pool.
func NewUserRepo(db *pgxpool.Pool) *UserRepo {
	return &UserRepo{db: db}
}

// Create inserts a new user row and returns the populated User (with DB-generated fields).
// Returns ErrEmailTaken if the email already exists.
func (r *UserRepo) Create(ctx context.Context, email, passwordHash, name string, role models.Role) (*models.User, error) {
	const q = `
		INSERT INTO users (email, password_hash, name, role)
		VALUES ($1, $2, $3, $4)
		RETURNING id, email, password_hash, name, role, is_active, created_at, updated_at`

	u := &models.User{}
	err := r.db.QueryRow(ctx, q, email, passwordHash, name, string(role)).
		Scan(&u.ID, &u.Email, &u.PasswordHash, &u.Name, &u.Role, &u.IsActive, &u.CreatedAt, &u.UpdatedAt)
	if err != nil {
		// pgx wraps the Postgres unique-violation code inside the error message.
		if isUniqueViolation(err) {
			return nil, ErrEmailTaken
		}
		return nil, fmt.Errorf("UserRepo.Create: %w", err)
	}
	return u, nil
}

// FindByEmail fetches a user by their unique email address.
// Returns ErrUserNotFound when no row matches.
func (r *UserRepo) FindByEmail(ctx context.Context, email string) (*models.User, error) {
	const q = `
		SELECT id, email, password_hash, name, role, is_active, created_at, updated_at
		FROM users WHERE email = $1 AND is_active = TRUE`

	u := &models.User{}
	err := r.db.QueryRow(ctx, q, email).
		Scan(&u.ID, &u.Email, &u.PasswordHash, &u.Name, &u.Role, &u.IsActive, &u.CreatedAt, &u.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrUserNotFound
		}
		return nil, fmt.Errorf("UserRepo.FindByEmail: %w", err)
	}
	return u, nil
}

// FindByID fetches a user by their UUID primary key.
// Returns ErrUserNotFound when no row matches.
func (r *UserRepo) FindByID(ctx context.Context, id string) (*models.User, error) {
	const q = `
		SELECT id, email, password_hash, name, role, is_active, created_at, updated_at
		FROM users WHERE id = $1 AND is_active = TRUE`

	u := &models.User{}
	err := r.db.QueryRow(ctx, q, id).
		Scan(&u.ID, &u.Email, &u.PasswordHash, &u.Name, &u.Role, &u.IsActive, &u.CreatedAt, &u.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrUserNotFound
		}
		return nil, fmt.Errorf("UserRepo.FindByID: %w", err)
	}
	return u, nil
}

// Update modifies the name and/or email of an existing user row.
// The updated_at trigger on the DB side will refresh the timestamp automatically.
func (r *UserRepo) Update(ctx context.Context, id, name, email string) (*models.User, error) {
	const q = `
		UPDATE users SET name = $2, email = $3
		WHERE id = $1 AND is_active = TRUE
		RETURNING id, email, password_hash, name, role, is_active, created_at, updated_at`

	u := &models.User{}
	err := r.db.QueryRow(ctx, q, id, name, email).
		Scan(&u.ID, &u.Email, &u.PasswordHash, &u.Name, &u.Role, &u.IsActive, &u.CreatedAt, &u.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrUserNotFound
		}
		if isUniqueViolation(err) {
			return nil, ErrEmailTaken
		}
		return nil, fmt.Errorf("UserRepo.Update: %w", err)
	}
	return u, nil
}

// StoreRefreshToken persists a hashed refresh token tied to a user with a TTL.
func (r *UserRepo) StoreRefreshToken(ctx context.Context, userID, tokenHash string, expiresAt time.Time) error {
	const q = `
		INSERT INTO refresh_tokens (user_id, token_hash, expires_at)
		VALUES ($1, $2, $3)`

	_, err := r.db.Exec(ctx, q, userID, tokenHash, expiresAt)
	if err != nil {
		return fmt.Errorf("UserRepo.StoreRefreshToken: %w", err)
	}
	return nil
}

// FindRefreshToken returns the user_id for a valid (non-revoked, non-expired) token hash.
func (r *UserRepo) FindRefreshToken(ctx context.Context, tokenHash string) (string, error) {
	const q = `
		SELECT user_id FROM refresh_tokens
		WHERE token_hash = $1
		  AND revoked_at IS NULL
		  AND expires_at > NOW()`

	var userID string
	err := r.db.QueryRow(ctx, q, tokenHash).Scan(&userID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrUserNotFound
		}
		return "", fmt.Errorf("UserRepo.FindRefreshToken: %w", err)
	}
	return userID, nil
}

// RevokeRefreshToken marks a token as revoked by setting revoked_at = NOW().
func (r *UserRepo) RevokeRefreshToken(ctx context.Context, tokenHash string) error {
	const q = `UPDATE refresh_tokens SET revoked_at = NOW() WHERE token_hash = $1`
	_, err := r.db.Exec(ctx, q, tokenHash)
	if err != nil {
		return fmt.Errorf("UserRepo.RevokeRefreshToken: %w", err)
	}
	return nil
}

// RevokeAllUserTokens revokes every active refresh token for a user (used on logout-all).
func (r *UserRepo) RevokeAllUserTokens(ctx context.Context, userID string) error {
	const q = `UPDATE refresh_tokens SET revoked_at = NOW() WHERE user_id = $1 AND revoked_at IS NULL`
	_, err := r.db.Exec(ctx, q, userID)
	if err != nil {
		return fmt.Errorf("UserRepo.RevokeAllUserTokens: %w", err)
	}
	return nil
}

// isUniqueViolation checks if the error is a Postgres unique-constraint violation (23505).
func isUniqueViolation(err error) bool {
	return err != nil && (containsCode(err.Error(), "23505") || containsCode(err.Error(), "unique"))
}

func containsCode(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(s) > 0 && containsStr(s, sub))
}

func containsStr(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}
