package httpapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"go/parser"
	"go/token"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/ai"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/httpapi"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/testkit"
)

// TestW11_SDKIsolation_R_AI1 ensures only server/internal/ai imports google.golang.org/genai
// and no other LLM SDKs exist anywhere in server/.
func TestW11_SDKIsolation_R_AI1(t *testing.T) {
	t.Parallel()

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatalf("resolve caller path")
	}
	serverRoot := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))
	allowedPrefix := filepath.Join(serverRoot, "internal", "ai") + string(filepath.Separator)

	forbidden := []string{
		"google.golang.org/genai",
		"github.com/openai",
		"github.com/anthropics",
		"cloud.google.com/go/vertexai",
		"github.com/google/generative-ai-go",
	}

	fset := token.NewFileSet()
	err := filepath.WalkDir(serverRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		f, parseErr := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if parseErr != nil {
			return parseErr
		}
		inAI := strings.HasPrefix(path, allowedPrefix)
		for _, imp := range f.Imports {
			pkg := strings.Trim(imp.Path.Value, `"`)
			for _, bad := range forbidden {
				if pkg == bad || strings.HasPrefix(pkg, bad+"/") {
					if inAI && pkg == "google.golang.org/genai" {
						continue
					}
					t.Errorf("R-AI1 violation: %s imports disallowed LLM SDK %q", path, pkg)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk server source: %v", err)
	}
}

func TestW11_AIProposalsLifecyclePrivacyConsentAndQueueInvariant(t *testing.T) {
	// Not t.Parallel(): asserts on pg_snapshot_xmin-gated GET /v1/events (EV-4).

	api := testkit.NewAPI(t)
	sara := api.HumanCoach("sara-w11")
	helper := api.Assistant("helper-w11", sara)
	supervisor := api.HumanCoach("omid-w11")
	maxAI := api.AICoach("MaxAI-w11", &supervisor)
	amir := api.ClientActor("amir-w11")
	elena := api.ClientActor("elena-w11")
	stranger := api.ClientActor("stranger-w11")

	// Set distinctive display names so we can prove zero PII enters ai_context (R-AI3).
	if resp := api.DoAs(amir, http.MethodPatch, "/v1/me", map[string]any{"display_name": "Amir UniqueClientName"}); resp.StatusCode != http.StatusOK {
		t.Fatalf("rename amir: %d (%s)", resp.StatusCode, string(resp.Body))
	}
	if resp := api.DoAs(sara, http.MethodPatch, "/v1/me", map[string]any{"display_name": "Sara UniqueCoachName"}); resp.StatusCode != http.StatusOK {
		t.Fatalf("rename sara: %d (%s)", resp.StatusCode, string(resp.Body))
	}

	// Link Amir -> Sara (human coach) and Elena -> MaxAI (AI coach with supervisor).
	var amirLink, elenaLink struct {
		ID string `json:"id"`
	}
	if resp := api.DoAs(amir, http.MethodPost, "/v1/me/coach", map[string]any{"coach_id": sara.ID}); resp.StatusCode != http.StatusOK {
		t.Fatalf("link amir: %d (%s)", resp.StatusCode, string(resp.Body))
	} else {
		resp.DecodeJSON(t, &amirLink)
	}
	if resp := api.DoAs(elena, http.MethodPost, "/v1/me/coach", map[string]any{"coach_id": maxAI.ID}); resp.StatusCode != http.StatusOK {
		t.Fatalf("link elena: %d (%s)", resp.StatusCode, string(resp.Body))
	} else {
		resp.DecodeJSON(t, &elenaLink)
	}

	// R-AI3: Coach profile starts with empty ai_instructions and returns default_ai_instructions.
	var saraMe struct {
		CoachProfile struct {
			AIInstructions        string `json:"ai_instructions"`
			DefaultAIInstructions string `json:"default_ai_instructions"`
		} `json:"coach_profile"`
	}
	api.DoAs(sara, http.MethodGet, "/v1/me", nil).DecodeJSON(t, &saraMe)
	if saraMe.CoachProfile.AIInstructions != "" {
		t.Fatalf("expected empty initial ai_instructions, got %q", saraMe.CoachProfile.AIInstructions)
	}
	if saraMe.CoachProfile.DefaultAIInstructions == "" {
		t.Fatalf("expected non-empty default_ai_instructions")
	}

	// Update coach standing AI instructions (R-AI3, R-AI4).
	const standingInstr = "SECRET_COACH_STANDING_RULE: Keep warm-up concise and favor compound lifts."
	if resp := api.DoAs(sara, http.MethodPatch, "/v1/coach/profile", map[string]any{
		"ai_instructions": standingInstr,
	}); resp.StatusCode != http.StatusOK {
		t.Fatalf("patch coach ai_instructions: %d (%s)", resp.StatusCode, string(resp.Body))
	}

	// R-AI4: member-facing coach directory & profile never expose ai_instructions.
	if resp := api.DoAs(amir, http.MethodGet, "/v1/coaches/"+sara.ID, nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("get coach profile: %d (%s)", resp.StatusCode, string(resp.Body))
	} else if strings.Contains(string(resp.Body), "SECRET_COACH_STANDING_RULE") || strings.Contains(string(resp.Body), "ai_instructions") {
		t.Fatalf("R-AI4 violation: coach profile leaked ai_instructions to member: %s", string(resp.Body))
	}

	// Client-specific AI instructions on link (R-AI3, R-AI4, R-AI8).
	const clientInstr = "SECRET_CLIENT_LINK_RULE: Protect left shoulder on overhead pressing."
	if resp := api.DoAs(amir, http.MethodGet, "/v1/links/"+amirLink.ID+"/ai-instructions", nil); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("R-AI4/R-AI8: client GET ai-instructions expected 404, got %d", resp.StatusCode)
	}
	if resp := api.DoAs(amir, http.MethodPut, "/v1/links/"+amirLink.ID+"/ai-instructions", map[string]any{"text": "hack"}); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("R-AI4/R-AI8: client PUT ai-instructions expected 404, got %d", resp.StatusCode)
	}
	if resp := api.DoAs(helper, http.MethodPut, "/v1/links/"+amirLink.ID+"/ai-instructions", map[string]any{"text": "hack"}); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("R-AI8: assistant PUT ai-instructions expected 403, got %d", resp.StatusCode)
	}
	if resp := api.DoAs(maxAI, http.MethodPut, "/v1/links/"+elenaLink.ID+"/ai-instructions", map[string]any{"text": "hack"}); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("R-AI8: AI coach PUT ai-instructions expected 403, got %d", resp.StatusCode)
	}
	if resp := api.DoAs(supervisor, http.MethodPut, "/v1/links/"+elenaLink.ID+"/ai-instructions", map[string]any{"text": "hack"}); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("R-AI8: supervisor PUT ai-instructions expected 403, got %d", resp.StatusCode)
	}
	putInstrResp := api.DoAs(sara, http.MethodPut, "/v1/links/"+amirLink.ID+"/ai-instructions", map[string]any{"text": clientInstr})
	if putInstrResp.StatusCode != http.StatusOK {
		t.Fatalf("PUT link ai-instructions: %d (%s)", putInstrResp.StatusCode, string(putInstrResp.Body))
	}
	var instrView struct {
		Text          string  `json:"text"`
		UpdatedAt     *string `json:"updated_at"`
		UpdatedBy     *string `json:"updated_by"`
		UpdatedByName string  `json:"updated_by_name"`
	}
	putInstrResp.DecodeJSON(t, &instrView)
	if instrView.Text != clientInstr || instrView.UpdatedAt == nil || instrView.UpdatedBy == nil || *instrView.UpdatedBy != sara.ID {
		t.Fatalf("unexpected link ai-instructions response: %+v", instrView)
	}

	// Populate member profile (including coach-only summary) + 1 completed session with check-in + 4 queued sessions.
	if resp := api.DoAs(sara, http.MethodPatch, "/v1/links/"+amirLink.ID+"/profile", map[string]any{
		"base_version":     0,
		"about":            "Desk worker building strength",
		"experience_level": "intermediate",
		"training_focus":   []string{"strength"},
		"goals":            "Stronger squat and back",
		"injury_areas":     []string{"shoulder_left"},
		"injuries":         "Mild impingement overhead",
		"days_per_week":    3,
		"session_minutes":  45,
		"equipment":        "Full gym",
		"summary":          "COACH_ONLY_SUMMARY_NOTE: responds well to 3x8 progression",
	}); resp.StatusCode != http.StatusOK {
		t.Fatalf("update profile: %d (%s)", resp.StatusCode, string(resp.Body))
	}

	var exPage struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	api.DoAs(sara, http.MethodGet, "/v1/exercises?limit=10", nil).DecodeJSON(t, &exPage)
	exID1 := exPage.Items[0].ID
	exID2 := exPage.Items[1].ID

	// Create 1 session, complete + check-in so history is populated.
	var histSess struct {
		ID string `json:"id"`
	}
	api.DoAs(sara, http.MethodPost, "/v1/links/"+amirLink.ID+"/sessions", map[string]any{
		"title": "Prior Full Body",
		"exercises": []map[string]any{
			{"exercise_id": exID1, "target_sets": 3, "target_reps": "8"},
		},
	}).DecodeJSON(t, &histSess)

	logID := "11111111-1111-4111-8111-111111111111"
	setID := "22222222-2222-4222-8222-222222222222"
	ciID := "33333333-3333-4333-8333-333333333333"
	if resp := api.DoAs(amir, http.MethodPost, "/v1/sessions/"+histSess.ID+"/log", map[string]any{
		"id":           logID,
		"started_at":   "2026-01-15T09:00:00Z",
		"completed_at": "2026-01-15T09:45:00Z",
		"notes":        "Felt solid",
		"sets": []map[string]any{
			{"id": setID, "exercise_id": exID1, "set_number": 1, "reps": 8, "weight_kg": 60, "rpe": 7.5},
		},
	}); resp.StatusCode != http.StatusCreated {
		t.Fatalf("log session: %d (%s)", resp.StatusCode, string(resp.Body))
	}
	if resp := api.DoAs(amir, http.MethodPost, "/v1/session-logs/"+logID+"/check-in", map[string]any{
		"id":         ciID,
		"effort":     7,
		"feeling":    4,
		"pain":       true,
		"pain_areas": []string{"shoulder_left"},
		"note":       "Slight twinge on press",
	}); resp.StatusCode != http.StatusCreated {
		t.Fatalf("submit check-in: %d (%s)", resp.StatusCode, string(resp.Body))
	}

	// Create 4 queued sessions (so visible=4, hidden=0) to test queue invariant (R-AI7).
	var queuedIDs []string
	for i := 1; i <= 4; i++ {
		if resp := api.DoAs(sara, http.MethodPost, "/v1/links/"+amirLink.ID+"/sessions", map[string]any{
			"title": "Queued Session",
			"exercises": []map[string]any{
				{"exercise_id": exID1, "target_sets": 3, "target_reps": "10"},
			},
		}); resp.StatusCode != http.StatusCreated {
			t.Fatalf("create queued %d: %d (%s)", i, resp.StatusCode, string(resp.Body))
		} else {
			var qCreated struct {
				ID string `json:"id"`
			}
			resp.DecodeJSON(t, &qCreated)
			queuedIDs = append(queuedIDs, qCreated.ID)
		}
	}

	// R-AI10: Consent enforcement when ai_planning_consent is NULL.
	resp := api.DoAs(sara, http.MethodPost, "/v1/links/"+amirLink.ID+"/session-proposals", map[string]any{"note": "Upper focus"})
	if resp.StatusCode != http.StatusConflict || !strings.Contains(string(resp.Body), "This client hasn't allowed AI-assisted planning") {
		t.Fatalf("R-AI10 (null): expected 409 with consent message, got %d (%s)", resp.StatusCode, string(resp.Body))
	}

	// R-AI10: Consent enforcement when ai_planning_consent is FALSE.
	if resp := api.DoAs(amir, http.MethodPatch, "/v1/me", map[string]any{"ai_planning_consent": false}); resp.StatusCode != http.StatusOK {
		t.Fatalf("set consent false: %d (%s)", resp.StatusCode, string(resp.Body))
	}
	resp = api.DoAs(sara, http.MethodPost, "/v1/links/"+amirLink.ID+"/session-proposals", map[string]any{"note": "Upper focus"})
	if resp.StatusCode != http.StatusConflict || !strings.Contains(string(resp.Body), "This client hasn't allowed AI-assisted planning") {
		t.Fatalf("R-AI10 (false): expected 409 with consent message, got %d (%s)", resp.StatusCode, string(resp.Body))
	}

	// Member grants consent -> true.
	if resp := api.DoAs(amir, http.MethodPatch, "/v1/me", map[string]any{"ai_planning_consent": true}); resp.StatusCode != http.StatusOK {
		t.Fatalf("set consent true: %d (%s)", resp.StatusCode, string(resp.Body))
	}
	if resp := api.DoAs(elena, http.MethodPatch, "/v1/me", map[string]any{"ai_planning_consent": true}); resp.StatusCode != http.StatusOK {
		t.Fatalf("elena set consent true: %d (%s)", resp.StatusCode, string(resp.Body))
	}

	// R-AI8: non-human-coach roles rejected when proposing.
	if resp := api.DoAs(helper, http.MethodPost, "/v1/links/"+amirLink.ID+"/session-proposals", map[string]any{}); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("R-AI8: assistant propose expected 403, got %d", resp.StatusCode)
	}
	if resp := api.DoAs(maxAI, http.MethodPost, "/v1/links/"+elenaLink.ID+"/session-proposals", map[string]any{}); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("R-AI8: AI coach propose expected 403, got %d", resp.StatusCode)
	}
	if resp := api.DoAs(supervisor, http.MethodPost, "/v1/links/"+elenaLink.ID+"/session-proposals", map[string]any{}); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("R-AI8: supervisor propose expected 403, got %d", resp.StatusCode)
	}
	if resp := api.DoAs(amir, http.MethodPost, "/v1/links/"+amirLink.ID+"/session-proposals", map[string]any{}); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("R-AI8: client propose expected 403, got %d", resp.StatusCode)
	}
	if resp := api.DoAs(stranger, http.MethodPost, "/v1/links/"+amirLink.ID+"/session-proposals", map[string]any{}); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("R-X1: stranger propose expected 404, got %d", resp.StatusCode)
	}

	// Human coach Sara creates proposal #1 with a one-off note.
	const oneOffNote = "SECRET_ONEOFF_NOTE: Upper body today, 45 minutes"
	p1Resp := api.DoAs(sara, http.MethodPost, "/v1/links/"+amirLink.ID+"/session-proposals", map[string]any{
		"note": oneOffNote,
	})
	if p1Resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST session-proposals #1: %d (%s)", p1Resp.StatusCode, string(p1Resp.Body))
	}
	var p1 struct {
		ID            string          `json:"id"`
		Status        string          `json:"status"`
		Position      int32           `json:"position"`
		Title         string          `json:"title"`
		Notes         string          `json:"notes"`
		AIRationale   string          `json:"ai_rationale"`
		AIModel       string          `json:"ai_model"`
		AIContext     json.RawMessage `json:"ai_context"`
		AIRequestedBy *string         `json:"ai_requested_by"`
		Exercises     []struct {
			Exercise struct {
				ID string `json:"id"`
			} `json:"exercise"`
			TargetSets int32  `json:"target_sets"`
			TargetReps string `json:"target_reps"`
		} `json:"exercises"`
		Provenance struct {
			Author struct {
				ID          string `json:"id"`
				Kind        string `json:"kind"`
				DisplayName string `json:"display_name"`
			} `json:"author"`
			AIInvolved           bool   `json:"ai_involved"`
			EditedBeforeApproval bool   `json:"edited_before_approval"`
			Label                string `json:"label"`
		} `json:"provenance"`
	}
	p1Resp.DecodeJSON(t, &p1)

	if p1.Status != "proposed" || p1.Position != 0 {
		t.Fatalf("expected status=proposed position=0, got status=%q position=%d", p1.Status, p1.Position)
	}
	if len(p1.Exercises) < 5 || len(p1.Exercises) > 8 {
		t.Fatalf("expected 5..8 exercises, got %d", len(p1.Exercises))
	}
	if p1.Provenance.Author.ID != ai.SpotterAIActorID || p1.Provenance.Author.Kind != "agent" || p1.Provenance.Author.DisplayName != "Spotter AI" || !p1.Provenance.AIInvolved {
		t.Fatalf("unexpected proposal provenance: %+v", p1.Provenance)
	}
	if p1.AIRationale == "" || p1.AIModel == "" || len(p1.AIContext) == 0 || p1.AIRequestedBy == nil || *p1.AIRequestedBy != sara.ID {
		t.Fatalf("expected ai_rationale, ai_model, ai_context, ai_requested_by on proposal")
	}

	// R-AI3: verify ai_context includes required sections and ZERO PII (no names, emails, actor/link IDs).
	ctxStr := string(p1.AIContext)
	for _, mustContain := range []string{
		"Desk worker building strength",
		"COACH_ONLY_SUMMARY_NOTE",
		standingInstr,
		clientInstr,
		"Prior Full Body",
		"Slight twinge on press",
		"Queued Session",
		oneOffNote,
	} {
		if !strings.Contains(ctxStr, mustContain) {
			t.Errorf("R-AI3: ai_context missing expected %q", mustContain)
		}
	}
	for _, forbiddenPII := range []string{
		"Amir UniqueClientName",
		"Sara UniqueCoachName",
		amir.Email,
		sara.Email,
		amir.ID,
		sara.ID,
		amirLink.ID,
	} {
		if strings.Contains(ctxStr, forbiddenPII) {
			t.Errorf("R-AI3 PII violation: ai_context contains %q", forbiddenPII)
		}
	}

	// R-AI8: members get 404 on ALL proposed session operations; assistant gets 403.
	for _, check := range []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodGet, "/v1/links/" + amirLink.ID + "/sessions?status=proposed", nil},
		{http.MethodGet, "/v1/sessions/" + p1.ID, nil},
		{http.MethodPatch, "/v1/sessions/" + p1.ID, map[string]any{"title": "Nope"}},
		{http.MethodDelete, "/v1/sessions/" + p1.ID, nil},
		{http.MethodPost, "/v1/sessions/" + p1.ID + "/accept", map[string]any{}},
		{http.MethodPost, "/v1/sessions/" + p1.ID + "/regenerate", map[string]any{}},
	} {
		if r := api.DoAs(amir, check.method, check.path, check.body); r.StatusCode != http.StatusNotFound {
			t.Errorf("R-AI8: client %s %s expected 404, got %d (%s)", check.method, check.path, r.StatusCode, string(r.Body))
		}
		if r := api.DoAs(helper, check.method, check.path, check.body); r.StatusCode != http.StatusForbidden {
			t.Errorf("R-AI8: assistant %s %s expected 403, got %d (%s)", check.method, check.path, r.StatusCode, string(r.Body))
		}
	}

	// R-AI9: Create proposals #2 and #3, then verify #4 returns 409 conflict.
	var p2, p3 struct {
		ID string `json:"id"`
	}
	if r := api.DoAs(sara, http.MethodPost, "/v1/links/"+amirLink.ID+"/session-proposals", map[string]any{}); r.StatusCode != http.StatusCreated {
		t.Fatalf("proposal #2: %d (%s)", r.StatusCode, string(r.Body))
	} else {
		r.DecodeJSON(t, &p2)
	}
	if r := api.DoAs(sara, http.MethodPost, "/v1/links/"+amirLink.ID+"/session-proposals", map[string]any{}); r.StatusCode != http.StatusCreated {
		t.Fatalf("proposal #3: %d (%s)", r.StatusCode, string(r.Body))
	} else {
		r.DecodeJSON(t, &p3)
	}
	if r := api.DoAs(sara, http.MethodPost, "/v1/links/"+amirLink.ID+"/session-proposals", map[string]any{}); r.StatusCode != http.StatusConflict {
		t.Fatalf("R-AI9: 4th open proposal expected 409, got %d (%s)", r.StatusCode, string(r.Body))
	}

	// R-AI7: Queue invariant untouched by 3 open proposals + tick never reveals proposals.
	if tickResp := api.Tick(); tickResp.StatusCode != http.StatusOK {
		t.Fatalf("tick: %d (%s)", tickResp.StatusCode, string(tickResp.Body))
	}
	var mySess struct {
		Sessions []struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"sessions"`
	}
	api.DoAs(amir, http.MethodGet, "/v1/me/sessions", nil).DecodeJSON(t, &mySess)
	if len(mySess.Sessions) != 4 {
		t.Fatalf("R-AI7: expected 4 visible queued sessions for member, got %d", len(mySess.Sessions))
	}
	for _, s := range mySess.Sessions {
		if s.Status == "proposed" {
			t.Fatalf("R-AI7: proposed session leaked into GET /v1/me/sessions")
		}
	}
	var clientsPage struct {
		Items []struct {
			LinkID       string `json:"link_id"`
			VisibleCount int32  `json:"visible_count"`
			HiddenCount  int32  `json:"hidden_count"`
		} `json:"items"`
	}
	api.DoAs(sara, http.MethodGet, "/v1/clients", nil).DecodeJSON(t, &clientsPage)
	for _, c := range clientsPage.Items {
		if c.LinkID == amirLink.ID && (c.VisibleCount != 4 || c.HiddenCount != 0) {
			t.Fatalf("R-AI7: proposals affected queue counts: visible=%d hidden=%d", c.VisibleCount, c.HiddenCount)
		}
	}
	// Default GET /v1/links/{id}/sessions excludes proposed; ?status=proposed returns all 3.
	var defaultList, propList struct {
		Items []struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"items"`
	}
	api.DoAs(sara, http.MethodGet, "/v1/links/"+amirLink.ID+"/sessions", nil).DecodeJSON(t, &defaultList)
	for _, s := range defaultList.Items {
		if s.Status == "proposed" {
			t.Fatalf("default listLinkSessions must exclude proposed sessions")
		}
	}
	api.DoAs(sara, http.MethodGet, "/v1/links/"+amirLink.ID+"/sessions?status=proposed", nil).DecodeJSON(t, &propList)
	if len(propList.Items) != 3 {
		t.Fatalf("expected 3 proposed sessions, got %d", len(propList.Items))
	}

	// Regenerate p3 in place (R-AI7, R-AI11), then discard p3 (R-AI7, R-AI11).
	regenResp := api.DoAs(sara, http.MethodPost, "/v1/sessions/"+p3.ID+"/regenerate", map[string]any{"note": "Focus on lower body"})
	if regenResp.StatusCode != http.StatusOK {
		t.Fatalf("regenerate p3: %d (%s)", regenResp.StatusCode, string(regenResp.Body))
	}
	if r := api.DoAs(sara, http.MethodDelete, "/v1/sessions/"+p3.ID, nil); r.StatusCode != http.StatusNoContent {
		t.Fatalf("discard p3: %d (%s)", r.StatusCode, string(r.Body))
	}
	if r := api.DoAs(sara, http.MethodGet, "/v1/sessions/"+p3.ID, nil); r.StatusCode != http.StatusNotFound {
		t.Fatalf("discarded p3 should return 404, got %d", r.StatusCode)
	}

	// Edit p1 via PATCH /v1/sessions/{id} -> author stays Spotter AI, edited_before_approval=true (R-AI7).
	editResp := api.DoAs(sara, http.MethodPatch, "/v1/sessions/"+p1.ID, map[string]any{
		"title": "Coach-Refined AI Session",
		"exercises": []map[string]any{
			{"exercise_id": exID2, "target_sets": 4, "target_reps": "6"},
		},
	})
	if editResp.StatusCode != http.StatusOK {
		t.Fatalf("edit p1: %d (%s)", editResp.StatusCode, string(editResp.Body))
	}
	var p1Edited struct {
		Status     string `json:"status"`
		Provenance struct {
			Author struct {
				ID   string `json:"id"`
				Kind string `json:"kind"`
			} `json:"author"`
			EditedBeforeApproval bool `json:"edited_before_approval"`
		} `json:"provenance"`
	}
	editResp.DecodeJSON(t, &p1Edited)
	if p1Edited.Status != "proposed" || p1Edited.Provenance.Author.ID != ai.SpotterAIActorID || !p1Edited.Provenance.EditedBeforeApproval {
		t.Fatalf("R-AI7: unexpected edited proposal state: %+v", p1Edited)
	}

	// Remove 2 of the 4 queued sessions so accepting p1 and p2 fills the visible window immediately (R-Q1, R-Q3).
	for _, qid := range queuedIDs[:2] {
		if r := api.DoAs(sara, http.MethodDelete, "/v1/sessions/"+qid, nil); r.StatusCode != http.StatusNoContent {
			t.Fatalf("delete queued session %s: %d (%s)", qid, r.StatusCode, string(r.Body))
		}
	}

	// Accept p1 at position 1 (visible to member immediately!) and accept p2 at position 2 (also visible!).
	acc1Resp := api.DoAs(sara, http.MethodPost, "/v1/sessions/"+p1.ID+"/accept", map[string]any{"position": 1})
	if acc1Resp.StatusCode != http.StatusOK {
		t.Fatalf("accept p1: %d (%s)", acc1Resp.StatusCode, string(acc1Resp.Body))
	}
	acc2Resp := api.DoAs(sara, http.MethodPost, "/v1/sessions/"+p2.ID+"/accept", map[string]any{"position": 2})
	if acc2Resp.StatusCode != http.StatusOK {
		t.Fatalf("accept p2: %d (%s)", acc2Resp.StatusCode, string(acc2Resp.Body))
	}

	// Member reads /v1/me/sessions: sees exact R-P3 provenance labels and ZERO AI internals (R-AI4, R-AI7).
	memberSessResp := api.DoAs(amir, http.MethodGet, "/v1/me/sessions", nil)
	if memberSessResp.StatusCode != http.StatusOK {
		t.Fatalf("member GET /v1/me/sessions: %d (%s)", memberSessResp.StatusCode, string(memberSessResp.Body))
	}
	rawMemberBody := string(memberSessResp.Body)
	for _, secret := range []string{"ai_rationale", "ai_context", "ai_model", "ai_requested_by", standingInstr, clientInstr, oneOffNote} {
		if strings.Contains(rawMemberBody, secret) {
			t.Fatalf("R-AI4 violation: member /v1/me/sessions leaked %q", secret)
		}
	}
	var memberSess struct {
		Sessions []struct {
			ID         string `json:"id"`
			Provenance struct {
				Author struct {
					Kind string `json:"kind"`
				} `json:"author"`
				AIInvolved           bool   `json:"ai_involved"`
				EditedBeforeApproval bool   `json:"edited_before_approval"`
				Label                string `json:"label"`
			} `json:"provenance"`
		} `json:"sessions"`
	}
	memberSessResp.DecodeJSON(t, &memberSess)
	foundEdited, foundUnedited := false, false
	for _, s := range memberSess.Sessions {
		if s.ID == p1.ID {
			foundEdited = true
			want := "Drafted by AI, edited and approved by Sara UniqueCoachName"
			if s.Provenance.Label != want || s.Provenance.Author.Kind != "agent" || !s.Provenance.AIInvolved || !s.Provenance.EditedBeforeApproval {
				t.Fatalf("R-AI7/R-P3 edited label mismatch: got %+v, want %q", s.Provenance, want)
			}
		}
		if s.ID == p2.ID {
			foundUnedited = true
			want := "Drafted by AI, approved by Sara UniqueCoachName"
			if s.Provenance.Label != want || s.Provenance.Author.Kind != "agent" || !s.Provenance.AIInvolved || s.Provenance.EditedBeforeApproval {
				t.Fatalf("R-AI7/R-P3 unedited label mismatch: got %+v, want %q", s.Provenance, want)
			}
		}
	}
	if !foundEdited || !foundUnedited {
		t.Fatalf("expected both accepted proposals visible in /v1/me/sessions (edited=%v unedited=%v)", foundEdited, foundUnedited)
	}

	// Verify coach event feed recorded proposal.created, proposal.regenerated, proposal.discarded, proposal.accepted
	// and NO session.deleted for discarded proposal (R-AI11).
	coachFeed := api.Events(sara, "")
	seen := map[string]int{}
	for _, ev := range coachFeed.Events {
		seen[ev.Type]++
	}
	for _, evType := range []string{"proposal.created", "proposal.regenerated", "proposal.discarded", "proposal.accepted"} {
		if seen[evType] == 0 {
			t.Errorf("R-AI11: expected coach feed to include %s, got %+v", evType, seen)
		}
	}
	if seen["session.deleted"] != 2 {
		t.Errorf("R-AI11: expected exactly 2 session.deleted events (from queued deletes, not discarded proposal), got %d", seen["session.deleted"])
	}
}

