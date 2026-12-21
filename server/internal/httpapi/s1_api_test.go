package httpapi_test

import (
	"fmt"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/testkit"
)

func TestAuthAndMe_R_A1_R_A2_R_A3_R_A4(t *testing.T) {
	t.Parallel()

	api := testkit.NewAPI(t)

	// R-A1: missing or malformed Bearer token -> 401.
	for _, tok := range []string{"", "not-a-valid-token", "spk_12345678_invalid"} {
		resp := api.DoWithToken(tok, http.MethodGet, "/v1/me", nil)
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("R-A1 token %q: expected 401, got %d", tok, resp.StatusCode)
		}
	}

	// R-A3: human sign-in, PATCH /v1/me, custom display name preserved on later sign-in.
	amir := api.ClientActor("amir")
	patchResp := api.DoAs(amir, http.MethodPatch, "/v1/me", map[string]any{
		"display_name": "Amir S.",
		"unit_pref":    "lb",
		"timezone":     "America/Los_Angeles",
	})
	if patchResp.StatusCode != http.StatusOK {
		t.Fatalf("PATCH /v1/me: expected 200, got %d (%s)", patchResp.StatusCode, string(patchResp.Body))
	}
	// Sign in again with same UID, new email and token name -> display_name stays "Amir S.", email updates.
	laterTok := "dev:amir-uid:amir.new@example.com:OverwrittenName"
	meResp := api.DoWithToken(laterTok, http.MethodGet, "/v1/me", nil)
	if meResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /v1/me after update: %d (%s)", meResp.StatusCode, string(meResp.Body))
	}
	var me struct {
		Actor struct {
			DisplayName string `json:"display_name"`
			Email       string `json:"email"`
			UnitPref    string `json:"unit_pref"`
			Timezone    string `json:"timezone"`
		} `json:"actor"`
	}
	meResp.DecodeJSON(t, &me)
	if me.Actor.DisplayName != "Amir S." || me.Actor.Email != "amir.new@example.com" || me.Actor.UnitPref != "lb" || me.Actor.Timezone != "America/Los_Angeles" {
		t.Fatalf("R-A3 mismatch: %+v", me.Actor)
	}

	// Devices: register and delete (humans only).
	if resp := api.DoAs(amir, http.MethodPost, "/v1/devices", map[string]string{
		"fcm_token": "tok-123",
		"platform":  "android",
	}); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("POST /v1/devices: expected 204, got %d (%s)", resp.StatusCode, string(resp.Body))
	}
	if resp := api.DoAs(amir, http.MethodDelete, "/v1/devices/tok-123", nil); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE /v1/devices: expected 204, got %d", resp.StatusCode)
	}

	// R-A2 & R-A4: Agent API key calls GET /v1/me; revoked key gets 401; re-issued key works.
	admin := api.Admin()
	sara := api.HumanCoach("sara")
	max := api.AICoach("Max", &sara)

	agentMe := api.DoAs(max, http.MethodGet, "/v1/me", nil)
	if agentMe.StatusCode != http.StatusOK {
		t.Fatalf("R-A2 agent GET /v1/me: expected 200, got %d (%s)", agentMe.StatusCode, string(agentMe.Body))
	}

	// Agent cannot PATCH /v1/me or register devices.
	if resp := api.DoAs(max, http.MethodPatch, "/v1/me", map[string]string{"display_name": "Nope"}); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for agent PATCH /v1/me, got %d", resp.StatusCode)
	}
	if resp := api.DoAs(max, http.MethodPost, "/v1/devices", map[string]string{"fcm_token": "x", "platform": "ios"}); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for agent POST /v1/devices, got %d", resp.StatusCode)
	}

	// Revoke initial key -> 401.
	if resp := api.DoAs(admin, http.MethodDelete, "/v1/admin/keys/"+max.KeyID, nil); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE /v1/admin/keys: expected 204, got %d", resp.StatusCode)
	}
	if resp := api.DoAs(max, http.MethodGet, "/v1/me", nil); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("R-A2 revoked key expected 401, got %d", resp.StatusCode)
	}

	// Issue a new key -> 200 on /v1/me.
	newKeyResp := api.DoAs(admin, http.MethodPost, "/v1/admin/agents/"+max.ID+"/keys", map[string]string{"label": "rotated"})
	if newKeyResp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /v1/admin/agents/{id}/keys: expected 201, got %d (%s)", newKeyResp.StatusCode, string(newKeyResp.Body))
	}
	var newKey struct {
		Key string `json:"key"`
	}
	newKeyResp.DecodeJSON(t, &newKey)
	if resp := api.DoWithToken(newKey.Key, http.MethodGet, "/v1/me", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("rotated key GET /v1/me: expected 200, got %d", resp.StatusCode)
	}
}

