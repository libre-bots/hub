package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"

	"github.com/libre-bots/hub/migrations"
)

// DatabaseURL reads the connection string from DATABASE_URL or from the file named by DATABASE_URL_FILE.
func DatabaseURL(getenv func(string) string, readFile func(string) ([]byte, error)) (string, error) {
	url, urlFile := getenv("DATABASE_URL"), getenv("DATABASE_URL_FILE")
	switch {
	case url != "" && urlFile != "":
		return "", fmt.Errorf("DATABASE_URL: set either DATABASE_URL or DATABASE_URL_FILE, not both")
	case url == "" && urlFile == "":
		return "", fmt.Errorf("DATABASE_URL: set either DATABASE_URL or DATABASE_URL_FILE")
	case urlFile != "":
		content, err := readFile(urlFile)
		if err != nil {
			return "", fmt.Errorf("DATABASE_URL_FILE: %w", err)
		}
		url = strings.TrimSpace(string(content))
		if url == "" {
			return "", fmt.Errorf("DATABASE_URL_FILE: file is empty")
		}
	}
	return url, nil
}

// OpenRetrying opens the database, trying again every second until deadline has passed; each try may take attempt.
func OpenRetrying(ctx context.Context, url string, attempt, deadline time.Duration) (*pgxpool.Pool, error) {
	end := time.Now().Add(deadline)
	for {
		attemptCtx, cancel := context.WithTimeout(ctx, attempt)
		pool, err := Open(attemptCtx, url)
		cancel()
		if err == nil {
			return pool, nil
		}
		if time.Now().After(end) {
			return nil, fmt.Errorf("open database: %w", err)
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("open database: %w", err)
		case <-time.After(time.Second):
		}
	}
}

// Open connects to Postgres and pings before it returns.
func Open(ctx context.Context, url string) (*pgxpool.Pool, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, fmt.Errorf("open pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}
	return pool, nil
}

// Migrate applies all pending migrations. It refuses a database that a newer hub has migrated.
func Migrate(ctx context.Context, pool *pgxpool.Pool) error {
	db := stdlib.OpenDBFromPool(pool)
	defer db.Close()
	// The hub and the inbound program both migrate when they start, possibly at the same moment.
	locker, err := lock.NewPostgresSessionLocker(lock.WithLockTimeout(1, 300))
	if err != nil {
		return fmt.Errorf("create migration lock: %w", err)
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, db, migrations.FS, goose.WithSessionLocker(locker))
	if err != nil {
		return fmt.Errorf("create migration provider: %w", err)
	}
	applied, err := provider.GetDBVersion(ctx)
	if err != nil {
		return fmt.Errorf("read the applied migrations: %w", err)
	}
	sources := provider.ListSources()
	// An older hub would run its clean-up without knowing the newer tables and leave their rows behind.
	if known := sources[len(sources)-1].Version; applied > known {
		return fmt.Errorf("the database is at migration %d and this hub only knows %d: a newer hub migrated it, run that version", applied, known)
	}
	if _, err := provider.Up(ctx); err != nil {
		return fmt.Errorf("apply migrations: %w", err)
	}
	return nil
}