func TestW11_DailyCoachLimit_R_AI9(t *testing.T) {
	t.Parallel()

	api := testkit.NewAPIWithOptions(t, testkit.APIOptions{
		AIMaxOpenProposals:          10,
		AIMaxDailyProposalsPerCoach: 2,
	})
	sara := api.HumanCoach("sara-limit")
	amir := api.ClientActor("amir-limit")
	var link struct {
		ID string `json:"id"`
	}
	api.DoAs(amir, http.MethodPost, "/v1/me/coach", map[string]any{"coach_id": sara.ID}).DecodeJSON(t, &link)
	api.DoAs(amir, http.MethodPatch, "/v1/me", map[string]any{"ai_planning_consent": true})

	for i := 1; i <= 2; i++ {
		if r := api.DoAs(sara, http.MethodPost, "/v1/links/"+link.ID+"/session-proposals", map[string]any{}); r.StatusCode != http.StatusCreated {
			t.Fatalf("call %d: expected 201, got %d (%s)", i, r.StatusCode, string(r.Body))
		}
	}

	// 3rd call on same UTC day -> 429 rate_limited.
	r3 := api.DoAs(sara, http.MethodPost, "/v1/links/"+link.ID+"/session-proposals", map[string]any{})
	if r3.StatusCode != http.StatusTooManyRequests || !strings.Contains(string(r3.Body), `"rate_limited"`) {
		t.Fatalf("R-AI9: expected 429 rate_limited, got %d (%s)", r3.StatusCode, string(r3.Body))
	}

	// Advance clock into next UTC day -> succeeds again.
	api.Clock.Advance(24 * time.Hour)
	if r4 := api.DoAs(sara, http.MethodPost, "/v1/links/"+link.ID+"/session-proposals", map[string]any{}); r4.StatusCode != http.StatusCreated {
		t.Fatalf("R-AI9 next day: expected 201, got %d (%s)", r4.StatusCode, string(r4.Body))
	}
}

