package events_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/clock"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/db"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/events"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/notify"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/testkit"
)

type failingNotifier struct{}

func (failingNotifier) Send(context.Context, string, []string, notify.Message) error {
	return errors.New("fcm unavailable")
}

func TestFeedCursor_EV_5(t *testing.T) {
	t.Parallel()

	enc, err := events.EncodeFeedCursor("42001", 99)
	if err != nil {
		t.Fatalf("EncodeFeedCursor: %v", err)
	}
	dec, err := events.DecodeFeedCursor(enc)
	if err != nil || dec.TxID != "42001" || dec.ID != 99 {
		t.Fatalf("DecodeFeedCursor: got %+v err=%v", dec, err)
	}

	badMissingTx, _ := domain.EncodeCursor(events.FeedCursor{TxID: "", ID: 1})
	badNonNumericTx, _ := domain.EncodeCursor(events.FeedCursor{TxID: "abc", ID: 1})
	badNegID, _ := domain.EncodeCursor(events.FeedCursor{TxID: "10", ID: -5})
	for _, raw := range []string{"!!!", badMissingTx, badNonNumericTx, badNegID} {
		if _, err := events.DecodeFeedCursor(raw); !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("expected ErrValidation for %q, got %v", raw, err)
		}
	}
}

func TestEventsVisibilityAndFilters_EV_1_EV_4_EV_6_EV_7(t *testing.T) {
	// Not t.Parallel(): pg_snapshot_xmin (EV-5) is cluster-wide, so concurrent write txs
	// in sibling tests would temporarily hold back visibility without sleeping (T-4).

	pool := testkit.NewDB(t)
	clk := clock.NewFake(time.Date(2026, 4, 1, 9, 0, 0, 0, time.UTC))
	q := db.New(pool)
	svc := events.NewService(pool)
	ctx := context.Background()
	now := db.Timestamptz(clk.Now())

	admin, _ := q.UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role: db.ActorRoleAdmin, DisplayName: "Admin", Email: "adm@e.test", FirebaseUid: pgtype.Text{String: "u-adm", Valid: true}, CreatedAt: now,
	})
	sara, _ := q.UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role: db.ActorRoleCoach, DisplayName: "Sara", Email: "sara@e.test", FirebaseUid: pgtype.Text{String: "u-sara", Valid: true}, CreatedAt: now,
	})
	_, _ = q.UpsertCoachProfile(ctx, db.UpsertCoachProfileParams{
		ActorID: sara.ID, Specialties: []string{}, AcceptingClients: true, MaxClients: 10, CreatedAt: now,
	})
	amir, _ := q.UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role: db.ActorRoleClient, DisplayName: "Amir", Email: "amir@e.test", FirebaseUid: pgtype.Text{String: "u-amir", Valid: true}, CreatedAt: now,
	})
	other, _ := q.UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role: db.ActorRoleClient, DisplayName: "Other", Email: "other@e.test", FirebaseUid: pgtype.Text{String: "u-other", Valid: true}, CreatedAt: now,
	})
	asst, _ := q.CreateAgentActor(ctx, db.CreateAgentActorParams{Role: db.ActorRoleNone, DisplayName: "Helper", CreatedAt: now})
	_ = q.LinkAssistant(ctx, db.LinkAssistantParams{AssistantID: asst.ID, CoachID: sara.ID, CreatedAt: now})

	linkAmir, _ := q.CreateCoachClientLink(ctx, db.CreateCoachClientLinkParams{
		CoachID: sara.ID, ClientID: amir.ID, Source: db.LinkSourcePicked, StartedAt: now,
	})
	linkOther, _ := q.CreateCoachClientLink(ctx, db.CreateCoachClientLinkParams{
		CoachID: sara.ID, ClientID: other.ID, Source: db.LinkSourcePicked, StartedAt: now,
	})

	// Append a variety of events across both links and actor-level events.
	appendEv := func(ev events.NewEvent) {
		t.Helper()
		if err := db.InTx(ctx, pool, func(tq *db.Queries) error {
			_, err := events.Append(ctx, tq, clk, ev)
			return err
		}); err != nil {
			t.Fatalf("append %s: %v", ev.Type, err)
		}
	}

	// Visible to Amir & coach side.
	appendEv(events.NewEvent{Type: events.TypeLinkStarted, LinkID: linkAmir.ID, ActorID: amir.ID, SubjectType: "link", SubjectID: linkAmir.ID, Payload: map[string]any{"source": "picked"}})
	appendEv(events.NewEvent{Type: events.TypeSessionCreated, LinkID: linkAmir.ID, ActorID: sara.ID, SubjectType: "session", Payload: map[string]any{"visible": true}})
	appendEv(events.NewEvent{Type: events.TypeSessionUpdated, LinkID: linkAmir.ID, ActorID: sara.ID, SubjectType: "session", Payload: map[string]any{"visible_to_client": true}})
	// Hidden from client Amir (EV-4 / R-X4), visible to Sara, Helper, and Admin.
	appendEv(events.NewEvent{Type: events.TypeSessionCreated, LinkID: linkAmir.ID, ActorID: sara.ID, SubjectType: "session", Payload: map[string]any{"visible": false}})
	appendEv(events.NewEvent{Type: events.TypeSessionUpdated, LinkID: linkAmir.ID, ActorID: sara.ID, SubjectType: "session", Payload: map[string]any{"visible_to_client": false}})
	appendEv(events.NewEvent{Type: events.TypeDraftCreated, LinkID: linkAmir.ID, ActorID: asst.ID, SubjectType: "draft", Payload: map[string]any{"kind": "message"}})
	appendEv(events.NewEvent{Type: events.TypeEscalationOpened, LinkID: linkAmir.ID, ActorID: amir.ID, SubjectType: "escalation", Payload: map[string]any{"reason": "pain"}})
	appendEv(events.NewEvent{Type: events.TypeQueueLow, LinkID: linkAmir.ID, SubjectType: "link", SubjectID: linkAmir.ID, Payload: map[string]any{"queued_count": 4}})
	// Event on Other's link (invisible to Amir!).
	appendEv(events.NewEvent{Type: events.TypeLinkStarted, LinkID: linkOther.ID, ActorID: other.ID, SubjectType: "link", SubjectID: linkOther.ID, Payload: map[string]any{"source": "picked"}})
	// Actor-level briefing event for Sara only.
	appendEv(events.NewEvent{Type: events.TypeBriefingReady, SubjectType: "actor", SubjectID: sara.ID, Payload: map[string]any{}})

	// EV-4: Amir sees ONLY the 3 client-visible events on his own link.
	amirFeed, err := svc.List(ctx, amir, events.ListInput{})
	if err != nil {
		t.Fatalf("Amir List: %v", err)
	}
	if len(amirFeed.Events) != 3 {
		t.Fatalf("EV-4 Amir expected 3 visible events, got %d (%+v)", len(amirFeed.Events), amirFeed.Events)
	}
	for _, ev := range amirFeed.Events {
		if ev.LinkID == nil || *ev.LinkID != db.UUIDString(linkAmir.ID) {
			t.Fatalf("EV-4 Amir leaked non-owned event: %+v", ev)
		}
	}

	// EV-4: Admin sees all 10 events.
	adminFeed, err := svc.List(ctx, admin, events.ListInput{})
	if err != nil {
		t.Fatalf("Admin List: %v", err)
	}
	if len(adminFeed.Events) != 10 {
		t.Fatalf("EV-4 Admin expected 10 events, got %d", len(adminFeed.Events))
	}

	// EV-4: Sara sees all 10 events (both her clients' links + her own actor-level briefing.ready).
	saraFeed, err := svc.List(ctx, sara, events.ListInput{})
	if err != nil || len(saraFeed.Events) != 10 {
		t.Fatalf("EV-4 Sara expected 10 events, got %d err=%v", len(saraFeed.Events), err)
	}

	// EV-4: Helper (assistant) sees the 9 link-scoped events for Sara's active links, NOT Sara's personal briefing.ready.
	asstFeed, err := svc.List(ctx, asst, events.ListInput{})
	if err != nil || len(asstFeed.Events) != 9 {
		t.Fatalf("EV-4 Assistant expected 9 link events, got %d err=%v", len(asstFeed.Events), err)
	}

	// EV-6: Types filter + link_id filter + limit bounds.
	filtered, err := svc.List(ctx, sara, events.ListInput{
		Types:  []string{events.TypeDraftCreated, events.TypeEscalationOpened},
		LinkID: db.UUIDString(linkAmir.ID),
		Limit:  1,
	})
	if err != nil || len(filtered.Events) != 1 || filtered.Events[0].Type != events.TypeDraftCreated {
		t.Fatalf("EV-6 filtered page 1: got %+v err=%v", filtered, err)
	}
	filtered2, err := svc.List(ctx, sara, events.ListInput{
		After:  filtered.NextCursor,
		Types:  []string{events.TypeDraftCreated, events.TypeEscalationOpened},
		LinkID: db.UUIDString(linkAmir.ID),
		Limit:  10,
	})
	if err != nil || len(filtered2.Events) != 1 || filtered2.Events[0].Type != events.TypeEscalationOpened {
		t.Fatalf("EV-6 filtered page 2: got %+v err=%v", filtered2, err)
	}

	// R-X1: Amir passing Other's link_id gets ErrNotFound.
	if _, err := svc.List(ctx, amir, events.ListInput{LinkID: db.UUIDString(linkOther.ID)}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("R-X1 expected ErrNotFound for other link_id, got %v", err)
	}
	if _, err := svc.List(ctx, amir, events.ListInput{LinkID: "not-a-uuid"}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for bad link_id, got %v", err)
	}
	if _, err := svc.List(ctx, amir, events.ListInput{Limit: 501}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("EV-6 expected ErrValidation for limit > 500, got %v", err)
	}
}

