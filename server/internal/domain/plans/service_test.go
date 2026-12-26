package plans_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/clock"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/db"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/drafts"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/logging"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/plans"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/testkit"
)

func seedPlanEnv(t *testing.T) (*db.Queries, *clock.Fake, *plans.Service, *logging.Service, *drafts.Service, db.Actor, db.Actor, db.Actor, db.CoachClient, db.CoachClient, db.Exercise, db.Exercise) {
	t.Helper()
	pool := testkit.NewDB(t)
	clk := clock.NewFake(time.Date(2026, 4, 10, 9, 0, 0, 0, time.UTC))
	planSvc := plans.NewService(pool, clk, nil)
	logSvc := logging.NewService(pool, clk, nil)
	draftsSvc := drafts.NewService(pool, clk, nil)
	draftsSvc.RegisterPublisher(db.DraftKindSessionCreate, planSvc.PublishCreateSessionDraftTx)
	draftsSvc.RegisterPublisher(db.DraftKindSessionUpdate, planSvc.PublishUpdateSessionDraftTx)
	q := db.New(pool)
	ctx := context.Background()

	coach, err := q.UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role: db.ActorRoleCoach, DisplayName: "Coach", Email: "coach@p.test", FirebaseUid: pgtype.Text{String: "p-coach", Valid: true}, CreatedAt: db.Timestamptz(clk.Now()),
	})
	if err != nil {
		t.Fatalf("seed coach: %v", err)
	}
	client1, err := q.UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role: db.ActorRoleClient, DisplayName: "Client 1", Email: "c1@p.test", FirebaseUid: pgtype.Text{String: "p-c1", Valid: true}, CreatedAt: db.Timestamptz(clk.Now()),
	})
	if err != nil {
		t.Fatalf("seed client1: %v", err)
	}
	client2, err := q.UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role: db.ActorRoleClient, DisplayName: "Client 2", Email: "c2@p.test", FirebaseUid: pgtype.Text{String: "p-c2", Valid: true}, CreatedAt: db.Timestamptz(clk.Now()),
	})
	if err != nil {
		t.Fatalf("seed client2: %v", err)
	}
	asst, err := q.CreateAgentActor(ctx, db.CreateAgentActorParams{
		Role: db.ActorRoleNone, DisplayName: "Assistant", CreatedAt: db.Timestamptz(clk.Now()),
	})
	if err != nil {
		t.Fatalf("seed assistant: %v", err)
	}
	if err := q.LinkAssistant(ctx, db.LinkAssistantParams{
		CoachID: coach.ID, AssistantID: asst.ID, CreatedAt: db.Timestamptz(clk.Now()),
	}); err != nil {
		t.Fatalf("assign assistant: %v", err)
	}

	link1, err := q.CreateCoachClientLink(ctx, db.CreateCoachClientLinkParams{
		CoachID: coach.ID, ClientID: client1.ID, Source: db.LinkSourceInvited, StartedAt: db.Timestamptz(clk.Now()),
	})
	if err != nil {
		t.Fatalf("seed link1: %v", err)
	}
	link2, err := q.CreateCoachClientLink(ctx, db.CreateCoachClientLinkParams{
		CoachID: coach.ID, ClientID: client2.ID, Source: db.LinkSourceInvited, StartedAt: db.Timestamptz(clk.Now()),
	})
	if err != nil {
		t.Fatalf("seed link2: %v", err)
	}

	exs, err := q.ListExercises(ctx, db.ListExercisesParams{Limit: 2})
	if err != nil || len(exs) < 2 {
		t.Fatalf("list seeded exercises: %v (%d)", err, len(exs))
	}
	return q, clk, planSvc, logSvc, draftsSvc, coach, client1, asst, link1, link2, exs[0], exs[1]
}