type scriptedProposer struct {
	calls int
	fn    func(attempt int, input ai.Context, validationErrors []string) (ai.RawResult, error)
}

func (s *scriptedProposer) ModelName() string { return "scripted-test-model" }

func (s *scriptedProposer) Propose(_ context.Context, input ai.Context, validationErrors []string) (ai.RawResult, error) {
	s.calls++
	return s.fn(s.calls, input, validationErrors)
}

func TestW11_InvalidOutputRetryOnceThen502_R_AI6(t *testing.T) {
	t.Parallel()

	// Case 1: invalid on attempt 1 -> retried with validation errors -> succeeds on attempt 2 (201).
	var sawErrorsOnRetry bool
	retryProposer := &scriptedProposer{
		fn: func(attempt int, input ai.Context, validationErrors []string) (ai.RawResult, error) {
			if attempt == 1 {
				return ai.RawResult{
					Model: "scripted-test-model",
					Output: ai.ProposalOutput{
						Title:     "Bad Proposal",
						Rationale: "Too few exercises and bad ID",
						Exercises: []ai.ProposedExercise{
							{ExerciseID: "not-in-library", TargetSets: 3, TargetReps: 8, RestSeconds: 60},
						},
					},
				}, nil
			}
			sawErrorsOnRetry = len(validationErrors) > 0
			return ai.NewFakeProposer().Propose(context.Background(), input, validationErrors)
		},
	}

	api1 := testkit.NewAPIWithOptions(t, testkit.APIOptions{Proposer: retryProposer})
	sara1 := api1.HumanCoach("sara-retry")
	amir1 := api1.ClientActor("amir-retry")
	var link1 struct {
		ID string `json:"id"`
	}
	api1.DoAs(amir1, http.MethodPost, "/v1/me/coach", map[string]any{"coach_id": sara1.ID}).DecodeJSON(t, &link1)
	api1.DoAs(amir1, http.MethodPatch, "/v1/me", map[string]any{"ai_planning_consent": true})

	resp1 := api1.DoAs(sara1, http.MethodPost, "/v1/links/"+link1.ID+"/session-proposals", map[string]any{})
	if resp1.StatusCode != http.StatusCreated {
		t.Fatalf("R-AI6 retry success: expected 201, got %d (%s)", resp1.StatusCode, string(resp1.Body))
	}
	if retryProposer.calls != 2 || !sawErrorsOnRetry {
		t.Fatalf("R-AI6 expected 2 calls with validation errors on retry, got calls=%d sawErrors=%v", retryProposer.calls, sawErrorsOnRetry)
	}

	// Case 2: invalid on both attempts -> returns 502 ai_failed with coach-readable message.
	alwaysBad := &scriptedProposer{
		fn: func(_ int, _ ai.Context, _ []string) (ai.RawResult, error) {
			return ai.RawResult{
				Model: "scripted-test-model",
				Output: ai.ProposalOutput{
					Title:     "Still Invalid",
					Rationale: "Only 2 exercises",
					Exercises: []ai.ProposedExercise{
						{ExerciseID: "fake-1", TargetSets: 3, TargetReps: 10, RestSeconds: 60},
						{ExerciseID: "fake-2", TargetSets: 3, TargetReps: 10, RestSeconds: 60},
					},
				},
			}, nil
		},
	}

	api2 := testkit.NewAPIWithOptions(t, testkit.APIOptions{Proposer: alwaysBad})
	sara2 := api2.HumanCoach("sara-502")
	amir2 := api2.ClientActor("amir-502")
	var link2 struct {
		ID string `json:"id"`
	}
	api2.DoAs(amir2, http.MethodPost, "/v1/me/coach", map[string]any{"coach_id": sara2.ID}).DecodeJSON(t, &link2)
	api2.DoAs(amir2, http.MethodPatch, "/v1/me", map[string]any{"ai_planning_consent": true})

	resp2 := api2.DoAs(sara2, http.MethodPost, "/v1/links/"+link2.ID+"/session-proposals", map[string]any{})
	if resp2.StatusCode != http.StatusBadGateway {
		t.Fatalf("R-AI6 double failure: expected 502, got %d (%s)", resp2.StatusCode, string(resp2.Body))
	}
	if !strings.Contains(string(resp2.Body), `"ai_failed"`) {
		t.Fatalf("R-AI6 double failure: expected error code ai_failed, got %s", string(resp2.Body))
	}
	if alwaysBad.calls != 2 {
		t.Fatalf("R-AI6 expected exactly 2 attempts (1 initial + 1 retry), got %d", alwaysBad.calls)
	}
}

