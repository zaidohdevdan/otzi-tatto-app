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
	ver := user.TokenVersion
	if ver <= 0 {
		ver = 1
	}
	const q = `
		INSERT INTO users (id, name, email, password_hash, token_version, created_at)
		VALUES ($1, $2, $3, $4, $5, $6);`
	_, err := r.db.ExecContext(ctx, q, user.ID, user.Name, user.Email, user.PasswordHash, ver, user.CreatedAt)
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
		SELECT id, name, email, password_hash, token_version, created_at
		FROM users
		WHERE email = $1
		LIMIT 1;`
	return r.scanOne(ctx, q, email)
}

func (r *AuthRepository) FindByID(ctx context.Context, id string) (auth.StoredUser, bool, error) {
	const q = `
		SELECT id, name, email, password_hash, token_version, created_at
		FROM users
		WHERE id = $1
		LIMIT 1;`
	return r.scanOne(ctx, q, id)
}

func (r *AuthRepository) BumpTokenVersion(ctx context.Context, userID string) error {
	res, err := r.db.ExecContext(ctx, `UPDATE users SET token_version = token_version + 1 WHERE id = $1;`, userID)
	if err != nil {
		return fmt.Errorf("bump token version: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("bump token version rows: %w", err)
	}
	if affected == 0 {
		return auth.ErrUserNotFound
	}
	return nil
}

func (r *AuthRepository) Delete(ctx context.Context, userID string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin delete user tx: %w", err)
	}
	subjectKey := "user:" + userID
	for _, stmt := range []struct {
		query string
		arg   string
	}{
		{`DELETE FROM daily_ai_usage WHERE subject_key = $1;`, subjectKey},
		{`DELETE FROM subscriptions WHERE subject_key = $1;`, subjectKey},
		{`DELETE FROM billing_events WHERE subject_key = $1;`, subjectKey},
	} {
		if _, err := tx.ExecContext(ctx, stmt.query, stmt.arg); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("delete user data: %w", err)
		}
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM users WHERE id = $1;`, userID)
	if err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("delete user row: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("delete user rows affected: %w", err)
	}
	if affected == 0 {
		_ = tx.Rollback()
		return auth.ErrUserNotFound
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit delete user: %w", err)
	}
	return nil
}

func (r *AuthRepository) scanOne(ctx context.Context, query, arg string) (auth.StoredUser, bool, error) {
	var u auth.StoredUser
	err := r.db.QueryRowContext(ctx, query, arg).Scan(
		&u.ID,
		&u.Name,
		&u.Email,
		&u.PasswordHash,
		&u.TokenVersion,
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
