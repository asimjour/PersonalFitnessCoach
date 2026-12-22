package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/testkit"
)

func TestSpotterCLI_S1Flow(t *testing.T) {
	api := testkit.NewAPIWithControllableClock(t)
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	t.Setenv("SPOTTER_CONFIG", cfgPath)

	exec := func(args ...string) string {
		t.Helper()
		var out, errBuf bytes.Buffer
		if err := run(args, &out, &errBuf); err != nil {
			t.Fatalf("spotter %v failed: %v (stderr: %s)", args, err, errBuf.String())
		}
		return out.String()
	}

	// 1. Login as admin and verify `me`.
	exec("login", "--profile", "admin", "--api", api.Server.URL, "--dev-uid", "admin-uid", "--email", "admin@example.com")
	if out := exec("me"); !strings.Contains(out, "admin") {
		t.Fatalf("expected admin role in me output: %s", out)
	}

	// 2. Sign in Sara and promote her via `admin make-coach <email>`.
	exec("login", "--profile", "sara", "--api", api.Server.URL, "--dev-uid", "sara-uid", "--email", "sara@example.com")
	exec("me")
	exec("--profile", "admin", "admin", "make-coach", "sara@example.com")

	// 3. Admin creates an AI coach via CLI with --json and assigns Sara as supervisor.
	saraJSON := exec("--profile", "sara", "--json", "me")
	var saraMe struct {
		Actor struct {
			ID string `json:"id"`
		} `json:"actor"`
	}
	if err := json.Unmarshal([]byte(saraJSON), &saraMe); err != nil {
		t.Fatalf("parse sara me json: %v", err)
	}

	agentJSON := exec("--profile", "admin", "--json", "admin", "create-agent", "--name", "Max", "--role", "coach", "--bio", "AI coach")
	var createdAgent struct {
		Actor struct {
			ID string `json:"id"`
		} `json:"actor"`
		APIKey struct {
			Key string `json:"key"`
		} `json:"api_key"`
	}
	if err := json.Unmarshal([]byte(agentJSON), &createdAgent); err != nil {
		t.Fatalf("parse create-agent json: %v", err)
	}
	exec("--profile", "admin", "admin", "set-supervisor", createdAgent.Actor.ID, saraMe.Actor.ID)

	// 4. Login with agent API key and call `me`.
	exec("login", "--profile", "max", "--api", api.Server.URL, "--api-key", createdAgent.APIKey.Key)
	if out := exec("--profile", "max", "me"); !strings.Contains(out, "agent") {
		t.Fatalf("expected agent kind in max me output: %s", out)
	}

	// 5. Client signs in, lists coaches, picks Sara, and Sara sees client.
	exec("login", "--profile", "amir", "--api", api.Server.URL, "--dev-uid", "amir-uid", "--email", "amir@example.com")
	coachesOut := exec("--profile", "amir", "coaches")
	if !strings.Contains(coachesOut, "Max") || !strings.Contains(coachesOut, "sara") {
		t.Fatalf("expected Sara and Max in coaches output: %s", coachesOut)
	}
	pickOut := exec("--profile", "amir", "pick-coach", saraMe.Actor.ID)
	if !strings.Contains(pickOut, "link_id=") {
		t.Fatalf("expected link_id in pick-coach output: %s", pickOut)
	}
	clientsOut := exec("--profile", "sara", "clients")
	if !strings.Contains(clientsOut, "amir@example.com") {
		t.Fatalf("expected amir in sara's clients output: %s", clientsOut)
	}

	// 5b. Sara reads the link.started event via `spotter events`.
	eventsOut := exec("--profile", "sara", "events")
	if !strings.Contains(eventsOut, "link.started") {
		t.Fatalf("expected link.started in sara's events output: %s", eventsOut)
	}

	// 5c. S3 CLI flow: session-create, sessions, log, checkin, profile.
	exJSON := exec("--profile", "sara", "--json", "exercises", "--q", "Back Squat")
	var exPage struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(exJSON), &exPage); err != nil || len(exPage.Items) == 0 {
		t.Fatalf("parse exercises json: %v (%s)", err, exJSON)
	}
	squatID := exPage.Items[0].ID

	amirMeJSON := exec("--profile", "amir", "--json", "me")
	var amirMe struct {
		Link struct {
			ID string `json:"id"`
		} `json:"link"`
	}
	if err := json.Unmarshal([]byte(amirMeJSON), &amirMe); err != nil || amirMe.Link.ID == "" {
		t.Fatalf("parse amir me link: %v", err)
	}

	sessJSON := exec("--profile", "sara", "--json", "session-create", "--link", amirMe.Link.ID, "--title", "Leg Day", "--exercise", squatID+":3x5@100")
	var createdSess struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(sessJSON), &createdSess); err != nil || createdSess.ID == "" {
		t.Fatalf("parse session-create json: %v", err)
	}
	if out := exec("--profile", "amir", "sessions"); !strings.Contains(out, "Leg Day") {
		t.Fatalf("expected Leg Day in amir sessions output: %s", out)
	}
	logJSON := exec("--profile", "amir", "--json", "log", createdSess.ID, "--set", squatID+":5x100")
	var logged struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(logJSON), &logged); err != nil || logged.ID == "" {
		t.Fatalf("parse log json: %v", err)
	}
	if out := exec("--profile", "amir", "checkin", logged.ID, "--effort", "8", "--feeling", "4"); !strings.Contains(out, logged.ID) {
		t.Fatalf("unexpected checkin output: %s", out)
	}
	exec("--profile", "amir", "profile", "update", "--link", amirMe.Link.ID, "--base-version", "0", "--goals", "Stronger legs")
	if out := exec("--profile", "sara", "profile", "--link", amirMe.Link.ID); !strings.Contains(out, "Stronger legs") {
		t.Fatalf("expected Stronger legs in profile output: %s", out)
	}

	// 6. Advance controllable clock via CLI.
	clockOut := exec("--profile", "admin", "clock", "advance", "24h")
	if !strings.Contains(clockOut, "2026-01-16T10:00:00Z") {
		t.Fatalf("unexpected clock advance output: %s", clockOut)
	}
}
