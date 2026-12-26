package httpapi_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/testkit"
)

func TestW3_ListAllVideoThreads_CoachSupervisorAccessAndOrder(t *testing.T) {
	t.Parallel()
	api := testkit.NewAPI(t)

	sara := api.HumanCoach("sara-w3")
	omid := api.HumanCoach("omid-w3")
	max := api.AICoach("Max-w3", &sara)
	amir := api.ClientActor("amir-w3")
	nadia := api.ClientActor("nadia-w3")

	var linkAmir, linkNadia struct {
		ID string `json:"id"`
	}
	resp := api.DoAs(amir, http.MethodPost, "/v1/me/coach", map[string]any{"coach_id": sara.ID})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("link amir: %d (%s)", resp.StatusCode, string(resp.Body))
	}
	resp.DecodeJSON(t, &linkAmir)

	resp = api.DoAs(nadia, http.MethodPost, "/v1/me/coach", map[string]any{"coach_id": max.ID})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("link nadia: %d (%s)", resp.StatusCode, string(resp.Body))
	}
	resp.DecodeJSON(t, &linkNadia)

	// Amir uploads a video and opens a thread; Sara answers it.
	v1 := uuid.NewString()
	resp = api.DoAs(amir, http.MethodPost, "/v1/videos", map[string]any{
		"id":           v1,
		"content_type": "video/mp4",
		"duration_ms":  4000,
		"size_bytes":   100,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create video 1: %d (%s)", resp.StatusCode, string(resp.Body))
	}

	t1 := uuid.NewString()
	resp = api.DoAs(amir, http.MethodPost, "/v1/links/"+linkAmir.ID+"/video-threads", map[string]any{
		"id":        t1,
		"video_ids": []string{v1},
		"question":  "Squat form",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create thread 1: %d (%s)", resp.StatusCode, string(resp.Body))
	}

	resp = api.DoAs(sara, http.MethodPost, "/v1/video-threads/"+t1+"/comments", map[string]any{
		"video_id":     v1,
		"timestamp_ms": 1500,
		"body":         "Looks great",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("comment thread 1: %d (%s)", resp.StatusCode, string(resp.Body))
	}

	// Advance clock; Nadia opens an open (waiting) thread on supervised AI coach link.
	api.Clock.Advance(2 * time.Minute)
	v2 := uuid.NewString()
	resp = api.DoAs(nadia, http.MethodPost, "/v1/videos", map[string]any{
		"id":           v2,
		"content_type": "video/quicktime",
		"duration_ms":  3000,
		"size_bytes":   200,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create video 2: %d (%s)", resp.StatusCode, string(resp.Body))
	}

	t2 := uuid.NewString()
	resp = api.DoAs(nadia, http.MethodPost, "/v1/links/"+linkNadia.ID+"/video-threads", map[string]any{
		"id":        t2,
		"video_ids": []string{v2},
		"question":  "Deadlift check",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create thread 2: %d (%s)", resp.StatusCode, string(resp.Body))
	}

	// Client is forbidden on cross-client endpoint.
	resp = api.DoAs(amir, http.MethodGet, "/v1/video-threads", nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("client GET /v1/video-threads = %d, want 403", resp.StatusCode)
	}

	// Sara sees both (open waiting thread first, then answered).
	resp = api.DoAs(sara, http.MethodGet, "/v1/video-threads", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("sara GET /v1/video-threads = %d (%s)", resp.StatusCode, string(resp.Body))
	}
	var page struct {
		Items []struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"items"`
	}
	resp.DecodeJSON(t, &page)
	if len(page.Items) != 2 {
		t.Fatalf("expected 2 threads for Sara, got %d", len(page.Items))
	}
	if page.Items[0].ID != t2 || page.Items[0].Status != "open" {
		t.Fatalf("expected open thread t2 first, got %+v", page.Items[0])
	}
	if page.Items[1].ID != t1 || page.Items[1].Status != "answered" {
		t.Fatalf("expected answered thread t1 second, got %+v", page.Items[1])
	}

	// Status filter works.
	resp = api.DoAs(sara, http.MethodGet, "/v1/video-threads?status=open", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("sara GET /v1/video-threads?status=open = %d", resp.StatusCode)
	}
	resp.DecodeJSON(t, &page)
	if len(page.Items) != 1 || page.Items[0].ID != t2 {
		t.Fatalf("expected 1 open thread t2, got %+v", page.Items)
	}

	// Unrelated coach sees none.
	resp = api.DoAs(omid, http.MethodGet, "/v1/video-threads", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("omid GET /v1/video-threads = %d", resp.StatusCode)
	}
	resp.DecodeJSON(t, &page)
	if len(page.Items) != 0 {
		t.Fatalf("expected 0 threads for Omid, got %d", len(page.Items))
	}
}