// TestW11_ConsentWithdrawalAndLinkEndDiscardOpenProposals_R_AI10 verifies that withdrawing
// ai_planning_consent (to false or null) OR ending a coaching link deletes all open proposals
// (including their ai_context) in the same transaction and emits proposal.discarded for each.
func TestW11_ConsentWithdrawalAndLinkEndDiscardOpenProposals_R_AI10(t *testing.T) {
	// Not t.Parallel(): asserts on pg_snapshot_xmin-gated GET /v1/events (EV-4).

	api := testkit.NewAPI(t)
	sara := api.HumanCoach("sara-cleanup")
	omid := api.HumanCoach("omid-cleanup")
	amir := api.ClientActor("amir-cleanup")

	var link1 struct {
		ID string `json:"id"`
	}
	if r := api.DoAs(amir, http.MethodPost, "/v1/me/coach", map[string]any{"coach_id": sara.ID}); r.StatusCode != http.StatusOK {
		t.Fatalf("link amir->sara: %d (%s)", r.StatusCode, string(r.Body))
	} else {
		r.DecodeJSON(t, &link1)
	}
	if r := api.DoAs(amir, http.MethodPatch, "/v1/me", map[string]any{"ai_planning_consent": true}); r.StatusCode != http.StatusOK {
		t.Fatalf("grant consent: %d (%s)", r.StatusCode, string(r.Body))
	}

	createProposal := func(coach testkit.TestActor, linkID string) string {
		t.Helper()
		r := api.DoAs(coach, http.MethodPost, "/v1/links/"+linkID+"/session-proposals", map[string]any{"note": "test"})
		if r.StatusCode != http.StatusCreated {
			t.Fatalf("create proposal: %d (%s)", r.StatusCode, string(r.Body))
		}
		var out struct {
			ID string `json:"id"`
		}
		r.DecodeJSON(t, &out)
		return out.ID
	}

	countOpenInDB := func(linkID string) int {
		t.Helper()
		var n int
		if err := api.Pool.QueryRow(context.Background(),
			`SELECT COUNT(*) FROM plan_sessions WHERE coach_client_id = $1 AND status = 'proposed'`, linkID,
		).Scan(&n); err != nil {
			t.Fatalf("count open proposals in db: %v", err)
		}
		return n
	}

	// Path A: member sets ai_planning_consent = false -> deletes both open proposals and emits proposal.discarded for each.
	p1 := createProposal(sara, link1.ID)
	p2 := createProposal(sara, link1.ID)
	if countOpenInDB(link1.ID) != 2 {
		t.Fatalf("expected 2 open proposals before consent withdrawal")
	}

	saraCursor := api.Events(sara, "").NextCursor
	if r := api.DoAs(amir, http.MethodPatch, "/v1/me", map[string]any{"ai_planning_consent": false}); r.StatusCode != http.StatusOK {
		t.Fatalf("withdraw consent false: %d (%s)", r.StatusCode, string(r.Body))
	}
	if got := countOpenInDB(link1.ID); got != 0 {
		t.Fatalf("R-AI10: expected 0 open proposals after consent=false, got %d", got)
	}
	feedA := api.Events(sara, saraCursor)
	discardedA := map[string]bool{}
	for _, ev := range feedA.Events {
		if ev.Type == "proposal.discarded" && ev.Subject.ID != nil {
			discardedA[*ev.Subject.ID] = true
		}
	}
	if !discardedA[p1] || !discardedA[p2] {
		t.Fatalf("R-AI10: expected proposal.discarded for %s and %s on consent=false, got %+v", p1, p2, discardedA)
	}

	// Path B: member sets ai_planning_consent = null -> deletes open proposal and emits proposal.discarded.
	if r := api.DoAs(amir, http.MethodPatch, "/v1/me", map[string]any{"ai_planning_consent": true}); r.StatusCode != http.StatusOK {
		t.Fatalf("re-grant consent: %d (%s)", r.StatusCode, string(r.Body))
	}
	p3 := createProposal(sara, link1.ID)
	saraCursor = api.Events(sara, "").NextCursor
	if r := api.DoAs(amir, http.MethodPatch, "/v1/me", map[string]any{"ai_planning_consent": nil}); r.StatusCode != http.StatusOK {
		t.Fatalf("withdraw consent null: %d (%s)", r.StatusCode, string(r.Body))
	}
	if got := countOpenInDB(link1.ID); got != 0 {
		t.Fatalf("R-AI10: expected 0 open proposals after consent=null, got %d", got)
	}
	feedB := api.Events(sara, saraCursor)
	foundP3 := false
	for _, ev := range feedB.Events {
		if ev.Type == "proposal.discarded" && ev.Subject.ID != nil && *ev.Subject.ID == p3 {
			foundP3 = true
		}
	}
	if !foundP3 {
		t.Fatalf("R-AI10: expected proposal.discarded for %s on consent=null", p3)
	}

	// Path C1: member switches coach via POST /v1/me/coach -> ended link's open proposals deleted + proposal.discarded emitted.
	if r := api.DoAs(amir, http.MethodPatch, "/v1/me", map[string]any{"ai_planning_consent": true}); r.StatusCode != http.StatusOK {
		t.Fatalf("re-grant consent for link switch: %d (%s)", r.StatusCode, string(r.Body))
	}
	p4 := createProposal(sara, link1.ID)
	p5 := createProposal(sara, link1.ID)
	saraCursor = api.Events(sara, "").NextCursor

	var link2 struct {
		ID string `json:"id"`
	}
	if r := api.DoAs(amir, http.MethodPost, "/v1/me/coach", map[string]any{"coach_id": omid.ID}); r.StatusCode != http.StatusOK {
		t.Fatalf("switch amir->omid: %d (%s)", r.StatusCode, string(r.Body))
	} else {
		r.DecodeJSON(t, &link2)
	}
	if got := countOpenInDB(link1.ID); got != 0 {
		t.Fatalf("R-AI10: expected 0 open proposals on ended link1 after coach switch, got %d", got)
	}
	feedC1 := api.Events(sara, saraCursor)
	discardedC1 := map[string]bool{}
	for _, ev := range feedC1.Events {
		if ev.Type == "proposal.discarded" && ev.Subject.ID != nil {
			discardedC1[*ev.Subject.ID] = true
		}
	}
	if !discardedC1[p4] || !discardedC1[p5] {
		t.Fatalf("R-AI10: expected proposal.discarded for %s and %s on link end, got %+v", p4, p5, discardedC1)
	}

	// Path C2: member switches coach via invitation acceptance -> Omid's ended link's open proposal deleted + proposal.discarded emitted.
	p6 := createProposal(omid, link2.ID)
	omidCursor := api.Events(omid, "").NextCursor
	var inv struct {
		Token string `json:"token"`
	}
	if r := api.DoAs(sara, http.MethodPost, "/v1/invitations", nil); r.StatusCode != http.StatusCreated {
		t.Fatalf("sara create invite: %d (%s)", r.StatusCode, string(r.Body))
	} else {
		r.DecodeJSON(t, &inv)
	}
	if r := api.DoAs(amir, http.MethodPost, "/v1/invitations/"+inv.Token+"/accept", nil); r.StatusCode != http.StatusOK {
		t.Fatalf("amir accept invite: %d (%s)", r.StatusCode, string(r.Body))
	}
	if got := countOpenInDB(link2.ID); got != 0 {
		t.Fatalf("R-AI10: expected 0 open proposals on ended link2 after invitation switch, got %d", got)
	}
	feedC2 := api.Events(omid, omidCursor)
	foundP6 := false
	for _, ev := range feedC2.Events {
		if ev.Type == "proposal.discarded" && ev.Subject.ID != nil && *ev.Subject.ID == p6 {
			foundP6 = true
		}
	}
	if !foundP6 {
		t.Fatalf("R-AI10: expected proposal.discarded for %s on invitation coach switch", p6)
	}
}

