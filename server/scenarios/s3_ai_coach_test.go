package scenarios_test

import (
	"context"
	"math"
	"net/http"
	"testing"
	"time"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/stubagent"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/testkit"
)

// TestS3_AICoachWithSupervisor verifies Scenario S-3 (docs/spec/07-testing.md §7.3, S4 scope):
// Admin creates AI coach Max with supervisor Sara -> Max appears in GET /v1/coaches with kind=agent ->
// Client auto-assigns/picks Max -> stubagent (as Max) reacts to link.started by creating 5 sessions
// labeled "Max (AI coach)" -> client completes session 1 + effort=9 check-in -> stubagent appends
// a +2.5 kg session and reduces the next hidden session weight by 10%.
// (Meeting request escalation step joins in S5.)
func TestS3_AICoachWithSupervisor(t *testing.T) {
	// Not t.Parallel(): asserts on pg_snapshot_xmin-gated GET /v1/events via stubagent.
	api := testkit.NewAPI(t)
	sara := api.HumanCoach("sara")
	max := api.AICoach("Max", &sara)
	amir := api.ClientActor("amir")

	// 1. Max is listed in GET /v1/coaches with kind="agent".
	var coaches struct {
		Items []struct {
			ID          string `json:"id"`
			Kind        string `json:"kind"`
			DisplayName string `json:"display_name"`
		} `json:"items"`
	}
	api.DoAs(amir, http.MethodGet, "/v1/coaches", nil).DecodeJSON(t, &coaches)
	foundMax := false
	for _, c := range coaches.Items {
		if c.ID == max.ID && c.Kind == "agent" && c.DisplayName == "Max" {
			foundMax = true
		}
	}
	if !foundMax {
		t.Fatalf("expected AI coach Max with kind=agent in GET /v1/coaches, got %+v", coaches.Items)
	}

	// 2. Amir picks Max.
	var link struct {
		ID string `json:"id"`
	}
	pickResp := api.DoAs(amir, http.MethodPost, "/v1/me/coach", map[string]any{"coach_id": max.ID})
	if pickResp.StatusCode != http.StatusOK {
		t.Fatalf("pick AI coach Max: %d (%s)", pickResp.StatusCode, string(pickResp.Body))
	}
	pickResp.DecodeJSON(t, &link)

	// 3. Stub agent running as Max polls GET /v1/events and reacts to link.started -> creates 5 template sessions.
	agent := stubagent.New(stubagent.Config{
		BaseURL:    api.Server.URL,
		APIKey:     max.Token,
		HTTPClient: api.Client,
	})
	step1, err := agent.Step(context.Background())
	if err != nil {
		t.Fatalf("stubagent step 1: %v", err)
	}
	if step1.ActionsTaken != 1 {
		t.Fatalf("expected 1 action on link.started, got %+v", step1)
	}

	// 4. Amir sees 4 visible sessions, all labeled "Max (AI coach)" (R-P3).
	var mySessions struct {
		Sessions []struct {
			ID         string `json:"id"`
			Title      string `json:"title"`
			Provenance struct {
				AIInvolved bool   `json:"ai_involved"`
				Label      string `json:"label"`
			} `json:"provenance"`
			Exercises []struct {
				Exercise struct {
					ID string `json:"id"`
				} `json:"exercise"`
				TargetWeightKg *float64 `json:"target_weight_kg"`
			} `json:"exercises"`
		} `json:"sessions"`
	}
	api.DoAs(amir, http.MethodGet, "/v1/me/sessions", nil).DecodeJSON(t, &mySessions)
	if len(mySessions.Sessions) != 4 {
		t.Fatalf("expected 4 visible sessions for Amir, got %d", len(mySessions.Sessions))
	}
	for _, s := range mySessions.Sessions {
		if !s.Provenance.AIInvolved || s.Provenance.Label != "Max (AI coach)" {
			t.Fatalf("R-P3 expected provenance 'Max (AI coach)', got %+v", s.Provenance)
		}
	}

	// 5. Amir completes session 1 and submits an effort=9 check-in (no pain).
	s1 := mySessions.Sessions[0]
	logID := "33333333-3333-4333-8333-333333333310"
	if resp := api.DoAs(amir, http.MethodPost, "/v1/sessions/"+s1.ID+"/log", map[string]any{
		"id":           logID,
		"completed_at": api.Clock.Now().UTC().Format(time.RFC3339),
		"sets": []map[string]any{
			{"id": "33333333-3333-4333-8333-333333333311", "exercise_id": s1.Exercises[0].Exercise.ID, "set_number": 1, "reps": 8, "weight_kg": 50},
		},
	}); resp.StatusCode != http.StatusCreated {
		t.Fatalf("log session 1: %d (%s)", resp.StatusCode, string(resp.Body))
	}
	if resp := api.DoAs(amir, http.MethodPost, "/v1/session-logs/"+logID+"/check-in", map[string]any{
		"id":      "33333333-3333-4333-8333-333333333312",
		"effort":  9,
		"feeling": 3,
		"pain":    false,
	}); resp.StatusCode != http.StatusCreated {
		t.Fatalf("submit high-effort check-in: %d (%s)", resp.StatusCode, string(resp.Body))
	}

	// 6. Stub agent polls again:
	//    - on session.completed: appends a 5th queued session (+2.5 kg on ex 1: 60 + 2.5 = 62.5 kg), which is hidden!
	//    - on checkin.submitted (effort=9): deloads that newly hidden session by -10% (62.5 * 0.9 = 56.25 kg)!
	step2, err := agent.Step(context.Background())
	if err != nil {
		t.Fatalf("stubagent step 2: %v", err)
	}
	if step2.ActionsTaken != 2 {
		t.Fatalf("expected 2 actions (progression append + deload update), got %+v", step2)
	}

	// Verify coach-side (supervisor Sara) sees 5 queued sessions and the hidden one was created & deloaded.
	var queued struct {
		Items []struct {
			Title      string  `json:"title"`
			Visibility *string `json:"visibility"`
			Exercises  []struct {
				TargetWeightKg *float64 `json:"target_weight_kg"`
			} `json:"exercises"`
		} `json:"items"`
	}
	api.DoAs(sara, http.MethodGet, "/v1/links/"+link.ID+"/sessions?status=queued", nil).DecodeJSON(t, &queued)
	if len(queued.Items) != 5 {
		t.Fatalf("expected 5 queued sessions after Max appended progression session, got %d", len(queued.Items))
	}
	last := queued.Items[4]
	if last.Visibility == nil || *last.Visibility != "hidden" {
		t.Fatalf("expected 5th queued session to be hidden, got %v", last.Visibility)
	}
	if last.Exercises[0].TargetWeightKg == nil || math.Abs(*last.Exercises[0].TargetWeightKg-56.25) > 0.01 {
		t.Fatalf("expected hidden session first exercise weight 56.25 kg (62.5 * 0.9), got %v", last.Exercises[0].TargetWeightKg)
	}
}
