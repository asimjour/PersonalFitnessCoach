package main

import (
	"bytes"
	"encoding/json"
	"os"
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

	// 5d. S4 CLI flow: assistant drafts, approve, reject, escalations create/list/ack/resolve.
	asstJSON := exec("--profile", "admin", "--json", "admin", "create-agent", "--name", "Helper", "--role", "none")
	var createdAsst struct {
		Actor struct {
			ID string `json:"id"`
		} `json:"actor"`
		APIKey struct {
			Key string `json:"key"`
		} `json:"api_key"`
	}
	if err := json.Unmarshal([]byte(asstJSON), &createdAsst); err != nil {
		t.Fatalf("parse create-agent assistant json: %v", err)
	}
	exec("--profile", "admin", "admin", "link-assistant", createdAsst.Actor.ID, saraMe.Actor.ID)
	exec("login", "--profile", "helper", "--api", api.Server.URL, "--api-key", createdAsst.APIKey.Key)

	// Assistant drafts two sessions -> Sara approves one and rejects the other.
	d1Raw := exec("--profile", "helper", "--json", "session-create", "--link", amirMe.Link.ID, "--title", "Draft One", "--exercise", squatID+":3x5@105")
	d2Raw := exec("--profile", "helper", "--json", "session-create", "--link", amirMe.Link.ID, "--title", "Draft Two", "--exercise", squatID+":3x5@110")
	var d1Env, d2Env struct {
		Draft struct {
			ID string `json:"id"`
		} `json:"draft"`
	}
	if err := json.Unmarshal([]byte(d1Raw), &d1Env); err != nil || d1Env.Draft.ID == "" {
		t.Fatalf("parse draft 1: %v (%s)", err, d1Raw)
	}
	if err := json.Unmarshal([]byte(d2Raw), &d2Env); err != nil || d2Env.Draft.ID == "" {
		t.Fatalf("parse draft 2: %v (%s)", err, d2Raw)
	}
	if out := exec("--profile", "sara", "drafts", "--status", "pending"); !strings.Contains(out, d1Env.Draft.ID) || !strings.Contains(out, d2Env.Draft.ID) {
		t.Fatalf("expected both drafts in sara drafts output: %s", out)
	}
	if out := exec("--profile", "sara", "approve", d1Env.Draft.ID); !strings.Contains(out, "approved") {
		t.Fatalf("unexpected approve output: %s", out)
	}
	if out := exec("--profile", "sara", "reject", "--reason", "duplicate", d2Env.Draft.ID); !strings.Contains(out, "rejected") {
		t.Fatalf("unexpected reject output: %s", out)
	}

	// Escalations create, list, ack, resolve via CLI.
	escJSON := exec("--profile", "helper", "--json", "escalations", "create", "--reason", "health", "--note", "Knee discomfort", amirMe.Link.ID)
	var esc struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(escJSON), &esc); err != nil || esc.ID == "" {
		t.Fatalf("parse escalation create: %v (%s)", err, escJSON)
	}
	if out := exec("--profile", "sara", "escalations", "--status", "open"); !strings.Contains(out, esc.ID) {
		t.Fatalf("expected escalation in sara escalations output: %s", out)
	}
	if out := exec("--profile", "sara", "escalations", "ack", esc.ID); !strings.Contains(out, "acknowledged") {
		t.Fatalf("unexpected ack output: %s", out)
	}
	if out := exec("--profile", "sara", "escalations", "resolve", "--note", "Cleared after form check", esc.ID); !strings.Contains(out, "resolved") {
		t.Fatalf("unexpected resolve output: %s", out)
	}

	// 5e. S5 CLI flow: say, messages, upload, thread, comment, meeting.
	exec("--profile", "amir", "say", "--link", amirMe.Link.ID, "Hello from CLI")
	if out := exec("--profile", "sara", "messages", "--link", amirMe.Link.ID); !strings.Contains(out, "Hello from CLI") {
		t.Fatalf("expected CLI message in messages output: %s", out)
	}
	clipPath := filepath.Join(t.TempDir(), "clip.mp4")
	if err := os.WriteFile(clipPath, []byte("fake-mp4-data"), 0o600); err != nil {
		t.Fatalf("write temp clip: %v", err)
	}
	vidJSON := exec("--profile", "amir", "--json", "upload", "--duration-ms", "15000", clipPath)
	var vid struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(vidJSON), &vid); err != nil || vid.ID == "" {
		t.Fatalf("parse upload json: %v (%s)", err, vidJSON)
	}
	thJSON := exec("--profile", "amir", "--json", "thread", "create", "--link", amirMe.Link.ID, "--video", vid.ID, "--question", "How is depth?")
	var th struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(thJSON), &th); err != nil || th.ID == "" {
		t.Fatalf("parse thread json: %v (%s)", err, thJSON)
	}
	exec("--profile", "sara", "comment", "--video", vid.ID, "--at", "2.5s", th.ID, "Looks solid")
	exec("--profile", "sara", "thread", "close", th.ID)

	meetJSON := exec("--profile", "amir", "--json", "meeting", "request", "--link", amirMe.Link.ID, "--note", "Quick sync")
	var meet struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(meetJSON), &meet); err != nil || meet.ID == "" {
		t.Fatalf("parse meeting json: %v (%s)", err, meetJSON)
	}
	exec("--profile", "sara", "meeting", "schedule", "--at", "2026-01-20T15:00:00Z", "--url", "https://meet.google.com/cli-test-abc", meet.ID)

	// 5f. S6 CLI briefing.
	if out := exec("--profile", "sara", "briefing"); !strings.Contains(out, "Briefing") {
		t.Fatalf("unexpected briefing output: %s", out)
	}

	// 6. Advance controllable clock via CLI.
	clockOut := exec("--profile", "admin", "clock", "advance", "24h")
	if !strings.Contains(clockOut, "2026-01-16T10:00:00Z") {
		t.Fatalf("unexpected clock advance output: %s", clockOut)
	}
}