// TestW11_AcceptClearsAIContextKeepsMetadata_R_AI7 verifies AcceptProposedSession sets
// ai_context = NULL while preserving ai_model, ai_rationale, and ai_requested_by.
func TestW11_AcceptClearsAIContextKeepsMetadata_R_AI7(t *testing.T) {
	t.Parallel()

	api := testkit.NewAPI(t)
	sara := api.HumanCoach("sara-ctx")
	amir := api.ClientActor("amir-ctx")

	var link struct {
		ID string `json:"id"`
	}
	api.DoAs(amir, http.MethodPost, "/v1/me/coach", map[string]any{"coach_id": sara.ID}).DecodeJSON(t, &link)
	api.DoAs(amir, http.MethodPatch, "/v1/me", map[string]any{"ai_planning_consent": true})

	propResp := api.DoAs(sara, http.MethodPost, "/v1/links/"+link.ID+"/session-proposals", map[string]any{"note": "Upper"})
	if propResp.StatusCode != http.StatusCreated {
		t.Fatalf("create proposal: %d (%s)", propResp.StatusCode, string(propResp.Body))
	}
	var prop struct {
		ID            string          `json:"id"`
		AIModel       string          `json:"ai_model"`
		AIRationale   string          `json:"ai_rationale"`
		AIContext     json.RawMessage `json:"ai_context"`
		AIRequestedBy *string         `json:"ai_requested_by"`
	}
	propResp.DecodeJSON(t, &prop)
	if len(prop.AIContext) == 0 || prop.AIModel == "" || prop.AIRationale == "" || prop.AIRequestedBy == nil {
		t.Fatalf("expected all AI fields populated on open proposal, got %+v", prop)
	}

	accResp := api.DoAs(sara, http.MethodPost, "/v1/sessions/"+prop.ID+"/accept", map[string]any{})
	if accResp.StatusCode != http.StatusOK {
		t.Fatalf("accept proposal: %d (%s)", accResp.StatusCode, string(accResp.Body))
	}
	var accepted struct {
		Status        string          `json:"status"`
		AIModel       string          `json:"ai_model"`
		AIRationale   string          `json:"ai_rationale"`
		AIContext     json.RawMessage `json:"ai_context"`
		AIRequestedBy *string         `json:"ai_requested_by"`
	}
	accResp.DecodeJSON(t, &accepted)
	if accepted.Status != "queued" {
		t.Fatalf("expected status queued, got %q", accepted.Status)
	}
	if len(accepted.AIContext) != 0 {
		t.Fatalf("R-AI7: expected ai_context cleared on accept, got %s", string(accepted.AIContext))
	}
	if accepted.AIModel != prop.AIModel || accepted.AIRationale != prop.AIRationale || accepted.AIRequestedBy == nil || *accepted.AIRequestedBy != sara.ID {
		t.Fatalf("R-AI7: expected ai_model/ai_rationale/ai_requested_by preserved after accept, got %+v", accepted)
	}

	// Verify DB column ai_context IS NULL.
	var ctxIsNull bool
	var dbModel, dbRationale string
	if err := api.Pool.QueryRow(context.Background(),
		`SELECT ai_context IS NULL, ai_model, ai_rationale FROM plan_sessions WHERE id = $1`, prop.ID,
	).Scan(&ctxIsNull, &dbModel, &dbRationale); err != nil {
		t.Fatalf("query plan_sessions: %v", err)
	}
	if !ctxIsNull || dbModel != prop.AIModel || dbRationale != prop.AIRationale {
		t.Fatalf("R-AI7 DB check failed: ai_context_is_null=%v model=%q rationale=%q", ctxIsNull, dbModel, dbRationale)
	}
}

