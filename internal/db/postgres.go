package db

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"log"
	"sort"
	"strings"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Open connects to PostgreSQL using pgx/v5/stdlib with production pool limits and retry backoff.
func Open(ctx context.Context, databaseURL string) (*sql.DB, error) {
	dsn := strings.TrimSpace(databaseURL)
	if dsn == "" {
		return nil, fmt.Errorf("empty DATABASE_URL")
	}

	sqlDB, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, fmt.Errorf("open postgres pool: %w", err)
	}
	sqlDB.SetMaxOpenConns(20)
	sqlDB.SetMaxIdleConns(5)
	sqlDB.SetConnMaxLifetime(30 * time.Minute)
	sqlDB.SetConnMaxIdleTime(5 * time.Minute)

	const maxAttempts = 10
	delay := 500 * time.Millisecond
	var lastErr error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		err = sqlDB.PingContext(pingCtx)
		cancel()
		if err == nil {
			log.Printf("[DB] Conectado ao PostgreSQL na tentativa %d/%d (max_open=20 max_idle=5)", attempt, maxAttempts)
			return sqlDB, nil
		}
		lastErr = err
		if attempt == maxAttempts {
			break
		}
		log.Printf("[DB] Aguardando PostgreSQL (tentativa %d/%d)...", attempt, maxAttempts)
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			_ = sqlDB.Close()
			return nil, ctx.Err()
		case <-timer.C:
		}
		if delay < 2*time.Second {
			delay *= 2
			if delay > 2*time.Second {
				delay = 2 * time.Second
			}
		}
	}

	_ = sqlDB.Close()
	return nil, fmt.Errorf("ping postgres after %d attempts: %w", maxAttempts, lastErr)
}

type migrationFile struct {
	name string
	sql  string
}

func loadMigrations() ([]migrationFile, error) {
	entries, err := fs.ReadDir(migrationsFS, "migrations")
	if err != nil {
		return nil, fmt.Errorf("read embedded migrations: %w", err)
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)

	out := make([]migrationFile, 0, len(names))
	for _, name := range names {
		raw, err := fs.ReadFile(migrationsFS, "migrations/"+name)
		if err != nil {
			return nil, fmt.Errorf("read migration %s: %w", name, err)
		}
		sqlText := strings.TrimSpace(string(raw))
		if sqlText == "" {
			return nil, fmt.Errorf("migration %s is empty", name)
		}
		out = append(out, migrationFile{name: name, sql: sqlText})
	}
	return out, nil
}

// Migrate applies embedded SQL migrations idempotently inside transactions.
func Migrate(ctx context.Context, sqlDB *sql.DB) error {
	if sqlDB == nil {
		return fmt.Errorf("nil *sql.DB")
	}
	migrations, err := loadMigrations()
	if err != nil {
		return err
	}

	const ensureTableSQL = `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version TEXT PRIMARY KEY,
			applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);`
	if _, err := sqlDB.ExecContext(ctx, ensureTableSQL); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	var applied, skipped int
	for _, m := range migrations {
		var already bool
		err := sqlDB.QueryRowContext(
			ctx,
			`SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version = $1)`,
			m.name,
		).Scan(&already)
		if err != nil {
			return fmt.Errorf("check migration %s: %w", m.name, err)
		}
		if already {
			skipped++
			continue
		}

		tx, err := sqlDB.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("begin migration %s: %w", m.name, err)
		}
		if _, err := tx.ExecContext(ctx, m.sql); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("exec migration %s: %w", m.name, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations (version) VALUES ($1)`, m.name); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("record migration %s: %w", m.name, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %s: %w", m.name, err)
		}
		applied++
		log.Printf("[DB] Migration aplicada: %s", m.name)
	}
	log.Printf("[DB] Migrations verificadas: total=%d aplicadas=%d existentes=%d", len(migrations), applied, skipped)
	return nil
}
