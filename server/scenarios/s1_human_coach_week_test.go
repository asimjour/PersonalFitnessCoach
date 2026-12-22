package scenarios_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/events"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/testkit"
)

// TestS1_HumanCoachWeek verifies Scenario S-1 (docs/spec/07-testing.md §7.3):
// Admin promotes Sara -> Amir picks Sara -> Sara creates 5 sessions -> Amir sees 4 ->
// Amir logs session 1 + check-in -> Amir sees 3 + next_reveal_at +24h ->
// queue.low fires -> advance 24h -> Amir sees 4 -> Sara edits visible session ->
// Amir's feed has session.updated with visible_to_client: true.
func TestS1_HumanCoachWeek(t *testing.T) {
	// Not t.Parallel(): asserts on pg_snapshot_xmin-gated GET /v1/events.
	api := testkit.NewAPI(t)
	sara := api.HumanCoach("sara")
	amir := api.ClientActor("amir")

	// Amir picks Sara.
	linkResp := api.DoAs(amir, http.MethodPost, "/v1/me/coach", map[string]any{"coach_id": sara.ID})
	if linkResp.StatusCode != http.StatusOK {
		t.Fatalf("pick Sara: %d (%s)", linkResp.StatusCode, string(linkResp.Body))
	}
	var link struct {
		ID string `json:"id"`
	}
	linkResp.DecodeJSON(t, &link)

	// Pick an exercise from the seeded shared library.
	exResp := api.DoAs(sara, http.MethodGet, "/v1/exercises?q=Back%20Squat", nil)
	var exPage struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	exResp.DecodeJSON(t, &exPage)
	if len(exPage.Items) == 0 {
		t.Fatalf("expected seeded Back Squat exercise")
	}
	squatID := exPage.Items[0].ID

	// Sara creates 5 sessions.
	sessionIDs := make([]string, 5)
	for i := range 5 {
		resp := api.DoAs(sara, http.MethodPost, "/v1/links/"+link.ID+"/sessions", map[string]any{
			"title": fmt.Sprintf("Session %d", i+1),
			"exercises": []map[string]any{
				{
					"exercise_id":      squatID,
					"target_sets":      3,
					"target_reps":      "5",
					"target_weight_kg": 100,
				},
			},
		})
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("create session %d: %d (%s)", i+1, resp.StatusCode, string(resp.Body))
		}
		var s struct {
			ID string `json:"id"`
		}
		resp.DecodeJSON(t, &s)
		sessionIDs[i] = s.ID
	}

	// Amir sees 4 visible sessions, next_reveal_at is null.
	getMySessions := func() (int, *time.Time, []string) {
		t.Helper()
		resp := api.DoAs(amir, http.MethodGet, "/v1/me/sessions", nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET /v1/me/sessions: %d (%s)", resp.StatusCode, string(resp.Body))
		}
		var body struct {
			Sessions []struct {
				ID string `json:"id"`
			} `json:"sessions"`
			NextRevealAt *time.Time `json:"next_reveal_at"`
		}
		resp.DecodeJSON(t, &body)
		ids := make([]string, len(body.Sessions))
		for i, s := range body.Sessions {
			ids[i] = s.ID
		}
		return len(body.Sessions), body.NextRevealAt, ids
	}

	count, nextReveal, _ := getMySessions()
	if count != 4 || nextReveal != nil {
		t.Fatalf("S-1 expected 4 visible & nil next_reveal_at, got %d / %v", count, nextReveal)
	}

	// Capture Sara's event cursor before Amir completes session 1 (after session 5 reset low_queue_alerted).
	saraCursor := api.Events(sara, "").NextCursor

	// Amir logs session 1 with sets and submits a check-in (no pain).
	completedAt := api.Clock.Now().UTC()
	logID := "11111111-1111-4111-8111-111111111101"
	logResp := api.DoAs(amir, http.MethodPost, "/v1/sessions/"+sessionIDs[0]+"/log", map[string]any{
		"id":           logID,
		"completed_at": completedAt.Format(time.RFC3339),
		"sets": []map[string]any{
			{"id": "11111111-1111-4111-8111-111111111201", "exercise_id": squatID, "set_number": 1, "reps": 5, "weight_kg": 100},
			{"id": "11111111-1111-4111-8111-111111111202", "exercise_id": squatID, "set_number": 2, "reps": 5, "weight_kg": 100},
		},
	})
	if logResp.StatusCode != http.StatusCreated {
		t.Fatalf("log session 1: %d (%s)", logResp.StatusCode, string(logResp.Body))
	}

	ciResp := api.DoAs(amir, http.MethodPost, "/v1/session-logs/"+logID+"/check-in", map[string]any{
		"id":      "11111111-1111-4111-8111-111111111301",
		"effort":  7,
		"feeling": 4,
		"pain":    false,
		"note":    "Felt solid",
	})
	if ciResp.StatusCode != http.StatusCreated {
		t.Fatalf("check-in: %d (%s)", ciResp.StatusCode, string(ciResp.Body))
	}

	// Amir still sees 3 visible; next_reveal_at is completedAt + 24h.
	count, nextReveal, visibleIDs := getMySessions()
	wantReveal := completedAt.Add(24 * time.Hour)
	if count != 3 || nextReveal == nil || !nextReveal.UTC().Equal(wantReveal) {
		t.Fatalf("S-1 after log: expected 3 visible & next_reveal_at=%v, got %d / %v", wantReveal, count, nextReveal)
	}

	// Verify queue.low fired for Sara when hidden dropped to 0.
	saraEvents := api.Events(sara, saraCursor)
	sawQueueLow := false
	for _, ev := range saraEvents.Events {
		if ev.Type == events.TypeQueueLow {
			sawQueueLow = true
		}
	}
	if !sawQueueLow {
		t.Fatalf("S-1 expected queue.low event in Sara's feed, got %+v", saraEvents.Events)
	}

	// Advance 24h: Amir sees 4 visible again and next_reveal_at is nil.
	api.Clock.Advance(24 * time.Hour)
	count, nextReveal, _ = getMySessions()
	if count != 4 || nextReveal != nil {
		t.Fatalf("S-1 after +24h: expected 4 visible & nil next_reveal_at, got %d / %v", count, nextReveal)
	}

	// Sara edits a visible session -> Amir's feed has session.updated with visible_to_client: true.
	amirCursor := api.Events(amir, "").NextCursor
	patchResp := api.DoAs(sara, http.MethodPatch, "/v1/sessions/"+visibleIDs[0], map[string]any{
		"title": "Session 2 (Adjusted)",
	})
	if patchResp.StatusCode != http.StatusOK {
		t.Fatalf("PATCH visible session: %d (%s)", patchResp.StatusCode, string(patchResp.Body))
	}

	amirNew := api.Events(amir, amirCursor)
	foundVisibleUpdate := false
	for _, ev := range amirNew.Events {
		if ev.Type == events.TypeSessionUpdated {
			var p struct {
				VisibleToClient bool `json:"visible_to_client"`
			}
			_ = json.Unmarshal(ev.Payload, &p)
			if p.VisibleToClient {
				foundVisibleUpdate = true
			}
		}
	}
	if !foundVisibleUpdate {
		t.Fatalf("S-1 expected session.updated with visible_to_client=true in Amir's feed, got %+v", amirNew.Events)
	}
}