type virtualTimerEntry struct {
	deadline time.Duration
	cancel   context.CancelCauseFunc
	done     bool
}

type virtualTimeoutClock struct {
	mu       sync.Mutex
	now      time.Duration
	entries  []*virtualTimerEntry
	recorded []time.Duration
}

func (v *virtualTimeoutClock) WithTimeout(parent context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	ctx, cancelCause := context.WithCancelCause(parent)
	v.mu.Lock()
	v.recorded = append(v.recorded, d)
	entry := &virtualTimerEntry{
		deadline: v.now + d,
		cancel:   cancelCause,
	}
	v.entries = append(v.entries, entry)
	v.mu.Unlock()

	return ctx, func() {
		v.mu.Lock()
		entry.done = true
		v.mu.Unlock()
		cancelCause(context.Canceled)
	}
}

func (v *virtualTimeoutClock) Advance(delta time.Duration) {
	v.mu.Lock()
	v.now += delta
	now := v.now
	var toCancel []context.CancelCauseFunc
	for _, e := range v.entries {
		if !e.done && e.deadline <= now {
			e.done = true
			toCancel = append(toCancel, e.cancel)
		}
	}
	v.mu.Unlock()
	for _, fn := range toCancel {
		fn(context.DeadlineExceeded)
	}
}

