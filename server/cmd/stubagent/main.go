// Command stubagent runs the deterministic, rule-based test agent against a Spotter API server.
// It contains no AI and calls no model (docs/spec/07-testing.md §7.2).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/stubagent"
)

func main() {
	apiURL := flag.String("api", "http://localhost:8080", "Spotter API base URL")
	apiKey := flag.String("key", "", "Agent API key (spk_...)")
	poll := flag.Duration("poll", 2*time.Second, "Event feed poll interval")
	once := flag.Bool("once", false, "Run a single poll-and-react step and exit")
	flag.Parse()

	if *apiKey == "" {
		fmt.Fprintln(os.Stderr, "error: --key is required (spk_...)")
		os.Exit(2)
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	agent := stubagent.New(stubagent.Config{
		BaseURL: *apiURL,
		APIKey:  *apiKey,
	})

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if *once {
		res, err := agent.Step(ctx)
		if err != nil {
			logger.Error("stubagent step failed", "error", err)
			os.Exit(1)
		}
		logger.Info("stubagent step complete", "events_seen", res.EventsSeen, "actions_taken", res.ActionsTaken)
		return
	}

	logger.Info("stubagent starting", "api", *apiURL, "poll", poll.String())
	if err := agent.Run(ctx, *poll); err != nil && !errors.Is(err, context.Canceled) {
		logger.Error("stubagent stopped with error", "error", err)
		os.Exit(1)
	}
}
