package httpapi_test

import (
	"net/http"
	"testing"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/events"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/testkit"
)

func TestEventsLinkLifecycleAndPush_R_M5_EV_4_EV_6_EV_7(t *testing.T) {
	// Not t.Parallel(): pg_snapshot_xmin (EV-5) is cluster-wide, so concurrent write txs
	// in sibling tests (e.g. concurrency lock tests) would temporarily hold back visibility.

	api := testkit.NewAPI(t)
	sara := api.HumanCoach("sara")
	max := api.AICoach("Max", &sara)
	amir := api.ClientActor("amir")
	zara := api.ClientActor("zara")

	// Amir picks human coach Sara -> emits link.started + push to Sara.
	r1 := api.DoAs(amir, http.MethodPost, "/v1/me/coach", map[string]any{"coach_id": sara.ID})
	if r1.StatusCode != http.StatusOK {
		t.Fatalf("pick sara: %d (%s)", r1.StatusCode, string(r1.Body))
	}
	var link1 struct {
		ID string `json:"id"`
	}
	r1.DecodeJSON(t, &link1)

	// Re-picking Sara is a no-op -> must NOT emit duplicate link.started.
	if resp := api.DoAs(amir, http.MethodPost, "/v1/me/coach", map[string]any{"coach_id": sara.ID}); resp.StatusCode != http.StatusOK {
		t.Fatalf("re-pick sara: %d", resp.StatusCode)
	}

	amirFeed := api.Events(amir, "")
	if len(amirFeed.Events) != 1 || amirFeed.Events[0].Type != events.TypeLinkStarted {
		t.Fatalf("R-M5 expected 1 link.started event for Amir, got %+v", amirFeed.Events)
	}
	if pushes := api.Notifier.ForActor(sara.ID); len(pushes) != 1 || pushes[0].Message.Type != events.TypeLinkStarted {
		t.Fatalf("expected 1 link.started push for human coach Sara, got %+v", pushes)
	}

	// EV-4 isolation: Zara must see 0 events from Amir's link, and gets 404 when filtering by Amir's link_id.
	zaraFeed := api.Events(zara, "")
	if len(zaraFeed.Events) != 0 {
		t.Fatalf("EV-4 isolation violated: Zara saw %+v", zaraFeed.Events)
	}
	if resp := api.DoAs(zara, http.MethodGet, "/v1/events?link_id="+link1.ID, nil); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("R-X1/EV-4 expected 404 for Zara querying Amir's link_id, got %d", resp.StatusCode)
	}

	// Amir switches to AI coach Max -> emits link.ended on link1 and link.started on link2.
	r2 := api.DoAs(amir, http.MethodPost, "/v1/me/coach", map[string]any{"coach_id": max.ID})
	if r2.StatusCode != http.StatusOK {
		t.Fatalf("switch to max: %d (%s)", r2.StatusCode, string(r2.Body))
	}

	nextFeed := api.Events(amir, amirFeed.NextCursor)
	if len(nextFeed.Events) != 2 || nextFeed.Events[0].Type != events.TypeLinkEnded || nextFeed.Events[1].Type != events.TypeLinkStarted {
		t.Fatalf("R-M5 expected [link.ended, link.started], got %+v", nextFeed.Events)
	}
	// Agent Max must NOT get a push notification, but DOES see link.started on his event feed!
	if pushes := api.Notifier.ForActor(max.ID); len(pushes) != 0 {
		t.Fatalf("AI coach agent Max must not receive push notifications, got %+v", pushes)
	}
	maxFeed := api.Events(max, "")
	if len(maxFeed.Events) != 1 || maxFeed.Events[0].Type != events.TypeLinkStarted {
		t.Fatalf("expected Max to see link.started on feed, got %+v", maxFeed.Events)
	}

	// Bad cursor returns 400.
	if resp := api.DoAs(amir, http.MethodGet, "/v1/events?after=not-valid-base64!!!", nil); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid cursor, got %d", resp.StatusCode)
	}

	// Invitation acceptance emits link.started (source=invited) and link.ended on previous link.
	invResp := api.DoAs(sara, http.MethodPost, "/v1/invitations", nil)
	var inv struct {
		Token string `json:"token"`
	}
	invResp.DecodeJSON(t, &inv)
	if resp := api.DoAs(amir, http.MethodPost, "/v1/invitations/"+inv.Token+"/accept", nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("accept invitation: %d (%s)", resp.StatusCode, string(resp.Body))
	}
	invFeed := api.Events(amir, nextFeed.NextCursor)
	if len(invFeed.Events) != 2 || invFeed.Events[0].Type != events.TypeLinkEnded || invFeed.Events[1].Type != events.TypeLinkStarted {
		t.Fatalf("R-M5 invitation accept expected [link.ended, link.started], got %+v", invFeed.Events)
	}
}
