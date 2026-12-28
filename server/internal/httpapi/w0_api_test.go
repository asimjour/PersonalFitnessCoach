package httpapi_test

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/auth"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/clock"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/db"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/testkit"
)

func TestW0_EventsCursor_CacheControl_InviteURL_QuickTime_And_AdminEmails(t *testing.T) {
	// Not t.Parallel(): asserts on pg_snapshot_xmin-gated GET /v1/events/cursor (EV-8).

	api := testkit.NewAPI(t)
	sara := api.HumanCoach("sara")
	amir := api.ClientActor("amir")
	zara := api.ClientActor("zara")

	// W-H2: every /v1 response includes Cache-Control: no-store (even 401).
	unauth := api.Do(http.MethodGet, "/v1/me", nil)
	if cc := unauth.Header.Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("W-H2 expected Cache-Control: no-store on 401 /v1/me, got %q", cc)
	}
	meResp := api.DoAs(amir, http.MethodGet, "/v1/me", nil)
	if cc := meResp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("W-H2 expected Cache-Control: no-store on 200 /v1/me, got %q", cc)
	}

	// EV-8: empty feed cursor returns "".
	c0Resp := api.DoAs(amir, http.MethodGet, "/v1/events/cursor", nil)
	if c0Resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /v1/events/cursor (empty): %d (%s)", c0Resp.StatusCode, string(c0Resp.Body))
	}
	var cur0 struct {
		Cursor string `json:"cursor"`
	}
	c0Resp.DecodeJSON(t, &cur0)
	if cur0.Cursor != "" {
		t.Fatalf("EV-8 expected empty cursor when no visible events exist, got %q", cur0.Cursor)
	}

	// W-H3: invitation URL uses PUBLIC_URL + "/invite/" + token.
	invResp := api.DoAs(sara, http.MethodPost, "/v1/invitations", nil)
	if invResp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /v1/invitations: %d (%s)", invResp.StatusCode, string(invResp.Body))
	}
	var inv struct {
		Token string `json:"token"`
		URL   string `json:"url"`
	}
	invResp.DecodeJSON(t, &inv)
	wantURL := "https://spotter.test/invite/" + inv.Token
	if inv.URL != wantURL {
		t.Fatalf("W-H3 expected invitation URL %q, got %q", wantURL, inv.URL)
	}

	// Amir links to Sara -> emits link.started.
	var link struct {
		ID string `json:"id"`
	}
	api.DoAs(amir, http.MethodPost, "/v1/me/coach", map[string]any{"coach_id": sara.ID}).DecodeJSON(t, &link)

	// EV-8 + EV-4: Amir's cursor is non-empty and polling after it skips link.started;
	// Zara (unrelated) still has empty cursor!
	var curAmir, curZara struct {
		Cursor string `json:"cursor"`
	}
	api.DoAs(amir, http.MethodGet, "/v1/events/cursor", nil).DecodeJSON(t, &curAmir)
	api.DoAs(zara, http.MethodGet, "/v1/events/cursor", nil).DecodeJSON(t, &curZara)
	if curAmir.Cursor == "" {
		t.Fatalf("EV-8 expected non-empty cursor for Amir after link.started")
	}
	if curZara.Cursor != "" {
		t.Fatalf("EV-4/EV-8 expected empty cursor for unrelated Zara, got %q", curZara.Cursor)
	}

	if page := api.Events(amir, curAmir.Cursor); len(page.Events) != 0 {
		t.Fatalf("EV-8 expected 0 events when polling after head cursor, got %+v", page.Events)
	}

	// New event after head cursor IS returned on next poll.
	api.DoAs(amir, http.MethodPost, "/v1/links/"+link.ID+"/messages", map[string]any{"body": "hello"})
	if page := api.Events(amir, curAmir.Cursor); len(page.Events) != 1 || page.Events[0].Type != "message.posted" {
		t.Fatalf("EV-8 expected 1 message.posted after head cursor, got %+v", page.Events)
	}

	// R-V1 / W-V1a: video/quicktime (.mov) upload, complete, and download serves Content-Type: video/quicktime.
	movID := "00000000-0000-4000-8000-000000000099"
	movBytes := []byte("quicktime-mov-sample-payload-bytes")
	upResp := api.DoAs(amir, http.MethodPost, "/v1/videos", map[string]any{
		"id":           movID,
		"content_type": "video/quicktime",
		"duration_ms":  9000,
		"size_bytes":   len(movBytes),
	})
	if upResp.StatusCode != http.StatusCreated {
		t.Fatalf("R-V1 video/quicktime upload create: %d (%s)", upResp.StatusCode, string(upResp.Body))
	}
	var up struct {
		Video struct {
			ContentType string `json:"content_type"`
		} `json:"video"`
		Upload struct {
			URL     string            `json:"url"`
			Method  string            `json:"method"`
			Headers map[string]string `json:"headers"`
		} `json:"upload"`
	}
	upResp.DecodeJSON(t, &up)
	if up.Video.ContentType != "video/quicktime" || !strings.Contains(up.Upload.URL, ".mov") {
		t.Fatalf("R-V1 expected video/quicktime and .mov path, got %+v", up)
	}
	putReq, _ := http.NewRequest(up.Upload.Method, up.Upload.URL, bytes.NewReader(movBytes))
	for k, v := range up.Upload.Headers {
		putReq.Header.Set(k, v)
	}
	putResp, err := api.Client.Do(putReq)
	if err != nil || putResp.StatusCode != http.StatusOK {
		t.Fatalf("PUT .mov upload: err=%v resp=%v", err, putResp)
	}
	putResp.Body.Close()

	if comp := api.DoAs(amir, http.MethodPost, "/v1/videos/"+movID+"/complete", nil); comp.StatusCode != http.StatusOK {
		t.Fatalf("complete .mov: %d (%s)", comp.StatusCode, string(comp.Body))
	}

	var dl struct {
		URL string `json:"url"`
	}
	api.DoAs(sara, http.MethodGet, "/v1/videos/"+movID+"/download", nil).DecodeJSON(t, &dl)
	getResp, err := api.Client.Get(dl.URL)
	if err != nil || getResp.StatusCode != http.StatusOK {
		t.Fatalf("GET .mov download: err=%v resp=%v", err, getResp)
	}
	gotBody, _ := io.ReadAll(getResp.Body)
	getResp.Body.Close()
	if ct := getResp.Header.Get("Content-Type"); ct != "video/quicktime" {
		t.Fatalf("R-V1 expected Content-Type video/quicktime on download, got %q", ct)
	}
	if !bytes.Equal(gotBody, movBytes) {
		t.Fatalf("downloaded .mov bytes mismatch")
	}

	// R-R5: SPOTTER_ADMIN_EMAILS promotes an ALREADY-EXISTING client account on subsequent sign-in.
	pool := testkit.NewDB(t)
	clk := clock.NewFake(time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC))
	ctx := context.Background()
	existing, err := db.New(pool).UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role:        db.ActorRoleClient,
		DisplayName: "Amir",
		Email:       "amir@example.com",
		FirebaseUid: pgtype.Text{String: "existing-amir", Valid: true},
		CreatedAt:   db.Timestamptz(clk.Now()),
	})
	if err != nil || existing.Role != db.ActorRoleClient {
		t.Fatalf("seed existing client: (%+v, %v)", existing, err)
	}
	authenticator := auth.NewAuthenticator(pool, clk, auth.DevVerifier{}, []string{"AMIR@example.com"})
	promoted, err := authenticator.Authenticate(ctx, "dev:existing-amir:amir@example.com:Amir")
	if err != nil || promoted.Role != db.ActorRoleAdmin {
		t.Fatalf("R-R5 expected existing client promoted to admin on sign-in, got (%+v, %v)", promoted, err)
	}
}