func TestPlansService_CRUDValidationCopyAndErrors(t *testing.T) {
	t.Parallel()

	_, clk, planSvc, logSvc, draftsSvc, coach, client, asst, link1, link2, ex1, ex2 := seedPlanEnv(t)
	ctx := context.Background()
	link1ID := db.UUIDString(link1.ID)
	link2ID := db.UUIDString(link2.ID)
	ex1ID := db.UUIDString(ex1.ID)
	ex2ID := db.UUIDString(ex2.ID)

	// Non-client calling GetMySessions is forbidden.
	if _, err := planSvc.GetMySessions(ctx, coach); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("coach GetMySessions = %v, want ErrForbidden", err)
	}

	// Bad link UUIDs return ErrNotFound.
	if _, err := planSvc.ListLinkSessions(ctx, coach, "not-a-uuid", ""); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("ListLinkSessions bad uuid = %v, want ErrNotFound", err)
	}
	if _, err := planSvc.ListLinkSessions(ctx, coach, link1ID, "bogus"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("ListLinkSessions bad status = %v, want ErrValidation", err)
	}
	if _, _, err := planSvc.CreateSession(ctx, coach, "not-a-uuid", plans.CreateSessionInput{Title: "A"}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("CreateSession bad link = %v, want ErrNotFound", err)
	}

	// Exercise validation errors.
	negWeight := -1.0
	hugeWeight := 10000.0
	negRest := int32(-5)
	badCases := []plans.CreateSessionInput{
		{Title: ""},
		{Title: "Bad pos", Position: ptrInt32(0)},
		{Title: "Bad ex UUID", Exercises: []plans.ExerciseInput{{ExerciseID: "bad", TargetSets: 3, TargetReps: "8"}}},
		{Title: "Bad sets", Exercises: []plans.ExerciseInput{{ExerciseID: ex1ID, TargetSets: 0, TargetReps: "8"}}},
		{Title: "Bad reps", Exercises: []plans.ExerciseInput{{ExerciseID: ex1ID, TargetSets: 3, TargetReps: ""}}},
		{Title: "Neg weight", Exercises: []plans.ExerciseInput{{ExerciseID: ex1ID, TargetSets: 3, TargetReps: "8", TargetWeightKg: &negWeight}}},
		{Title: "Huge weight", Exercises: []plans.ExerciseInput{{ExerciseID: ex1ID, TargetSets: 3, TargetReps: "8", TargetWeightKg: &hugeWeight}}},
		{Title: "Neg rest", Exercises: []plans.ExerciseInput{{ExerciseID: ex1ID, TargetSets: 3, TargetReps: "8", RestSeconds: &negRest}}},
		{Title: "Unknown ex", Exercises: []plans.ExerciseInput{{ExerciseID: uuid.NewString(), TargetSets: 3, TargetReps: "8"}}},
	}
	for _, tc := range badCases {
		if _, _, err := planSvc.CreateSession(ctx, coach, link1ID, tc); !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("CreateSession(%q) = %v, want ErrValidation", tc.Title, err)
		}
	}

	// Assistant draft mode creates a pending draft (R-D1).
	if _, dr, err := planSvc.CreateSession(ctx, asst, link1ID, plans.CreateSessionInput{Title: "Draft", DraftRationale: "suggested"}); err != nil || dr == nil || dr.Kind != "session_create" || dr.Rationale != "suggested" {
		t.Fatalf("assistant CreateSession = (%+v, %v), want pending draft", dr, err)
	}

	// Create 5 sessions so #5 is hidden.
	var ids []string
	w := 60.0
	rest := int32(90)
	for i := 1; i <= 5; i++ {
		sv, dr, err := planSvc.CreateSession(ctx, coach, link1ID, plans.CreateSessionInput{
			Title: "Session " + string(rune('A'+i-1)),
			Exercises: []plans.ExerciseInput{{
				ExerciseID: ex1ID, TargetSets: 3, TargetReps: "8", TargetWeightKg: &w, RestSeconds: &rest, Notes: "form",
			}},
		})
		if err != nil || dr != nil {
			t.Fatalf("create session %d: (%+v, %v)", i, dr, err)
		}
		ids = append(ids, sv.ID)
	}

	// Client cannot read hidden session #5 (returns ErrNotFound per R-Q5).
	if _, err := planSvc.GetSession(ctx, client, ids[4]); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("client GetSession hidden = %v, want ErrNotFound", err)
	}
	if _, err := planSvc.GetSession(ctx, coach, "bad-uuid"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("GetSession bad uuid = %v, want ErrNotFound", err)
	}
	if _, err := planSvc.GetSession(ctx, coach, uuid.NewString()); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("GetSession missing = %v, want ErrNotFound", err)
	}
	if sv, err := planSvc.GetSession(ctx, client, ids[0]); err != nil || sv.ID != ids[0] {
		t.Fatalf("client GetSession visible = (%+v, %v)", sv, err)
	}

	// UpdateSession: title, notes, replace exercises, move position.
	newTitle := "Session A Edited"
	newNotes := "Updated notes"
	newPos := int32(3)
	w2 := 75.5
	updated, dr, err := planSvc.UpdateSession(ctx, coach, ids[0], plans.UpdateSessionInput{
		Title:        &newTitle,
		Notes:        &newNotes,
		Position:     &newPos,
		HasExercises: true,
		Exercises: []plans.ExerciseInput{{
			ExerciseID: ex2ID, TargetSets: 4, TargetReps: "6", TargetWeightKg: &w2,
		}},
	})
	if err != nil || dr != nil {
		t.Fatalf("UpdateSession: (%+v, %v)", dr, err)
	}
	if updated.Title != newTitle || updated.Notes != newNotes || updated.Position != 3 || len(updated.Exercises) != 1 || updated.Exercises[0].Exercise.ID != ex2ID {
		t.Fatalf("unexpected updated session: %+v", updated)
	}

	// UpdateSession validation & error cases.
	empty := "  "
	if _, _, err := planSvc.UpdateSession(ctx, coach, "bad-uuid", plans.UpdateSessionInput{Title: &newTitle}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("UpdateSession bad uuid = %v", err)
	}
	if _, _, err := planSvc.UpdateSession(ctx, coach, ids[0], plans.UpdateSessionInput{Title: &empty}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("UpdateSession empty title = %v", err)
	}
	if _, _, err := planSvc.UpdateSession(ctx, coach, ids[0], plans.UpdateSessionInput{Position: ptrInt32(0)}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("UpdateSession bad pos = %v", err)
	}
	if _, _, err := planSvc.UpdateSession(ctx, coach, ids[0], plans.UpdateSessionInput{
		HasExercises: true, Exercises: []plans.ExerciseInput{{ExerciseID: uuid.NewString(), TargetSets: 3, TargetReps: "8"}},
	}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("UpdateSession unknown ex = %v", err)
	}
	if _, udr, err := planSvc.UpdateSession(ctx, asst, ids[0], plans.UpdateSessionInput{Title: &newTitle, DraftRationale: "deload"}); err != nil || udr == nil || udr.Kind != "session_update" {
		t.Fatalf("assistant UpdateSession = (%+v, %v), want pending draft", udr, err)
	}

	// CopySession to second link + error cases.
	copied, err := planSvc.CopySession(ctx, coach, ids[0], link2ID)
	if err != nil {
		t.Fatalf("CopySession: %v", err)
	}
	if copied.LinkID != link2ID || copied.Title != newTitle || len(copied.Exercises) != 1 {
		t.Fatalf("unexpected copied session: %+v", copied)
	}
	if _, err := planSvc.CopySession(ctx, client, ids[0], link1ID); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("client CopySession = %v, want ErrForbidden", err)
	}
	if _, err := planSvc.CopySession(ctx, coach, "bad", link2ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("CopySession bad src = %v", err)
	}
	if _, err := planSvc.CopySession(ctx, coach, ids[0], "bad"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("CopySession bad target = %v", err)
	}

	// ReorderSessions error cases.
	if _, err := planSvc.ReorderSessions(ctx, coach, "bad", ids); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("ReorderSessions bad link = %v", err)
	}
	if _, err := planSvc.ReorderSessions(ctx, coach, link1ID, []string{ids[0]}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("ReorderSessions wrong ids = %v", err)
	}

	// Complete session ids[0], then verify edit and delete return 409 (R-Q6).
	reps := int32(6)
	if _, _, err := logSvc.LogSession(ctx, client, ids[0], logging.LogSessionInput{
		ID:          uuid.NewString(),
		CompletedAt: clk.Now(),
		Sets: []logging.SetLogInput{{
			ID: uuid.NewString(), ExerciseID: ex2ID, SetNumber: 1, Reps: &reps, WeightKg: &w2,
		}},
	}); err != nil {
		t.Fatalf("LogSession: %v", err)
	}
	if _, _, err := planSvc.UpdateSession(ctx, coach, ids[0], plans.UpdateSessionInput{Title: &newTitle}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("UpdateSession completed = %v, want ErrConflict", err)
	}
	if err := planSvc.DeleteSession(ctx, coach, ids[0]); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("DeleteSession completed = %v, want ErrConflict", err)
	}
	if err := planSvc.DeleteSession(ctx, coach, "bad"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("DeleteSession bad uuid = %v, want ErrNotFound", err)
	}

	// Happy-path GetMySessions, ReorderSessions, DeleteSession (queued), and session draft approvals.
	mySess, err := planSvc.GetMySessions(ctx, client)
	if err != nil || len(mySess.Sessions) == 0 {
		t.Fatalf("GetMySessions = %+v err=%v", mySess, err)
	}
	listBefore, err := planSvc.ListLinkSessions(ctx, coach, link1ID, "")
	if err != nil || len(listBefore.Items) < 2 {
		t.Fatalf("ListLinkSessions = %d err=%v", len(listBefore.Items), err)
	}
	queuedIDs := make([]string, 0, len(listBefore.Items))
	for _, s := range listBefore.Items {
		if s.Status == "queued" {
			queuedIDs = append(queuedIDs, s.ID)
		}
	}
	// Reverse queued IDs to test ReorderSessions happy path.
	for i, j := 0, len(queuedIDs)-1; i < j; i, j = i+1, j-1 {
		queuedIDs[i], queuedIDs[j] = queuedIDs[j], queuedIDs[i]
	}
	if reordered, err := planSvc.ReorderSessions(ctx, coach, link1ID, queuedIDs); err != nil || len(reordered.Items) == 0 {
		t.Fatalf("ReorderSessions = %d err=%v", len(reordered.Items), err)
	}
	// Delete a queued session.
	if err := planSvc.DeleteSession(ctx, coach, queuedIDs[len(queuedIDs)-1]); err != nil {
		t.Fatalf("DeleteSession queued: %v", err)
	}

	// Approve session_create and session_update assistant drafts via drafts.Service.
	_, createDraft, err := planSvc.CreateSession(ctx, asst, link1ID, plans.CreateSessionInput{
		Title: "Drafted Session",
		Exercises: []plans.ExerciseInput{{
			ExerciseID: ex2ID, TargetSets: 3, TargetReps: "10",
		}},
		DraftRationale: "progression",
	})
	if err != nil || createDraft == nil {
		t.Fatalf("assistant CreateSession draft = %+v err=%v", createDraft, err)
	}
	if _, err := draftsSvc.Approve(ctx, coach, createDraft.ID, nil); err != nil {
		t.Fatalf("Approve session_create draft: %v", err)
	}
	editedTitle := "Edited Update Draft"
	_, updateDraft, err := planSvc.UpdateSession(ctx, asst, queuedIDs[0], plans.UpdateSessionInput{
		Title:          &editedTitle,
		DraftRationale: "tweak",
	})
	if err != nil || updateDraft == nil {
		t.Fatalf("assistant UpdateSession draft = %+v err=%v", updateDraft, err)
	}
	if _, err := draftsSvc.Approve(ctx, coach, updateDraft.ID, nil); err != nil {
		t.Fatalf("Approve session_update draft: %v", err)
	}
}

func ptrInt32(v int32) *int32 { return &v }
