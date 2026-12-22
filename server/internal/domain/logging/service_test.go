package logging_test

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
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/logging"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/plans"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/testkit"
)

func TestLoggingService_ValidationPaginationAndIdempotencyConflicts(t *testing.T) {
	t.Parallel()

	pool := testkit.NewDB(t)
	clk := clock.NewFake(time.Date(2026, 4, 10, 9, 0, 0, 0, time.UTC))
	planSvc := plans.NewService(pool, clk, nil)
	logSvc := logging.NewService(pool, clk, nil)
	q := db.New(pool)
	ctx := context.Background()

	coach, err := q.UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role: db.ActorRoleCoach, DisplayName: "Coach", Email: "c@l.test", FirebaseUid: pgtype.Text{String: "l-coach", Valid: true}, CreatedAt: db.Timestamptz(clk.Now()),
	})
	if err != nil {
		t.Fatalf("seed coach: %v", err)
	}
	client, err := q.UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role: db.ActorRoleClient, DisplayName: "Client", Email: "cl@l.test", FirebaseUid: pgtype.Text{String: "l-client", Valid: true}, CreatedAt: db.Timestamptz(clk.Now()),
	})
	if err != nil {
		t.Fatalf("seed client: %v", err)
	}
	link, err := q.CreateCoachClientLink(ctx, db.CreateCoachClientLinkParams{
		CoachID: coach.ID, ClientID: client.ID, Source: db.LinkSourceInvited, StartedAt: db.Timestamptz(clk.Now()),
	})
	if err != nil {
		t.Fatalf("seed link: %v", err)
	}
	exs, err := q.ListExercises(ctx, db.ListExercisesParams{Limit: 2})
	if err != nil || len(exs) < 2 {
		t.Fatalf("list exercises: %v", err)
	}
	linkID := db.UUIDString(link.ID)
	ex1ID := db.UUIDString(exs[0].ID)
	ex2ID := db.UUIDString(exs[1].ID)

	var sessions []plans.SessionView
	for i := 1; i <= 3; i++ {
		sv, _, err := planSvc.CreateSession(ctx, coach, linkID, plans.CreateSessionInput{
			Title: "Workout " + string(rune('0'+i)),
			Exercises: []plans.ExerciseInput{{
				ExerciseID: ex1ID, TargetSets: 3, TargetReps: "8",
			}},
		})
		if err != nil {
			t.Fatalf("create session %d: %v", i, err)
		}
		sessions = append(sessions, sv)
	}

	// Set log validation errors.
	dupID := uuid.NewString()
	negInt := int32(-1)
	negW := -5.0
	badRPE := 11.0
	badLogInputs := []logging.LogSessionInput{
		{ID: "bad-uuid", CompletedAt: clk.Now()},
		{ID: uuid.NewString()}, // missing completed_at
		{ID: uuid.NewString(), CompletedAt: clk.Now(), Sets: []logging.SetLogInput{{ID: "bad", ExerciseID: ex1ID, SetNumber: 1}}},
		{ID: uuid.NewString(), CompletedAt: clk.Now(), Sets: []logging.SetLogInput{
			{ID: dupID, ExerciseID: ex1ID, SetNumber: 1},
			{ID: dupID, ExerciseID: ex1ID, SetNumber: 2},
		}},
		{ID: uuid.NewString(), CompletedAt: clk.Now(), Sets: []logging.SetLogInput{{ID: uuid.NewString(), ExerciseID: "bad", SetNumber: 1}}},
		{ID: uuid.NewString(), CompletedAt: clk.Now(), Sets: []logging.SetLogInput{{ID: uuid.NewString(), ExerciseID: ex1ID, SetNumber: 0}}},
		{ID: uuid.NewString(), CompletedAt: clk.Now(), Sets: []logging.SetLogInput{{ID: uuid.NewString(), ExerciseID: ex1ID, SetNumber: 1, Reps: &negInt}}},
		{ID: uuid.NewString(), CompletedAt: clk.Now(), Sets: []logging.SetLogInput{{ID: uuid.NewString(), ExerciseID: ex1ID, SetNumber: 1, WeightKg: &negW}}},
		{ID: uuid.NewString(), CompletedAt: clk.Now(), Sets: []logging.SetLogInput{{ID: uuid.NewString(), ExerciseID: ex1ID, SetNumber: 1, DurationSeconds: &negInt}}},
		{ID: uuid.NewString(), CompletedAt: clk.Now(), Sets: []logging.SetLogInput{{ID: uuid.NewString(), ExerciseID: ex1ID, SetNumber: 1, RPE: &badRPE}}},
	}
	for i, in := range badLogInputs {
		if _, _, err := logSvc.LogSession(ctx, client, sessions[0].ID, in); !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("LogSession bad case %d = %v, want ErrValidation", i, err)
		}
	}
	if _, _, err := logSvc.LogSession(ctx, client, "bad-uuid", logging.LogSessionInput{ID: uuid.NewString(), CompletedAt: clk.Now()}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("LogSession bad session uuid = %v, want ErrNotFound", err)
	}

	// Log session 1 and verify idempotent replay + conflict on different payload fields.
	log1ID := uuid.NewString()
	set1ID := uuid.NewString()
	startedAt := clk.Now().Add(-30 * time.Minute)
	completedAt := clk.Now()
	reps := int32(8)
	weight := 80.0
	rpe := 8.0
	baseIn := logging.LogSessionInput{
		ID:          log1ID,
		StartedAt:   &startedAt,
		CompletedAt: completedAt,
		Notes:       "solid",
		Sets: []logging.SetLogInput{{
			ID: set1ID, ExerciseID: ex1ID, SetNumber: 1, Reps: &reps, WeightKg: &weight, RPE: &rpe,
		}},
	}
	if _, created, err := logSvc.LogSession(ctx, client, sessions[0].ID, baseIn); err != nil || !created {
		t.Fatalf("LogSession 1 = (%v, %v)", created, err)
	}
	if _, created, err := logSvc.LogSession(ctx, client, sessions[0].ID, baseIn); err != nil || created {
		t.Fatalf("LogSession 1 idempotent replay = (%v, %v)", created, err)
	}

	// Conflicting payloads with same log ID return ErrConflict.
	otherW := 85.0
	otherRPE := 9.0
	otherStart := startedAt.Add(time.Minute)
	conflicts := []logging.LogSessionInput{
		{ID: log1ID, StartedAt: &startedAt, CompletedAt: completedAt, Notes: "different", Sets: baseIn.Sets},
		{ID: log1ID, StartedAt: &startedAt, CompletedAt: completedAt.Add(-time.Second), Notes: "solid", Sets: baseIn.Sets},
		{ID: log1ID, StartedAt: nil, CompletedAt: completedAt, Notes: "solid", Sets: baseIn.Sets},
		{ID: log1ID, StartedAt: &otherStart, CompletedAt: completedAt, Notes: "solid", Sets: baseIn.Sets},
		{ID: log1ID, StartedAt: &startedAt, CompletedAt: completedAt, Notes: "solid", Sets: nil},
		{ID: log1ID, StartedAt: &startedAt, CompletedAt: completedAt, Notes: "solid", Sets: []logging.SetLogInput{{ID: uuid.NewString(), ExerciseID: ex1ID, SetNumber: 1, Reps: &reps, WeightKg: &weight, RPE: &rpe}}},
		{ID: log1ID, StartedAt: &startedAt, CompletedAt: completedAt, Notes: "solid", Sets: []logging.SetLogInput{{ID: set1ID, ExerciseID: ex2ID, SetNumber: 1, Reps: &reps, WeightKg: &weight, RPE: &rpe}}},
		{ID: log1ID, StartedAt: &startedAt, CompletedAt: completedAt, Notes: "solid", Sets: []logging.SetLogInput{{ID: set1ID, ExerciseID: ex1ID, SetNumber: 1, Reps: &reps, WeightKg: &otherW, RPE: &rpe}}},
		{ID: log1ID, StartedAt: &startedAt, CompletedAt: completedAt, Notes: "solid", Sets: []logging.SetLogInput{{ID: set1ID, ExerciseID: ex1ID, SetNumber: 1, Reps: &reps, WeightKg: &weight, RPE: &otherRPE}}},
	}
	for i, c := range conflicts {
		if _, _, err := logSvc.LogSession(ctx, client, sessions[0].ID, c); !errors.Is(err, domain.ErrConflict) {
			t.Fatalf("LogSession conflict case %d = %v, want ErrConflict", i, err)
		}
	}

	// Check-in validation & idempotency.
	badCheckIns := []logging.CheckInInput{
		{ID: "bad", Effort: 3, Feeling: 3},
		{ID: uuid.NewString(), Effort: 0, Feeling: 3},
		{ID: uuid.NewString(), Effort: 11, Feeling: 3},
		{ID: uuid.NewString(), Effort: 3, Feeling: 6},
		{ID: uuid.NewString(), Effort: 3, Feeling: 3, Pain: false, PainAreas: []string{"lower_back"}},
		{ID: uuid.NewString(), Effort: 3, Feeling: 3, Pain: true, PainAreas: nil},
		{ID: uuid.NewString(), Effort: 3, Feeling: 3, Pain: true, PainAreas: []string{"invalid_area"}},
	}
	for i, ci := range badCheckIns {
		if _, _, err := logSvc.SubmitCheckIn(ctx, client, log1ID, ci); !errors.Is(err, domain.ErrValidation) {
			t.Fatalf("SubmitCheckIn bad case %d = %v, want ErrValidation", i, err)
		}
	}
	if _, _, err := logSvc.SubmitCheckIn(ctx, client, "bad", logging.CheckInInput{ID: uuid.NewString(), Effort: 5, Feeling: 3}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("SubmitCheckIn bad log uuid = %v, want ErrNotFound", err)
	}
	ciID := uuid.NewString()
	ciIn := logging.CheckInInput{ID: ciID, Effort: 4, Feeling: 4, Pain: true, PainAreas: []string{"knee_left"}, Note: "tight"}
	if _, created, err := logSvc.SubmitCheckIn(ctx, client, log1ID, ciIn); err != nil || !created {
		t.Fatalf("SubmitCheckIn = (%v, %v)", created, err)
	}
	if _, created, err := logSvc.SubmitCheckIn(ctx, client, log1ID, ciIn); err != nil || created {
		t.Fatalf("SubmitCheckIn replay = (%v, %v)", created, err)
	}
	ciConflict := ciIn
	ciConflict.Effort = 5
	if _, _, err := logSvc.SubmitCheckIn(ctx, client, log1ID, ciConflict); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("SubmitCheckIn conflict = %v, want ErrConflict", err)
	}

	// SkipSession edge cases.
	if _, err := logSvc.SkipSession(ctx, client, "bad", "travel"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("SkipSession bad uuid = %v", err)
	}
	if _, err := logSvc.SkipSession(ctx, client, sessions[0].ID, "already done"); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("SkipSession completed = %v, want ErrConflict", err)
	}
	if _, err := logSvc.SkipSession(ctx, client, sessions[1].ID, "travel"); err != nil {
		t.Fatalf("SkipSession 2: %v", err)
	}

	// Log session 3 on a later day to test ListHistory filters + cursor pagination.
	clk.Advance(48 * time.Hour)
	if _, _, err := logSvc.LogSession(ctx, client, sessions[2].ID, logging.LogSessionInput{
		ID:          uuid.NewString(),
		CompletedAt: clk.Now(),
		Sets: []logging.SetLogInput{{
			ID: uuid.NewString(), ExerciseID: ex2ID, SetNumber: 1, Reps: &reps, WeightKg: &weight,
		}},
	}); err != nil {
		t.Fatalf("LogSession 3: %v", err)
	}

	// Paginate history with limit=1.
	p1, err := logSvc.ListHistory(ctx, coach, linkID, "", 1)
	if err != nil || len(p1.Items) != 1 || p1.NextCursor == nil {
		t.Fatalf("ListHistory p1 = (%+v, %v)", p1, err)
	}
	p2, err := logSvc.ListHistory(ctx, coach, linkID, *p1.NextCursor, 1)
	if err != nil || len(p2.Items) != 1 || p2.Items[0].Log.ID == p1.Items[0].Log.ID {
		t.Fatalf("ListHistory p2 = (%+v, %v)", p2, err)
	}
	if _, err := logSvc.ListHistory(ctx, coach, linkID, "bad-cursor", 10); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("ListHistory bad cursor = %v", err)
	}
	if _, err := logSvc.ListHistory(ctx, coach, "bad", "", 10); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("ListHistory bad link = %v", err)
	}

	// Progress bad UUID & valid exercise checks.
	if _, err := logSvc.GetProgress(ctx, coach, "bad", ex1ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("GetProgress bad link = %v", err)
	}
	if _, err := logSvc.GetProgress(ctx, coach, linkID, "bad-ex"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("GetProgress bad exercise_id = %v", err)
	}
	if pv, err := logSvc.GetProgress(ctx, coach, linkID, ex1ID); err != nil || len(pv.Days) != 1 {
		t.Fatalf("GetProgress ex1 = (%+v, %v)", pv, err)
	}
}
