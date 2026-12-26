package httpapi_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/testkit"
)

func TestW1_ListClientsComputesSummaryFields_F3(t *testing.T) {
	t.Parallel()

	api := testkit.NewAPI(t)
	sara := api.HumanCoach("sara-f3")
	max := api.AICoach("Max-f3", &sara)
	amir := api.ClientActor("amir-f3")
	elena := api.ClientActor("elena-f3")

	var amirLink, elenaLink struct {
		ID string `json:"id"`
	}
	api.DoAs(amir, http.MethodPost, "/v1/me/coach", map[string]any{"coach_id": sara.ID}).DecodeJSON(t, &amirLink)
	api.DoAs(elena, http.MethodPost, "/v1/me/coach", map[string]any{"coach_id": max.ID}).DecodeJSON(t, &elenaLink)

	// Load one exercise id.
	var exPage struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	api.DoAs(sara, http.MethodGet, "/v1/exercises?limit=5", nil).DecodeJSON(t, &exPage)
	exID := exPage.Items[0].ID

	// Create 5 sessions for Amir (4 visible, 1 hidden -> low_queue=false).
	// Elena has 0 sessions -> low_queue=true.
	var firstSessID string
	for i := 1; i <= 5; i++ {
		resp := api.DoAs(sara, http.MethodPost, "/v1/links/"+amirLink.ID+"/sessions", map[string]any{
			"title": "Session",
			"exercises": []map[string]any{
				{"exercise_id": exID, "target_sets": 3, "target_reps": "8"},
			},
		})
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("create session %d: %d (%s)", i, resp.StatusCode, string(resp.Body))
		}
		var created struct {
			ID string `json:"id"`
		}
		resp.DecodeJSON(t, &created)
		if i == 1 {
			firstSessID = created.ID
		}
	}

	// Amir completes session 1 and submits a check-in -> 3 visible, 0 hidden (5th is scheduled +24h), low_queue=true, last_check_in populated.
	logID := "00000000-0000-4000-8000-000000000101"
	setID := "00000000-0000-4000-8000-000000000102"
	checkInID := "00000000-0000-4000-8000-000000000103"
	logResp := api.DoAs(amir, http.MethodPost, "/v1/sessions/"+firstSessID+"/log", map[string]any{
		"id":           logID,
		"completed_at": api.Clock.Now().UTC().Format(time.RFC3339),
		"sets": []map[string]any{
			{"id": setID, "exercise_id": exID, "set_number": 1, "reps": 8, "weight_kg": 80},
		},
	})
	if logResp.StatusCode != http.StatusCreated {
		t.Fatalf("log session: %d (%s)", logResp.StatusCode, string(logResp.Body))
	}
	ciResp := api.DoAs(amir, http.MethodPost, "/v1/session-logs/"+logID+"/check-in", map[string]any{
		"id":      checkInID,
		"effort":  7,
		"feeling": 4,
		"pain":    false,
		"note":    "Felt strong",
	})
	if ciResp.StatusCode != http.StatusCreated {
		t.Fatalf("check-in: %d (%s)", ciResp.StatusCode, string(ciResp.Body))
	}

	// Add 2 more sessions for Amir so 1 hidden exists (low_queue=false).
	for i := 0; i < 2; i++ {
		resp := api.DoAs(sara, http.MethodPost, "/v1/links/"+amirLink.ID+"/sessions", map[string]any{
			"title": "Extra",
			"exercises": []map[string]any{
				{"exercise_id": exID, "target_sets": 3, "target_reps": "8"},
			},
		})
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("create extra session: %d (%s)", resp.StatusCode, string(resp.Body))
		}
	}

	// Advance clock 8 days; Amir logs nothing -> both Amir and Elena become inactive,
	// then Amir posts a message -> Amir is active again while Elena stays inactive.
	api.Clock.Advance(8 * 24 * time.Hour)
	if msgResp := api.DoAs(amir, http.MethodPost, "/v1/links/"+amirLink.ID+"/messages", map[string]any{"body": "Still here"}); msgResp.StatusCode != http.StatusCreated {
		t.Fatalf("amir post message: %d (%s)", msgResp.StatusCode, string(msgResp.Body))
	}

	// Sara lists clients (sees both her direct client Amir and supervised AI coach Max's client Elena).
	type clientRow struct {
		LinkID string `json:"link_id"`
		Client struct {
			ID string `json:"id"`
		} `json:"client"`
		Coach struct {
			ID          string `json:"id"`
			DisplayName string `json:"display_name"`
			Kind        string `json:"kind"`
		} `json:"coach"`
		VisibleCount int32 `json:"visible_count"`
		HiddenCount  int32 `json:"hidden_count"`
		LowQueue     bool  `json:"low_queue"`
		Inactive     bool  `json:"inactive"`
		LastCheckIn  *struct {
			ID      string `json:"id"`
			Effort  int    `json:"effort"`
			Feeling int    `json:"feeling"`
			Pain    bool   `json:"pain"`
			Note    string `json:"note"`
		} `json:"last_check_in"`
	}
	var page struct {
		Items []clientRow `json:"items"`
	}
	clientsResp := api.DoAs(sara, http.MethodGet, "/v1/clients", nil)
	if clientsResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /v1/clients: %d (%s)", clientsResp.StatusCode, string(clientsResp.Body))
	}
	clientsResp.DecodeJSON(t, &page)

	byLink := map[string]clientRow{}
	for _, item := range page.Items {
		byLink[item.LinkID] = item
	}

	gotAmir, ok := byLink[amirLink.ID]
	if !ok {
		t.Fatalf("expected Amir in Sara's clients list, got %+v", page.Items)
	}
	if gotAmir.Coach.ID != sara.ID || gotAmir.Coach.Kind != "human" {
		t.Fatalf("expected human coach Sara on Amir, got %+v", gotAmir.Coach)
	}
	if gotAmir.VisibleCount != 4 || gotAmir.HiddenCount != 2 || gotAmir.LowQueue {
		t.Fatalf("expected Amir visible=4 hidden=2 low_queue=false, got visible=%d hidden=%d low_queue=%v",
			gotAmir.VisibleCount, gotAmir.HiddenCount, gotAmir.LowQueue)
	}
	if gotAmir.Inactive {
		t.Fatalf("expected Amir inactive=false after posting message")
	}
	if gotAmir.LastCheckIn == nil || gotAmir.LastCheckIn.ID != checkInID || gotAmir.LastCheckIn.Effort != 7 || gotAmir.LastCheckIn.Note != "Felt strong" {
		t.Fatalf("expected Amir last_check_in=%s, got %+v", checkInID, gotAmir.LastCheckIn)
	}

	gotElena, ok := byLink[elenaLink.ID]
	if !ok {
		t.Fatalf("expected supervised client Elena in Sara's clients list, got %+v", page.Items)
	}
	if gotElena.Coach.ID != max.ID || gotElena.Coach.Kind != "agent" || gotElena.Coach.DisplayName != "Max-f3" {
		t.Fatalf("expected AI coach Max-f3 on Elena, got %+v", gotElena.Coach)
	}
	if gotElena.VisibleCount != 0 || gotElena.HiddenCount != 0 || !gotElena.LowQueue {
		t.Fatalf("expected Elena visible=0 hidden=0 low_queue=true, got visible=%d hidden=%d low_queue=%v",
			gotElena.VisibleCount, gotElena.HiddenCount, gotElena.LowQueue)
	}
	if !gotElena.Inactive {
		t.Fatalf("expected Elena inactive=true after 8 days")
	}
	if gotElena.LastCheckIn != nil {
		t.Fatalf("expected Elena last_check_in=nil, got %+v", gotElena.LastCheckIn)
	}
}