func TestW0_EventsCursorMatchesFeedVisibilityForAllRoles_EV_4_EV_8(t *testing.T) {
	// Not t.Parallel(): asserts on pg_snapshot_xmin-gated GET /v1/events and GET /v1/events/cursor.

	api := testkit.NewAPI(t)
	admin := api.Admin()
	sara := api.HumanCoach("sara-cur")
	helper := api.Assistant("helper-cur", sara)
	amir := api.ClientActor("amir-cur")

	supervisor := api.HumanCoach("omid-cur")
	max := api.AICoach("Max-cur", &supervisor)
	elena := api.ClientActor("elena-cur")

	unrelated := api.ClientActor("zara-cur")

	actors := []struct {
		name  string
		actor testkit.TestActor
	}{
		{"client(amir)", amir},
		{"client(elena)", elena},
		{"coach(sara)", sara},
		{"ai-coach(max)", max},
		{"assistant(helper)", helper},
		{"supervisor(omid)", supervisor},
		{"unrelated(zara)", unrelated},
		{"admin", admin},
	}

	getCursor := func(a testkit.TestActor) string {
		t.Helper()
		resp := api.DoAs(a, http.MethodGet, "/v1/events/cursor", nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET /v1/events/cursor for %s: %d (%s)", a.DisplayName, resp.StatusCode, string(resp.Body))
		}
		var out struct {
			Cursor string `json:"cursor"`
		}
		resp.DecodeJSON(t, &out)
		return out.Cursor
	}

	assertAllParity := func(stage string) map[string]string {
		t.Helper()
		cursors := make(map[string]string, len(actors))
		for _, tc := range actors {
			feed := api.Events(tc.actor, "")
			head := getCursor(tc.actor)
			if head != feed.NextCursor {
				t.Fatalf("[%s] %s: /v1/events/cursor (%q) != GET /v1/events next_cursor (%q) (visible events=%d)",
					stage, tc.name, head, feed.NextCursor, len(feed.Events))
			}
			if head != "" {
				after := api.Events(tc.actor, head)
				if len(after.Events) != 0 {
					t.Fatalf("[%s] %s: expected 0 events after head cursor, got %d", stage, tc.name, len(after.Events))
				}
			}
			cursors[tc.name] = head
		}
		return cursors
	}

	// Stage 0: empty feeds everywhere.
	c0 := assertAllParity("empty")
	if c0["unrelated(zara)"] != "" || c0["client(amir)"] != "" || c0["coach(sara)"] != "" {
		t.Fatalf("expected empty initial cursors, got %+v", c0)
	}

	// Stage 1: start both coaching links.
	var amirLink, elenaLink struct {
		ID string `json:"id"`
	}
	api.DoAs(amir, http.MethodPost, "/v1/me/coach", map[string]any{"coach_id": sara.ID}).DecodeJSON(t, &amirLink)
	api.DoAs(elena, http.MethodPost, "/v1/me/coach", map[string]any{"coach_id": max.ID}).DecodeJSON(t, &elenaLink)
	c1 := assertAllParity("links-started")
	if c1["client(amir)"] == "" || c1["coach(sara)"] == "" || c1["assistant(helper)"] == "" || c1["supervisor(omid)"] == "" {
		t.Fatalf("expected non-empty cursors for linked roles, got %+v", c1)
	}
	if c1["unrelated(zara)"] != "" {
		t.Fatalf("expected empty cursor for unrelated actor, got %q", c1["unrelated(zara)"])
	}

	// Stage 2: Sara creates 5 sessions on Amir's link -> 5th is hidden (visible=false).
	var exPage struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	api.DoAs(sara, http.MethodGet, "/v1/exercises?limit=5", nil).DecodeJSON(t, &exPage)
	exID := exPage.Items[0].ID

	var fifthSessionID string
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
		fifthSessionID = created.ID
	}
	c2 := assertAllParity("hidden-session-created")
	if c2["client(amir)"] == c2["coach(sara)"] {
		t.Fatalf("client cursor should stop before 5th hidden session.created, but matched coach cursor %q", c2["client(amir)"])
	}
	if c2["assistant(helper)"] != c2["coach(sara)"] {
		t.Fatalf("assistant cursor %q should match coach cursor %q", c2["assistant(helper)"], c2["coach(sara)"])
	}

	// Stage 3: Sara edits the hidden 5th session (session.updated with visible_to_client=false).
	if resp := api.DoAs(sara, http.MethodPatch, "/v1/sessions/"+fifthSessionID, map[string]any{"title": "Session 5 Edited"}); resp.StatusCode != http.StatusOK {
		t.Fatalf("patch hidden session: %d (%s)", resp.StatusCode, string(resp.Body))
	}
	c3 := assertAllParity("hidden-session-updated")
	if c3["client(amir)"] != c2["client(amir)"] {
		t.Fatalf("client cursor should not advance on hidden session.updated: %q -> %q", c2["client(amir)"], c3["client(amir)"])
	}

	// Stage 4: Assistant creates a draft (draft.created -> visible to coach & assistant, hidden from client).
	if resp := api.DoAs(helper, http.MethodPost, "/v1/links/"+amirLink.ID+"/messages", map[string]any{"body": "Draft note"}); resp.StatusCode != http.StatusAccepted {
		t.Fatalf("assistant draft message: %d (%s)", resp.StatusCode, string(resp.Body))
	}
	c4 := assertAllParity("assistant-draft-created")
	if c4["client(amir)"] != c3["client(amir)"] {
		t.Fatalf("client cursor should not advance on draft.created: %q -> %q", c3["client(amir)"], c4["client(amir)"])
	}
	if c4["coach(sara)"] == c3["coach(sara)"] || c4["assistant(helper)"] != c4["coach(sara)"] {
		t.Fatalf("coach & assistant cursors should both advance on draft.created: prev=%q coach=%q assistant=%q",
			c3["coach(sara)"], c4["coach(sara)"], c4["assistant(helper)"])
	}

	// Stage 5: Elena requests a meeting on AI coach Max's link -> emits escalation.opened assigned to supervisor Omid
	// (hidden from Elena, visible to Max & supervisor Omid).
	if resp := api.DoAs(elena, http.MethodPost, "/v1/links/"+elenaLink.ID+"/meetings", map[string]any{"note": "Check form"}); resp.StatusCode != http.StatusCreated {
		t.Fatalf("elena request meeting: %d (%s)", resp.StatusCode, string(resp.Body))
	}
	c5 := assertAllParity("meeting-escalation-for-supervisor")
	if c5["client(elena)"] == c5["supervisor(omid)"] {
		t.Fatalf("client elena cursor should not match supervisor cursor after escalation.opened: %q", c5["client(elena)"])
	}
	if c5["unrelated(zara)"] != "" {
		t.Fatalf("unrelated actor cursor must stay empty, got %q", c5["unrelated(zara)"])
	}

	// Stage 6: Sara posts a direct visible message -> Amir's cursor advances to match Sara's.
	if resp := api.DoAs(sara, http.MethodPost, "/v1/links/"+amirLink.ID+"/messages", map[string]any{"body": "Great work!"}); resp.StatusCode != http.StatusCreated {
		t.Fatalf("sara post message: %d (%s)", resp.StatusCode, string(resp.Body))
	}
	c6 := assertAllParity("visible-message-posted")
	if c6["client(amir)"] != c6["coach(sara)"] {
		t.Fatalf("expected client and coach cursors to converge on visible message.posted: client=%q coach=%q",
			c6["client(amir)"], c6["coach(sara)"])
	}

	// Stage 7 (R-AI11): proposal.* events are coach-side only and excluded from both GET /v1/events
	// and GET /v1/events/cursor for the client.
	if resp := api.DoAs(amir, http.MethodPatch, "/v1/me", map[string]any{"ai_planning_consent": true}); resp.StatusCode != http.StatusOK {
		t.Fatalf("amir grant ai consent: %d (%s)", resp.StatusCode, string(resp.Body))
	}
	propResp := api.DoAs(sara, http.MethodPost, "/v1/links/"+amirLink.ID+"/session-proposals", map[string]any{"note": "Upper body"})
	if propResp.StatusCode != http.StatusCreated {
		t.Fatalf("sara create proposal: %d (%s)", propResp.StatusCode, string(propResp.Body))
	}
	var prop struct {
		ID string `json:"id"`
	}
	propResp.DecodeJSON(t, &prop)

	c7a := assertAllParity("proposal-created")
	if c7a["client(amir)"] != c6["client(amir)"] {
		t.Fatalf("R-AI11: client cursor must not advance on proposal.created: %q -> %q", c6["client(amir)"], c7a["client(amir)"])
	}
	if c7a["coach(sara)"] == c6["coach(sara)"] {
		t.Fatalf("R-AI11: coach cursor must advance on proposal.created")
	}

	if resp := api.DoAs(sara, http.MethodPost, "/v1/sessions/"+prop.ID+"/regenerate", map[string]any{"note": "Lower body"}); resp.StatusCode != http.StatusOK {
		t.Fatalf("sara regenerate proposal: %d (%s)", resp.StatusCode, string(resp.Body))
	}
	c7b := assertAllParity("proposal-regenerated")
	if c7b["client(amir)"] != c6["client(amir)"] {
		t.Fatalf("R-AI11: client cursor must not advance on proposal.regenerated: %q -> %q", c6["client(amir)"], c7b["client(amir)"])
	}

	if resp := api.DoAs(sara, http.MethodDelete, "/v1/sessions/"+prop.ID, nil); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("sara discard proposal: %d (%s)", resp.StatusCode, string(resp.Body))
	}
	c7c := assertAllParity("proposal-discarded")
	if c7c["client(amir)"] != c6["client(amir)"] {
		t.Fatalf("R-AI11: client cursor must not advance on proposal.discarded: %q -> %q", c6["client(amir)"], c7c["client(amir)"])
	}

	// Verify Amir's entire feed contains zero proposal.* events.
	amirFeed := api.Events(amir, "")
	for _, ev := range amirFeed.Events {
		if strings.HasPrefix(ev.Type, "proposal.") {
			t.Fatalf("R-AI11: client feed leaked proposal event %q", ev.Type)
		}
	}
}
