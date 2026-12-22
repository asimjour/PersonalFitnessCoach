package httpapi_test

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/testkit"
)

func TestSessionsLoggingAndProgress_R_Q1_to_R_Q11_R_L1_to_R_L6_R_PR1(t *testing.T) {
	t.Parallel()

	api := testkit.NewAPI(t)
	sara := api.HumanCoach("sara")
	amir := api.ClientActor("amir")
	zara := api.ClientActor("zara")

	// Link Amir and Zara to Sara.
	linkAmirResp := api.DoAs(amir, http.MethodPost, "/v1/me/coach", map[string]any{"coach_id": sara.ID})
	var linkAmir struct {
		ID string `json:"id"`
	}
	linkAmirResp.DecodeJSON(t, &linkAmir)

	linkZaraResp := api.DoAs(zara, http.MethodPost, "/v1/me/coach", map[string]any{"coach_id": sara.ID})
	var linkZara struct {
		ID string `json:"id"`
	}
	linkZaraResp.DecodeJSON(t, &linkZara)

	exResp := api.DoAs(sara, http.MethodGet, "/v1/exercises?q=Back%20Squat", nil)
	var exPage struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	exResp.DecodeJSON(t, &exPage)
	squatID := exPage.Items[0].ID

	// Create 5 sessions for Amir: 1..4 visible, 5 hidden.
	sessIDs := make([]string, 5)
	for i := range 5 {
		resp := api.DoAs(sara, http.MethodPost, "/v1/links/"+linkAmir.ID+"/sessions", map[string]any{
			"title": fmt.Sprintf("Day %d", i+1),
			"exercises": []map[string]any{
				{"exercise_id": squatID, "target_sets": 3, "target_reps": "5", "target_weight_kg": 100},
			},
		})
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("create session %d: %d (%s)", i+1, resp.StatusCode, string(resp.Body))
		}
		var s struct {
			ID         string `json:"id"`
			Provenance struct {
				Label string `json:"label"`
			} `json:"provenance"`
		}
		resp.DecodeJSON(t, &s)
		if s.Provenance.Label != "sara" {
			t.Fatalf("R-P3 expected provenance label 'sara', got %q", s.Provenance.Label)
		}
		sessIDs[i] = s.ID
	}

	// Coach lists all 5 sessions with visibility; client gets 403 on link sessions & 404 on hidden session 5 (R-Q5, R-X4).
	coachList := api.DoAs(sara, http.MethodGet, "/v1/links/"+linkAmir.ID+"/sessions?status=queued", nil)
	if coachList.StatusCode != http.StatusOK {
		t.Fatalf("GET /v1/links/{id}/sessions: %d (%s)", coachList.StatusCode, string(coachList.Body))
	}
	if resp := api.DoAs(amir, http.MethodGet, "/v1/links/"+linkAmir.ID+"/sessions", nil); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("R-X4 expected 403 for client listing all link sessions, got %d", resp.StatusCode)
	}
	if resp := api.DoAs(amir, http.MethodGet, "/v1/sessions/"+sessIDs[4], nil); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("R-Q5/R-X4 expected 404 for client reading hidden session, got %d", resp.StatusCode)
	}
	if resp := api.DoAs(amir, http.MethodGet, "/v1/sessions/"+sessIDs[0], nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for client reading visible session, got %d", resp.StatusCode)
	}

	// R-Q4 reorder: reverse order; session 5 remains hidden, 1..4 remain visible.
	rev := []string{sessIDs[4], sessIDs[3], sessIDs[2], sessIDs[1], sessIDs[0]}
	if resp := api.DoAs(sara, http.MethodPut, "/v1/links/"+linkAmir.ID+"/sessions/order", map[string]any{"session_ids": rev}); resp.StatusCode != http.StatusOK {
		t.Fatalf("R-Q4 reorder: %d (%s)", resp.StatusCode, string(resp.Body))
	}
	if resp := api.DoAs(sara, http.MethodPut, "/v1/links/"+linkAmir.ID+"/sessions/order", map[string]any{"session_ids": sessIDs[:2]}); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 on incomplete reorder permutation, got %d", resp.StatusCode)
	}

	// R-Q11 copy session 0 to Zara's link.
	copyResp := api.DoAs(sara, http.MethodPost, "/v1/sessions/"+sessIDs[0]+"/copy", map[string]string{"link_id": linkZara.ID})
	if copyResp.StatusCode != http.StatusCreated {
		t.Fatalf("R-Q11 copy session: %d (%s)", copyResp.StatusCode, string(copyResp.Body))
	}

	// R-Q3 delete session 3 -> session 5 becomes visible immediately!
	if resp := api.DoAs(sara, http.MethodDelete, "/v1/sessions/"+sessIDs[3], nil); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE session: %d", resp.StatusCode)
	}
	if resp := api.DoAs(amir, http.MethodGet, "/v1/sessions/"+sessIDs[4], nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("R-Q3 expected session 5 visible immediately after delete, got %d", resp.StatusCode)
	}

	// R-L2 skip session 2 -> R-Q6 forbids editing or deleting skipped session (409).
	if resp := api.DoAs(amir, http.MethodPost, "/v1/sessions/"+sessIDs[2]+"/skip", map[string]string{"reason": "travel"}); resp.StatusCode != http.StatusOK {
		t.Fatalf("R-L2 skip: %d (%s)", resp.StatusCode, string(resp.Body))
	}
	if resp := api.DoAs(sara, http.MethodPatch, "/v1/sessions/"+sessIDs[2], map[string]any{"title": "Nope"}); resp.StatusCode != http.StatusConflict {
		t.Fatalf("R-Q6 expected 409 editing skipped session, got %d", resp.StatusCode)
	}
	if resp := api.DoAs(sara, http.MethodDelete, "/v1/sessions/"+sessIDs[2], nil); resp.StatusCode != http.StatusConflict {
		t.Fatalf("R-Q6 expected 409 deleting skipped session, got %d", resp.StatusCode)
	}

	// R-L1 future completed_at rejected with 400.
	futureTS := api.Clock.Now().UTC().Add(time.Hour).Format(time.RFC3339)
	if resp := api.DoAs(amir, http.MethodPost, "/v1/sessions/"+sessIDs[0]+"/log", map[string]any{
		"id":           "33333333-3333-4333-8333-333333333301",
		"completed_at": futureTS,
	}); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("R-L1 expected 400 for future completed_at, got %d", resp.StatusCode)
	}

	// Log session 0 & session 1 on two different days to test history + progress (R-PR1).
	log1ID := "33333333-3333-4333-8333-333333333301"
	if resp := api.DoAs(amir, http.MethodPost, "/v1/sessions/"+sessIDs[0]+"/log", map[string]any{
		"id":           log1ID,
		"completed_at": api.Clock.Now().UTC().Format(time.RFC3339),
		"sets": []map[string]any{
			{"id": "33333333-3333-4333-8333-333333333401", "exercise_id": squatID, "set_number": 1, "reps": 5, "weight_kg": 100, "rpe": 8.0},
		},
	}); resp.StatusCode != http.StatusCreated {
		t.Fatalf("log1: %d (%s)", resp.StatusCode, string(resp.Body))
	}

	// R-L4 check-in pain validation.
	if resp := api.DoAs(amir, http.MethodPost, "/v1/session-logs/"+log1ID+"/check-in", map[string]any{
		"id": "33333333-3333-4333-8333-333333333501", "effort": 8, "feeling": 4, "pain": true, "pain_areas": []string{},
	}); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("R-L4 pain=true with empty areas expected 400, got %d", resp.StatusCode)
	}
	if resp := api.DoAs(amir, http.MethodPost, "/v1/session-logs/"+log1ID+"/check-in", map[string]any{
		"id": "33333333-3333-4333-8333-333333333501", "effort": 8, "feeling": 4, "pain": true, "pain_areas": []string{"invalid_area"},
	}); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("R-L4 unknown pain area expected 400, got %d", resp.StatusCode)
	}
	if resp := api.DoAs(amir, http.MethodPost, "/v1/session-logs/"+log1ID+"/check-in", map[string]any{
		"id": "33333333-3333-4333-8333-333333333501", "effort": 8, "feeling": 4, "pain": true, "pain_areas": []string{"knee_left"}, "note": "slight tweak",
	}); resp.StatusCode != http.StatusCreated {
		t.Fatalf("valid pain check-in expected 201, got %d (%s)", resp.StatusCode, string(resp.Body))
	}

	// Advance 2 days, log session 1 with heavier weight; check-in after 8 days -> 409 (R-L3).
	api.Clock.Advance(48 * time.Hour)
	log2ID := "33333333-3333-4333-8333-333333333302"
	if resp := api.DoAs(amir, http.MethodPost, "/v1/sessions/"+sessIDs[1]+"/log", map[string]any{
		"id":           log2ID,
		"completed_at": api.Clock.Now().UTC().Format(time.RFC3339),
		"sets": []map[string]any{
			{"id": "33333333-3333-4333-8333-333333333402", "exercise_id": squatID, "set_number": 1, "reps": 5, "weight_kg": 110},
		},
	}); resp.StatusCode != http.StatusCreated {
		t.Fatalf("log2: %d (%s)", resp.StatusCode, string(resp.Body))
	}

	api.Clock.Advance(8 * 24 * time.Hour)
	if resp := api.DoAs(amir, http.MethodPost, "/v1/session-logs/"+log2ID+"/check-in", map[string]any{
		"id": "33333333-3333-4333-8333-333333333502", "effort": 7, "feeling": 4, "pain": false,
	}); resp.StatusCode != http.StatusConflict {
		t.Fatalf("R-L3 check-in after 7 days expected 409, got %d", resp.StatusCode)
	}

	// History pagination (newest first).
	h1 := api.DoAs(sara, http.MethodGet, "/v1/links/"+linkAmir.ID+"/history?limit=1", nil)
	if h1.StatusCode != http.StatusOK {
		t.Fatalf("GET history: %d (%s)", h1.StatusCode, string(h1.Body))
	}
	var hp1 struct {
		Items []struct {
			Log struct {
				ID string `json:"id"`
			} `json:"log"`
		} `json:"items"`
		NextCursor *string `json:"next_cursor"`
	}
	h1.DecodeJSON(t, &hp1)
	if len(hp1.Items) != 1 || hp1.Items[0].Log.ID != log2ID || hp1.NextCursor == nil {
		t.Fatalf("history page 1 mismatch: %+v", hp1)
	}

	// Progress report R-PR1.
	progResp := api.DoAs(amir, http.MethodGet, "/v1/links/"+linkAmir.ID+"/progress?exercise_id="+squatID, nil)
	if progResp.StatusCode != http.StatusOK {
		t.Fatalf("GET progress: %d (%s)", progResp.StatusCode, string(progResp.Body))
	}
	var prog struct {
		Days    []map[string]any `json:"days"`
		Records struct {
			HeaviestWeight *struct {
				WeightKg float64 `json:"weight_kg"`
			} `json:"heaviest_weight"`
		} `json:"records"`
	}
	progResp.DecodeJSON(t, &prog)
	if len(prog.Days) != 2 || prog.Records.HeaviestWeight == nil || prog.Records.HeaviestWeight.WeightKg != 110 {
		t.Fatalf("R-PR1 progress mismatch: %+v", prog)
	}
}

