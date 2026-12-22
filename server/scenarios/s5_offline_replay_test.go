package scenarios_test

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/testkit"
)

// TestS5_OfflineReplay_LogsAndCheckIns verifies Scenario S-5 for S3 (docs/spec/07-testing.md §7.3,
// rules R-I1, R-L1, R-Q2): replaying identical session logs and check-ins returns 200 without
// duplicating data; same id with different content returns 409; an offline log with completed_at
// 2 days ago applies R-Q2 from completed_at so the revealed session is visible immediately.
func TestS5_OfflineReplay_LogsAndCheckIns(t *testing.T) {
	// Not t.Parallel(): asserts on event counts via GET /v1/events.
	api := testkit.NewAPI(t)
	sara := api.HumanCoach("sara")
	amir := api.ClientActor("amir")

	linkResp := api.DoAs(amir, http.MethodPost, "/v1/me/coach", map[string]any{"coach_id": sara.ID})
	var link struct {
		ID string `json:"id"`
	}
	linkResp.DecodeJSON(t, &link)

	exResp := api.DoAs(sara, http.MethodGet, "/v1/exercises?q=Overhead%20Press", nil)
	var exPage struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	exResp.DecodeJSON(t, &exPage)
	pressID := exPage.Items[0].ID

	// Create 5 sessions so session 5 starts hidden.
	sessionIDs := make([]string, 5)
	for i := range 5 {
		resp := api.DoAs(sara, http.MethodPost, "/v1/links/"+link.ID+"/sessions", map[string]any{
			"title": fmt.Sprintf("Workout %d", i+1),
		})
		var s struct {
			ID string `json:"id"`
		}
		resp.DecodeJSON(t, &s)
		sessionIDs[i] = s.ID
	}

	// Offline session log completed 2 days ago: R-Q2 reveals session 5 at (now - 48h) + 24h = now - 24h (already visible!).
	twoDaysAgo := api.Clock.Now().UTC().Add(-48 * time.Hour)
	logID := "22222222-2222-4222-8222-222222222201"
	logBody := map[string]any{
		"id":           logID,
		"completed_at": twoDaysAgo.Format(time.RFC3339),
		"notes":        "Done offline",
		"sets": []map[string]any{
			{"id": "22222222-2222-4222-8222-222222222301", "exercise_id": pressID, "set_number": 1, "reps": 5, "weight_kg": 60},
		},
	}

	r1 := api.DoAs(amir, http.MethodPost, "/v1/sessions/"+sessionIDs[0]+"/log", logBody)
	if r1.StatusCode != http.StatusCreated {
		t.Fatalf("first log expected 201, got %d (%s)", r1.StatusCode, string(r1.Body))
	}

	// Because completed_at was 2 days ago, session 5's visible_from is 1 day ago -> Amir IMMEDIATELY sees 4 visible!
	mySessResp := api.DoAs(amir, http.MethodGet, "/v1/me/sessions", nil)
	var mySess struct {
		Sessions     []map[string]any `json:"sessions"`
		NextRevealAt *time.Time       `json:"next_reveal_at"`
	}
	mySessResp.DecodeJSON(t, &mySess)
	if len(mySess.Sessions) != 4 || mySess.NextRevealAt != nil {
		t.Fatalf("S-5 offline log (2d ago) should reveal immediately: got %d visible, next_reveal_at=%v", len(mySess.Sessions), mySess.NextRevealAt)
	}

	// Capture event count before replay.
	beforeReplay := api.Events(amir, "")

	// Replay identical session log -> 200 OK, zero new events!
	r2 := api.DoAs(amir, http.MethodPost, "/v1/sessions/"+sessionIDs[0]+"/log", logBody)
	if r2.StatusCode != http.StatusOK {
		t.Fatalf("R-I1 replay log expected 200, got %d (%s)", r2.StatusCode, string(r2.Body))
	}
	afterReplay := api.Events(amir, beforeReplay.NextCursor)
	if len(afterReplay.Events) != 0 {
		t.Fatalf("R-I1 replay emitted unexpected events: %+v", afterReplay.Events)
	}

	// Same log id with different notes -> 409 conflict!
	modifiedLog := map[string]any{
		"id":           logID,
		"completed_at": twoDaysAgo.Format(time.RFC3339),
		"notes":        "Tampered notes",
		"sets": []map[string]any{
			{"id": "22222222-2222-4222-8222-222222222301", "exercise_id": pressID, "set_number": 1, "reps": 5, "weight_kg": 60},
		},
	}
	if resp := api.DoAs(amir, http.MethodPost, "/v1/sessions/"+sessionIDs[0]+"/log", modifiedLog); resp.StatusCode != http.StatusConflict {
		t.Fatalf("R-I1 mismatched log replay expected 409, got %d", resp.StatusCode)
	}

	// Check-in idempotent replay: 201 first, 200 second, 409 on content mismatch.
	ciBody := map[string]any{
		"id":      "22222222-2222-4222-8222-222222222401",
		"effort":  8,
		"feeling": 4,
		"pain":    false,
		"note":    "Good session",
	}
	if resp := api.DoAs(amir, http.MethodPost, "/v1/session-logs/"+logID+"/check-in", ciBody); resp.StatusCode != http.StatusCreated {
		t.Fatalf("first check-in expected 201, got %d (%s)", resp.StatusCode, string(resp.Body))
	}
	if resp := api.DoAs(amir, http.MethodPost, "/v1/session-logs/"+logID+"/check-in", ciBody); resp.StatusCode != http.StatusOK {
		t.Fatalf("R-I1 replay check-in expected 200, got %d (%s)", resp.StatusCode, string(resp.Body))
	}
	ciConflict := map[string]any{
		"id":      "22222222-2222-4222-8222-222222222401",
		"effort":  9,
		"feeling": 4,
		"pain":    false,
		"note":    "Good session",
	}
	if resp := api.DoAs(amir, http.MethodPost, "/v1/session-logs/"+logID+"/check-in", ciConflict); resp.StatusCode != http.StatusConflict {
		t.Fatalf("R-I1 mismatched check-in expected 409, got %d", resp.StatusCode)
	}

	// Message idempotent replay: 201 first, 200 second, 409 on content mismatch (R-I1).
	msgID := "22222222-2222-4222-8222-222222222501"
	msgBody := map[string]any{"id": msgID, "body": "Offline message"}
	if resp := api.DoAs(amir, http.MethodPost, "/v1/links/"+link.ID+"/messages", msgBody); resp.StatusCode != http.StatusCreated {
		t.Fatalf("first message expected 201, got %d (%s)", resp.StatusCode, string(resp.Body))
	}
	if resp := api.DoAs(amir, http.MethodPost, "/v1/links/"+link.ID+"/messages", msgBody); resp.StatusCode != http.StatusOK {
		t.Fatalf("R-I1 replay message expected 200, got %d (%s)", resp.StatusCode, string(resp.Body))
	}
	if resp := api.DoAs(amir, http.MethodPost, "/v1/links/"+link.ID+"/messages", map[string]any{"id": msgID, "body": "Modified"}); resp.StatusCode != http.StatusConflict {
		t.Fatalf("R-I1 mismatched message expected 409, got %d", resp.StatusCode)
	}

	// Video + VideoThread idempotent replay: 201 first, 200 second, 409 on content mismatch (R-I1).
	vidID := "22222222-2222-4222-8222-222222222601"
	vidBody := map[string]any{"id": vidID, "content_type": "video/mp4", "duration_ms": 10000, "size_bytes": 1234}
	if resp := api.DoAs(amir, http.MethodPost, "/v1/videos", vidBody); resp.StatusCode != http.StatusCreated {
		t.Fatalf("first video expected 201, got %d (%s)", resp.StatusCode, string(resp.Body))
	}
	if resp := api.DoAs(amir, http.MethodPost, "/v1/videos", vidBody); resp.StatusCode != http.StatusOK {
		t.Fatalf("R-I1 replay video expected 200, got %d (%s)", resp.StatusCode, string(resp.Body))
	}
	if resp := api.DoAs(amir, http.MethodPost, "/v1/videos", map[string]any{"id": vidID, "content_type": "video/mp4", "duration_ms": 9999, "size_bytes": 1234}); resp.StatusCode != http.StatusConflict {
		t.Fatalf("R-I1 mismatched video expected 409, got %d", resp.StatusCode)
	}

	thID := "22222222-2222-4222-8222-222222222701"
	thBody := map[string]any{"id": thID, "video_ids": []string{vidID}, "question": "Check form"}
	if resp := api.DoAs(amir, http.MethodPost, "/v1/links/"+link.ID+"/video-threads", thBody); resp.StatusCode != http.StatusCreated {
		t.Fatalf("first thread expected 201, got %d (%s)", resp.StatusCode, string(resp.Body))
	}
	if resp := api.DoAs(amir, http.MethodPost, "/v1/links/"+link.ID+"/video-threads", thBody); resp.StatusCode != http.StatusOK {
		t.Fatalf("R-I1 replay thread expected 200, got %d (%s)", resp.StatusCode, string(resp.Body))
	}
	if resp := api.DoAs(amir, http.MethodPost, "/v1/links/"+link.ID+"/video-threads", map[string]any{"id": thID, "video_ids": []string{vidID}, "question": "Changed"}); resp.StatusCode != http.StatusConflict {
		t.Fatalf("R-I1 mismatched thread expected 409, got %d", resp.StatusCode)
	}
}
