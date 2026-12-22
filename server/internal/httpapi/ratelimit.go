package httpapi

import (
	"net/http"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/auth"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/clock"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/db"
)

const (
	// DefaultRateLimitRPS is the per-actor token-bucket refill rate (docs/spec/08-milestones.md S7).
	DefaultRateLimitRPS = 20.0
	// DefaultRateLimitBurst is the per-actor token-bucket burst size (docs/spec/08-milestones.md S7).
	DefaultRateLimitBurst = 40
)

type actorBucket struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

type actorRateLimiter struct {
	mu      sync.Mutex
	rps     rate.Limit
	burst   int
	clock   clock.Clock
	buckets map[string]*actorBucket
}

func newActorRateLimiter(rps float64, burst int, clk clock.Clock) *actorRateLimiter {
	if rps <= 0 {
		rps = DefaultRateLimitRPS
	}
	if burst <= 0 {
		burst = DefaultRateLimitBurst
	}
	if clk == nil {
		clk = clock.Real{}
	}
	return &actorRateLimiter{
		rps:     rate.Limit(rps),
		burst:   burst,
		clock:   clk,
		buckets: make(map[string]*actorBucket),
	}
}

func (rl *actorRateLimiter) allow(actorID string) bool {
	now := rl.clock.Now().UTC()
	rl.mu.Lock()
	defer rl.mu.Unlock()

	// Periodically evict stale entries to keep memory bounded.
	if len(rl.buckets) > 10000 {
		cutoff := now.Add(-15 * time.Minute)
		for k, b := range rl.buckets {
			if b.lastSeen.Before(cutoff) {
				delete(rl.buckets, k)
			}
		}
	}

	b, ok := rl.buckets[actorID]
	if !ok {
		b = &actorBucket{
			limiter: rate.NewLimiter(rl.rps, rl.burst),
		}
		rl.buckets[actorID] = b
	}
	b.lastSeen = now
	return b.limiter.AllowN(now, 1)
}

func (rl *actorRateLimiter) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		caller, ok := auth.ActorFromContext(r.Context())
		if !ok {
			next.ServeHTTP(w, r)
			return
		}
		if !rl.allow(db.UUIDString(caller.ID)) {
			w.Header().Set("Retry-After", "1")
			WriteError(w, http.StatusTooManyRequests, CodeRateLimited, "rate limit exceeded")
			return
		}
		next.ServeHTTP(w, r)
	})
}
