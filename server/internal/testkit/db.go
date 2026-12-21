package testkit

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/db"
)

const defaultTestDatabaseURL = "postgres://spotter:spotter@localhost:5432/postgres?sslmode=disable"

// NewDB creates a uniquely named Postgres database, applies all migrations, and drops it on cleanup.
func NewDB(t testing.TB) *pgxpool.Pool {
	t.Helper()

	pool := NewEmptyDB(t)
	if err := db.MigrateUp(context.Background(), pool); err != nil {
		t.Fatalf("migrate test database: %v", err)
	}
	return pool
}

// NewEmptyDB creates a uniquely named Postgres database with no migrations applied and drops it on cleanup.
func NewEmptyDB(t testing.TB) *pgxpool.Pool {
	t.Helper()

	baseURL := strings.TrimSpace(os.Getenv("TEST_DATABASE_URL"))
	if baseURL == "" {
		baseURL = defaultTestDatabaseURL
	}

	parsed, err := url.Parse(baseURL)
	if err != nil {
		t.Fatalf("parse TEST_DATABASE_URL: %v", err)
	}

	dbName := randomDBName(t)
	ctx := context.Background()

	adminConn, err := pgx.Connect(ctx, baseURL)
	if err != nil {
		t.Fatalf("connect to postgres admin db (%s): %v", redactedURL(parsed), err)
	}
	if _, err := adminConn.Exec(ctx, fmt.Sprintf("CREATE DATABASE %s", pgx.Identifier{dbName}.Sanitize())); err != nil {
		_ = adminConn.Close(ctx)
		t.Fatalf("create test database %s: %v", dbName, err)
	}
	if err := adminConn.Close(ctx); err != nil {
		t.Fatalf("close admin connection: %v", err)
	}

	testURL := *parsed
	testURL.Path = "/" + dbName

	pool, err := db.Open(ctx, testURL.String())
	if err != nil {
		dropDatabase(baseURL, dbName)
		t.Fatalf("open test database %s: %v", dbName, err)
	}

	t.Cleanup(func() {
		pool.Close()
		dropDatabase(baseURL, dbName)
	})

	return pool
}

func randomDBName(t testing.TB) string {
	t.Helper()
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {
		t.Fatalf("generate random db name: %v", err)
	}
	return "spotter_test_" + hex.EncodeToString(buf[:])
}

func dropDatabase(adminURL, dbName string) {
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		return
	}
	defer func() { _ = conn.Close(ctx) }()
	_, _ = conn.Exec(ctx, fmt.Sprintf("DROP DATABASE IF EXISTS %s WITH (FORCE)", pgx.Identifier{dbName}.Sanitize()))
}

func redactedURL(u *url.URL) string {
	cp := *u
	if cp.User != nil {
		cp.User = url.User(cp.User.Username())
	}
	return cp.String()
}