func TestRolesAdminAndClock_R_R1_R_R2_R_R3_R_R4(t *testing.T) {
	t.Parallel()

	api := testkit.NewAPI(t)
	admin := api.Admin()
	sara := api.HumanCoach("sara")
	amir := api.ClientActor("amir")

	// R-R2: non-admin cannot call admin endpoints.
	if resp := api.DoAs(sara, http.MethodGet, "/v1/admin/actors", nil); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("R-R2 expected 403 for non-admin, got %d", resp.StatusCode)
	}

	// R-R1 & R-R3: AI coach supervisor must be human coach or admin (not client).
	aiNoSup := api.AICoach("Nova", nil)
	if resp := api.DoAs(admin, http.MethodPut, "/v1/admin/coaches/"+aiNoSup.ID+"/supervisor", map[string]string{
		"supervisor_id": amir.ID,
	}); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("R-R3 expected 400 when supervisor is a client, got %d", resp.StatusCode)
	}
	if resp := api.DoAs(admin, http.MethodPut, "/v1/admin/coaches/"+aiNoSup.ID+"/supervisor", map[string]string{
		"supervisor_id": admin.ID,
	}); resp.StatusCode != http.StatusOK {
		t.Fatalf("R-R3 expected 200 when supervisor is admin, got %d (%s)", resp.StatusCode, string(resp.Body))
	}

	// R-R4: agent cannot be both AI coach and assistant.
	if resp := api.DoAs(admin, http.MethodPost, "/v1/admin/assistants", map[string]string{
		"assistant_id": aiNoSup.ID,
		"coach_id":     sara.ID,
	}); resp.StatusCode != http.StatusConflict {
		t.Fatalf("R-R4 expected 409 linking AI coach as assistant, got %d", resp.StatusCode)
	}

	asst := api.Assistant("Helper", sara)
	if resp := api.DoAs(admin, http.MethodPost, "/v1/admin/actors/"+asst.ID+"/role", map[string]string{
		"role": "coach",
	}); resp.StatusCode != http.StatusConflict {
		t.Fatalf("R-R4 expected 409 promoting linked assistant to coach, got %d", resp.StatusCode)
	}

	// Unlinking assistant succeeds, then promoting to coach succeeds.
	if resp := api.DoAs(admin, http.MethodDelete, "/v1/admin/assistants/"+asst.ID+"/"+sara.ID, nil); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE /v1/admin/assistants: expected 204, got %d", resp.StatusCode)
	}
	if resp := api.DoAs(admin, http.MethodPost, "/v1/admin/actors/"+asst.ID+"/role", map[string]string{
		"role": "coach",
	}); resp.StatusCode != http.StatusOK {
		t.Fatalf("promote unlinked assistant: expected 200, got %d (%s)", resp.StatusCode, string(resp.Body))
	}

	// List actors with filtering and pagination.
	page1Resp := api.DoAs(admin, http.MethodGet, "/v1/admin/actors?kind=agent&limit=1", nil)
	if page1Resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /v1/admin/actors: expected 200, got %d", page1Resp.StatusCode)
	}
	var page1 struct {
		Items      []map[string]any `json:"items"`
		NextCursor *string          `json:"next_cursor"`
	}
	page1Resp.DecodeJSON(t, &page1)
	if len(page1.Items) != 1 || page1.NextCursor == nil {
		t.Fatalf("expected 1 item + next_cursor, got %d / %v", len(page1.Items), page1.NextCursor)
	}

	// Clock advance returns 404 when controllable clock is disabled.
	if resp := api.DoAs(admin, http.MethodPost, "/v1/admin/clock/advance", map[string]int64{"seconds": 60}); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 when controllable clock disabled, got %d", resp.StatusCode)
	}

	// With controllable clock enabled, admin advances clock and /v1/time reflects it.
	ctrlAPI := testkit.NewAPIWithControllableClock(t)
	ctrlAdmin := ctrlAPI.Admin()
	advResp := ctrlAPI.DoAs(ctrlAdmin, http.MethodPost, "/v1/admin/clock/advance", map[string]int64{"seconds": 86400})
	if advResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /v1/admin/clock/advance: expected 200, got %d (%s)", advResp.StatusCode, string(advResp.Body))
	}
	var advBody struct {
		Now string `json:"now"`
	}
	advResp.DecodeJSON(t, &advBody)
	if advBody.Now != "2026-01-16T10:00:00Z" {
		t.Fatalf("expected advanced time 2026-01-16T10:00:00Z, got %q", advBody.Now)
	}
}