func TestDispatcher_NotificationMapping(t *testing.T) {
	t.Parallel()

	pool := testkit.NewDB(t)
	clk := clock.NewFake(time.Date(2026, 4, 1, 9, 0, 0, 0, time.UTC))
	q := db.New(pool)
	ctx := context.Background()
	now := db.Timestamptz(clk.Now())

	sara, _ := q.UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role: db.ActorRoleCoach, DisplayName: "Sara", Email: "sara@n.test", FirebaseUid: pgtype.Text{String: "u-sn", Valid: true}, CreatedAt: now,
	})
	_, _ = q.UpsertCoachProfile(ctx, db.UpsertCoachProfileParams{
		ActorID: sara.ID, Specialties: []string{}, AcceptingClients: true, MaxClients: 10, CreatedAt: now,
	})
	max, _ := q.CreateAgentActor(ctx, db.CreateAgentActorParams{Role: db.ActorRoleCoach, DisplayName: "Max", CreatedAt: now})
	_, _ = q.UpsertCoachProfile(ctx, db.UpsertCoachProfileParams{
		ActorID: max.ID, Specialties: []string{}, AcceptingClients: true, MaxClients: 10, SupervisorID: sara.ID, CreatedAt: now,
	})
	amir, _ := q.UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role: db.ActorRoleClient, DisplayName: "Amir", Email: "amir@n.test", FirebaseUid: pgtype.Text{String: "u-an", Valid: true}, CreatedAt: now,
	})
	_ = q.UpsertDevice(ctx, db.UpsertDeviceParams{ActorID: sara.ID, FcmToken: "sara-tok", Platform: "ios", CreatedAt: now})
	_ = q.UpsertDevice(ctx, db.UpsertDeviceParams{ActorID: amir.ID, FcmToken: "amir-tok", Platform: "android", CreatedAt: now})

	humanLink, _ := q.CreateCoachClientLink(ctx, db.CreateCoachClientLinkParams{
		CoachID: sara.ID, ClientID: amir.ID, Source: db.LinkSourcePicked, StartedAt: now,
	})
	_, _ = q.EndActiveLinkForClient(ctx, db.EndActiveLinkForClientParams{ClientID: amir.ID, EndedAt: now})
	aiLink, _ := q.CreateCoachClientLink(ctx, db.CreateCoachClientLinkParams{
		CoachID: max.ID, ClientID: amir.ID, Source: db.LinkSourcePicked, StartedAt: now,
	})

	rec := notify.NewRecorder()
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	disp := events.NewDispatcher(pool, rec, logger)

	emit := func(ev events.NewEvent) db.InsertEventRow {
		t.Helper()
		row, err := events.Append(ctx, q, clk, ev)
		if err != nil {
			t.Fatalf("append %s: %v", ev.Type, err)
		}
		return row
	}

	rows := []db.InsertEventRow{
		emit(events.NewEvent{Type: events.TypeLinkStarted, LinkID: humanLink.ID, ActorID: amir.ID, SubjectType: "link", Payload: map[string]any{"source": "picked"}}),
		// AI coach link.started: agent Max must NOT receive push notifications (§6.4).
		emit(events.NewEvent{Type: events.TypeLinkStarted, LinkID: aiLink.ID, ActorID: amir.ID, SubjectType: "link", Payload: map[string]any{"source": "picked"}}),
		emit(events.NewEvent{Type: events.TypeLinkEnded, LinkID: humanLink.ID, ActorID: amir.ID, SubjectType: "link"}),
		emit(events.NewEvent{Type: events.TypeSessionCreated, LinkID: humanLink.ID, ActorID: sara.ID, SubjectType: "session", Payload: map[string]any{"visible": false}}),
		emit(events.NewEvent{Type: events.TypeSessionCreated, LinkID: humanLink.ID, ActorID: sara.ID, SubjectType: "session", Payload: map[string]any{"visible": true}}),
		emit(events.NewEvent{Type: events.TypeSessionUpdated, LinkID: humanLink.ID, ActorID: sara.ID, SubjectType: "session", Payload: map[string]any{"visible_to_client": true}}),
		emit(events.NewEvent{Type: events.TypeSessionRevealed, LinkID: humanLink.ID, SubjectType: "session"}),
		// Coach-side notifications on AI coach link route to supervisor Sara!
		emit(events.NewEvent{Type: events.TypeSessionCompleted, LinkID: aiLink.ID, ActorID: amir.ID, SubjectType: "session"}),
		emit(events.NewEvent{Type: events.TypeSessionSkipped, LinkID: aiLink.ID, ActorID: amir.ID, SubjectType: "session"}),
		emit(events.NewEvent{Type: events.TypeCheckinSubmitted, LinkID: aiLink.ID, ActorID: amir.ID, SubjectType: "check_in"}),
		emit(events.NewEvent{Type: events.TypeVideoThreadOpened, LinkID: aiLink.ID, ActorID: amir.ID, SubjectType: "thread"}),
		emit(events.NewEvent{Type: events.TypeVideoCommentPosted, LinkID: aiLink.ID, ActorID: max.ID, SubjectType: "comment"}),
		emit(events.NewEvent{Type: events.TypeMessagePosted, LinkID: aiLink.ID, ActorID: amir.ID, SubjectType: "message"}),
		emit(events.NewEvent{Type: events.TypeMeetingRequested, LinkID: aiLink.ID, ActorID: amir.ID, SubjectType: "meeting"}),
		emit(events.NewEvent{Type: events.TypeMeetingUpdated, LinkID: aiLink.ID, ActorID: sara.ID, SubjectType: "meeting"}),
		emit(events.NewEvent{Type: events.TypeDraftCreated, LinkID: humanLink.ID, SubjectType: "draft"}),
		emit(events.NewEvent{Type: events.TypeEscalationOpened, LinkID: aiLink.ID, SubjectType: "escalation", Payload: map[string]any{"assignee_id": db.UUIDString(sara.ID)}}),
		emit(events.NewEvent{Type: events.TypeQueueLow, LinkID: aiLink.ID, SubjectType: "link"}),
		emit(events.NewEvent{Type: events.TypeClientInactive, LinkID: aiLink.ID, SubjectType: "link"}),
		emit(events.NewEvent{Type: events.TypeBriefingReady, SubjectType: "actor", SubjectID: sara.ID}),
	}

	disp.Dispatch(ctx, rows)

	if len(rec.ForActor(db.UUIDString(max.ID))) != 0 {
		t.Fatalf("AI coach agent must NEVER receive push notifications")
	}
	if len(rec.ForActor(db.UUIDString(sara.ID))) != 12 {
		t.Fatalf("expected 12 pushes for Sara (human coach + supervisor), got %d", len(rec.ForActor(db.UUIDString(sara.ID))))
	}
	if len(rec.ForActor(db.UUIDString(amir.ID))) != 5 {
		t.Fatalf("expected 5 pushes for Amir, got %d", len(rec.ForActor(db.UUIDString(amir.ID))))
	}

	// Best-effort error handling: failing notifier logs and does not panic.
	failDisp := events.NewDispatcher(pool, failingNotifier{}, logger)
	failDisp.Dispatch(ctx, rows[:1])

	// Log notifier exercises its Send path cleanly.
	logDisp := events.NewDispatcher(pool, &notify.Log{Logger: logger}, logger)
	logDisp.Dispatch(ctx, rows[:1])

	rec.Reset()
	if len(rec.All()) != 0 {
		t.Fatalf("expected empty recorder after Reset")
	}
}
