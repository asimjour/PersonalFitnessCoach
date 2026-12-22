package scenarios_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/testkit"
)

// TestS7_AccessIsolation verifies Scenario S-7 (docs/spec/07-testing.md §7.3):
// Another coach, another client, an unrelated agent, and a revoked API key each get
// 404 or 401 on Amir's data, and see none of Amir's events (R-X1, R-A2, EV-4).
func TestS7_AccessIsolation(t *testing.T) {
	// Not t.Parallel(): asserts on pg_snapshot_xmin-gated GET /v1/events.
	api := testkit.NewAPI(t)
	admin := api.Admin()
	sara := api.HumanCoach("sara")
	asstSara := api.Assistant("sara-helper", sara)
	amir := api.ClientActor("amir")

	// Outsiders: another human coach, another client, an unrelated assistant agent, and an agent with a revoked key.
	otherCoach := api.HumanCoach("omid")
	otherClient := api.ClientActor("nina")
	unrelatedAgent := api.Assistant("omid-helper", otherCoach)
	revokedAgent := api.Assistant("revoked-helper", sara)

	// Revoke revokedAgent's API key (R-A2).
	if resp := api.DoAs(admin, http.MethodDelete, "/v1/admin/keys/"+revokedAgent.KeyID, nil); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("revoke key: %d (%s)", resp.StatusCode, string(resp.Body))
	}

	// Set up Amir's link, session, log, pain check-in (opening an escalation), profile, and assistant draft.
	var link struct {
		ID string `json:"id"`
	}
	api.DoAs(amir, http.MethodPost, "/v1/me/coach", map[string]any{"coach_id": sara.ID}).DecodeJSON(t, &link)

	var exPage struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	api.DoAs(sara, http.MethodGet, "/v1/exercises?limit=1", nil).DecodeJSON(t, &exPage)
	exID := exPage.Items[0].ID

	var sess struct {
		ID string `json:"id"`
	}
	api.DoAs(sara, http.MethodPost, "/v1/links/"+link.ID+"/sessions", map[string]any{
		"title": "Amir Private Session",
		"exercises": []map[string]any{
			{"exercise_id": exID, "target_sets": 3, "target_reps": "8", "target_weight_kg": 80},
		},
	}).DecodeJSON(t, &sess)

	// Draft by Sara's assistant.
	var draftEnv struct {
		Draft struct {
			ID string `json:"id"`
		} `json:"draft"`
	}
	api.DoAs(asstSara, http.MethodPost, "/v1/links/"+link.ID+"/sessions", map[string]any{
		"title": "Amir Draft",
	}).DecodeJSON(t, &draftEnv)

	// Log + pain check-in -> opens escalation on Amir's link.
	logID := "77777777-7777-4777-8777-777777777701"
	api.DoAs(amir, http.MethodPost, "/v1/sessions/"+sess.ID+"/log", map[string]any{
		"id":           logID,
		"completed_at": api.Clock.Now().UTC().Format(time.RFC3339),
		"sets": []map[string]any{
			{"id": "77777777-7777-4777-8777-777777777702", "exercise_id": exID, "set_number": 1, "reps": 8, "weight_kg": 80},
		},
	})
	api.DoAs(amir, http.MethodPost, "/v1/session-logs/"+logID+"/check-in", map[string]any{
		"id":         "77777777-7777-4777-8777-777777777703",
		"effort":     7,
		"feeling":    3,
		"pain":       true,
		"pain_areas": []string{"lower_back"},
		"note":       "Stiff back",
	})
	var escList struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	api.DoAs(sara, http.MethodGet, "/v1/escalations?link_id="+link.ID, nil).DecodeJSON(t, &escList)
	if len(escList.Items) != 1 {
		t.Fatalf("expected 1 escalation on Amir's link, got %d", len(escList.Items))
	}
	escID := escList.Items[0].ID

	// 1. Revoked key gets 401 on every endpoint (R-A2).
	revokedChecks := []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodGet, "/v1/me", nil},
		{http.MethodGet, "/v1/links/" + link.ID, nil},
		{http.MethodGet, "/v1/events", nil},
		{http.MethodGet, "/v1/drafts", nil},
		{http.MethodGet, "/v1/escalations", nil},
	}
	for _, rc := range revokedChecks {
		if resp := api.DoAs(revokedAgent, rc.method, rc.path, rc.body); resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("R-A2 revoked key %s %s = %d, want 401", rc.method, rc.path, resp.StatusCode)
		}
	}

	// 2. Outsiders (otherCoach, otherClient, unrelatedAgent) get 404 on every link-scoped resource (R-X1)
	// and see ZERO of Amir's events in GET /v1/events (EV-4).
	outsiders := []struct {
		name  string
		actor testkit.TestActor
	}{
		{"otherCoach", otherCoach},
		{"otherClient", otherClient},
		{"unrelatedAgent", unrelatedAgent},
	}
	protectedChecks := []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodGet, "/v1/links/" + link.ID, nil},
		{http.MethodGet, "/v1/links/" + link.ID + "/sessions", nil},
		{http.MethodGet, "/v1/sessions/" + sess.ID, nil},
		{http.MethodGet, "/v1/links/" + link.ID + "/history", nil},
		{http.MethodGet, "/v1/links/" + link.ID + "/progress?exercise_id=" + exID, nil},
		{http.MethodGet, "/v1/links/" + link.ID + "/profile", nil},
		{http.MethodGet, "/v1/links/" + link.ID + "/profile/versions", nil},
		{http.MethodPost, "/v1/drafts/" + draftEnv.Draft.ID + "/approve", nil},
		{http.MethodPost, "/v1/drafts/" + draftEnv.Draft.ID + "/reject", nil},
		{http.MethodPost, "/v1/links/" + link.ID + "/escalations", map[string]string{"reason": "health", "note": "intrude"}},
		{http.MethodPatch, "/v1/escalations/" + escID, map[string]string{"status": "acknowledged"}},
		{http.MethodGet, "/v1/events?link_id=" + link.ID, nil},
	}

	for _, out := range outsiders {
		for _, pc := range protectedChecks {
			if resp := api.DoAs(out.actor, pc.method, pc.path, pc.body); resp.StatusCode != http.StatusNotFound {
				t.Fatalf("R-X1 %s %s %s = %d (%s), want 404", out.name, pc.method, pc.path, resp.StatusCode, string(resp.Body))
			}
		}
		feed := api.Events(out.actor, "")
		for _, ev := range feed.Events {
			if ev.LinkID != nil && *ev.LinkID == link.ID {
				t.Fatalf("EV-4 %s saw event on Amir's link: %+v", out.name, ev)
			}
		}
	}
}
