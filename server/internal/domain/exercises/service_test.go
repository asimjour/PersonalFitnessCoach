package exercises_test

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
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/exercises"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/storage"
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

	// W10 PatchImage rules (R-EX2, R-EX3).
	store, err := storage.NewLocal(t.TempDir(), "http://localhost:8080", clk)
	if err != nil {
		t.Fatalf("local store: %v", err)
	}
	svc.SetStore(store)

	admin, err := q.UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role: db.ActorRoleAdmin, DisplayName: "Admin", Email: "adm@e.test", FirebaseUid: pgtype.Text{String: "u-adm", Valid: true}, CreatedAt: db.Timestamptz(clk.Now()),
	})
	if err != nil {
		t.Fatalf("seed admin: %v", err)
	}
	otherCoach, err := q.UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role: db.ActorRoleCoach, DisplayName: "Other", Email: "o@e.test", FirebaseUid: pgtype.Text{String: "u-o", Valid: true}, CreatedAt: db.Timestamptz(clk.Now()),
	})
	if err != nil {
		t.Fatalf("seed other coach: %v", err)
	}

	// Seed a ready exercise_image owned by coach and an actor_photo owned by coach.
	exImgID, _ := db.ParseUUID(uuid.NewString())
	if _, err := q.CreateImage(ctx, db.CreateImageParams{
		ID: exImgID, OwnerID: coach.ID, Purpose: db.ImagePurposeExerciseImage,
		ContentType: "image/jpeg", SizeBytes: 120, IncomingPath: "images/incoming/" + db.UUIDString(exImgID), CreatedAt: db.Timestamptz(clk.Now()),
	}); err != nil {
		t.Fatalf("create ex image: %v", err)
	}
	if _, err := q.MarkImageReady(ctx, db.MarkImageReadyParams{
		ID: exImgID, StoragePath: "images/" + db.UUIDString(exImgID) + ".jpg", Width: 400, Height: 300, SizeBytes: 120, UpdatedAt: db.Timestamptz(clk.Now()),
	}); err != nil {
		t.Fatalf("mark ex image ready: %v", err)
	}
	photoImgID, _ := db.ParseUUID(uuid.NewString())
	if _, err := q.CreateImage(ctx, db.CreateImageParams{
		ID: photoImgID, OwnerID: coach.ID, Purpose: db.ImagePurposeActorPhoto,
		ContentType: "image/jpeg", SizeBytes: 120, IncomingPath: "images/incoming/" + db.UUIDString(photoImgID), CreatedAt: db.Timestamptz(clk.Now()),
	}); err != nil {
		t.Fatalf("create actor photo: %v", err)
	}
	if _, err := q.MarkImageReady(ctx, db.MarkImageReadyParams{
		ID: photoImgID, StoragePath: "images/" + db.UUIDString(photoImgID) + ".jpg", Width: 200, Height: 200, SizeBytes: 120, UpdatedAt: db.Timestamptz(clk.Now()),
	}); err != nil {
		t.Fatalf("mark actor photo ready: %v", err)
	}

	if _, err := svc.PatchImage(ctx, coach, "bad-uuid", db.UUIDString(exImgID)); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("bad exercise uuid = %v, want ErrNotFound", err)
	}
	if _, err := svc.PatchImage(ctx, coach, created.ID, "bad-uuid"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("bad image uuid = %v, want ErrValidation", err)
	}
	if _, err := svc.PatchImage(ctx, coach, created.ID, db.UUIDString(photoImgID)); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("wrong image purpose = %v, want ErrValidation", err)
	}
	if _, err := svc.PatchImage(ctx, otherCoach, created.ID, db.UUIDString(exImgID)); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("other coach on custom exercise = %v, want ErrForbidden", err)
	}
	// Shared exercise cannot be modified by coach (R-EX2).
	sharedEx := p1.Items[0]
	if _, err := svc.PatchImage(ctx, coach, sharedEx.ID, db.UUIDString(exImgID)); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("coach on shared exercise = %v, want ErrForbidden", err)
	}
	// Owner coach succeeds on own exercise.
	updatedOwn, err := svc.PatchImage(ctx, coach, created.ID, db.UUIDString(exImgID))
	if err != nil || updatedOwn.ImageURL == "" {
		t.Fatalf("owner coach PatchImage = (%+v, %v)", updatedOwn, err)
	}
	// Admin can update shared exercise.
	updatedShared, err := svc.PatchImage(ctx, admin, sharedEx.ID, db.UUIDString(exImgID))
	if err != nil || updatedShared.ImageURL == "" || updatedShared.ImageAuthor != "" {
		t.Fatalf("admin PatchImage on shared = (%+v, %v)", updatedShared, err)
	}
}
