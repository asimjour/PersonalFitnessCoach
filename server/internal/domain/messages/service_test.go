package messages_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/clock"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/db"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/drafts"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/messages"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/provenance"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/testkit"
)

func TestMessagesService_PostListIdempotencyDraftsAndSystem_R_C1_R_C2_R_I1(t *testing.T) {
	t.Parallel()
	pool := testkit.NewDB(t)
	clk := clock.NewFake(time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC))
	q := db.New(pool)
	ctx := context.Background()
	now := db.Timestamptz(clk.Now())

	coach, err := q.UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role: db.ActorRoleCoach, DisplayName: "Sara", Email: "sara@m.test",
		FirebaseUid: pgtype.Text{String: "m-sara", Valid: true}, CreatedAt: now,
	})
	if err != nil {
		t.Fatalf("seed coach: %v", err)
	}
	if _, err := q.UpsertCoachProfile(ctx, db.UpsertCoachProfileParams{
		ActorID: coach.ID, Specialties: []string{"strength"}, AcceptingClients: true, MaxClients: 10, CreatedAt: now,
	}); err != nil {
		t.Fatalf("seed coach profile: %v", err)
	}
	otherCoach, err := q.UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role: db.ActorRoleCoach, DisplayName: "Omid", Email: "omid@m.test",
		FirebaseUid: pgtype.Text{String: "m-omid", Valid: true}, CreatedAt: now,
	})
	if err != nil {
		t.Fatalf("seed other coach: %v", err)
	}
	assistant, err := q.CreateAgentActor(ctx, db.CreateAgentActorParams{
		Role: db.ActorRoleCoach, DisplayName: "DraftBot", CreatedAt: now,
	})
	if err != nil {
		t.Fatalf("seed assistant: %v", err)
	}
	if err := q.LinkAssistant(ctx, db.LinkAssistantParams{
		AssistantID: assistant.ID, CoachID: coach.ID, CreatedAt: now,
	}); err != nil {
		t.Fatalf("link assistant: %v", err)
	}
	client, err := q.UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role: db.ActorRoleClient, DisplayName: "Amir", Email: "amir@m.test",
		FirebaseUid: pgtype.Text{String: "m-amir", Valid: true}, CreatedAt: now,
	})
	if err != nil {
		t.Fatalf("seed client: %v", err)
	}
	link, err := q.CreateCoachClientLink(ctx, db.CreateCoachClientLinkParams{
		CoachID: coach.ID, ClientID: client.ID, Source: db.LinkSourcePicked, StartedAt: now,
	})
	if err != nil {
		t.Fatalf("seed link: %v", err)
	}
	linkID := db.UUIDString(link.ID)

	svc := messages.NewService(pool, clk, nil)
	draftsSvc := drafts.NewService(pool, clk, nil)
	draftsSvc.RegisterPublisher(db.DraftKindMessage, svc.PublishMessageDraftTx)

	// Validation & access checks.
	if _, _, _, err := svc.Post(ctx, client, linkID, messages.PostInput{Body: "   "}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("empty body = %v, want ErrValidation", err)
	}
	if _, _, _, err := svc.Post(ctx, client, linkID, messages.PostInput{ID: "not-a-uuid", Body: "hi"}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("bad id = %v, want ErrValidation", err)
	}
	if _, _, _, err := svc.Post(ctx, otherCoach, linkID, messages.PostInput{Body: "nope"}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unrelated coach Post = %v, want ErrNotFound", err)
	}

	// Client posts with device UUID -> updates last_active_at (R-C2), idempotent replay (R-I1), conflict on mismatch.
	msgID := uuid.NewString()
	m1, d1, created1, err := svc.Post(ctx, client, linkID, messages.PostInput{
		ID:   msgID,
		Body: "Hello coach!",
	})
	if err != nil || d1 != nil || !created1 || m1.Kind != "text" || m1.Provenance.Label != "Amir" {
		t.Fatalf("client Post = %+v draft=%v created=%v err=%v", m1, d1, created1, err)
	}
	reloadedClient, err := q.GetActorByID(ctx, client.ID)
	if err != nil || !reloadedClient.LastActiveAt.Valid {
		t.Fatalf("expected client last_active_at updated (R-C2), got %+v err=%v", reloadedClient.LastActiveAt, err)
	}

	// Idempotent replay with same ID + body -> created=false.
	m1Replay, _, createdReplay, err := svc.Post(ctx, client, linkID, messages.PostInput{
		ID:   msgID,
		Body: "Hello coach!",
	})
	if err != nil || createdReplay || m1Replay.ID != m1.ID {
		t.Fatalf("idempotent replay = %+v created=%v err=%v", m1Replay, createdReplay, err)
	}
	// Same ID + different body -> 409 conflict.
	if _, _, _, err := svc.Post(ctx, client, linkID, messages.PostInput{
		ID:   msgID,
		Body: "Different text",
	}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("mismatched replay = %v, want ErrConflict", err)
	}

	// Coach posts a reply.
	clk.Advance(time.Minute)
	m2, _, created2, err := svc.Post(ctx, coach, linkID, messages.PostInput{Body: "Great work today!"})
	if err != nil || !created2 || m2.Provenance.Label != "Sara" {
		t.Fatalf("coach Post = %+v created=%v err=%v", m2, created2, err)
	}

	// Assistant posts twice -> two independent pending drafts (R-D1, R-D2: no target_id so never supersede).
	clk.Advance(time.Minute)
	_, draftA, _, err := svc.Post(ctx, assistant, linkID, messages.PostInput{Body: "Draft msg 1", DraftRationale: "check in"})
	if err != nil || draftA == nil || draftA.Kind != "message" {
		t.Fatalf("assistant draftA = %+v, %v", draftA, err)
	}
	_, draftB, _, err := svc.Post(ctx, assistant, linkID, messages.PostInput{Body: "Draft msg 2", DraftRationale: "reminder"})
	if err != nil || draftB == nil {
		t.Fatalf("assistant draftB = %+v, %v", draftB, err)
	}
	pending, err := draftsSvc.List(ctx, coach, drafts.ListInput{Status: "pending", LinkID: linkID, Limit: 50})
	if err != nil || len(pending.Items) != 2 {
		t.Fatalf("expected 2 pending message drafts (no superseding), got %d err=%v", len(pending.Items), err)
	}

	// Approve draftA with edits -> published with provenance label.
	clk.Advance(time.Minute)
	edited, _ := json.Marshal(map[string]any{"body": "Edited AI follow-up"})
	if _, err := draftsSvc.Approve(ctx, coach, draftA.ID, edited); err != nil {
		t.Fatalf("approve draftA: %v", err)
	}

	// System message & EscalationHook & PostRefTx.
	clk.Advance(time.Minute)
	hook := messages.EscalationHook(clk)
	if err := db.InTx(ctx, pool, func(txQ *db.Queries) error {
		evs, hookErr := hook(ctx, txQ, link.ID, "Flagged for your coach", clk.Now())
		if hookErr != nil || len(evs) != 1 {
			t.Fatalf("EscalationHook evs=%d err=%v", len(evs), hookErr)
		}
		refID, _ := db.ParseUUID(uuid.NewString())
		clk.Advance(time.Second)
		refMsg, refEvs, refErr := messages.PostRefTx(ctx, txQ, clk, link.ID, db.MessageKindVideoThread, "Squat clip", refID, provenance.Direct(client))
		if refErr != nil || len(refEvs) != 1 || refMsg.RefID == nil {
			t.Fatalf("PostRefTx = %+v evs=%d err=%v", refMsg, len(refEvs), refErr)
		}
		return nil
	}); err != nil {
		t.Fatalf("system/ref tx: %v", err)
	}

	// List newest first with cursor pagination (R-C1): 5 published messages total.
	page1, err := svc.List(ctx, client, linkID, "", 3)
	if err != nil || len(page1.Items) != 3 || page1.NextCursor == nil {
		t.Fatalf("List page1 = len:%d cursor:%v err:%v", len(page1.Items), page1.NextCursor, err)
	}
	if page1.Items[0].Kind != "video_thread" || page1.Items[1].Kind != "system" || page1.Items[1].Provenance.Label != "Spotter" {
		t.Fatalf("unexpected newest messages: %+v", page1.Items[:2])
	}
	if page1.Items[2].Provenance.Label != "Drafted by AI, edited and approved by Sara" {
		t.Fatalf("unexpected edited draft provenance: %+v", page1.Items[2].Provenance)
	}

	page2, err := svc.List(ctx, client, linkID, *page1.NextCursor, 3)
	if err != nil || len(page2.Items) != 2 || page2.NextCursor != nil {
		t.Fatalf("List page2 = len:%d cursor:%v err:%v", len(page2.Items), page2.NextCursor, err)
	}
	if page2.Items[1].ID != m1.ID {
		t.Fatalf("oldest message = %s, want %s", page2.Items[1].ID, m1.ID)
	}

	// Unrelated coach cannot list messages.
	if _, err := svc.List(ctx, otherCoach, linkID, "", 50); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unrelated coach List = %v, want ErrNotFound", err)
	}
}