type channelGatedProposer struct {
	started chan struct{}
	release chan struct{}
	ctxErr  chan error
	inner   ai.Proposer
}

func (c *channelGatedProposer) ModelName() string { return "channel-gated-test-model" }

func (c *channelGatedProposer) Propose(ctx context.Context, input ai.Context, valErrs []string) (ai.RawResult, error) {
	select {
	case c.started <- struct{}{}:
	default:
	}
	select {
	case <-c.release:
		c.ctxErr <- ctx.Err()
		return c.inner.Propose(ctx, input, valErrs)
	case <-ctx.Done():
		c.ctxErr <- ctx.Err()
		return ai.RawResult{Model: c.ModelName()}, ctx.Err()
	}
}

// TestW11_RouteAwareTimeout_ExactPathsAnd35sProposal_R_AI2 verifies without sleeping that:
// 1. Only exact paths POST /v1/links/{id}/session-proposals and POST /v1/sessions/{id}/regenerate get 55s.
// 2. A proposal call waiting 35 virtual seconds succeeds with 201 Created.
// 3. An ordinary route (and non-matching paths ending in /regenerate) still time out at 30 virtual seconds.
func TestW11_RouteAwareTimeout_ExactPathsAnd35sProposal_R_AI2(t *testing.T) {
	t.Parallel()

	// 1. Exact path matching unit checks (no accidental suffix matching).
	pathCases := []struct {
		method string
		path   string
		want   bool
	}{
		{http.MethodPost, "/v1/links/abc-123/session-proposals", true},
		{http.MethodPost, "/v1/sessions/xyz-456/regenerate", true},
		{http.MethodGet, "/v1/links/abc-123/session-proposals", false},
		{http.MethodGet, "/v1/sessions/xyz-456/regenerate", false},
		{http.MethodPost, "/v1/other/xyz-456/regenerate", false},
		{http.MethodPost, "/v1/admin/keys/xyz/regenerate", false},
		{http.MethodPost, "/v1/links/abc-123/extra/session-proposals", false},
		{http.MethodPost, "/v1/sessions//regenerate", false},
		{http.MethodGet, "/v1/me", false},
	}
	for _, tc := range pathCases {
		if got := httpapi.IsAIProposalTimeoutRoute(tc.method, tc.path); got != tc.want {
			t.Errorf("IsAIProposalTimeoutRoute(%s, %q) = %v, want %v", tc.method, tc.path, got, tc.want)
		}
	}

	// 2. Full API test: POST /v1/links/{id}/session-proposals waits 35 virtual seconds and succeeds (201).
	vclock := &virtualTimeoutClock{}
	gated := &channelGatedProposer{
		started: make(chan struct{}, 1),
		release: make(chan struct{}),
		ctxErr:  make(chan error, 1),
		inner:   ai.NewFakeProposer(),
	}
	api := testkit.NewAPIWithOptions(t, testkit.APIOptions{
		Proposer:    gated,
		TimeoutFunc: vclock.WithTimeout,
	})
	sara := api.HumanCoach("sara-timeout")
	amir := api.ClientActor("amir-timeout")
	var link struct {
		ID string `json:"id"`
	}
	api.DoAs(amir, http.MethodPost, "/v1/me/coach", map[string]any{"coach_id": sara.ID}).DecodeJSON(t, &link)
	api.DoAs(amir, http.MethodPatch, "/v1/me", map[string]any{"ai_planning_consent": true})

	respCh := make(chan *testkit.Response, 1)
	go func() {
		respCh <- api.DoAs(sara, http.MethodPost, "/v1/links/"+link.ID+"/session-proposals", map[string]any{"note": "35s wait"})
	}()

	<-gated.started
	// Advance virtual clock by 35 seconds: proposal route has 55s timeout so it must remain alive.
	vclock.Advance(35 * time.Second)
	close(gated.release)

	if err := <-gated.ctxErr; err != nil {
		t.Fatalf("R-AI2: expected proposal context alive after 35s virtual wait, got %v", err)
	}
	resp := <-respCh
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("R-AI2: expected 201 after 35s virtual wait, got %d (%s)", resp.StatusCode, string(resp.Body))
	}

	// 3. Ordinary route & decoy /regenerate suffix still time out at 30 virtual seconds.
	for _, tc := range []struct {
		name   string
		method string
		path   string
	}{
		{"ordinary GET /v1/me", http.MethodGet, "/v1/me"},
		{"decoy POST /v1/other/123/regenerate", http.MethodPost, "/v1/other/123/regenerate"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			vc := &virtualTimeoutClock{}
			started := make(chan struct{})
			doneErr := make(chan error, 1)

			mw := httpapi.RouteAwareTimeout(30*time.Second, 55*time.Second, vc.WithTimeout)
			h := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				close(started)
				<-r.Context().Done()
				doneErr <- context.Cause(r.Context())
				w.WriteHeader(http.StatusGatewayTimeout)
			}))

			go func() {
				req := httptest.NewRequest(tc.method, tc.path, nil)
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)
			}()

			<-started
			// At 29s still alive; advancing to 35s crosses the 30s deadline and cancels with DeadlineExceeded.
			vc.Advance(29 * time.Second)
			select {
			case err := <-doneErr:
				t.Fatalf("%s timed out too early at 29s: %v", tc.name, err)
			default:
			}
			vc.Advance(6 * time.Second) // total 35s > 30s
			err := <-doneErr
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("%s expected context.DeadlineExceeded at 35s, got %v", tc.name, err)
			}
		})
	}
}
