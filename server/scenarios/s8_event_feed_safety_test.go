package scenarios_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/db"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/events"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/testkit"
)

// TestS8_EventFeedSafety_EV_5 proves the no-gap commit-order guarantee (docs/spec/06-events.md EV-5,
// docs/spec/07-testing.md §7.3 S-8): two overlapping transactions committing in reverse order
// are never skipped or duplicated by a consumer polling with cursors.
func TestS8_EventFeedSafety_EV_5(t *testing.T) {
	// Not t.Parallel(): intentionally holds open transactions to test cluster-wide pg_snapshot_xmin (EV-5).

	api := testkit.NewAPI(t)
	sara := api.HumanCoach("sara")
	amir := api.ClientActor("amir")

	linkResp := api.DoAs(amir, http.MethodPost, "/v1/me/coach", map[string]any{"coach_id": sara.ID})
	if linkResp.StatusCode != http.StatusOK {
		t.Fatalf("pick coach: %d (%s)", linkResp.StatusCode, string(linkResp.Body))
	}
	var link struct {
		ID string `json:"id"`
	}
	linkResp.DecodeJSON(t, &link)

	linkUUID, err := db.ParseUUID(link.ID)
	if err != nil {
		t.Fatalf("parse link id: %v", err)
	}
	saraUUID, err := db.ParseUUID(sara.ID)
	if err != nil {
		t.Fatalf("parse sara id: %v", err)
	}

	// Capture cursor after initial link.started event.
	baseline := api.Events(sara, "")
	if len(baseline.Events) != 1 || baseline.Events[0].Type != events.TypeLinkStarted {
		t.Fatalf("expected 1 baseline link.started event, got %+v", baseline.Events)
	}
	cursor := baseline.NextCursor

	ctx := context.Background()

	// Case 1: tx1 gets lower txid and lower id, stays open while tx2 commits first.
	tx1, err := api.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		t.Fatalf("begin tx1: %v", err)
	}
	defer func() { _ = tx1.Rollback(ctx) }()

	// Assign tx1's xid8 and insert E1 (stays uncommitted).
	e1, err := events.Append(ctx, db.New(tx1), api.Clock, events.NewEvent{
		Type:        events.TypeMessagePosted,
		LinkID:      linkUUID,
		ActorID:     saraUUID,
		SubjectType: "message",
		Payload:     map[string]any{"seq": "tx1-first-xid"},
	})
	if err != nil {
		t.Fatalf("append e1 in tx1: %v", err)
	}

	// tx2 starts later, inserts E2, and commits BEFORE tx1.
	tx2, err := api.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		t.Fatalf("begin tx2: %v", err)
	}
	e2, err := events.Append(ctx, db.New(tx2), api.Clock, events.NewEvent{
		Type:        events.TypeMessagePosted,
		LinkID:      linkUUID,
		ActorID:     saraUUID,
		SubjectType: "message",
		Payload:     map[string]any{"seq": "tx2-commits-first"},
	})
	if err != nil {
		_ = tx2.Rollback(ctx)
		t.Fatalf("append e2 in tx2: %v", err)
	}
	if err := tx2.Commit(ctx); err != nil {
		t.Fatalf("commit tx2: %v", err)
	}

	// Consumer polls while tx1 is still open: EV-5 must hold back E2 so the cursor does not jump past tx1.
	mid := api.Events(sara, cursor)
	if len(mid.Events) != 0 {
		t.Fatalf("EV-5 violated: saw %d events while older tx1 was still open (%+v)", len(mid.Events), mid.Events)
	}
	if mid.NextCursor != cursor {
		t.Fatalf("EV-7 violated: empty poll changed cursor from %q to %q", cursor, mid.NextCursor)
	}

	// Now tx1 commits.
	if err := tx1.Commit(ctx); err != nil {
		t.Fatalf("commit tx1: %v", err)
	}

	// Consumer polls with the saved cursor and must see BOTH E1 and E2 in (txid, id) order.
	after := api.Events(sara, mid.NextCursor)
	if len(after.Events) != 2 {
		t.Fatalf("EV-5 expected 2 events after tx1 commit, got %d (%+v)", len(after.Events), after.Events)
	}
	if after.Events[0].ID != e1.ID || after.Events[1].ID != e2.ID {
		t.Fatalf("EV-5 unexpected order: got IDs [%d, %d], want [%d, %d]",
			after.Events[0].ID, after.Events[1].ID, e1.ID, e2.ID)
	}
	cursor = after.NextCursor

	// Case 2: reverse-ID overlap — txA acquires its xid8 first, txB inserts an event (lower ID) and commits,
	// then txA inserts an event (higher ID) and commits second.
	txA, err := api.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		t.Fatalf("begin txA: %v", err)
	}
	defer func() { _ = txA.Rollback(ctx) }()
	// Force Postgres to allocate txA's xid8 before txB starts.
	if _, err := txA.Exec(ctx, "SELECT pg_current_xact_id()"); err != nil {
		t.Fatalf("allocate xid for txA: %v", err)
	}

	txB, err := api.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		t.Fatalf("begin txB: %v", err)
	}
	eB, err := events.Append(ctx, db.New(txB), api.Clock, events.NewEvent{
		Type:        events.TypeMessagePosted,
		LinkID:      linkUUID,
		ActorID:     saraUUID,
		SubjectType: "message",
		Payload:     map[string]any{"seq": "txB-lower-id-commits-first"},
	})
	if err != nil {
		_ = txB.Rollback(ctx)
		t.Fatalf("append eB in txB: %v", err)
	}
	if err := txB.Commit(ctx); err != nil {
		t.Fatalf("commit txB: %v", err)
	}

	// Poll while txA is still open: must NOT skip ahead to eB.
	mid2 := api.Events(sara, cursor)
	if len(mid2.Events) != 0 {
		t.Fatalf("EV-5 reverse-ID: expected 0 events while txA open, got %d", len(mid2.Events))
	}

	// Now txA inserts eA (higher identity ID than eB, but lower txid!) and commits.
	eA, err := events.Append(ctx, db.New(txA), api.Clock, events.NewEvent{
		Type:        events.TypeMessagePosted,
		LinkID:      linkUUID,
		ActorID:     saraUUID,
		SubjectType: "message",
		Payload:     map[string]any{"seq": "txA-higher-id-commits-second"},
	})
	if err != nil {
		t.Fatalf("append eA in txA: %v", err)
	}
	if eA.ID <= eB.ID {
		t.Fatalf("expected eA.ID (%d) > eB.ID (%d) to test reverse-ID commit order", eA.ID, eB.ID)
	}
	if err := txA.Commit(ctx); err != nil {
		t.Fatalf("commit txA: %v", err)
	}

	finalPage := api.Events(sara, mid2.NextCursor)
	if len(finalPage.Events) != 2 {
		t.Fatalf("EV-5 reverse-ID expected both events, got %d", len(finalPage.Events))
	}
	if finalPage.Events[0].ID != eA.ID || finalPage.Events[1].ID != eB.ID {
		t.Fatalf("EV-5 reverse-ID expected (txid, id) order [%d, %d], got [%d, %d]",
			eA.ID, eB.ID, finalPage.Events[0].ID, finalPage.Events[1].ID)
	}

	// Polling again must return 0 events (exactly once, no duplicates).
	empty := api.Events(sara, finalPage.NextCursor)
	if len(empty.Events) != 0 || empty.NextCursor != finalPage.NextCursor {
		t.Fatalf("expected empty stable poll, got %d events cursor=%q", len(empty.Events), empty.NextCursor)
	}
}
