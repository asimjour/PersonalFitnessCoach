package httpapi_test

import (
	"bytes"
	"net/http"
	"testing"
	"time"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/testkit"
)

func TestVideosMessagesAndMeetingsAPI_R_V1_to_R_V6_R_C1_R_C2_R_MT1_R_MT2(t *testing.T) {
	t.Parallel()

	api := testkit.NewAPI(t)
	sara := api.HumanCoach("sara")
	asst := api.Assistant("helper", sara)
	amir := api.ClientActor("amir")

	var link struct {
		ID string `json:"id"`
	}
	api.DoAs(amir, http.MethodPost, "/v1/me/coach", map[string]any{"coach_id": sara.ID}).DecodeJSON(t, &link)

	// --- Messages (R-C1, R-C2, R-D1, R-I1) ---
	if resp := api.DoAs(amir, http.MethodPost, "/v1/links/"+link.ID+"/messages", map[string]any{"body": "   "}); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("empty message body expected 400, got %d", resp.StatusCode)
	}
	if resp := api.DoAs(amir, http.MethodPost, "/v1/links/"+link.ID+"/messages", map[string]any{"body": "Hello coach"}); resp.StatusCode != http.StatusCreated {
		t.Fatalf("post message 1: %d (%s)", resp.StatusCode, string(resp.Body))
	}
	api.Clock.Advance(time.Minute)
	if resp := api.DoAs(sara, http.MethodPost, "/v1/links/"+link.ID+"/messages", map[string]any{"body": "Welcome Amir!"}); resp.StatusCode != http.StatusCreated {
		t.Fatalf("post message 2: %d (%s)", resp.StatusCode, string(resp.Body))
	}

	// Paginate messages newest first (R-C1).
	var mp1, mp2 struct {
		Items      []struct{ Body string } `json:"items"`
		NextCursor *string                 `json:"next_cursor"`
	}
	api.DoAs(amir, http.MethodGet, "/v1/links/"+link.ID+"/messages?limit=1", nil).DecodeJSON(t, &mp1)
	if len(mp1.Items) != 1 || mp1.Items[0].Body != "Welcome Amir!" || mp1.NextCursor == nil {
		t.Fatalf("R-C1 messages page 1 = %+v", mp1)
	}
	api.DoAs(amir, http.MethodGet, "/v1/links/"+link.ID+"/messages?limit=1&cursor="+*mp1.NextCursor, nil).DecodeJSON(t, &mp2)
	if len(mp2.Items) != 1 || mp2.Items[0].Body != "Hello coach" {
		t.Fatalf("R-C1 messages page 2 = %+v", mp2)
	}

	// Assistant message becomes draft (202), Sara approves un-edited -> "Drafted by AI, approved by sara".
	mdResp := api.DoAsWithHeaders(asst, http.MethodPost, "/v1/links/"+link.ID+"/messages",
		map[string]string{"X-Draft-Rationale": "Encouragement"},
		map[string]any{"body": "Keep up the great consistency!"})
	if mdResp.StatusCode != http.StatusAccepted {
		t.Fatalf("assistant message expected 202, got %d (%s)", mdResp.StatusCode, string(mdResp.Body))
	}
	var mDraft struct {
		Draft struct{ ID string } `json:"draft"`
	}
	mdResp.DecodeJSON(t, &mDraft)
	mApp := api.DoAs(sara, http.MethodPost, "/v1/drafts/"+mDraft.Draft.ID+"/approve", nil)
	if mApp.StatusCode != http.StatusOK {
		t.Fatalf("approve message draft: %d (%s)", mApp.StatusCode, string(mApp.Body))
	}

	// --- Videos & Threads (R-V1 to R-V6) ---
	// Validation checks.
	if resp := api.DoAs(sara, http.MethodPost, "/v1/videos", map[string]any{
		"id": "55555555-5555-4555-8555-555555555500", "content_type": "video/mp4", "duration_ms": 5000, "size_bytes": 10,
	}); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("coach upload expected 403, got %d", resp.StatusCode)
	}
	if resp := api.DoAs(amir, http.MethodPost, "/v1/videos", map[string]any{
		"id": "55555555-5555-4555-8555-555555555501", "content_type": "image/png", "duration_ms": 5000, "size_bytes": 10,
	}); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad content_type expected 400, got %d", resp.StatusCode)
	}
	if resp := api.DoAs(amir, http.MethodPost, "/v1/videos", map[string]any{
		"id": "55555555-5555-4555-8555-555555555501", "content_type": "video/mp4", "duration_ms": 180001, "size_bytes": 10,
	}); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("duration > 180000 expected 400, got %d", resp.StatusCode)
	}

	// Upload video, check /complete before PUT fails with 400, size mismatch fails with 400, matching PUT succeeds.
	vidID := "55555555-5555-4555-8555-555555555502"
	payload := []byte("0123456789abcdef")
	upResp := api.DoAs(amir, http.MethodPost, "/v1/videos", map[string]any{
		"id": vidID, "content_type": "video/mp4", "duration_ms": 8000, "size_bytes": len(payload),
	})
	if upResp.StatusCode != http.StatusCreated {
		t.Fatalf("create upload: %d (%s)", upResp.StatusCode, string(upResp.Body))
	}
	var up struct {
		Upload struct {
			URL     string            `json:"url"`
			Method  string            `json:"method"`
			Headers map[string]string `json:"headers"`
		} `json:"upload"`
	}
	upResp.DecodeJSON(t, &up)

	if resp := api.DoAs(amir, http.MethodPost, "/v1/videos/"+vidID+"/complete", nil); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("R-V2 complete before upload expected 400, got %d", resp.StatusCode)
	}
	if resp := api.DoAs(sara, http.MethodGet, "/v1/videos/"+vidID+"/download", nil); resp.StatusCode != http.StatusConflict {
		t.Fatalf("download pending video expected 409, got %d", resp.StatusCode)
	}

	// Upload wrong size -> 400, then upload right size -> 200.
	putWrong, _ := http.NewRequest(up.Upload.Method, up.Upload.URL, bytes.NewReader([]byte("short")))
	rW, _ := api.Client.Do(putWrong)
	rW.Body.Close()
	if resp := api.DoAs(amir, http.MethodPost, "/v1/videos/"+vidID+"/complete", nil); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("R-V2 size mismatch expected 400, got %d", resp.StatusCode)
	}
	putRight, _ := http.NewRequest(up.Upload.Method, up.Upload.URL, bytes.NewReader(payload))
	rR, _ := api.Client.Do(putRight)
	rR.Body.Close()
	if resp := api.DoAs(amir, http.MethodPost, "/v1/videos/"+vidID+"/complete", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("R-V2 complete expected 200, got %d (%s)", resp.StatusCode, string(resp.Body))
	}
	// Idempotent /complete -> 200.
	if resp := api.DoAs(amir, http.MethodPost, "/v1/videos/"+vidID+"/complete", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("second complete expected 200, got %d", resp.StatusCode)
	}

	// Open thread, list threads, client general reply, assistant close forbidden, Sara closes thread.
	thID := "55555555-5555-4555-8555-555555555510"
	if resp := api.DoAs(amir, http.MethodPost, "/v1/links/"+link.ID+"/video-threads", map[string]any{
		"id": thID, "video_ids": []string{vidID}, "question": "Thoughts?",
	}); resp.StatusCode != http.StatusCreated {
		t.Fatalf("create thread: %d (%s)", resp.StatusCode, string(resp.Body))
	}
	if resp := api.DoAs(sara, http.MethodGet, "/v1/links/"+link.ID+"/video-threads?status=open", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("list threads: %d (%s)", resp.StatusCode, string(resp.Body))
	}
	if resp := api.DoAs(amir, http.MethodPost, "/v1/video-threads/"+thID+"/comments", map[string]any{
		"id": "55555555-5555-4555-8555-555555555511", "body": "Felt good on set 2",
	}); resp.StatusCode != http.StatusCreated {
		t.Fatalf("client general reply: %d (%s)", resp.StatusCode, string(resp.Body))
	}
	if resp := api.DoAs(asst, http.MethodPost, "/v1/video-threads/"+thID+"/close", nil); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("assistant close thread expected 403, got %d", resp.StatusCode)
	}
	if resp := api.DoAs(sara, http.MethodPost, "/v1/video-threads/"+thID+"/close", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("close thread: %d (%s)", resp.StatusCode, string(resp.Body))
	}
	if resp := api.DoAs(sara, http.MethodPost, "/v1/video-threads/"+thID+"/comments", map[string]any{"body": "Too late"}); resp.StatusCode != http.StatusConflict {
		t.Fatalf("comment on closed thread expected 409, got %d", resp.StatusCode)
	}

	// --- Meetings (R-MT1, R-MT2) ---
	mResp := api.DoAs(amir, http.MethodPost, "/v1/links/"+link.ID+"/meetings", map[string]string{
		"note": "Check-in call", "preferred_times": "Fri afternoon",
	})
	if mResp.StatusCode != http.StatusCreated {
		t.Fatalf("request meeting: %d (%s)", mResp.StatusCode, string(mResp.Body))
	}
	var m struct{ ID string }
	mResp.DecodeJSON(t, &m)

	if resp := api.DoAs(sara, http.MethodGet, "/v1/links/"+link.ID+"/meetings", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("list meetings: %d (%s)", resp.StatusCode, string(resp.Body))
	}
	// Bad Meet URL & past scheduled_at rejected (400).
	if resp := api.DoAs(sara, http.MethodPatch, "/v1/meetings/"+m.ID, map[string]any{
		"action":       "schedule",
		"scheduled_at": api.Clock.Now().UTC().Add(24 * time.Hour).Format(time.RFC3339),
		"meet_url":     "https://zoom.us/j/123",
	}); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("R-MT2 non-Meet URL expected 400, got %d", resp.StatusCode)
	}
	if resp := api.DoAs(sara, http.MethodPatch, "/v1/meetings/"+m.ID, map[string]any{
		"action": "decline",
	}); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("R-MT2 decline without note expected 400, got %d", resp.StatusCode)
	}
	if resp := api.DoAs(sara, http.MethodPatch, "/v1/meetings/"+m.ID, map[string]any{
		"action": "decline",
		"note":   "Out of office Friday, please try Monday",
	}); resp.StatusCode != http.StatusOK {
		t.Fatalf("decline meeting: %d (%s)", resp.StatusCode, string(resp.Body))
	}
	if resp := api.DoAs(sara, http.MethodPatch, "/v1/meetings/"+m.ID, map[string]any{"action": "cancel"}); resp.StatusCode != http.StatusConflict {
		t.Fatalf("cancel already declined meeting expected 409, got %d", resp.StatusCode)
	}
}
