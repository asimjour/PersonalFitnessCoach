package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/clock"
)

// DBPinger checks database reachability (satisfied by *pgxpool.Pool).
type DBPinger interface {
	Ping(ctx context.Context) error
}

// Dependencies holds injected dependencies for the HTTP API server.
type Dependencies struct {
	Pool    *pgxpool.Pool
	Pinger  DBPinger
	Clock   clock.Clock
	Logger  *slog.Logger
	Version string
}

// NewRouter constructs the Chi HTTP router with middleware and S0 routes.
func NewRouter(deps Dependencies) http.Handler {
	logger := deps.Logger
	if logger == nil {
		logger = slog.Default()
	}
	clk := deps.Clock
	if clk == nil {
		clk = clock.Real{}
	}
	pinger := deps.Pinger
	if pinger == nil && deps.Pool != nil {
		pinger = deps.Pool
	}
	version := deps.Version
	if version == "" {
		version = "dev"
	}

	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(requestIDHeader)
	r.Use(requestLogger(logger, clk))
	r.Use(recoverJSON(logger))
	r.Use(middleware.Timeout(30 * time.Second))
	r.Use(maxBodyLimit(MaxBodyBytes))

	r.NotFound(func(w http.ResponseWriter, _ *http.Request) {
		WriteError(w, http.StatusNotFound, CodeNotFound, "route not found")
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, _ *http.Request) {
		WriteError(w, http.StatusMethodNotAllowed, CodeBadRequest, "method not allowed")
	})

	h := &handlers{
		pinger:  pinger,
		clock:   clk,
		logger:  logger,
		version: version,
	}

	r.Get("/healthz", h.healthz)
	// Cloud Run's Google Front End reserves /healthz on *.run.app; /health serves the same check.
	r.Get("/health", h.healthz)
	r.Route("/v1", func(r chi.Router) {
		// Auth middleware is attached in Milestone S1 (docs/spec/08-milestones.md).
		r.Get("/time", h.getTime)
	})

	return r
}

type handlers struct {
	pinger  DBPinger
	clock   clock.Clock
	logger  *slog.Logger
	version string
}

type healthResponse struct {
	Status  string `json:"status"`
	Version string `json:"version"`
}

func (h *handlers) healthz(w http.ResponseWriter, r *http.Request) {
	if h.pinger == nil {
		WriteError(w, http.StatusServiceUnavailable, CodeInternal, "database unreachable")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()

	if err := h.pinger.Ping(ctx); err != nil {
		h.logger.Error("healthz database ping failed", "error", err)
		WriteError(w, http.StatusServiceUnavailable, CodeInternal, "database unreachable")
		return
	}
	WriteJSON(w, http.StatusOK, healthResponse{
		Status:  "ok",
		Version: h.version,
	})
}

type timeResponse struct {
	Now string `json:"now"`
}

func (h *handlers) getTime(w http.ResponseWriter, _ *http.Request) {
	WriteJSON(w, http.StatusOK, timeResponse{
		Now: h.clock.Now().UTC().Format(time.RFC3339),
	})
}