func TestMatchingAndConcurrency_R_M1_R_M2_R_M4(t *testing.T) {
	t.Parallel()

	api := testkit.NewAPI(t)
	sara := api.HumanCoach("sara")
	api.Clock.Advance(time.Minute)
	omid := api.HumanCoach("omid")
	api.Clock.Advance(time.Minute)
	max := api.AICoach("Max", &sara)
	_ = api.AICoach("UnsupervisedBot", nil) // Must NOT appear in GET /v1/coaches (R-M1).

	// Limit Sara to 2 clients and update bio.
	if resp := api.DoAs(sara, http.MethodPatch, "/v1/coach/profile", map[string]any{
		"bio":         "Strength coach",
		"specialties": []string{"powerlifting"},
		"max_clients": 2,
	}); resp.StatusCode != http.StatusOK {
		t.Fatalf("PATCH /v1/coach/profile: %d (%s)", resp.StatusCode, string(resp.Body))
	}

	// R-M1: GET /v1/coaches returns Sara, Omid, Max (with kind=agent), excluding UnsupervisedBot.
	amir := api.ClientActor("amir")
	coachesResp := api.DoAs(amir, http.MethodGet, "/v1/coaches", nil)
	if coachesResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /v1/coaches: %d", coachesResp.StatusCode)
	}
	var coachesPage struct {
		Items []struct {
			ID   string `json:"id"`
			Kind string `json:"kind"`
		} `json:"items"`
	}
	coachesResp.DecodeJSON(t, &coachesPage)
	if len(coachesPage.Items) != 3 {
		t.Fatalf("R-M1 expected 3 eligible coaches, got %d (%s)", len(coachesPage.Items), string(coachesResp.Body))
	}
	foundAgent := false
	for _, c := range coachesPage.Items {
		if c.ID == max.ID && c.Kind == "agent" {
			foundAgent = true
		}
	}
	if !foundAgent {
		t.Fatalf("R-M1 expected AI coach Max with kind=agent in GET /v1/coaches")
	}

	// R-M2 auto-assign: Sara is oldest with 0 clients -> Amir gets Sara.
	linkResp := api.DoAs(amir, http.MethodPost, "/v1/me/coach", map[string]any{"auto": true})
	if linkResp.StatusCode != http.StatusOK {
		t.Fatalf("R-M2 auto assign: %d (%s)", linkResp.StatusCode, string(linkResp.Body))
	}
	var link1 struct {
		ID    string `json:"id"`
		Coach struct {
			ID string `json:"id"`
		} `json:"coach"`
		Source string `json:"source"`
	}
	linkResp.DecodeJSON(t, &link1)
	if link1.Coach.ID != sara.ID || link1.Source != "assigned" {
		t.Fatalf("R-M2 expected oldest coach Sara (assigned), got %+v", link1)
	}

	// R-M4: re-picking Sara is a no-op returning the same link ID.
	noopResp := api.DoAs(amir, http.MethodPost, "/v1/me/coach", map[string]any{"coach_id": sara.ID})
	if noopResp.StatusCode != http.StatusOK {
		t.Fatalf("R-M4 re-link no-op: %d", noopResp.StatusCode)
	}
	var linkNoop struct {
		ID string `json:"id"`
	}
	noopResp.DecodeJSON(t, &linkNoop)
	if linkNoop.ID != link1.ID {
		t.Fatalf("R-M4 expected same link ID %s, got %s", link1.ID, linkNoop.ID)
	}

	// R-M4: switching to Omid ends previous link (which remains readable per R-X2).
	switchResp := api.DoAs(amir, http.MethodPost, "/v1/me/coach", map[string]any{"coach_id": omid.ID})
	if switchResp.StatusCode != http.StatusOK {
		t.Fatalf("R-M4 switch coach: %d (%s)", switchResp.StatusCode, string(switchResp.Body))
	}
	oldLinkResp := api.DoAs(amir, http.MethodGet, "/v1/links/"+link1.ID, nil)
	if oldLinkResp.StatusCode != http.StatusOK {
		t.Fatalf("R-X2 expected old ended link readable by client, got %d", oldLinkResp.StatusCode)
	}
	var oldLink struct {
		Status string `json:"status"`
	}
	oldLinkResp.DecodeJSON(t, &oldLink)
	if oldLink.Status != "ended" {
		t.Fatalf("R-M4 expected old link status=ended, got %q", oldLink.Status)
	}

	// R-M2 concurrency: 6 clients race to pick Sara (max_clients=2, currently 0 active).
	// Exactly 2 must succeed (200) and 4 must receive 409 conflict.
	clients := make([]testkit.TestActor, 6)
	for i := range clients {
		clients[i] = api.ClientActor(fmt.Sprintf("racer-%d", i))
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	okCount, conflictCount := 0, 0
	for _, cl := range clients {
		wg.Add(1)
		go func(c testkit.TestActor) {
			defer wg.Done()
			r := api.DoAs(c, http.MethodPost, "/v1/me/coach", map[string]any{"coach_id": sara.ID})
			mu.Lock()
			defer mu.Unlock()
			switch r.StatusCode {
			case http.StatusOK:
				okCount++
			case http.StatusConflict:
				conflictCount++
			default:
				t.Errorf("unexpected status %d (%s)", r.StatusCode, string(r.Body))
			}
		}(cl)
	}
	wg.Wait()
	if okCount != 2 || conflictCount != 4 {
		t.Fatalf("R-M2 concurrency violated: ok=%d conflict=%d (want 2 and 4)", okCount, conflictCount)
	}
}

