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
