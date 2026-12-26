package httpapi_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/testkit"
)

// TestW7AdminListActorsMetadata verifies GET /v1/admin/actors returns non-secret API key
// prefixes (R-A4), AI coach supervisor_id (R-R3), and assistant_coach_ids (R-R4) for /admin (W-AD1).
func TestW7AdminListActorsMetadata(t *testing.T) {
	t.Parallel()
	api := testkit.NewAPI(t)

	admin := api.Admin()
	coach := api.HumanCoach("w7-coach")

	// Create an AI coach agent and assign supervisor.
	var aiCoach struct {
		Actor struct {
			ID string `json:"id"`
		} `json:"actor"`
		APIKey struct {
			ID     string `json:"id"`
			Prefix string `json:"prefix"`
			Key    string `json:"key"`
		} `json:"api_key"`
	}
	resp := api.DoAs(admin, http.MethodPost, "/v1/admin/agents", map[string]any{
		"display_name": "Max AI",
		"role":         "coach",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create AI coach: %d (%s)", resp.StatusCode, string(resp.Body))
	}
	resp.DecodeJSON(t, &aiCoach)

	resp = api.DoAs(admin, http.MethodPut, "/v1/admin/coaches/"+aiCoach.Actor.ID+"/supervisor", map[string]any{
		"supervisor_id": coach.ID,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("set supervisor: %d (%s)", resp.StatusCode, string(resp.Body))
	}

	// Issue a second key and revoke the initial key.
	var secondKey struct {
		ID     string `json:"id"`
		Prefix string `json:"prefix"`
		Key    string `json:"key"`
	}
	resp = api.DoAs(admin, http.MethodPost, "/v1/admin/agents/"+aiCoach.Actor.ID+"/keys", map[string]any{
		"label": "rotation",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("issue second key: %d (%s)", resp.StatusCode, string(resp.Body))
	}
	resp.DecodeJSON(t, &secondKey)

	resp = api.DoAs(admin, http.MethodDelete, "/v1/admin/keys/"+aiCoach.APIKey.ID, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("revoke initial key: %d (%s)", resp.StatusCode, string(resp.Body))
	}

	// Create an assistant agent and link it to Coach Sara.
	var assistant struct {
		Actor struct {
			ID string `json:"id"`
		} `json:"actor"`
	}
	resp = api.DoAs(admin, http.MethodPost, "/v1/admin/agents", map[string]any{
		"display_name": "Helper Bot",
		"role":         "none",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create assistant: %d (%s)", resp.StatusCode, string(resp.Body))
	}
	resp.DecodeJSON(t, &assistant)

	resp = api.DoAs(admin, http.MethodPost, "/v1/admin/assistants", map[string]any{
		"assistant_id": assistant.Actor.ID,
		"coach_id":     coach.ID,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("link assistant: %d (%s)", resp.StatusCode, string(resp.Body))
	}

	// List actors and verify metadata + R-A4 (full keys never returned in list).
	resp = api.DoAs(admin, http.MethodGet, "/v1/admin/actors?limit=200", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list actors: %d (%s)", resp.StatusCode, string(resp.Body))
	}
	if strings.Contains(string(resp.Body), aiCoach.APIKey.Key) || strings.Contains(string(resp.Body), secondKey.Key) {
		t.Fatalf("R-A4 violation: full API key leaked in GET /v1/admin/actors response")
	}

	var list struct {
		Items []struct {
			ID      string `json:"id"`
			APIKeys []struct {
				ID        string  `json:"id"`
				Prefix    string  `json:"prefix"`
				Label     string  `json:"label"`
				RevokedAt *string `json:"revoked_at"`
			} `json:"api_keys"`
			SupervisorID      *string  `json:"supervisor_id"`
			AssistantCoachIDs []string `json:"assistant_coach_ids"`
		} `json:"items"`
	}
	resp.DecodeJSON(t, &list)

	var foundAI, foundAsst bool
	for _, a := range list.Items {
		switch a.ID {
		case aiCoach.Actor.ID:
			foundAI = true
			if a.SupervisorID == nil || *a.SupervisorID != coach.ID {
				t.Fatalf("expected supervisor_id=%s, got %v", coach.ID, a.SupervisorID)
			}
			if len(a.APIKeys) != 2 {
				t.Fatalf("expected 2 api_keys for AI coach, got %d", len(a.APIKeys))
			}
			var revokedCount, activeCount int
			for _, k := range a.APIKeys {
				if k.ID == aiCoach.APIKey.ID && k.RevokedAt != nil && k.Prefix == aiCoach.APIKey.Prefix {
					revokedCount++
				}
				if k.ID == secondKey.ID && k.RevokedAt == nil && k.Prefix == secondKey.Prefix && k.Label == "rotation" {
					activeCount++
				}
			}
			if revokedCount != 1 || activeCount != 1 {
				t.Fatalf("unexpected api_keys state: %+v", a.APIKeys)
			}
		case assistant.Actor.ID:
			foundAsst = true
			if len(a.AssistantCoachIDs) != 1 || a.AssistantCoachIDs[0] != coach.ID {
				t.Fatalf("expected assistant_coach_ids=[%s], got %v", coach.ID, a.AssistantCoachIDs)
			}
		}
	}
	if !foundAI || !foundAsst {
		t.Fatalf("expected both AI coach and assistant in GET /v1/admin/actors")
	}

	// Non-admin must still receive 403 (R-R2).
	resp = api.DoAs(coach, http.MethodGet, "/v1/admin/actors", nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for non-admin, got %d", resp.StatusCode)
	}
}
