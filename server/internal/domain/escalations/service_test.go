package escalations_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/clock"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/db"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/escalations"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/testkit"
)

func TestSystemMessageText_R_E3(t *testing.T) {
	t.Parallel()
	if got := escalations.SystemMessageText(true); got != "Your coach has asked a human to take a look" {
		t.Fatalf("AI coach R-E3 text = %q", got)
	}
	if got := escalations.SystemMessageText(false); got != "Flagged for your coach" {
		t.Fatalf("human coach R-E3 text = %q", got)
	}
}

func TestEscalationsService_R_E1_to_R_E4(t *testing.T) {
	t.Parallel()

	pool := testkit.NewDB(t)
	clk := clock.NewFake(time.Date(2026, 4, 10, 9, 0, 0, 0, time.UTC))
	q := db.New(pool)
	ctx := context.Background()

	admin, err := q.UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role: db.ActorRoleAdmin, DisplayName: "Admin", Email: "a@e.test", FirebaseUid: pgtype.Text{String: "e-admin", Valid: true}, CreatedAt: db.Timestamptz(clk.Now()),
	})
	if err != nil {
		t.Fatalf("seed admin: %v", err)
	}
	sup, err := q.UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role: db.ActorRoleCoach, DisplayName: "Sara", Email: "s@e.test", FirebaseUid: pgtype.Text{String: "e-sup", Valid: true}, CreatedAt: db.Timestamptz(clk.Now()),
	})
	if err != nil {
		t.Fatalf("seed supervisor: %v", err)
	}
	otherCoach, err := q.UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role: db.ActorRoleCoach, DisplayName: "Omid", Email: "o@e.test", FirebaseUid: pgtype.Text{String: "e-other", Valid: true}, CreatedAt: db.Timestamptz(clk.Now()),
	})
	if err != nil {
		t.Fatalf("seed other coach: %v", err)
	}
	aiCoach, err := q.CreateAgentActor(ctx, db.CreateAgentActorParams{
		Role: db.ActorRoleCoach, DisplayName: "Max", CreatedAt: db.Timestamptz(clk.Now()),
	})
	if err != nil {
		t.Fatalf("seed aiCoach: %v", err)
	}
	if _, err := q.UpsertCoachProfile(ctx, db.UpsertCoachProfileParams{
		ActorID: aiCoach.ID, Specialties: []string{"strength"}, AcceptingClients: true, MaxClients: 10, SupervisorID: sup.ID, CreatedAt: db.Timestamptz(clk.Now()),
	}); err != nil {
		t.Fatalf("seed aiCoach profile: %v", err)
	}
	client, err := q.UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role: db.ActorRoleClient, DisplayName: "Amir", Email: "c@e.test", FirebaseUid: pgtype.Text{String: "e-client", Valid: true}, CreatedAt: db.Timestamptz(clk.Now()),
	})
	if err != nil {
		t.Fatalf("seed client: %v", err)
	}
	link, err := q.CreateCoachClientLink(ctx, db.CreateCoachClientLinkParams{
		CoachID: aiCoach.ID, ClientID: client.ID, Source: db.LinkSourcePicked, StartedAt: db.Timestamptz(clk.Now()),
	})
	if err != nil {
		t.Fatalf("seed link: %v", err)
	}
	linkID := db.UUIDString(link.ID)

	svc := escalations.NewService(pool, clk, nil)
	hookCalled := ""
	svc.SetMessageHook(func(_ context.Context, _ *db.Queries, _ pgtype.UUID, body string, _ time.Time) ([]db.InsertEventRow, error) {
		hookCalled = body
		return nil, nil
	})

	// Validation errors.
	if _, err := svc.Create(ctx, aiCoach, "bad", escalations.CreateInput{Reason: "health", Note: "x"}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("Create bad link = %v", err)
	}
	if _, err := svc.Create(ctx, aiCoach, linkID, escalations.CreateInput{Reason: "pain", Note: "x"}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("Create explicit pain reason = %v, want ErrValidation", err)
	}
	if _, err := svc.Create(ctx, aiCoach, linkID, escalations.CreateInput{Reason: "health", Note: ""}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("Create empty note = %v", err)
	}
	if _, err := svc.Create(ctx, aiCoach, linkID, escalations.CreateInput{Reason: "health", Note: "x", SourceType: "bogus"}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("Create bad source_type = %v", err)
	}
	if _, err := svc.Create(ctx, aiCoach, linkID, escalations.CreateInput{Reason: "health", Note: "x", SourceID: "bad"}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("Create bad source_id = %v", err)
	}
	// Client cannot open or list escalations.
	if _, err := svc.Create(ctx, client, linkID, escalations.CreateInput{Reason: "health", Note: "help"}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("client Create = %v, want ErrForbidden", err)
	}
	if _, err := svc.List(ctx, client, escalations.ListInput{}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("client List = %v, want ErrForbidden", err)
	}

	// R-E1 & R-E2: AI coach opens escalation -> assigned to supervisor Sara.
	esc1, err := svc.Create(ctx, aiCoach, linkID, escalations.CreateInput{
		Reason: "health",
		Note:   "Client mentions sharp shoulder pain",
	})
	if err != nil {
		t.Fatalf("Create esc1: %v", err)
	}
	if esc1.AssigneeID != db.UUIDString(sup.ID) || esc1.SourceType != "agent" || esc1.Status != "open" {
		t.Fatalf("unexpected esc1: %+v", esc1)
	}
	if hookCalled != "Your coach has asked a human to take a look" {
		t.Fatalf("expected R-E3 AI coach message hook text, got %q", hookCalled)
	}

	clk.Advance(time.Minute)
	esc2, err := svc.Create(ctx, sup, linkID, escalations.CreateInput{
		Reason:     "agent_request",
		Note:       "Follow up on programming",
		SourceType: "coach",
		SourceID:   uuid.NewString(),
	})
	if err != nil {
		t.Fatalf("Create esc2: %v", err)
	}

	// List pagination & filters.
	if _, err := svc.List(ctx, sup, escalations.ListInput{Status: "bogus"}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("List bad status = %v", err)
	}
	if _, err := svc.List(ctx, sup, escalations.ListInput{LinkID: "bad"}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("List bad link = %v", err)
	}
	if _, err := svc.List(ctx, sup, escalations.ListInput{Cursor: "bad"}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("List bad cursor = %v", err)
	}
	p1, err := svc.List(ctx, sup, escalations.ListInput{Status: "open", LinkID: linkID, Limit: 1})
	if err != nil || len(p1.Items) != 1 || p1.NextCursor == nil {
		t.Fatalf("List p1 = (%+v, %v)", p1, err)
	}
	p2, err := svc.List(ctx, sup, escalations.ListInput{Status: "open", LinkID: linkID, Cursor: *p1.NextCursor, Limit: 1})
	if err != nil || len(p2.Items) != 1 || p2.NextCursor != nil {
		t.Fatalf("List p2 = (%+v, %v)", p2, err)
	}
	if admp, err := svc.List(ctx, admin, escalations.ListInput{Status: "open"}); err != nil || len(admp.Items) != 2 {
		t.Fatalf("admin List = (%+v, %v)", admp, err)
	}

	// R-E4: Update validation, access control, acknowledge, resolve, and 409 after resolved.
	if _, err := svc.Update(ctx, sup, "bad", escalations.UpdateInput{Status: "acknowledged"}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("Update bad id = %v", err)
	}
	if _, err := svc.Update(ctx, sup, uuid.NewString(), escalations.UpdateInput{Status: "acknowledged"}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("Update missing id = %v", err)
	}
	if _, err := svc.Update(ctx, sup, esc1.ID, escalations.UpdateInput{Status: "open"}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("Update bad status = %v", err)
	}
	if _, err := svc.Update(ctx, sup, esc1.ID, escalations.UpdateInput{Status: "resolved"}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("R-E4 resolve without note = %v, want ErrValidation", err)
	}
	if _, err := svc.Update(ctx, sup, esc1.ID, escalations.UpdateInput{Status: "resolved", ResolutionNote: strings.Repeat("x", 4001)}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("resolve long note = %v", err)
	}
	if _, err := svc.Update(ctx, aiCoach, esc1.ID, escalations.UpdateInput{Status: "acknowledged"}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("AI coach cannot acknowledge escalation: %v", err)
	}
	if _, err := svc.Update(ctx, otherCoach, esc1.ID, escalations.UpdateInput{Status: "acknowledged"}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unrelated coach gets 404: %v", err)
	}

	ack, err := svc.Update(ctx, sup, esc1.ID, escalations.UpdateInput{Status: "acknowledged"})
	if err != nil || ack.Status != "acknowledged" || ack.ResolvedBy != nil {
		t.Fatalf("ack esc1 = (%+v, %v)", ack, err)
	}
	res, err := svc.Update(ctx, sup, esc1.ID, escalations.UpdateInput{Status: "resolved", ResolutionNote: "Switched to neutral-grip press"})
	if err != nil || res.Status != "resolved" || res.ResolvedBy == nil || *res.ResolvedBy != db.UUIDString(sup.ID) {
		t.Fatalf("resolve esc1 = (%+v, %v)", res, err)
	}
	if _, err := svc.Update(ctx, sup, esc1.ID, escalations.UpdateInput{Status: "acknowledged"}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("update already resolved = %v, want ErrConflict", err)
	}
	// Admin can resolve esc2.
	adminRes, err := svc.Update(ctx, admin, esc2.ID, escalations.UpdateInput{Status: "resolved", ResolutionNote: "Handled by admin"})
	if err != nil || adminRes.Status != "resolved" {
		t.Fatalf("admin resolve esc2 = (%+v, %v)", adminRes, err)
	}
}
