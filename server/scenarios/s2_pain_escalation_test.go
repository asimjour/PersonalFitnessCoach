package scenarios_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/events"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/testkit"
)

// TestS2_PainEscalation verifies Scenario S-2 (docs/spec/07-testing.md §7.3):
// Amir checks in with pain in knee_left -> escalation auto-opened & assigned to Sara (R-L5, R-E1) ->
// Sara receives a push notification in notify.Recorder (R-E3) -> Amir sees no escalation.* events (R-X4, EV-4) ->
// Sara acknowledges and resolves it with a note (R-E4).
// (Note: persistence of the R-E3 system message into the messages table lands in S5.)
func TestS2_PainEscalation(t *testing.T) {
	// Not t.Parallel(): asserts on pg_snapshot_xmin-gated GET /v1/events.
	api := testkit.NewAPI(t)
	sara := api.HumanCoach("sara")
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

	var sess struct {
		ID string `json:"id"`
	}
	api.DoAs(sara, http.MethodPost, "/v1/links/"+link.ID+"/sessions", map[string]any{
		"title": "Leg Day",
		"exercises": []map[string]any{
			{"exercise_id": squatID, "target_sets": 3, "target_reps": "5", "target_weight_kg": 100},
		},
	}).DecodeJSON(t, &sess)

	logID := "22222222-2222-4222-8222-222222222201"
	if resp := api.DoAs(amir, http.MethodPost, "/v1/sessions/"+sess.ID+"/log", map[string]any{
		"id":           logID,
		"completed_at": api.Clock.Now().UTC().Format(time.RFC3339),
		"sets": []map[string]any{
			{"id": "22222222-2222-4222-8222-222222222202", "exercise_id": squatID, "set_number": 1, "reps": 5, "weight_kg": 100},
		},
	}); resp.StatusCode != http.StatusCreated {
		t.Fatalf("log session: %d (%s)", resp.StatusCode, string(resp.Body))
	}

	// Reset recorded push notifications so we specifically verify the check-in + escalation pushes.
	api.Notifier.Reset()

	// Amir submits a pain check-in for knee_left.
	ciID := "22222222-2222-4222-8222-222222222203"
	if resp := api.DoAs(amir, http.MethodPost, "/v1/session-logs/"+logID+"/check-in", map[string]any{
		"id":         ciID,
		"effort":     8,
		"feeling":    2,
		"pain":       true,
		"pain_areas": []string{"knee_left"},
		"note":       "Sharp pain on deep knee flexion",
	}); resp.StatusCode != http.StatusCreated {
		t.Fatalf("submit pain check-in: %d (%s)", resp.StatusCode, string(resp.Body))
	}

	// 1. Escalation exists, reason=pain, assigned to Sara, source_type=check_in, source_id=ciID.
	var escPage struct {
		Items []struct {
			ID         string  `json:"id"`
			LinkID     string  `json:"link_id"`
			Reason     string  `json:"reason"`
			AssigneeID string  `json:"assignee_id"`
			SourceType string  `json:"source_type"`
			SourceID   *string `json:"source_id"`
			Status     string  `json:"status"`
		} `json:"items"`
	}
	escResp := api.DoAs(sara, http.MethodGet, "/v1/escalations?status=open", nil)
	if escResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /v1/escalations: %d (%s)", escResp.StatusCode, string(escResp.Body))
	}
	escResp.DecodeJSON(t, &escPage)
	if len(escPage.Items) != 1 {
		t.Fatalf("expected 1 open escalation, got %d (%+v)", len(escPage.Items), escPage.Items)
	}
	esc := escPage.Items[0]
	if esc.Reason != "pain" || esc.AssigneeID != sara.ID || esc.SourceType != "check_in" || esc.SourceID == nil || *esc.SourceID != ciID {
		t.Fatalf("unexpected escalation: %+v", esc)
	}

	// 1b. R-E3: system message "Flagged for your coach" appears in the conversation.
	var msgs struct {
		Items []struct {
			Kind       string `json:"kind"`
			Body       string `json:"body"`
			Provenance struct {
				Label string `json:"label"`
			} `json:"provenance"`
		} `json:"items"`
	}
	api.DoAs(amir, http.MethodGet, "/v1/links/"+link.ID+"/messages", nil).DecodeJSON(t, &msgs)
	sawSysMsg := false
	for _, m := range msgs.Items {
		if m.Kind == "system" && m.Body == "Flagged for your coach" && m.Provenance.Label == "Spotter" {
			sawSysMsg = true
		}
	}
	if !sawSysMsg {
		t.Fatalf("R-E3 expected system message 'Flagged for your coach' in conversation, got %+v", msgs.Items)
	}

	// 2. Sara received an escalation.opened push notification in notify.Recorder (R-E3).
	gotEscPush := false
	for _, m := range api.Notifier.ForActor(sara.ID) {
		if m.Message.Type == events.TypeEscalationOpened && m.Message.LinkID == link.ID {
			gotEscPush = true
			break
		}
	}
	if !gotEscPush {
		t.Fatalf("R-E3 expected escalation.opened push for Sara, got %+v", api.Notifier.ForActor(sara.ID))
	}

	// 3. Amir never sees escalation.* events in his feed and gets 403 on GET /v1/escalations (R-X4, EV-4).
	if resp := api.DoAs(amir, http.MethodGet, "/v1/escalations", nil); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("R-X4 expected 403 for client GET /v1/escalations, got %d", resp.StatusCode)
	}
	amirFeed := api.Events(amir, "")
	for _, ev := range amirFeed.Events {
		if ev.Type == events.TypeEscalationOpened || ev.Type == events.TypeEscalationUpdated {
			t.Fatalf("R-X4/EV-4 client received escalation event %+v", ev)
		}
	}

	// 4. Sara acknowledges and resolves the escalation with a note (R-E4).
	if resp := api.DoAs(sara, http.MethodPatch, "/v1/escalations/"+esc.ID, map[string]string{
		"status": "acknowledged",
	}); resp.StatusCode != http.StatusOK {
		t.Fatalf("acknowledge escalation: %d (%s)", resp.StatusCode, string(resp.Body))
	}
	if resp := api.DoAs(sara, http.MethodPatch, "/v1/escalations/"+esc.ID, map[string]string{
		"status": "resolved",
	}); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("R-E4 expected 400 when resolving without resolution_note, got %d", resp.StatusCode)
	}
	resolveResp := api.DoAs(sara, http.MethodPatch, "/v1/escalations/"+esc.ID, map[string]string{
		"status":          "resolved",
		"resolution_note": "Swapped squats for box squats; follow up next session",
	})
	if resolveResp.StatusCode != http.StatusOK {
		t.Fatalf("resolve escalation: %d (%s)", resolveResp.StatusCode, string(resolveResp.Body))
	}
	var resolved struct {
		Status         string  `json:"status"`
		ResolvedBy     *string `json:"resolved_by"`
		ResolutionNote string  `json:"resolution_note"`
	}
	resolveResp.DecodeJSON(t, &resolved)
	if resolved.Status != "resolved" || resolved.ResolvedBy == nil || *resolved.ResolvedBy != sara.ID {
		t.Fatalf("unexpected resolved escalation: %+v", resolved)
	}

	// Sara's feed contains both escalation.opened and escalation.updated.
	saraFeed := api.Events(sara, "")
	var sawOpened, sawUpdated bool
	for _, ev := range saraFeed.Events {
		if ev.Type == events.TypeEscalationOpened {
			sawOpened = true
		}
		if ev.Type == events.TypeEscalationUpdated {
			sawUpdated = true
		}
	}
	if !sawOpened || !sawUpdated {
		t.Fatalf("expected escalation.opened (%v) and escalation.updated (%v) in Sara's feed", sawOpened, sawUpdated)
	}
}
