package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/ai"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/auth"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/clock"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/config"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/db"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/httpapi"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/notify"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/storage"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		logger.Error("server exited with error", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	cfg, err := config.LoadFromEnv()
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	if err := db.MigrateUp(ctx, pool); err != nil {
		return err
	}

	var clk clock.Clock = clock.Real{}
	var ctrlClock *clock.Controllable
	if cfg.ControllableClock {
		ctrlClock = clock.NewControllable(clock.Real{}, pool, logger)
		clk = ctrlClock
	}

	var verifier auth.Verifier
	if cfg.DevAuth {
		verifier = auth.DevVerifier{}
	} else {
		verifier, err = auth.NewFirebaseVerifier(ctx, cfg.FirebaseProjectID)
		if err != nil {
			return err
		}
	}
	authenticator := auth.NewAuthenticator(pool, clk, verifier, cfg.AdminEmails)

	var notifier notify.Notifier = &notify.Log{Logger: logger}
	var store storage.Store
	var localStore *storage.Local
	if cfg.Env == config.EnvDev || cfg.Env == config.EnvProd {
		notifier, err = notify.NewFCM(ctx, cfg.FirebaseProjectID)
		if err != nil {
			return err
		}
		gcsStore, err := storage.NewGCS(ctx, cfg.VideoBucket)
		if err != nil {
			return err
		}
		defer gcsStore.Close()
		store = gcsStore
	} else {
		localStore, err = storage.NewLocal("", cfg.PublicURL, clk)
		if err != nil {
			return err
		}
		store = localStore
	}

	var proposer ai.Proposer = ai.NewFakeProposer()
	if cfg.GeminiEnabled {
		proposer, err = ai.NewVertexProposer(ctx, cfg.GeminiProject, cfg.GeminiLocation, cfg.GeminiModel)
		if err != nil {
			return err
		}
		logger.Info("ai session proposals enabled via vertex ai",
			"model", cfg.GeminiModel,
			"location", cfg.GeminiLocation,
		)
	} else {
		logger.Info("ai session proposals using deterministic fake proposer (GEMINI_ENABLED=0)")
	}

	router := httpapi.NewRouter(httpapi.Dependencies{
		Pool:                        pool,
		Clock:                       clk,
		ControllableClock:           ctrlClock,
		Authenticator:               authenticator,
		Notifier:                    notifier,
		Store:                       store,
		LocalStorage:                localStore,
		Logger:                      logger,
		Version:                     cfg.Version,
		PublicURL:                   cfg.PublicURL,
		TickSecret:                  cfg.TickSecret,
		Proposer:                    proposer,
		AIMaxOpenProposals:          cfg.AIMaxOpenProposals,
		AIMaxDailyProposalsPerCoach: cfg.AIMaxDailyProposalsPerCoach,
	})

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("starting spotter api server",
			"port", cfg.Port,
			"env", cfg.Env,
			"version", cfg.Version,
		)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		logger.Info("shutting down server")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			return err
		}
		return <-errCh
	}
}