func TestClientProfile_R_CP1_to_R_CP5(t *testing.T) {
	t.Parallel()

	api := testkit.NewAPI(t)
	sara := api.HumanCoach("sara")
	amir := api.ClientActor("amir")

	linkResp := api.DoAs(amir, http.MethodPost, "/v1/me/coach", map[string]any{"coach_id": sara.ID})
	var link struct {
		ID string `json:"id"`
	}
	linkResp.DecodeJSON(t, &link)

	// Initial GET returns version 0 with empty strings.
	p0 := api.DoAs(amir, http.MethodGet, "/v1/links/"+link.ID+"/profile", nil)
	if p0.StatusCode != http.StatusOK {
		t.Fatalf("GET profile v0: %d (%s)", p0.StatusCode, string(p0.Body))
	}
	var pv struct {
		Version    int    `json:"version"`
		Goals      string `json:"goals"`
		Summary    string `json:"summary"`
		Provenance struct {
			Label string `json:"label"`
		} `json:"provenance"`
	}
	p0.DecodeJSON(t, &pv)
	if pv.Version != 0 || pv.Provenance.Label != "Spotter" {
		t.Fatalf("expected version 0 / Spotter provenance, got %+v", pv)
	}

	// R-CP3: client cannot write summary -> 403.
	if resp := api.DoAs(amir, http.MethodPatch, "/v1/links/"+link.ID+"/profile", map[string]any{
		"base_version": 0,
		"summary":      "I am awesome",
	}); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("R-CP3 expected 403 for client writing summary, got %d", resp.StatusCode)
	}

	// R-CP1: client writes goals (v0 -> v1).
	p1 := api.DoAs(amir, http.MethodPatch, "/v1/links/"+link.ID+"/profile", map[string]any{
		"base_version": 0,
		"goals":        "Squat 140 kg",
	})
	if p1.StatusCode != http.StatusOK {
		t.Fatalf("PATCH profile v1: %d (%s)", p1.StatusCode, string(p1.Body))
	}

	// R-CP4: stale base_version 0 returns 409.
	if resp := api.DoAs(sara, http.MethodPatch, "/v1/links/"+link.ID+"/profile", map[string]any{
		"base_version": 0,
		"summary":      "Stale write",
	}); resp.StatusCode != http.StatusConflict {
		t.Fatalf("R-CP4 expected 409 on stale base_version, got %d", resp.StatusCode)
	}

	// R-CP2: coach writes summary (v1 -> v2), preserving client's goals.
	p2 := api.DoAs(sara, http.MethodPatch, "/v1/links/"+link.ID+"/profile", map[string]any{
		"base_version": 1,
		"summary":      "Experienced lifter, watch knee tracking",
	})
	if p2.StatusCode != http.StatusOK {
		t.Fatalf("PATCH profile v2: %d (%s)", p2.StatusCode, string(p2.Body))
	}
	p2.DecodeJSON(t, &pv)
	if pv.Version != 2 || pv.Goals != "Squat 140 kg" || pv.Summary != "Experienced lifter, watch knee tracking" || pv.Provenance.Label != "sara" {
		t.Fatalf("R-CP2/R-P3 v2 mismatch: %+v", pv)
	}

	// Coach lists profile versions; client gets 403.
	if resp := api.DoAs(amir, http.MethodGet, "/v1/links/"+link.ID+"/profile/versions", nil); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for client listing profile versions, got %d", resp.StatusCode)
	}
	versResp := api.DoAs(sara, http.MethodGet, "/v1/links/"+link.ID+"/profile/versions?limit=1", nil)
	if versResp.StatusCode != http.StatusOK {
		t.Fatalf("GET profile versions: %d (%s)", versResp.StatusCode, string(versResp.Body))
	}
	var vp struct {
		Items []struct {
			Version int `json:"version"`
		} `json:"items"`
		NextCursor *string `json:"next_cursor"`
	}
	versResp.DecodeJSON(t, &vp)
	if len(vp.Items) != 1 || vp.Items[0].Version != 2 || vp.NextCursor == nil {
		t.Fatalf("profile versions page 1 mismatch: %+v", vp)
	}
}
