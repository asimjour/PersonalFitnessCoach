package db_test

import (
	"context"
	"errors"
	"testing"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/db"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/testkit"
)

func TestMigrationsUpAndDown(t *testing.T) {
	t.Parallel()

	pool := testkit.NewEmptyDB(t)
	ctx := context.Background()

	// Apply all migrations to an empty database.
	if err := db.MigrateUp(ctx, pool); err != nil {
		t.Fatalf("MigrateUp on empty database: %v", err)
	}

	// Verify clock_offset exists and has the default 0 offset row.
	offset, err := db.New(pool).GetClockOffset(ctx)
	if err != nil {
		t.Fatalf("GetClockOffset after MigrateUp: %v", err)
	}
	if offset != 0 {
		t.Fatalf("expected initial offset 0, got %d", offset)
	}

	// Roll back all migrations to version 0.
	if err := db.MigrateDownAll(ctx, pool); err != nil {
		t.Fatalf("MigrateDownAll: %v", err)
	}

	// Table should no longer exist after rollback.
	if _, err := db.New(pool).GetClockOffset(ctx); err == nil {
		t.Fatalf("expected error querying clock_offset after MigrateDownAll, got nil")
	}

	// Re-applying migrations must succeed cleanly.
	if err := db.MigrateUp(ctx, pool); err != nil {
		t.Fatalf("second MigrateUp after rollback: %v", err)
	}
}

func TestInTxCommitAndRollback(t *testing.T) {
	t.Parallel()

	pool := testkit.NewDB(t)
	ctx := context.Background()

	sentinel := errors.New("abort transaction")
	err := db.InTx(ctx, pool, func(q *db.Queries) error {
		if _, err := q.AdvanceClockOffset(ctx, 120); err != nil {
			return err
		}
		return sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("expected sentinel error, got %v", err)
	}

	// Rollback must have discarded the +120 offset.
	offset, err := db.New(pool).GetClockOffset(ctx)
	if err != nil {
		t.Fatalf("GetClockOffset after rollback: %v", err)
	}
	if offset != 0 {
		t.Fatalf("expected offset 0 after rollback, got %d", offset)
	}

	// Commit must persist the +300 offset.
	if err := db.InTx(ctx, pool, func(q *db.Queries) error {
		_, err := q.AdvanceClockOffset(ctx, 300)
		return err
	}); err != nil {
		t.Fatalf("InTx commit: %v", err)
	}

	offset, err = db.New(pool).GetClockOffset(ctx)
	if err != nil {
		t.Fatalf("GetClockOffset after commit: %v", err)
	}
	if offset != 300 {
		t.Fatalf("expected offset 300 after commit, got %d", offset)
	}
}
