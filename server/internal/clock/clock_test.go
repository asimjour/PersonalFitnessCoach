package clock_test

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/clock"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/testkit"
)

func TestFakeClock(t *testing.T) {
	t.Parallel()

	start := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	fake := clock.NewFake(start)

	if got := fake.Now(); !got.Equal(start) {
		t.Fatalf("expected %v, got %v", start, got)
	}

	fake.Advance(24 * time.Hour)
	want := start.Add(24 * time.Hour)
	if got := fake.Now(); !got.Equal(want) {
		t.Fatalf("expected %v, got %v", want, got)
	}

	next := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	fake.Set(next)
	if got := fake.Now(); !got.Equal(next) {
		t.Fatalf("expected %v, got %v", next, got)
	}

	// Verify concurrent reads and advances are race-free.
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			fake.Advance(time.Second)
		}()
		go func() {
			defer wg.Done()
			_ = fake.Now()
		}()
	}
	wg.Wait()
}

func TestRealClockIsUTC(t *testing.T) {
	t.Parallel()

	got := (clock.Real{}).Now()
	if got.Location() != time.UTC {
		t.Fatalf("expected UTC location, got %v", got.Location())
	}
}

func TestControllableClock(t *testing.T) {
	t.Parallel()

	pool := testkit.NewDB(t)
	base := clock.NewFake(time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC))
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	ctrl := clock.NewControllable(base, pool, logger)

	if got := ctrl.Now(); !got.Equal(base.Now()) {
		t.Fatalf("initial controllable clock: expected %v, got %v", base.Now(), got)
	}

	advanced, err := ctrl.AdvanceSeconds(context.Background(), 86400)
	if err != nil {
		t.Fatalf("AdvanceSeconds: %v", err)
	}
	want := base.Now().Add(24 * time.Hour)
	if !advanced.Equal(want) {
		t.Fatalf("AdvanceSeconds returned %v, want %v", advanced, want)
	}
	if got := ctrl.Now(); !got.Equal(want) {
		t.Fatalf("ctrl.Now() returned %v, want %v", got, want)
	}
}