func TestInvitations_R_M3(t *testing.T) {
	t.Parallel()

	api := testkit.NewAPI(t)
	sara := api.HumanCoach("sara")
	amir := api.ClientActor("amir")
	bob := api.ClientActor("bob")

	// Sara turns OFF accepting_clients; invitations must still work (R-M3).
	if resp := api.DoAs(sara, http.MethodPatch, "/v1/coach/profile", map[string]any{
		"accepting_clients": false,
	}); resp.StatusCode != http.StatusOK {
		t.Fatalf("disable accepting_clients: %d", resp.StatusCode)
	}

	invResp := api.DoAs(sara, http.MethodPost, "/v1/invitations", nil)
	if invResp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /v1/invitations: %d (%s)", invResp.StatusCode, string(invResp.Body))
	}
	var inv struct {
		Token string `json:"token"`
		URL   string `json:"url"`
	}
	invResp.DecodeJSON(t, &inv)
	if len(inv.Token) != 32 {
		t.Fatalf("expected 32-char token, got %q", inv.Token)
	}

	// Inspect invitation.
	detailResp := api.DoAs(amir, http.MethodGet, "/v1/invitations/"+inv.Token, nil)
	if detailResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /v1/invitations/{token}: %d", detailResp.StatusCode)
	}

	// Amir accepts invitation (even though accepting_clients=false).
	acc1 := api.DoAs(amir, http.MethodPost, "/v1/invitations/"+inv.Token+"/accept", nil)
	if acc1.StatusCode != http.StatusOK {
		t.Fatalf("R-M3 accept invitation: %d (%s)", acc1.StatusCode, string(acc1.Body))
	}
	var l1 struct {
		ID     string `json:"id"`
		Source string `json:"source"`
	}
	acc1.DecodeJSON(t, &l1)
	if l1.Source != "invited" {
		t.Fatalf("expected source=invited, got %q", l1.Source)
	}

	// Amir accepts own used invitation again -> idempotent no-op.
	acc2 := api.DoAs(amir, http.MethodPost, "/v1/invitations/"+inv.Token+"/accept", nil)
	if acc2.StatusCode != http.StatusOK {
		t.Fatalf("R-M3 self re-accept expected 200, got %d", acc2.StatusCode)
	}

	// Bob tries to accept Amir's used invitation -> 409 conflict.
	if resp := api.DoAs(bob, http.MethodPost, "/v1/invitations/"+inv.Token+"/accept", nil); resp.StatusCode != http.StatusConflict {
		t.Fatalf("R-M3 other client used invite expected 409, got %d", resp.StatusCode)
	}

	// Create second invitation, advance clock 14 days + 1s -> 410 expired.
	inv2Resp := api.DoAs(sara, http.MethodPost, "/v1/invitations", nil)
	var inv2 struct {
		Token string `json:"token"`
	}
	inv2Resp.DecodeJSON(t, &inv2)
	api.Clock.Advance(14*24*time.Hour + time.Second)

	if resp := api.DoAs(bob, http.MethodPost, "/v1/invitations/"+inv2.Token+"/accept", nil); resp.StatusCode != http.StatusGone {
		t.Fatalf("R-M3 expired invite expected 410, got %d (%s)", resp.StatusCode, string(resp.Body))
	}

	// Coach lists their invitations.
	listResp := api.DoAs(sara, http.MethodGet, "/v1/invitations", nil)
	if listResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /v1/invitations: %d", listResp.StatusCode)
	}
}

