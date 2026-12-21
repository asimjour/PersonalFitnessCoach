package clock

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/db"
)

// Clock supplies the current UTC time. Domain code must never call time.Now directly.
type Clock interface {
	Now() time.Time
}

// Real returns the system wall clock in UTC.
type Real struct{}

// Now returns time.Now().UTC().
func (Real) Now() time.Time {
	return time.Now().UTC()
}

// Fake is a thread-safe controllable clock for deterministic unit and API tests.
type Fake struct {
	mu  sync.RWMutex
	now time.Time
}

// NewFake creates a Fake clock initialized to t (converted to UTC).
func NewFake(t time.Time) *Fake {
	return &Fake{now: t.UTC()}
}

// Now returns the fake clock's current UTC timestamp.
func (f *Fake) Now() time.Time {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.now
}

// Set sets the fake clock to t in UTC.
func (f *Fake) Set(t time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = t.UTC()
}

// Advance moves the fake clock forward (or backward) by d.
func (f *Fake) Advance(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = f.now.Add(d)
}

// Controllable adds a database-backed offset (in clock_offset) to a base Clock.
// Used only in local and dev environments (docs/spec/02-architecture.md §2.4).
type Controllable struct {
	base   Clock
	pool   *pgxpool.Pool
	logger *slog.Logger
}

// NewControllable constructs a database-backed controllable clock.
func NewControllable(base Clock, pool *pgxpool.Pool, logger *slog.Logger) *Controllable {
	if base == nil {
		base = Real{}
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Controllable{
		base:   base,
		pool:   pool,
		logger: logger,
	}
}

// Now returns the base clock time plus the offset stored in clock_offset.
func (c *Controllable) Now() time.Time {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	offsetSeconds, err := db.New(c.pool).GetClockOffset(ctx)
	if err != nil {
		c.logger.Error("read clock offset", "error", err)
		return c.base.Now().UTC()
	}
	return c.base.Now().UTC().Add(time.Duration(offsetSeconds) * time.Second)
}

// AdvanceSeconds increments the stored clock offset by deltaSeconds and returns the new clock time.
func (c *Controllable) AdvanceSeconds(ctx context.Context, deltaSeconds int64) (time.Time, error) {
	offsetSeconds, err := db.New(c.pool).AdvanceClockOffset(ctx, deltaSeconds)
	if err != nil {
		return time.Time{}, fmt.Errorf("advance clock offset: %w", err)
	}
	return c.base.Now().UTC().Add(time.Duration(offsetSeconds) * time.Second), nil
}