func TestSpotterCLI_SeedDemoIdempotent(t *testing.T) {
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

	// First run creates all demo actors, agents, links, queues, logs, check-ins, video thread, and chat.
	out1 := exec("seed-demo", "--api", api.Server.URL)
	if !strings.Contains(out1, "API Key — Max (AI coach): spk_") || !strings.Contains(out1, "API Key — Omid Assistant: spk_") {
		t.Fatalf("expected printed API keys on first seed-demo run, got:\n%s", out1)
	}

	exec("login", "--profile", "admin", "--api", api.Server.URL, "--dev-uid", "admin-amir", "--email", "admin@example.com")
	exec("login", "--profile", "sara", "--api", api.Server.URL, "--dev-uid", "coach-sara", "--email", "sara@example.com")

	countActors := func() int {
		raw := exec("--profile", "admin", "--json", "admin", "actors")
		var page struct {
			Items []struct{ ID string } `json:"items"`
		}
		if err := json.Unmarshal([]byte(raw), &page); err != nil {
			t.Fatalf("parse actors: %v", err)
		}
		return len(page.Items)
	}
	countSaraClients := func() int {
		raw := exec("--profile", "sara", "--json", "clients")
		var page struct {
			Items []struct{ LinkID string } `json:"items"`
		}
		if err := json.Unmarshal([]byte(raw), &page); err != nil {
			t.Fatalf("parse clients: %v", err)
		}
		return len(page.Items)
	}

	actors1 := countActors()
	saraClients1 := countSaraClients()
	if actors1 != 11 {
		// 1 admin + 2 human coaches + 2 demo agents + 1 platform Spotter AI actor (00014) + 5 clients = 11 actors.
		t.Fatalf("expected 11 seeded actors, got %d", actors1)
	}
	if saraClients1 != 3 {
		// Sara coaches Maya & Liam and supervises Max (who coaches Elena) = 3 clients visible.
		t.Fatalf("expected 3 clients visible to Sara, got %d", saraClients1)
	}

	// Second run must not duplicate any actors, agents, links, sessions, logs, or messages!
	out2 := exec("seed-demo", "--api", api.Server.URL)
	if !strings.Contains(out2, "no duplicate keys created") {
		t.Fatalf("expected second seed-demo run to skip duplicate agent creation, got:\n%s", out2)
	}
	if got := countActors(); got != actors1 {
		t.Fatalf("second seed-demo changed actor count: got %d, want %d", got, actors1)
	}
	if got := countSaraClients(); got != saraClients1 {
		t.Fatalf("second seed-demo changed client count: got %d, want %d", got, saraClients1)
	}
}
