package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
	"otzi-tattoo-api/internal/auth"
)

// AuthRepository persists user accounts in PostgreSQL.
type AuthRepository struct {
	db *sql.DB
}

// NewAuthRepository creates a PostgreSQL-backed auth.UserRepository.
func NewAuthRepository(sqlDB *sql.DB) *AuthRepository {
	return &AuthRepository{db: sqlDB}
}

func (r *AuthRepository) Create(ctx context.Context, user auth.StoredUser) error {
	const q = `
		INSERT INTO users (id, name, email, password_hash, created_at)
		VALUES ($1, $2, $3, $4, $5);`
	_, err := r.db.ExecContext(ctx, q, user.ID, user.Name, user.Email, user.PasswordHash, user.CreatedAt)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return auth.ErrEmailTaken
		}
		return fmt.Errorf("insert user: %w", err)
	}
	return nil
}

func (r *AuthRepository) FindByEmail(ctx context.Context, email string) (auth.StoredUser, bool, error) {
	const q = `
		SELECT id, name, email, password_hash, created_at
		FROM users
		WHERE email = $1
		LIMIT 1;`
	return r.scanOne(ctx, q, email)
}

func (r *AuthRepository) FindByID(ctx context.Context, id string) (auth.StoredUser, bool, error) {
	const q = `
		SELECT id, name, email, password_hash, created_at
		FROM users
		WHERE id = $1
		LIMIT 1;`
	return r.scanOne(ctx, q, id)
}

func (r *AuthRepository) scanOne(ctx context.Context, query, arg string) (auth.StoredUser, bool, error) {
	var u auth.StoredUser
	err := r.db.QueryRowContext(ctx, query, arg).Scan(
		&u.ID,
		&u.Name,
		&u.Email,
		&u.PasswordHash,
		&u.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return auth.StoredUser{}, false, nil
		}
		return auth.StoredUser{}, false, fmt.Errorf("query user: %w", err)
	}
	return u, true, nil
}
