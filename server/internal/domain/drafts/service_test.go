package drafts_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/clock"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/db"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/drafts"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/plans"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/profile"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/testkit"
)

func TestDraftsService_R_D1_to_R_D5(t *testing.T) {
	t.Parallel()

	pool := testkit.NewDB(t)
	clk := clock.NewFake(time.Date(2026, 4, 10, 9, 0, 0, 0, time.UTC))
	q := db.New(pool)
	ctx := context.Background()

	admin, err := q.UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role: db.ActorRoleAdmin, DisplayName: "Admin", Email: "a@d.test", FirebaseUid: pgtype.Text{String: "d-admin", Valid: true}, CreatedAt: db.Timestamptz(clk.Now()),
	})
	if err != nil {
		t.Fatalf("seed admin: %v", err)
	}
	coach, err := q.UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role: db.ActorRoleCoach, DisplayName: "Sara", Email: "s@d.test", FirebaseUid: pgtype.Text{String: "d-coach", Valid: true}, CreatedAt: db.Timestamptz(clk.Now()),
	})
	if err != nil {
		t.Fatalf("seed coach: %v", err)
	}
	client, err := q.UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role: db.ActorRoleClient, DisplayName: "Amir", Email: "c@d.test", FirebaseUid: pgtype.Text{String: "d-client", Valid: true}, CreatedAt: db.Timestamptz(clk.Now()),
	})
	if err != nil {
		t.Fatalf("seed client: %v", err)
	}
	asst, err := q.CreateAgentActor(ctx, db.CreateAgentActorParams{
		Role: db.ActorRoleNone, DisplayName: "Helper", CreatedAt: db.Timestamptz(clk.Now()),
	})
	if err != nil {
		t.Fatalf("seed assistant: %v", err)
	}
	if err := q.LinkAssistant(ctx, db.LinkAssistantParams{
		AssistantID: asst.ID, CoachID: coach.ID, CreatedAt: db.Timestamptz(clk.Now()),
	}); err != nil {
		t.Fatalf("link assistant: %v", err)
	}
	link, err := q.CreateCoachClientLink(ctx, db.CreateCoachClientLinkParams{
		CoachID: coach.ID, ClientID: client.ID, Source: db.LinkSourceInvited, StartedAt: db.Timestamptz(clk.Now()),
	})
	if err != nil {
		t.Fatalf("seed link: %v", err)
	}
	linkID := db.UUIDString(link.ID)

	exs, err := q.ListExercises(ctx, db.ListExercisesParams{Limit: 1})
	if err != nil || len(exs) == 0 {
		t.Fatalf("list exercises: %v", err)
	}
	exID := db.UUIDString(exs[0].ID)

	planSvc := plans.NewService(pool, clk, nil)
	profSvc := profile.NewService(pool, clk, nil)
	draftSvc := drafts.NewService(pool, clk, nil)
	draftSvc.RegisterPublisher(db.DraftKindSessionCreate, planSvc.PublishCreateSessionDraftTx)
	draftSvc.RegisterPublisher(db.DraftKindSessionUpdate, planSvc.PublishUpdateSessionDraftTx)
	draftSvc.RegisterPublisher(db.DraftKindProfileUpdate, profSvc.PublishProfileUpdateDraftTx)

	// R-D1: assistant creates two session_create drafts (no target_id) -> neither supersedes the other (R-D2).
	_, d1, err := planSvc.CreateSession(ctx, asst, linkID, plans.CreateSessionInput{
		Title:          "Draft 1",
		Exercises:      []plans.ExerciseInput{{ExerciseID: exID, TargetSets: 3, TargetReps: "8"}},
		DraftRationale: "First draft",
	})
	if err != nil || d1 == nil {
		t.Fatalf("create draft 1: (%+v, %v)", d1, err)
	}
	clk.Advance(time.Minute)
	_, d2, err := planSvc.CreateSession(ctx, asst, linkID, plans.CreateSessionInput{
		Title:          "Draft 2",
		Exercises:      []plans.ExerciseInput{{ExerciseID: exID, TargetSets: 3, TargetReps: "8"}},
		DraftRationale: "Second draft",
	})
	if err != nil || d2 == nil {
		t.Fatalf("create draft 2: (%+v, %v)", d2, err)
	}

	// Rationale > 2000 chars rejected.
	if _, _, err := planSvc.CreateSession(ctx, asst, linkID, plans.CreateSessionInput{
		Title:          "Long rationale",
		DraftRationale: strings.Repeat("x", 2001),
	}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for long rationale, got %v", err)
	}

	// R-D5: client cannot list drafts; coach, assistant, and admin can paginate & filter.
	if _, err := draftSvc.List(ctx, client, drafts.ListInput{}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("R-D5 client List = %v, want ErrForbidden", err)
	}
	if _, err := draftSvc.List(ctx, coach, drafts.ListInput{Status: "bogus"}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("bad status = %v", err)
	}
	if _, err := draftSvc.List(ctx, coach, drafts.ListInput{LinkID: "bad"}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("bad link_id = %v", err)
	}
	if _, err := draftSvc.List(ctx, coach, drafts.ListInput{Cursor: "bad-cursor"}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("bad cursor = %v", err)
	}

	page1, err := draftSvc.List(ctx, coach, drafts.ListInput{Status: "pending", LinkID: linkID, Limit: 1})
	if err != nil || len(page1.Items) != 1 || page1.NextCursor == nil {
		t.Fatalf("coach List page 1 = (%+v, %v)", page1, err)
	}
	page2, err := draftSvc.List(ctx, coach, drafts.ListInput{Status: "pending", LinkID: linkID, Cursor: *page1.NextCursor, Limit: 1})
	if err != nil || len(page2.Items) != 1 || page2.NextCursor != nil {
		t.Fatalf("coach List page 2 = (%+v, %v)", page2, err)
	}
	if ap, err := draftSvc.List(ctx, asst, drafts.ListInput{Status: "pending"}); err != nil || len(ap.Items) != 2 {
		t.Fatalf("assistant List = (%+v, %v)", ap, err)
	}
	if admp, err := draftSvc.List(ctx, admin, drafts.ListInput{Status: "pending"}); err != nil || len(admp.Items) != 2 {
		t.Fatalf("admin List = (%+v, %v)", admp, err)
	}

	// R-D3: approve d1 without edits -> published session has "Drafted by AI, approved by Sara".
	res1, err := draftSvc.Approve(ctx, coach, d1.ID, nil)
	if err != nil || res1.Draft.Status != "approved" || res1.Draft.PublishedID == nil {
		t.Fatalf("Approve d1 = (%+v, %v)", res1, err)
	}
	sv1, ok := res1.Published.(plans.SessionView)
	if !ok || sv1.Provenance.Label != "Drafted by AI, approved by Sara" || sv1.Provenance.EditedBeforeApproval {
		t.Fatalf("R-P3 unexpected published session provenance: %+v", res1.Published)
	}

	// R-D3: deciding already approved draft returns ErrConflict; non-coach returns ErrForbidden.
	if _, err := draftSvc.Approve(ctx, coach, d1.ID, nil); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("re-approve = %v, want ErrConflict", err)
	}
	if _, err := draftSvc.Approve(ctx, asst, d2.ID, nil); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("assistant approve = %v, want ErrForbidden", err)
	}
	if _, err := draftSvc.Approve(ctx, coach, "bad", nil); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("approve bad id = %v", err)
	}
	if _, err := draftSvc.Approve(ctx, coach, uuid.NewString(), nil); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("approve missing id = %v", err)
	}
	if _, err := draftSvc.Approve(ctx, coach, d2.ID, json.RawMessage("{invalid")); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("approve bad json = %v", err)
	}

	// R-D3: reject d2 with reason; re-rejecting returns 409.
	if _, err := draftSvc.Reject(ctx, coach, d2.ID, strings.Repeat("r", 1001)); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("reject long reason = %v", err)
	}
	rej, err := draftSvc.Reject(ctx, coach, d2.ID, "not needed")
	if err != nil || rej.Status != "rejected" {
		t.Fatalf("Reject d2 = (%+v, %v)", rej, err)
	}
	if _, err := draftSvc.Reject(ctx, coach, d2.ID, "again"); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("re-reject = %v, want ErrConflict", err)
	}

	// R-D2: two session_update drafts for same target -> second supersedes first.
	t1 := "Edit 1"
	_, u1, err := planSvc.UpdateSession(ctx, asst, sv1.ID, plans.UpdateSessionInput{Title: &t1})
	if err != nil || u1 == nil {
		t.Fatalf("update draft 1: (%+v, %v)", u1, err)
	}
	t2 := "Edit 2"
	_, u2, err := planSvc.UpdateSession(ctx, asst, sv1.ID, plans.UpdateSessionInput{Title: &t2})
	if err != nil || u2 == nil {
		t.Fatalf("update draft 2: (%+v, %v)", u2, err)
	}
	if _, err := draftSvc.Approve(ctx, coach, u1.ID, nil); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("R-D2 expected superseded draft u1 to fail with ErrConflict, got %v", err)
	}

	// R-D4: delete target session -> approving u2 returns 409 and leaves u2 pending.
	if err := planSvc.DeleteSession(ctx, coach, sv1.ID); err != nil {
		t.Fatalf("delete sv1: %v", err)
	}
	if _, err := draftSvc.Approve(ctx, coach, u2.ID, nil); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("R-D4 approve deleted target = %v, want ErrConflict", err)
	}
	stillPending, err := q.GetDraftByID(ctx, func() pgtype.UUID { u, _ := db.ParseUUID(u2.ID); return u }())
	if err != nil || stillPending.Status != db.DraftStatusPending {
		t.Fatalf("R-D4 expected u2 to stay pending after 409, got %+v (%v)", stillPending.Status, err)
	}

	// Profile draft: approve with edits + R-D4 stale base_version conflict.
	sum := "Draft summary"
	_, pd1, err := profSvc.PatchProfile(ctx, asst, linkID, profile.PatchInput{BaseVersion: 0, Summary: &sum})
	if err != nil || pd1 == nil {
		t.Fatalf("profile draft 1: (%+v, %v)", pd1, err)
	}
	editedPayload := json.RawMessage(`{"base_version":0,"summary":"Coach edited summary"}`)
	pres, err := draftSvc.Approve(ctx, coach, pd1.ID, editedPayload)
	if err != nil {
		t.Fatalf("approve profile draft: %v", err)
	}
	pv, ok := pres.Published.(profile.ProfileVersionView)
	if !ok || pv.Version != 1 || pv.Summary != "Coach edited summary" || pv.Provenance.Label != "Drafted by AI, edited and approved by Sara" {
		t.Fatalf("unexpected approved profile view: %+v", pres.Published)
	}
}
