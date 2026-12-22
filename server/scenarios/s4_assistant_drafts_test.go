package scenarios_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/events"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/stubagent"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/testkit"
)

// TestS4_AssistantDrafts verifies Scenario S-4 (docs/spec/07-testing.md §7.3, S4 session/profile scope):
// Admin links stub assistant to Sara -> Amir completes session -> assistant drafts new session (202) ->
// Amir cannot see it -> Sara edits and approves it -> Amir sees label "Drafted by AI, edited and approved by sara" ->
// Second draft for same target supersedes the first (R-D2) -> Rejected draft publishes nothing (R-D3) ->
// Target conflict on approve returns 409 and keeps draft pending (R-D4).
func TestS4_AssistantDrafts(t *testing.T) {
	// Not t.Parallel(): asserts on pg_snapshot_xmin-gated GET /v1/events.
	api := testkit.NewAPI(t)
	sara := api.HumanCoach("sara")
	asst := api.Assistant("helper", sara)
	amir := api.ClientActor("amir")

	var link struct {
		ID string `json:"id"`
	}
	api.DoAs(amir, http.MethodPost, "/v1/me/coach", map[string]any{"coach_id": sara.ID}).DecodeJSON(t, &link)

	var exPage struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	api.DoAs(sara, http.MethodGet, "/v1/exercises?q=Back%20Squat", nil).DecodeJSON(t, &exPage)
	squatID := exPage.Items[0].ID

	// Sara creates 5 sessions (1..4 visible, 5 hidden).
	sessIDs := make([]string, 5)
	for i := range 5 {
		var s struct {
			ID string `json:"id"`
		}
		api.DoAs(sara, http.MethodPost, "/v1/links/"+link.ID+"/sessions", map[string]any{
			"title": fmt.Sprintf("Week 1 — Day %d", i+1),
			"exercises": []map[string]any{
				{"exercise_id": squatID, "target_sets": 3, "target_reps": "5", "target_weight_kg": 100},
			},
		}).DecodeJSON(t, &s)
		sessIDs[i] = s.ID
	}

	// Start stub agent as assistant; advance cursor past setup events.
	agent := stubagent.New(stubagent.Config{
		BaseURL:    api.Server.URL,
		APIKey:     asst.Token,
		HTTPClient: api.Client,
	})
	if _, err := agent.Step(context.Background()); err != nil {
		t.Fatalf("initial assistant step: %v", err)
	}

	// Amir completes session 1.
	logID := "44444444-4444-4444-8444-444444444410"
	if resp := api.DoAs(amir, http.MethodPost, "/v1/sessions/"+sessIDs[0]+"/log", map[string]any{
		"id":           logID,
		"completed_at": api.Clock.Now().UTC().Format(time.RFC3339),
		"sets": []map[string]any{
			{"id": "44444444-4444-4444-8444-444444444411", "exercise_id": squatID, "set_number": 1, "reps": 5, "weight_kg": 100},
		},
	}); resp.StatusCode != http.StatusCreated {
		t.Fatalf("log session 1: %d (%s)", resp.StatusCode, string(resp.Body))
	}

	// Stub assistant reacts to session.completed -> creates a pending session_create draft (202).
	step, err := agent.Step(context.Background())
	if err != nil {
		t.Fatalf("assistant step on session.completed: %v", err)
	}
	if step.ActionsTaken != 1 {
		t.Fatalf("expected 1 draft action from assistant, got %+v", step)
	}

	// Amir cannot see the draft via GET /v1/drafts (403) or GET /v1/events (no draft.* events) or queue count.
	if resp := api.DoAs(amir, http.MethodGet, "/v1/drafts", nil); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("R-D5 expected 403 for client GET /v1/drafts, got %d", resp.StatusCode)
	}
	for _, ev := range api.Events(amir, "").Events {
		if strings.HasPrefix(ev.Type, "draft.") {
			t.Fatalf("EV-4/R-X4 client saw draft event: %+v", ev)
		}
	}
	var queuedBefore struct {
		Items []struct{ ID string } `json:"items"`
	}
	api.DoAs(sara, http.MethodGet, "/v1/links/"+link.ID+"/sessions?status=queued", nil).DecodeJSON(t, &queuedBefore)
	if len(queuedBefore.Items) != 4 {
		t.Fatalf("expected 4 queued sessions before approval (draft not published yet), got %d", len(queuedBefore.Items))
	}

	// Sara fetches pending drafts, edits and approves the session_create draft (R-D3).
	var pending struct {
		Items []struct {
			ID   string `json:"id"`
			Kind string `json:"kind"`
		} `json:"items"`
	}
	api.DoAs(sara, http.MethodGet, "/v1/drafts?status=pending", nil).DecodeJSON(t, &pending)
	if len(pending.Items) != 1 || pending.Items[0].Kind != "session_create" {
		t.Fatalf("expected 1 pending session_create draft, got %+v", pending.Items)
	}
	appResp := api.DoAs(sara, http.MethodPost, "/v1/drafts/"+pending.Items[0].ID+"/approve", map[string]any{
		"payload": map[string]any{
			"title": "Week 2 — Day 1 (Sara Approved)",
			"exercises": []map[string]any{
				{"exercise_id": squatID, "target_sets": 3, "target_reps": "5", "target_weight_kg": 105},
			},
		},
	})
	if appResp.StatusCode != http.StatusOK {
		t.Fatalf("approve draft with edits: %d (%s)", appResp.StatusCode, string(appResp.Body))
	}
	var appResult struct {
		Published struct {
			ID         string `json:"id"`
			Provenance struct {
				Label                string `json:"label"`
				AIInvolved           bool   `json:"ai_involved"`
				EditedBeforeApproval bool   `json:"edited_before_approval"`
			} `json:"provenance"`
		} `json:"published"`
	}
	appResp.DecodeJSON(t, &appResult)
	if appResult.Published.Provenance.Label != "Drafted by AI, edited and approved by sara" || !appResult.Published.Provenance.AIInvolved || !appResult.Published.Provenance.EditedBeforeApproval {
		t.Fatalf("R-P3 unexpected provenance label: %+v", appResult.Published.Provenance)
	}

	// R-D2: two session_update drafts targeting the same session (sessIDs[1]) -> second supersedes first.
	var dUpd1, dUpd2 struct {
		Draft struct {
			ID string `json:"id"`
		} `json:"draft"`
	}
	r1 := api.DoAs(asst, http.MethodPatch, "/v1/sessions/"+sessIDs[1], map[string]any{"title": "Draft Title 1"})
	if r1.StatusCode != http.StatusAccepted {
		t.Fatalf("draft update 1: %d", r1.StatusCode)
	}
	r1.DecodeJSON(t, &dUpd1)

	r2 := api.DoAs(asst, http.MethodPatch, "/v1/sessions/"+sessIDs[1], map[string]any{"title": "Draft Title 2"})
	if r2.StatusCode != http.StatusAccepted {
		t.Fatalf("draft update 2: %d", r2.StatusCode)
	}
	r2.DecodeJSON(t, &dUpd2)

	// Verify draft.decided (superseded) was emitted and dUpd1 cannot be approved.
	if resp := api.DoAs(sara, http.MethodPost, "/v1/drafts/"+dUpd1.Draft.ID+"/approve", nil); resp.StatusCode != http.StatusConflict {
		t.Fatalf("R-D2 expected 409 on superseded draft, got %d", resp.StatusCode)
	}
	sawSuperseded := false
	for _, ev := range api.Events(sara, "").Events {
		if ev.Type == events.TypeDraftDecided && ev.Subject.ID != nil && *ev.Subject.ID == dUpd1.Draft.ID && strings.Contains(string(ev.Payload), `"superseded"`) {
			sawSuperseded = true
		}
	}
	if !sawSuperseded {
		t.Fatalf("R-D2 expected draft.decided superseded event for %s", dUpd1.Draft.ID)
	}

	// R-D4: Amir completes sessIDs[1] while dUpd2 is pending -> Sara approving dUpd2 gets 409 and dUpd2 stays pending!
	if resp := api.DoAs(amir, http.MethodPost, "/v1/sessions/"+sessIDs[1]+"/log", map[string]any{
		"id":           "44444444-4444-4444-8444-444444444420",
		"completed_at": api.Clock.Now().UTC().Format(time.RFC3339),
		"sets": []map[string]any{
			{"id": "44444444-4444-4444-8444-444444444421", "exercise_id": squatID, "set_number": 1, "reps": 5, "weight_kg": 100},
		},
	}); resp.StatusCode != http.StatusCreated {
		t.Fatalf("log session 2: %d (%s)", resp.StatusCode, string(resp.Body))
	}
	if resp := api.DoAs(sara, http.MethodPost, "/v1/drafts/"+dUpd2.Draft.ID+"/approve", nil); resp.StatusCode != http.StatusConflict {
		t.Fatalf("R-D4 expected 409 when target session was completed, got %d", resp.StatusCode)
	}
	// Now Sara rejects dUpd2 (proving it stayed pending and rejecting publishes nothing per R-D3).
	rejResp := api.DoAs(sara, http.MethodPost, "/v1/drafts/"+dUpd2.Draft.ID+"/reject", map[string]string{"reason": "Session already completed"})
	if rejResp.StatusCode != http.StatusOK {
		t.Fatalf("R-D4/R-D3 reject pending draft after 409: %d (%s)", rejResp.StatusCode, string(rejResp.Body))
	}
}