func TestClientsLinksAndExercises_R_X1(t *testing.T) {
	t.Parallel()

	api := testkit.NewAPI(t)
	sara := api.HumanCoach("sara")
	omid := api.HumanCoach("omid")
	asst := api.Assistant("Helper", sara)
	max := api.AICoach("Max", &sara)
	amir := api.ClientActor("amir")
	zara := api.ClientActor("zara")

	// Amir picks Sara; Zara picks Max (supervised by Sara).
	r1 := api.DoAs(amir, http.MethodPost, "/v1/me/coach", map[string]any{"coach_id": sara.ID})
	var amirLink struct {
		ID string `json:"id"`
	}
	r1.DecodeJSON(t, &amirLink)
	_ = api.DoAs(zara, http.MethodPost, "/v1/me/coach", map[string]any{"coach_id": max.ID})

	// Sara sees BOTH Amir (own client) and Zara (supervised AI coach's client).
	saraClients := api.DoAs(sara, http.MethodGet, "/v1/clients", nil)
	if saraClients.StatusCode != http.StatusOK {
		t.Fatalf("GET /v1/clients (sara): %d", saraClients.StatusCode)
	}
	var sc struct {
		Items []map[string]any `json:"items"`
	}
	saraClients.DecodeJSON(t, &sc)
	if len(sc.Items) != 2 {
		t.Fatalf("expected Sara to see 2 clients (own + supervised), got %d", len(sc.Items))
	}

	// Assistant sees Sara's direct client Amir.
	asstClients := api.DoAs(asst, http.MethodGet, "/v1/clients", nil)
	if asstClients.StatusCode != http.StatusOK {
		t.Fatalf("GET /v1/clients (assistant): %d", asstClients.StatusCode)
	}
	var ac struct {
		Items []map[string]any `json:"items"`
	}
	asstClients.DecodeJSON(t, &ac)
	if len(ac.Items) != 1 {
		t.Fatalf("expected assistant to see 1 client, got %d", len(ac.Items))
	}

	// Plain client cannot list /v1/clients.
	if resp := api.DoAs(amir, http.MethodGet, "/v1/clients", nil); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for client GET /v1/clients, got %d", resp.StatusCode)
	}

	// R-X1: Omid and Zara get 404 on Amir's link.
	if resp := api.DoAs(omid, http.MethodGet, "/v1/links/"+amirLink.ID, nil); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("R-X1 expected 404 for unrelated coach, got %d", resp.StatusCode)
	}
	if resp := api.DoAs(zara, http.MethodGet, "/v1/links/"+amirLink.ID, nil); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("R-X1 expected 404 for unrelated client, got %d", resp.StatusCode)
	}

	// Exercises: shared library has ~60 seeded exercises; search & custom coach exercise work.
	exResp := api.DoAs(amir, http.MethodGet, "/v1/exercises?limit=200", nil)
	if exResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /v1/exercises: %d", exResp.StatusCode)
	}
	var exPage struct {
		Items []struct {
			Name string `json:"name"`
		} `json:"items"`
	}
	exResp.DecodeJSON(t, &exPage)
	if len(exPage.Items) < 55 {
		t.Fatalf("expected ~60 seeded shared exercises, got %d", len(exPage.Items))
	}

	// Coach creates custom exercise; duplicate returns 409; visible to Sara only.
	if resp := api.DoAs(sara, http.MethodPost, "/v1/exercises", map[string]string{
		"name":         "Sara Tempo Squat",
		"muscle_group": "quads",
		"equipment":    "barbell",
	}); resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /v1/exercises: %d (%s)", resp.StatusCode, string(resp.Body))
	}
	if resp := api.DoAs(sara, http.MethodPost, "/v1/exercises", map[string]string{
		"name": "sara tempo squat",
	}); resp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 for duplicate coach exercise, got %d", resp.StatusCode)
	}
	saraSearch := api.DoAs(sara, http.MethodGet, "/v1/exercises?q=Tempo", nil)
	var ss struct {
		Items []map[string]any `json:"items"`
	}
	saraSearch.DecodeJSON(t, &ss)
	if len(ss.Items) != 1 {
		t.Fatalf("expected Sara to see her custom exercise, got %d", len(ss.Items))
	}
	omidSearch := api.DoAs(omid, http.MethodGet, "/v1/exercises?q=Tempo", nil)
	var osPage struct {
		Items []map[string]any `json:"items"`
	}
	omidSearch.DecodeJSON(t, &osPage)
	if len(osPage.Items) != 0 {
		t.Fatalf("expected Omid NOT to see Sara's custom exercise, got %d", len(osPage.Items))
	}
}
