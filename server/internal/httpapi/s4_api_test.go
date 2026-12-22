package httpapi_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/testkit"
)

func TestDraftsAndEscalationsAPI_R_D1_to_R_D5_R_E1_to_R_E5_R_L5(t *testing.T) {
	t.Parallel()

	api := testkit.NewAPI(t)
	admin := api.Admin()
	sara := api.HumanCoach("sara")
	omid := api.HumanCoach("omid")
	asst := api.Assistant("helper", sara)
	max := api.AICoach("Max", &sara)
	amir := api.ClientActor("amir")

	// Link Amir to Sara.
	var link struct {
		ID string `json:"id"`
	}
	api.DoAs(amir, http.MethodPost, "/v1/me/coach", map[string]any{"coach_id": sara.ID}).DecodeJSON(t, &link)

	var exPage struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	api.DoAs(sara, http.MethodGet, "/v1/exercises?limit=2", nil).DecodeJSON(t, &exPage)
	exID := exPage.Items[0].ID

	// R-D1: assistant POST /v1/links/{id}/sessions returns 202 with {"draft": ...} and stores X-Draft-Rationale.
	draftResp := api.DoAsWithHeaders(asst, http.MethodPost, "/v1/links/"+link.ID+"/sessions",
		map[string]string{"X-Draft-Rationale": "Initial hypertrophy session"},
		map[string]any{
			"title": "Upper A",
			"exercises": []map[string]any{
				{"exercise_id": exID, "target_sets": 3, "target_reps": "10", "target_weight_kg": 60},
			},
		})
	if draftResp.StatusCode != http.StatusAccepted {
		t.Fatalf("R-D1 expected 202 for assistant session create, got %d (%s)", draftResp.StatusCode, string(draftResp.Body))
	}
	var env struct {
		Draft struct {
			ID        string `json:"id"`
			Kind      string `json:"kind"`
			Status    string `json:"status"`
			Rationale string `json:"rationale"`
		} `json:"draft"`
	}
	draftResp.DecodeJSON(t, &env)
	if env.Draft.Kind != "session_create" || env.Draft.Status != "pending" || env.Draft.Rationale != "Initial hypertrophy session" {
		t.Fatalf("unexpected draft envelope: %+v", env)
	}

	// Push sent to Sara for draft.created.
	if msgs := api.Notifier.ForActor(sara.ID); len(msgs) == 0 {
		t.Fatalf("expected push notification to Sara on draft.created")
	}

	// R-D5: client cannot read GET /v1/drafts (403).
	if resp := api.DoAs(amir, http.MethodGet, "/v1/drafts", nil); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("R-D5 expected 403 for client GET /v1/drafts, got %d", resp.StatusCode)
	}
	// Sara and assistant see the pending draft.
	if resp := api.DoAs(sara, http.MethodGet, "/v1/drafts?status=pending&link_id="+link.ID, nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("coach GET /v1/drafts: %d (%s)", resp.StatusCode, string(resp.Body))
	}
	if resp := api.DoAs(asst, http.MethodGet, "/v1/drafts?status=pending", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("assistant GET /v1/drafts: %d (%s)", resp.StatusCode, string(resp.Body))
	}

	// R-D3: Sara approves draft with edits -> published session labeled "Drafted by AI, edited and approved by sara".
	appResp := api.DoAs(sara, http.MethodPost, "/v1/drafts/"+env.Draft.ID+"/approve", map[string]any{
		"payload": map[string]any{
			"title": "Upper A (Edited)",
			"exercises": []map[string]any{
				{"exercise_id": exID, "target_sets": 4, "target_reps": "8", "target_weight_kg": 65},
			},
		},
	})
	if appResp.StatusCode != http.StatusOK {
		t.Fatalf("approve draft: %d (%s)", appResp.StatusCode, string(appResp.Body))
	}
	var approved struct {
		Draft struct {
			Status      string  `json:"status"`
			PublishedID *string `json:"published_id"`
		} `json:"draft"`
		Published struct {
			ID         string `json:"id"`
			Title      string `json:"title"`
			Provenance struct {
				AIInvolved           bool   `json:"ai_involved"`
				EditedBeforeApproval bool   `json:"edited_before_approval"`
				Label                string `json:"label"`
			} `json:"provenance"`
		} `json:"published"`
	}
	appResp.DecodeJSON(t, &approved)
	if approved.Draft.Status != "approved" || approved.Draft.PublishedID == nil || *approved.Draft.PublishedID != approved.Published.ID {
		t.Fatalf("unexpected approve response: %+v", approved)
	}
	if !approved.Published.Provenance.AIInvolved || !approved.Published.Provenance.EditedBeforeApproval || approved.Published.Provenance.Label != "Drafted by AI, edited and approved by sara" {
		t.Fatalf("unexpected provenance: %+v", approved.Published.Provenance)
	}

	// Assistant PATCH /v1/sessions/{id} returns 202 draft, and second draft supersedes first (R-D2).
	upd1 := api.DoAsWithHeaders(asst, http.MethodPatch, "/v1/sessions/"+approved.Published.ID,
		map[string]string{"X-Draft-Rationale": "First tweak"},
		map[string]any{"title": "Tweak 1"})
	if upd1.StatusCode != http.StatusAccepted {
		t.Fatalf("expected 202 for assistant PATCH session, got %d (%s)", upd1.StatusCode, string(upd1.Body))
	}
	var uEnv1, uEnv2 struct {
		Draft struct {
			ID string `json:"id"`
		} `json:"draft"`
	}
	upd1.DecodeJSON(t, &uEnv1)

	upd2 := api.DoAsWithHeaders(asst, http.MethodPatch, "/v1/sessions/"+approved.Published.ID,
		map[string]string{"X-Draft-Rationale": "Second tweak"},
		map[string]any{"title": "Tweak 2"})
	if upd2.StatusCode != http.StatusAccepted {
		t.Fatalf("expected 202 for second assistant PATCH session, got %d (%s)", upd2.StatusCode, string(upd2.Body))
	}
	upd2.DecodeJSON(t, &uEnv2)

	if resp := api.DoAs(sara, http.MethodPost, "/v1/drafts/"+uEnv1.Draft.ID+"/approve", nil); resp.StatusCode != http.StatusConflict {
		t.Fatalf("R-D2 expected 409 approving superseded draft, got %d", resp.StatusCode)
	}
	if resp := api.DoAs(sara, http.MethodPost, "/v1/drafts/"+uEnv2.Draft.ID+"/reject", map[string]string{"reason": "keep as is"}); resp.StatusCode != http.StatusOK {
		t.Fatalf("reject draft: %d (%s)", resp.StatusCode, string(resp.Body))
	}

	// Assistant PATCH /v1/links/{id}/profile returns 202 draft; Sara approves un-edited -> "Drafted by AI, approved by sara".
	profDraftResp := api.DoAsWithHeaders(asst, http.MethodPatch, "/v1/links/"+link.ID+"/profile",
		map[string]string{"X-Draft-Rationale": "Summary after intake"},
		map[string]any{"base_version": 0, "summary": "Consistent 3x/week lifter"})
	if profDraftResp.StatusCode != http.StatusAccepted {
		t.Fatalf("expected 202 for assistant PATCH profile, got %d (%s)", profDraftResp.StatusCode, string(profDraftResp.Body))
	}
	var pEnv struct {
		Draft struct {
			ID string `json:"id"`
		} `json:"draft"`
	}
	profDraftResp.DecodeJSON(t, &pEnv)
	pApp := api.DoAs(sara, http.MethodPost, "/v1/drafts/"+pEnv.Draft.ID+"/approve", nil)
	if pApp.StatusCode != http.StatusOK {
		t.Fatalf("approve profile draft: %d (%s)", pApp.StatusCode, string(pApp.Body))
	}
	var pAppBody struct {
		Published struct {
			Version    int32 `json:"version"`
			Provenance struct {
				Label string `json:"label"`
			} `json:"provenance"`
		} `json:"published"`
	}
	pApp.DecodeJSON(t, &pAppBody)
	if pAppBody.Published.Version != 1 || pAppBody.Published.Provenance.Label != "Drafted by AI, approved by sara" {
		t.Fatalf("unexpected approved profile: %+v", pAppBody.Published)
	}

	// R-L5: pain check-in opens an escalation assigned to Sara; R-E5 coach switch moves it to Omid;
	// switching to AI coach Max moves it to Max's supervisor Sara, and changing Max's supervisor to Omid moves it to Omid!
	logID := "44444444-4444-4444-8444-444444444401"
	logResp := api.DoAs(amir, http.MethodPost, "/v1/sessions/"+approved.Published.ID+"/log", map[string]any{
		"id":           logID,
		"completed_at": api.Clock.Now().UTC().Format(time.RFC3339),
		"sets": []map[string]any{
			{"id": "44444444-4444-4444-8444-444444444402", "exercise_id": exID, "set_number": 1, "reps": 8, "weight_kg": 65},
		},
	})
	if logResp.StatusCode != http.StatusCreated {
		t.Fatalf("log session: %d (%s)", logResp.StatusCode, string(logResp.Body))
	}
	ciResp := api.DoAs(amir, http.MethodPost, "/v1/session-logs/"+logID+"/check-in", map[string]any{
		"id":         "44444444-4444-4444-8444-444444444403",
		"effort":     8,
		"feeling":    2,
		"pain":       true,
		"pain_areas": []string{"knee_left"},
		"note":       "Twinge on bottom of squat",
	})
	if ciResp.StatusCode != http.StatusCreated {
		t.Fatalf("pain check-in: %d (%s)", ciResp.StatusCode, string(ciResp.Body))
	}

	var escList struct {
		Items []struct {
			ID         string `json:"id"`
			LinkID     string `json:"link_id"`
			Reason     string `json:"reason"`
			AssigneeID string `json:"assignee_id"`
			Status     string `json:"status"`
		} `json:"items"`
	}
	api.DoAs(sara, http.MethodGet, "/v1/escalations?status=open", nil).DecodeJSON(t, &escList)
	if len(escList.Items) != 1 || escList.Items[0].Reason != "pain" || escList.Items[0].AssigneeID != sara.ID {
		t.Fatalf("R-L5 expected 1 open pain escalation assigned to Sara, got %+v", escList.Items)
	}
	escID := escList.Items[0].ID

	// R-E5 (coach switch to AI coach Max): open escalation moves to Max's link & supervisor (Sara).
	var maxLink struct {
		ID string `json:"id"`
	}
	api.DoAs(amir, http.MethodPost, "/v1/me/coach", map[string]any{"coach_id": max.ID}).DecodeJSON(t, &maxLink)
	api.DoAs(admin, http.MethodGet, "/v1/escalations?status=open", nil).DecodeJSON(t, &escList)
	if len(escList.Items) != 1 || escList.Items[0].ID != escID || escList.Items[0].LinkID != maxLink.ID || escList.Items[0].AssigneeID != sara.ID {
		t.Fatalf("R-E5 after switch to AI coach Max: %+v", escList.Items)
	}

	// R-E5 (supervisor change for AI coach Max -> Omid): open escalation moves to Omid!
	supResp := api.DoAs(admin, http.MethodPut, "/v1/admin/coaches/"+max.ID+"/supervisor", map[string]string{"supervisor_id": omid.ID})
	if supResp.StatusCode != http.StatusOK {
		t.Fatalf("change supervisor to Omid: %d (%s)", supResp.StatusCode, string(supResp.Body))
	}
	api.DoAs(omid, http.MethodGet, "/v1/escalations?status=open", nil).DecodeJSON(t, &escList)
	if len(escList.Items) != 1 || escList.Items[0].ID != escID || escList.Items[0].AssigneeID != omid.ID {
		t.Fatalf("R-E5 expected escalation reassigned to Omid, got %+v", escList.Items)
	}

	// Omid resolves it.
	patchEsc := api.DoAs(omid, http.MethodPatch, "/v1/escalations/"+escID, map[string]string{
		"status":          "resolved",
		"resolution_note": "Adjusted knee tracking",
	})
	if patchEsc.StatusCode != http.StatusOK {
		t.Fatalf("Omid resolve escalation: %d (%s)", patchEsc.StatusCode, string(patchEsc.Body))
	}
}
