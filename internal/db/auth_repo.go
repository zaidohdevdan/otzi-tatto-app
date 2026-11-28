package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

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

func (r *AuthRepository) CreatePasswordReset(ctx context.Context, userID, tokenHash string, expiresAt time.Time) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin create password reset tx: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM password_reset_tokens WHERE user_id = $1 AND used_at IS NULL;`, userID); err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("clear previous password reset tokens: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM password_reset_tokens WHERE expires_at < NOW() - INTERVAL '24 hours';`); err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("prune expired password reset tokens: %w", err)
	}
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO password_reset_tokens (user_id, token_hash, expires_at) VALUES ($1, $2, $3);`,
		userID,
		tokenHash,
		expiresAt.UTC(),
	); err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("insert password reset token: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit password reset token: %w", err)
	}
	return nil
}

func (r *AuthRepository) ConsumePasswordReset(ctx context.Context, tokenHash, newPasswordHash string, now time.Time) (string, bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return "", false, fmt.Errorf("begin consume password reset tx: %w", err)
	}
	nowUTC := now.UTC()
	var (
		tokenID int64
		userID  string
	)
	err = tx.QueryRowContext(
		ctx,
		`SELECT id, user_id FROM password_reset_tokens
		 WHERE token_hash = $1 AND used_at IS NULL AND expires_at > $2
		 FOR UPDATE;`,
		tokenHash,
		nowUTC,
	).Scan(&tokenID, &userID)
	if err != nil {
		_ = tx.Rollback()
		if errors.Is(err, sql.ErrNoRows) {
			return "", false, nil
		}
		return "", false, fmt.Errorf("query password reset token: %w", err)
	}

	res, err := tx.ExecContext(
		ctx,
		`UPDATE users SET password_hash = $1, token_version = token_version + 1 WHERE id = $2;`,
		newPasswordHash,
		userID,
	)
	if err != nil {
		_ = tx.Rollback()
		return "", false, fmt.Errorf("update user password: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		_ = tx.Rollback()
		return "", false, fmt.Errorf("update user password rows: %w", err)
	}
	if affected == 0 {
		_ = tx.Rollback()
		return "", false, nil
	}

	if _, err := tx.ExecContext(
		ctx,
		`UPDATE password_reset_tokens SET used_at = $1 WHERE user_id = $2 AND used_at IS NULL;`,
		nowUTC,
		userID,
	); err != nil {
		_ = tx.Rollback()
		return "", false, fmt.Errorf("mark password reset token used: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return "", false, fmt.Errorf("commit password reset consume: %w", err)
	}
	return userID, true, nil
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
