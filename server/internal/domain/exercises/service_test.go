package exercises_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/clock"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/db"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/exercises"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/testkit"
)

func TestExercisesService_ListPaginationAndCreate(t *testing.T) {
	t.Parallel()

	pool := testkit.NewDB(t)
	clk := clock.NewFake(time.Date(2026, 4, 1, 8, 0, 0, 0, time.UTC))
	svc := exercises.NewService(pool, clk)
	q := db.New(pool)
	ctx := context.Background()

	coach, err := q.UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role: db.ActorRoleCoach, DisplayName: "Sara", Email: "s@e.test", FirebaseUid: pgtype.Text{String: "u-s", Valid: true}, CreatedAt: db.Timestamptz(clk.Now()),
	})
	if err != nil {
		t.Fatalf("seed coach: %v", err)
	}
	client, err := q.UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role: db.ActorRoleClient, DisplayName: "Amir", Email: "a@e.test", FirebaseUid: pgtype.Text{String: "u-a", Valid: true}, CreatedAt: db.Timestamptz(clk.Now()),
	})
	if err != nil {
		t.Fatalf("seed client: %v", err)
	}

	// Cursor pagination across seeded library.
	p1, err := svc.List(ctx, client, "", "", 10)
	if err != nil || len(p1.Items) != 10 || p1.NextCursor == nil {
		t.Fatalf("List page 1: %+v err=%v", p1, err)
	}
	p2, err := svc.List(ctx, client, "", *p1.NextCursor, 10)
	if err != nil || len(p2.Items) != 10 || p2.Items[0].ID == p1.Items[0].ID {
		t.Fatalf("List page 2: %+v err=%v", p2, err)
	}
	if _, err := svc.List(ctx, client, "", "bad-cursor", 10); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for bad cursor, got %v", err)
	}

	// Create validation & forbidden & conflict.
	if _, err := svc.Create(ctx, client, exercises.CreateInput{Name: "Custom"}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for client Create, got %v", err)
	}
	if _, err := svc.Create(ctx, coach, exercises.CreateInput{Name: "   "}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for empty name, got %v", err)
	}
	created, err := svc.Create(ctx, coach, exercises.CreateInput{Name: "Pin Squat", MuscleGroup: "quads", Equipment: "barbell"})
	if err != nil || created.OwnerCoachID == nil {
		t.Fatalf("Create valid: %+v err=%v", created, err)
	}
	if _, err := svc.Create(ctx, coach, exercises.CreateInput{Name: "pin squat"}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("expected ErrConflict for duplicate name, got %v", err)
	}
}
