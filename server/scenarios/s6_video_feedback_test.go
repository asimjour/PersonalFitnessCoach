package scenarios_test

import (
	"bytes"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/testkit"
)

// TestS6_VideoFeedback verifies Scenario S-6 (docs/spec/07-testing.md §7.3):
// Amir uploads two clips (local storage), completes them, opens a thread with a question ->
// Sara gets signed download URL & downloads bytes -> Sara posts timestamped comments ->
// thread becomes answered -> comments beyond clip duration -> 400 ->
// after 181 days retention deletes videos while comments remain (R-V1 to R-V7).
func TestS6_VideoFeedback(t *testing.T) {
	// Not t.Parallel(): asserts on pg_snapshot_xmin-gated GET /v1/events.
	api := testkit.NewAPI(t)
	sara := api.HumanCoach("sara")
	amir := api.ClientActor("amir")

	var link struct {
		ID string `json:"id"`
	}
	api.DoAs(amir, http.MethodPost, "/v1/me/coach", map[string]any{"coach_id": sara.ID}).DecodeJSON(t, &link)

	uploadClip := func(videoID string, durationMs int, payload []byte) {
		t.Helper()
		resp := api.DoAs(amir, http.MethodPost, "/v1/videos", map[string]any{
			"id":           videoID,
			"content_type": "video/mp4",
			"duration_ms":  durationMs,
			"size_bytes":   len(payload),
		})
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("POST /v1/videos %s: %d (%s)", videoID, resp.StatusCode, string(resp.Body))
		}
		var up struct {
			Upload struct {
				URL     string            `json:"url"`
				Method  string            `json:"method"`
				Headers map[string]string `json:"headers"`
			} `json:"upload"`
		}
		resp.DecodeJSON(t, &up)

		putReq, err := http.NewRequest(up.Upload.Method, up.Upload.URL, bytes.NewReader(payload))
		if err != nil {
			t.Fatalf("build PUT upload: %v", err)
		}
		for k, v := range up.Upload.Headers {
			putReq.Header.Set(k, v)
		}
		putResp, err := api.Client.Do(putReq)
		if err != nil || putResp.StatusCode != http.StatusOK {
			t.Fatalf("PUT upload %s: err=%v resp=%v", videoID, err, putResp)
		}
		putResp.Body.Close()

		comp := api.DoAs(amir, http.MethodPost, "/v1/videos/"+videoID+"/complete", nil)
		if comp.StatusCode != http.StatusOK {
			t.Fatalf("POST /v1/videos/%s/complete: %d (%s)", videoID, comp.StatusCode, string(comp.Body))
		}
	}

	vid1 := "66666666-6666-4666-8666-666666666601"
	vid2 := "66666666-6666-4666-8666-666666666602"
	clip1Bytes := []byte("mp4-clip-1-squat-side-angle")
	clip2Bytes := []byte("mp4-clip-2-squat-front-angle")
	uploadClip(vid1, 15000, clip1Bytes)
	uploadClip(vid2, 12000, clip2Bytes)

	// Open a video thread with both clips and a question (R-V3).
	threadID := "66666666-6666-4666-8666-666666666610"
	thResp := api.DoAs(amir, http.MethodPost, "/v1/links/"+link.ID+"/video-threads", map[string]any{
		"id":        threadID,
		"video_ids": []string{vid1, vid2},
		"question":  "How is my depth on rep 3?",
	})
	if thResp.StatusCode != http.StatusCreated {
		t.Fatalf("create video thread: %d (%s)", thResp.StatusCode, string(thResp.Body))
	}
	var th struct {
		ID     string `json:"id"`
		Status string `json:"status"`
		Videos []struct {
			ID string `json:"id"`
		} `json:"videos"`
	}
	thResp.DecodeJSON(t, &th)
	if th.Status != "open" || len(th.Videos) != 2 {
		t.Fatalf("unexpected thread: %+v", th)
	}

	// Sara gets signed download URL and downloads clip 1 bytes (R-V4).
	dlResp := api.DoAs(sara, http.MethodGet, "/v1/videos/"+vid1+"/download", nil)
	if dlResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /v1/videos/{id}/download: %d (%s)", dlResp.StatusCode, string(dlResp.Body))
	}
	var dl struct {
		URL string `json:"url"`
	}
	dlResp.DecodeJSON(t, &dl)
	getResp, err := api.Client.Get(dl.URL)
	if err != nil || getResp.StatusCode != http.StatusOK {
		t.Fatalf("GET signed download URL: err=%v resp=%v", err, getResp)
	}
	gotBytes, _ := io.ReadAll(getResp.Body)
	getResp.Body.Close()
	if !bytes.Equal(gotBytes, clip1Bytes) {
		t.Fatalf("downloaded clip mismatch: got %q, want %q", gotBytes, clip1Bytes)
	}

	// Comment beyond clip 1's duration_ms (15000) -> 400 (R-V5).
	if resp := api.DoAs(sara, http.MethodPost, "/v1/video-threads/"+threadID+"/comments", map[string]any{
		"video_id":     vid1,
		"timestamp_ms": 15001,
		"body":         "Too late",
	}); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("R-V5 expected 400 for timestamp beyond duration, got %d (%s)", resp.StatusCode, string(resp.Body))
	}

	// Client cannot post timestamped comments (403 per R-X3), only general replies.
	if resp := api.DoAs(amir, http.MethodPost, "/v1/video-threads/"+threadID+"/comments", map[string]any{
		"video_id":     vid1,
		"timestamp_ms": 1000,
		"body":         "Client timestamp",
	}); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("R-X3 expected 403 for client timestamped comment, got %d", resp.StatusCode)
	}

	// Sara posts timestamped comments on both clips -> thread becomes answered (R-V6).
	if resp := api.DoAs(sara, http.MethodPost, "/v1/video-threads/"+threadID+"/comments", map[string]any{
		"video_id":     vid1,
		"timestamp_ms": 4200,
		"body":         "Great depth, keep chest proud",
	}); resp.StatusCode != http.StatusCreated {
		t.Fatalf("post comment 1: %d (%s)", resp.StatusCode, string(resp.Body))
	}
	if resp := api.DoAs(sara, http.MethodPost, "/v1/video-threads/"+threadID+"/comments", map[string]any{
		"video_id":     vid2,
		"timestamp_ms": 2500,
		"body":         "Knees track nicely over toes",
	}); resp.StatusCode != http.StatusCreated {
		t.Fatalf("post comment 2: %d (%s)", resp.StatusCode, string(resp.Body))
	}

	var answered struct {
		Status   string `json:"status"`
		Comments []struct {
			Body string `json:"body"`
		} `json:"comments"`
	}
	api.DoAs(amir, http.MethodGet, "/v1/video-threads/"+threadID, nil).DecodeJSON(t, &answered)
	if answered.Status != "answered" || len(answered.Comments) != 2 {
		t.Fatalf("R-V6 expected thread status=answered with 2 comments, got %+v", answered)
	}

	// Advance clock 181 days -> POST /internal/tick deletes the videos; thread & comments remain (R-V7, R-T1).
	api.Clock.Advance(181 * 24 * time.Hour)
	tickResp := api.Tick()
	if tickResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /internal/tick: %d (%s)", tickResp.StatusCode, string(tickResp.Body))
	}
	var tickRes struct {
		VideosDeleted int `json:"videos_deleted"`
	}
	tickResp.DecodeJSON(t, &tickRes)
	if tickRes.VideosDeleted != 2 {
		t.Fatalf("R-V7 expected tick to delete 2 expired videos, got %d", tickRes.VideosDeleted)
	}
	// Running tick a second time deletes 0 (R-T2).
	var tickRes2 struct {
		VideosDeleted int `json:"videos_deleted"`
	}
	api.Tick().DecodeJSON(t, &tickRes2)
	if tickRes2.VideosDeleted != 0 {
		t.Fatalf("R-T2 expected 0 deleted on second tick, got %d", tickRes2.VideosDeleted)
	}
	if resp := api.DoAs(sara, http.MethodGet, "/v1/videos/"+vid1+"/download", nil); resp.StatusCode != http.StatusGone {
		t.Fatalf("R-V7 expected 410 for deleted video download, got %d", resp.StatusCode)
	}
	var afterRetention struct {
		Videos []struct {
			Status string `json:"status"`
		} `json:"videos"`
		Comments []struct {
			Body string `json:"body"`
		} `json:"comments"`
	}
	api.DoAs(amir, http.MethodGet, "/v1/video-threads/"+threadID, nil).DecodeJSON(t, &afterRetention)
	if len(afterRetention.Comments) != 2 || afterRetention.Videos[0].Status != "deleted" {
		t.Fatalf("R-V7 expected comments preserved and videos status=deleted, got %+v", afterRetention)
	}
}
