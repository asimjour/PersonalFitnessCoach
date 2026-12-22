package scenarios_test

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/events"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/testkit"
)

// TestS9_InactivityAndBriefing verifies Scenario S-9 (docs/spec/07-testing.md §7.3):
//   - POST /internal/tick requires X-Tick-Secret (401 without).
//   - Advance 8 days with no client activity -> client.inactive emitted once; ticking twice produces 0 duplicates (R-T1, R-T2).
//   - Scheduled session reveal emits session.revealed once after 24h; briefing.ready emits once per coach local day after 07:00.
//   - GET /v1/coach/briefing returns items in strict R-B2 priority order:
//     escalation -> pain_checkin -> waiting_video_thread -> waiting_message -> pending_draft -> low_queue -> inactive_client,
//     plus event_counts since ?since= (R-B1, R-B2).
func TestS9_InactivityAndBriefing(t *testing.T) {
	// Not t.Parallel(): asserts on pg_snapshot_xmin-gated GET /v1/events.
	api := testkit.NewAPI(t)
	sara := api.HumanCoach("sara")
	asst := api.Assistant("helper", sara)
	amir := api.ClientActor("amir")
	nina := api.ClientActor("nina")

	// Unauthorized tick rejected with 401.
	if resp := api.Do(http.MethodPost, "/internal/tick", nil); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("tick without secret expected 401, got %d", resp.StatusCode)
	}
	// Client forbidden from GET /v1/coach/briefing.
	if resp := api.DoAs(amir, http.MethodGet, "/v1/coach/briefing", nil); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("client briefing expected 403, got %d", resp.StatusCode)
	}

	// Link both Amir and Nina to Sara.
	var linkAmir, linkNina struct {
		ID string `json:"id"`
	}
	api.DoAs(amir, http.MethodPost, "/v1/me/coach", map[string]any{"coach_id": sara.ID}).DecodeJSON(t, &linkAmir)
	api.DoAs(nina, http.MethodPost, "/v1/me/coach", map[string]any{"coach_id": sara.ID}).DecodeJSON(t, &linkNina)

	// Advance 8 days with zero activity from Nina -> tick emits client.inactive once and briefing.ready once.
	api.Clock.Advance(8 * 24 * time.Hour)

	var tick1, tick2 struct {
		SessionsRevealed int `json:"sessions_revealed"`
		ClientsInactive  int `json:"clients_inactive"`
		VideosDeleted    int `json:"videos_deleted"`
		BriefingsReady   int `json:"briefings_ready"`
	}
	resp1 := api.Tick()
	if resp1.StatusCode != http.StatusOK {
		t.Fatalf("tick 1: %d (%s)", resp1.StatusCode, string(resp1.Body))
	}
	resp1.DecodeJSON(t, &tick1)
	if tick1.ClientsInactive != 2 || tick1.BriefingsReady < 1 {
		t.Fatalf("R-T1 expected 2 inactive clients and >=1 briefing.ready on tick 1, got %+v", tick1)
	}

	// R-T2: running tick a second time immediately produces ZERO duplicate events!
	resp2 := api.Tick()
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("tick 2: %d (%s)", resp2.StatusCode, string(resp2.Body))
	}
	resp2.DecodeJSON(t, &tick2)
	if tick2.ClientsInactive != 0 || tick2.SessionsRevealed != 0 || tick2.VideosDeleted != 0 || tick2.BriefingsReady != 0 {
		t.Fatalf("R-T2 expected all zero counts on immediate second tick, got %+v", tick2)
	}

	// Verify Nina's inactive alert appeared exactly once in Sara's event feed.
	saraEvents := api.Events(sara, "")
	ninaInactiveEvents := 0
	briefingEvents := 0
	for _, ev := range saraEvents.Events {
		if ev.Type == events.TypeClientInactive && ev.LinkID != nil && *ev.LinkID == linkNina.ID {
			ninaInactiveEvents++
		}
		if ev.Type == events.TypeBriefingReady && ev.Subject.ID != nil && *ev.Subject.ID == sara.ID {
			briefingEvents++
		}
	}
	if ninaInactiveEvents != 1 || briefingEvents != 1 {
		t.Fatalf("expected 1 client.inactive for Nina (%d) and 1 briefing.ready for Sara (%d)", ninaInactiveEvents, briefingEvents)
	}

	// Now create all 7 briefing categories across Amir (active today) + Nina (inactive 8 days):
	// 1. Create 5 sessions for Amir (5th hidden -> completing session 1 triggers queue.low + scheduled 24h reveal).
	var exPage struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	api.DoAs(sara, http.MethodGet, "/v1/exercises?limit=1", nil).DecodeJSON(t, &exPage)
	exID := exPage.Items[0].ID

	sessIDs := make([]string, 5)
	for i := range 5 {
		var s struct{ ID string }
		api.DoAs(sara, http.MethodPost, "/v1/links/"+linkAmir.ID+"/sessions", map[string]any{
			"title": fmt.Sprintf("S9 Session %d", i+1),
			"exercises": []map[string]any{
				{"exercise_id": exID, "target_sets": 3, "target_reps": "5", "target_weight_kg": 80},
			},
		}).DecodeJSON(t, &s)
		sessIDs[i] = s.ID
	}

	// Complete session 1 + submit pain check-in -> creates:
	//   - low_queue on Amir's link (0 hidden remaining)
	//   - open pain escalation assigned to Sara
	//   - pain_checkin within 48h
	//   - scheduled 5th session revealing at +24h
	logID := "99999999-9999-4999-8999-999999999901"
	api.DoAs(amir, http.MethodPost, "/v1/sessions/"+sessIDs[0]+"/log", map[string]any{
		"id":           logID,
		"completed_at": api.Clock.Now().UTC().Format(time.RFC3339),
		"sets": []map[string]any{
			{"id": "99999999-9999-4999-8999-999999999902", "exercise_id": exID, "set_number": 1, "reps": 5, "weight_kg": 80},
		},
	})
	api.DoAs(amir, http.MethodPost, "/v1/session-logs/"+logID+"/check-in", map[string]any{
		"id":         "99999999-9999-4999-8999-999999999903",
		"effort":     9,
		"feeling":    2,
		"pain":       true,
		"pain_areas": []string{"shoulder_right"},
		"note":       "Pinch on overhead press",
	})

	// Open a waiting video thread from Amir.
	vidID := "99999999-9999-4999-8999-999999999910"
	api.DoAs(amir, http.MethodPost, "/v1/videos", map[string]any{
		"id": vidID, "content_type": "video/mp4", "duration_ms": 10000, "size_bytes": 500,
	})
	api.DoAs(amir, http.MethodPost, "/v1/links/"+linkAmir.ID+"/video-threads", map[string]any{
		"id": "99999999-9999-4999-8999-999999999911", "video_ids": []string{vidID}, "question": "Check my shoulder angle",
	})

	// Send a waiting client message from Amir.
	api.DoAs(amir, http.MethodPost, "/v1/links/"+linkAmir.ID+"/messages", map[string]any{
		"body": "Should I skip overhead pressing this week?",
	})

	// Assistant creates a pending draft on Amir's link.
	api.DoAs(asst, http.MethodPost, "/v1/links/"+linkAmir.ID+"/messages", map[string]any{
		"body": "Let's swap to landmine press until Sara reviews.",
	})

	// Advance 25 hours and run tick -> scheduled session 5 emits session.revealed once!
	api.Clock.Advance(25 * time.Hour)
	var tick3, tick4 struct {
		SessionsRevealed int `json:"sessions_revealed"`
	}
	api.Tick().DecodeJSON(t, &tick3)
	if tick3.SessionsRevealed != 1 {
		t.Fatalf("R-T1 expected 1 session.revealed after 25h, got %d", tick3.SessionsRevealed)
	}
	api.Tick().DecodeJSON(t, &tick4)
	if tick4.SessionsRevealed != 0 {
		t.Fatalf("R-T2 expected 0 session.revealed on repeat tick, got %d", tick4.SessionsRevealed)
	}

	// Fetch Sara's daily briefing and verify strict R-B2 ordering across all 7 categories!
	bResp := api.DoAs(sara, http.MethodGet, "/v1/coach/briefing", nil)
	if bResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /v1/coach/briefing: %d (%s)", bResp.StatusCode, string(bResp.Body))
	}
	var brief struct {
		Items []struct {
			Kind       string `json:"kind"`
			LinkID     string `json:"link_id"`
			ClientName string `json:"client_name"`
			Summary    string `json:"summary"`
		} `json:"items"`
		EventCounts map[string]int `json:"event_counts"`
	}
	bResp.DecodeJSON(t, &brief)

	expectedOrder := []string{
		"escalation",
		"pain_checkin",
		"waiting_video_thread",
		"waiting_message",
		"pending_draft",
		"low_queue",
		"inactive_client",
	}
	orderRank := map[string]int{}
	for i, k := range expectedOrder {
		orderRank[k] = i
	}
	seen := map[string]bool{}
	lastRank := -1
	for _, it := range brief.Items {
		r, ok := orderRank[it.Kind]
		if !ok {
			t.Fatalf("unexpected briefing item kind %q", it.Kind)
		}
		if r < lastRank {
			t.Fatalf("R-B2 briefing items out of order: saw %q after rank %d (all items: %+v)", it.Kind, lastRank, brief.Items)
		}
		lastRank = r
		seen[it.Kind] = true
	}
	for _, k := range expectedOrder {
		if !seen[k] {
			t.Fatalf("R-B1 missing expected briefing category %q (got items: %+v)", k, brief.Items)
		}
	}
	if brief.EventCounts["session.revealed"] < 1 {
		t.Fatalf("R-B1 expected session.revealed in event_counts, got %+v", brief.EventCounts)
	}
}
