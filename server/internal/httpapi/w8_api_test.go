package httpapi_test

import (
	"net/http"
	"testing"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/testkit"
)

// TestW8ProfileOptionsAndIntakeRules verifies R-CP2, R-CP3, R-CP6, and R-CP7:
// - GET /v1/profile/options returns labeled lists
// - partial updates carry forward all new intake fields
// - missing_fields shrinks as steps are filled and ClientSummary.profile_incomplete reflects it
// - clients cannot write summary (403)
// - invalid option values and out-of-range numbers return 400
func TestW8ProfileOptionsAndIntakeRules(t *testing.T) {
	t.Parallel()
	api := testkit.NewAPI(t)

	coach := api.HumanCoach("w8-coach")
	member := api.ClientActor("w8-member")

	var link struct {
		ID string `json:"id"`
	}
	resp := api.DoAs(member, http.MethodPost, "/v1/me/coach", map[string]any{"coach_id": coach.ID})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("pick coach: %d (%s)", resp.StatusCode, string(resp.Body))
	}
	resp.DecodeJSON(t, &link)

	// R-CP7: GET /v1/profile/options returns non-empty labeled lists.
	var opts struct {
		ExperienceLevels []struct {
			Value string `json:"value"`
			Label string `json:"label"`
		} `json:"experience_levels"`
		TrainingFocuses []struct {
			Value string `json:"value"`
			Label string `json:"label"`
		} `json:"training_focuses"`
		InjuryAreas []struct {
			Value string `json:"value"`
			Label string `json:"label"`
		} `json:"injury_areas"`
	}
	resp = api.DoAs(member, http.MethodGet, "/v1/profile/options", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("profile options: %d (%s)", resp.StatusCode, string(resp.Body))
	}
	resp.DecodeJSON(t, &opts)
	if len(opts.ExperienceLevels) != 3 || len(opts.TrainingFocuses) != 8 || len(opts.InjuryAreas) != 17 {
		t.Fatalf("unexpected option counts: exp=%d focus=%d injury=%d",
			len(opts.ExperienceLevels), len(opts.TrainingFocuses), len(opts.InjuryAreas))
	}

	// Initial profile (version 0) has all 8 missing_fields, and ClientSummary.profile_incomplete is true.
	var pv struct {
		Version         int32    `json:"version"`
		About           string   `json:"about"`
		ExperienceLevel string   `json:"experience_level"`
		TrainingFocus   []string `json:"training_focus"`
		InjuryAreas     []string `json:"injury_areas"`
		DaysPerWeek     *int32   `json:"days_per_week"`
		SessionMinutes  *int32   `json:"session_minutes"`
		CurrentRoutine  string   `json:"current_routine"`
		Goals           string   `json:"goals"`
		Injuries        string   `json:"injuries"`
		Equipment       string   `json:"equipment"`
		Schedule        string   `json:"schedule"`
		Preferences     string   `json:"preferences"`
		MissingFields   []string `json:"missing_fields"`
	}
	resp = api.DoAs(member, http.MethodGet, "/v1/links/"+link.ID+"/profile", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get profile v0: %d (%s)", resp.StatusCode, string(resp.Body))
	}
	resp.DecodeJSON(t, &pv)
	if pv.Version != 0 || len(pv.MissingFields) != 8 {
		t.Fatalf("expected version=0 and 8 missing_fields, got v=%d missing=%v", pv.Version, pv.MissingFields)
	}

	var clients struct {
		Items []struct {
			LinkID            string `json:"link_id"`
			ProfileIncomplete bool   `json:"profile_incomplete"`
		} `json:"items"`
	}
	resp = api.DoAs(coach, http.MethodGet, "/v1/clients", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list clients: %d", resp.StatusCode)
	}
	resp.DecodeJSON(t, &clients)
	if len(clients.Items) != 1 || !clients.Items[0].ProfileIncomplete {
		t.Fatalf("expected profile_incomplete=true before intake, got %+v", clients.Items)
	}

	// R-CP3: member cannot write summary (403).
	resp = api.DoAs(member, http.MethodPatch, "/v1/links/"+link.ID+"/profile", map[string]any{
		"base_version": 0,
		"summary":      "member trying to write coach summary",
	})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("R-CP3: expected 403 for member writing summary, got %d (%s)", resp.StatusCode, string(resp.Body))
	}

	// R-CP6: invalid option values and out-of-range ints return 400.
	badPayloads := []map[string]any{
		{"base_version": 0, "experience_level": "expert"},
		{"base_version": 0, "training_focus": []string{"strength", "parkour"}},
		{"base_version": 0, "injury_areas": []string{"knee_left", "elbow_middle"}},
		{"base_version": 0, "days_per_week": 8},
		{"base_version": 0, "days_per_week": -1},
		{"base_version": 0, "session_minutes": 5},
		{"base_version": 0, "session_minutes": 300},
	}
	for i, body := range badPayloads {
		resp = api.DoAs(member, http.MethodPatch, "/v1/links/"+link.ID+"/profile", body)
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("R-CP6 case %d: expected 400, got %d (%s)", i, resp.StatusCode, string(resp.Body))
		}
	}

	// R-CP2: partial writes carry forward previous fields and reduce missing_fields step by step.
	resp = api.DoAs(member, http.MethodPatch, "/v1/links/"+link.ID+"/profile", map[string]any{
		"base_version":     0,
		"about":            "Desk worker getting back into lifting.",
		"experience_level": "intermediate",
		"training_focus":   []string{"strength", "mobility", "strength"},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch v1: %d (%s)", resp.StatusCode, string(resp.Body))
	}
	resp.DecodeJSON(t, &pv)
	if pv.Version != 1 || len(pv.TrainingFocus) != 2 || len(pv.MissingFields) != 5 {
		t.Fatalf("unexpected v1 state: %+v", pv)
	}

	resp = api.DoAs(member, http.MethodPatch, "/v1/links/"+link.ID+"/profile", map[string]any{
		"base_version":    1,
		"goals":           "Squat 120 kg pain-free",
		"injury_areas":    []string{"knee_left"},
		"injuries":        "Mild patellar tendinitis on deep squats",
		"days_per_week":   3,
		"session_minutes": 50,
		"current_routine": "Running twice a week",
		"equipment":       "Full commercial gym",
		"schedule":        "Mon/Wed/Fri mornings",
		"preferences":     "Prefer barbells and short rest",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch v2: %d (%s)", resp.StatusCode, string(resp.Body))
	}
	resp.DecodeJSON(t, &pv)
	if pv.Version != 2 || pv.About != "Desk worker getting back into lifting." || pv.ExperienceLevel != "intermediate" {
		t.Fatalf("R-CP2 carry-forward failed: %+v", pv)
	}
	if pv.DaysPerWeek == nil || *pv.DaysPerWeek != 3 || pv.SessionMinutes == nil || *pv.SessionMinutes != 50 {
		t.Fatalf("expected days=3, minutes=50, got %+v", pv)
	}
	if len(pv.MissingFields) != 0 {
		t.Fatalf("expected 0 missing_fields after completing all 8 steps, got %v", pv.MissingFields)
	}

	// ClientSummary.profile_incomplete is now false!
	resp = api.DoAs(coach, http.MethodGet, "/v1/clients", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list clients after intake: %d", resp.StatusCode)
	}
	resp.DecodeJSON(t, &clients)
	if len(clients.Items) != 1 || clients.Items[0].ProfileIncomplete {
		t.Fatalf("expected profile_incomplete=false after full intake, got %+v", clients.Items)
	}
}
