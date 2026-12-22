package scenarios_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/events"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/stubagent"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/testkit"
)

// TestS4_AssistantDrafts verifies Scenario S-4 (docs/spec/07-testing.md §7.3, S4 session/profile scope):
// Admin links stub assistant to Sara -> Amir completes session -> assistant drafts new session (202) ->
// Amir cannot see it -> Sara edits and approves it -> Amir sees label "Drafted by AI, edited and approved by sara" ->
// Second draft for same target supersedes the first (R-D2) -> Rejected draft publishes nothing (R-D3) ->
// Target conflict on approve returns 409 and keeps draft pending (R-D4).
func TestS4_AssistantDrafts(t *testing.T) {
	// Not t.Parallel(): asserts on pg_snapshot_xmin-gated GET /v1/events.
	api := testkit.NewAPI(t)
	sara := api.HumanCoach("sara")
	asst := api.Assistant("helper", sara)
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

	// Sara creates 5 sessions (1..4 visible, 5 hidden).
	sessIDs := make([]string, 5)
	for i := range 5 {
		var s struct {
			ID string `json:"id"`
		}
		api.DoAs(sara, http.MethodPost, "/v1/links/"+link.ID+"/sessions", map[string]any{
			"title": fmt.Sprintf("Week 1 — Day %d", i+1),
			"exercises": []map[string]any{
				{"exercise_id": squatID, "target_sets": 3, "target_reps": "5", "target_weight_kg": 100},
			},
		}).DecodeJSON(t, &s)
		sessIDs[i] = s.ID
	}

	// Start stub agent as assistant; advance cursor past setup events.
	agent := stubagent.New(stubagent.Config{
		BaseURL:    api.Server.URL,
		APIKey:     asst.Token,
		HTTPClient: api.Client,
	})
	if _, err := agent.Step(context.Background()); err != nil {
		t.Fatalf("initial assistant step: %v", err)
	}

	// Amir completes session 1.
	logID := "44444444-4444-4444-8444-444444444410"
	if resp := api.DoAs(amir, http.MethodPost, "/v1/sessions/"+sessIDs[0]+"/log", map[string]any{
		"id":           logID,
		"completed_at": api.Clock.Now().UTC().Format(time.RFC3339),
		"sets": []map[string]any{
			{"id": "44444444-4444-4444-8444-444444444411", "exercise_id": squatID, "set_number": 1, "reps": 5, "weight_kg": 100},
		},
	}); resp.StatusCode != http.StatusCreated {
		t.Fatalf("log session 1: %d (%s)", resp.StatusCode, string(resp.Body))
	}

	// Stub assistant reacts to session.completed -> creates a pending session_create draft (202).
	step, err := agent.Step(context.Background())
	if err != nil {
		t.Fatalf("assistant step on session.completed: %v", err)
	}
	if step.ActionsTaken != 1 {
		t.Fatalf("expected 1 draft action from assistant, got %+v", step)
	}

	// Amir cannot see the draft via GET /v1/drafts (403) or GET /v1/events (no draft.* events) or queue count.
	if resp := api.DoAs(amir, http.MethodGet, "/v1/drafts", nil); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("R-D5 expected 403 for client GET /v1/drafts, got %d", resp.StatusCode)
	}
	for _, ev := range api.Events(amir, "").Events {
		if strings.HasPrefix(ev.Type, "draft.") {
			t.Fatalf("EV-4/R-X4 client saw draft event: %+v", ev)
		}
	}
	var queuedBefore struct {
		Items []struct{ ID string } `json:"items"`
	}
	api.DoAs(sara, http.MethodGet, "/v1/links/"+link.ID+"/sessions?status=queued", nil).DecodeJSON(t, &queuedBefore)
	if len(queuedBefore.Items) != 4 {
		t.Fatalf("expected 4 queued sessions before approval (draft not published yet), got %d", len(queuedBefore.Items))
	}

	// Sara fetches pending drafts, edits and approves the session_create draft (R-D3).
	var pending struct {
		Items []struct {
			ID   string `json:"id"`
			Kind string `json:"kind"`
		} `json:"items"`
	}
	api.DoAs(sara, http.MethodGet, "/v1/drafts?status=pending", nil).DecodeJSON(t, &pending)
	var sessionCreateDraftID string
	sawWelcomeDraft := false
	for _, d := range pending.Items {
		if d.Kind == "session_create" {
			sessionCreateDraftID = d.ID
		}
		if d.Kind == "message" {
			sawWelcomeDraft = true
		}
	}
	if sessionCreateDraftID == "" || !sawWelcomeDraft {
		t.Fatalf("expected pending session_create and welcome message drafts, got %+v", pending.Items)
	}
	appResp := api.DoAs(sara, http.MethodPost, "/v1/drafts/"+sessionCreateDraftID+"/approve", map[string]any{
		"payload": map[string]any{
			"title": "Week 2 — Day 1 (Sara Approved)",
			"exercises": []map[string]any{
				{"exercise_id": squatID, "target_sets": 3, "target_reps": "5", "target_weight_kg": 105},
			},
		},
	})
	if appResp.StatusCode != http.StatusOK {
		t.Fatalf("approve draft with edits: %d (%s)", appResp.StatusCode, string(appResp.Body))
	}
	var appResult struct {
		Published struct {
			ID         string `json:"id"`
			Provenance struct {
				Label                string `json:"label"`
				AIInvolved           bool   `json:"ai_involved"`
				EditedBeforeApproval bool   `json:"edited_before_approval"`
			} `json:"provenance"`
		} `json:"published"`
	}
	appResp.DecodeJSON(t, &appResult)
	if appResult.Published.Provenance.Label != "Drafted by AI, edited and approved by sara" || !appResult.Published.Provenance.AIInvolved || !appResult.Published.Provenance.EditedBeforeApproval {
		t.Fatalf("R-P3 unexpected provenance label: %+v", appResult.Published.Provenance)
	}

	// R-D2: two session_update drafts targeting the same session (sessIDs[1]) -> second supersedes first.
	var dUpd1, dUpd2 struct {
		Draft struct {
			ID string `json:"id"`
		} `json:"draft"`
	}
	r1 := api.DoAs(asst, http.MethodPatch, "/v1/sessions/"+sessIDs[1], map[string]any{"title": "Draft Title 1"})
	if r1.StatusCode != http.StatusAccepted {
		t.Fatalf("draft update 1: %d", r1.StatusCode)
	}
	r1.DecodeJSON(t, &dUpd1)

	r2 := api.DoAs(asst, http.MethodPatch, "/v1/sessions/"+sessIDs[1], map[string]any{"title": "Draft Title 2"})
	if r2.StatusCode != http.StatusAccepted {
		t.Fatalf("draft update 2: %d", r2.StatusCode)
	}
	r2.DecodeJSON(t, &dUpd2)

	// Verify draft.decided (superseded) was emitted and dUpd1 cannot be approved.
	if resp := api.DoAs(sara, http.MethodPost, "/v1/drafts/"+dUpd1.Draft.ID+"/approve", nil); resp.StatusCode != http.StatusConflict {
		t.Fatalf("R-D2 expected 409 on superseded draft, got %d", resp.StatusCode)
	}
	sawSuperseded := false
	for _, ev := range api.Events(sara, "").Events {
		if ev.Type == events.TypeDraftDecided && ev.Subject.ID != nil && *ev.Subject.ID == dUpd1.Draft.ID && strings.Contains(string(ev.Payload), `"superseded"`) {
			sawSuperseded = true
		}
	}
	if !sawSuperseded {
		t.Fatalf("R-D2 expected draft.decided superseded event for %s", dUpd1.Draft.ID)
	}

	// R-D4: Amir completes sessIDs[1] while dUpd2 is pending -> Sara approving dUpd2 gets 409 and dUpd2 stays pending!
	if resp := api.DoAs(amir, http.MethodPost, "/v1/sessions/"+sessIDs[1]+"/log", map[string]any{
		"id":           "44444444-4444-4444-8444-444444444420",
		"completed_at": api.Clock.Now().UTC().Format(time.RFC3339),
		"sets": []map[string]any{
			{"id": "44444444-4444-4444-8444-444444444421", "exercise_id": squatID, "set_number": 1, "reps": 5, "weight_kg": 100},
		},
	}); resp.StatusCode != http.StatusCreated {
		t.Fatalf("log session 2: %d (%s)", resp.StatusCode, string(resp.Body))
	}
	if resp := api.DoAs(sara, http.MethodPost, "/v1/drafts/"+dUpd2.Draft.ID+"/approve", nil); resp.StatusCode != http.StatusConflict {
		t.Fatalf("R-D4 expected 409 when target session was completed, got %d", resp.StatusCode)
	}
	// Now Sara rejects dUpd2 (proving it stayed pending and rejecting publishes nothing per R-D3).
	rejResp := api.DoAs(sara, http.MethodPost, "/v1/drafts/"+dUpd2.Draft.ID+"/reject", map[string]string{"reason": "Session already completed"})
	if rejResp.StatusCode != http.StatusOK {
		t.Fatalf("R-D4/R-D3 reject pending draft after 409: %d (%s)", rejResp.StatusCode, string(rejResp.Body))
	}

	// Full S-4 video thread comment draft via stubagent:
	// Amir uploads a video and opens a thread -> stub assistant drafts a timestamped comment (202) ->
	// Amir cannot see it -> Sara edits & approves it -> Amir sees "Drafted by AI, edited and approved by sara"!
	vidID := "44444444-4444-4444-8444-444444444430"
	api.DoAs(amir, http.MethodPost, "/v1/videos", map[string]any{
		"id": vidID, "content_type": "video/mp4", "duration_ms": 10000, "size_bytes": 100,
	})
	thID := "44444444-4444-4444-8444-444444444431"
	if resp := api.DoAs(amir, http.MethodPost, "/v1/links/"+link.ID+"/video-threads", map[string]any{
		"id": thID, "video_ids": []string{vidID}, "question": "Check my depth",
	}); resp.StatusCode != http.StatusCreated {
		t.Fatalf("open video thread: %d (%s)", resp.StatusCode, string(resp.Body))
	}
	if _, err := agent.Step(context.Background()); err != nil {
		t.Fatalf("assistant step on video_thread.opened: %v", err)
	}

	// Amir sees 0 comments before Sara approves.
	var thBefore struct {
		Comments []struct{ Body string } `json:"comments"`
	}
	api.DoAs(amir, http.MethodGet, "/v1/video-threads/"+thID, nil).DecodeJSON(t, &thBefore)
	if len(thBefore.Comments) != 0 {
		t.Fatalf("expected 0 comments visible to Amir before draft approval, got %d", len(thBefore.Comments))
	}

	var vcDrafts struct {
		Items []struct {
			ID   string `json:"id"`
			Kind string `json:"kind"`
		} `json:"items"`
	}
	api.DoAs(sara, http.MethodGet, "/v1/drafts?status=pending&link_id="+link.ID, nil).DecodeJSON(t, &vcDrafts)
	var vcDraftID string
	for _, d := range vcDrafts.Items {
		if d.Kind == "video_comment" {
			vcDraftID = d.ID
			break
		}
	}
	if vcDraftID == "" {
		t.Fatalf("expected pending video_comment draft from stub assistant, got %+v", vcDrafts.Items)
	}

	// Sara edits & approves the video_comment draft -> Amir sees the published comment with edited label.
	vcApp := api.DoAs(sara, http.MethodPost, "/v1/drafts/"+vcDraftID+"/approve", map[string]any{
		"payload": map[string]any{
			"video_id":     vidID,
			"timestamp_ms": 1500,
			"body":         "Knees out at the bottom",
		},
	})
	if vcApp.StatusCode != http.StatusOK {
		t.Fatalf("approve video_comment draft: %d (%s)", vcApp.StatusCode, string(vcApp.Body))
	}
	var thAfter struct {
		Status   string `json:"status"`
		Comments []struct {
			Body       string `json:"body"`
			Provenance struct {
				Label string `json:"label"`
			} `json:"provenance"`
		} `json:"comments"`
	}
	api.DoAs(amir, http.MethodGet, "/v1/video-threads/"+thID, nil).DecodeJSON(t, &thAfter)
	if thAfter.Status != "answered" || len(thAfter.Comments) != 1 || thAfter.Comments[0].Provenance.Label != "Drafted by AI, edited and approved by sara" {
		t.Fatalf("unexpected video thread after draft approval: %+v", thAfter)
	}

	// Stub assistant message pain detection (§7.2): Amir sends message containing "hurt" -> assistant opens health escalation!
	if resp := api.DoAs(amir, http.MethodPost, "/v1/links/"+link.ID+"/messages", map[string]any{
		"body": "My left elbow started to hurt after bench press",
	}); resp.StatusCode != http.StatusCreated {
		t.Fatalf("post pain message: %d (%s)", resp.StatusCode, string(resp.Body))
	}
	if _, err := agent.Step(context.Background()); err != nil {
		t.Fatalf("assistant step on pain message: %v", err)
	}
	var escs struct {
		Items []struct {
			Reason     string `json:"reason"`
			SourceType string `json:"source_type"`
		} `json:"items"`
	}
	api.DoAs(sara, http.MethodGet, "/v1/escalations?status=open&link_id="+link.ID, nil).DecodeJSON(t, &escs)
	if len(escs.Items) != 1 || escs.Items[0].Reason != "health" || escs.Items[0].SourceType != "message" {
		t.Fatalf("expected stub assistant to open health escalation on pain message, got %+v", escs.Items)
	}
}
