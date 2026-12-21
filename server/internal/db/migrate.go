package db

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

func newMigrator(pool *pgxpool.Pool) (*goose.Provider, *sql.DB, error) {
	subFS, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		return nil, nil, fmt.Errorf("migrations subfs: %w", err)
	}
	sqlDB := stdlib.OpenDBFromPool(pool)
	provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, subFS)
	if err != nil {
		_ = sqlDB.Close()
		return nil, nil, fmt.Errorf("create goose provider: %w", err)
	}
	return provider, sqlDB, nil
}

// MigrateUp applies all pending embedded SQL migrations.
func MigrateUp(ctx context.Context, pool *pgxpool.Pool) error {
	provider, sqlDB, err := newMigrator(pool)
	if err != nil {
		return err
	}
	defer sqlDB.Close()

	if _, err := provider.Up(ctx); err != nil {
		return fmt.Errorf("apply migrations: %w", err)
	}
	return nil
}

// MigrateDownAll rolls back all applied embedded SQL migrations to version 0.
func MigrateDownAll(ctx context.Context, pool *pgxpool.Pool) error {
	provider, sqlDB, err := newMigrator(pool)
	if err != nil {
		return err
	}
	defer sqlDB.Close()

	if _, err := provider.DownTo(ctx, 0); err != nil {
		return fmt.Errorf("rollback migrations: %w", err)
	}
	return nil
}
