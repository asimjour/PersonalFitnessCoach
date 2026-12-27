package images_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/clock"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/db"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/images"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/storage"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/testkit"
)

func TestImagesService_DirectDomainRules(t *testing.T) {
	pool := testkit.NewDB(t)
	clk := clock.NewFake(time.Date(2026, 6, 1, 14, 23, 0, 0, time.UTC))
	store, err := storage.NewLocal(t.TempDir(), "http://localhost:8080", clk)
	if err != nil {
		t.Fatalf("new local store: %v", err)
	}
	svc := images.NewService(pool, clk, store)

	// HourlyWindow rounds up to next full hour + 1 hour (R-IM3).
	start, exp := images.HourlyWindow(clk.Now())
	if start.Hour() != 14 || start.Minute() != 0 || exp.Hour() != 16 || exp.Minute() != 0 {
		t.Fatalf("unexpected hourly window: start=%v exp=%v", start, exp)
	}

	ctx := context.Background()
	actor, err := db.New(pool).UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role:        db.ActorRoleCoach,
		DisplayName: "Coach Img",
		Email:       "img@example.com",
		PhotoUrl:    "https://example.com/google.jpg",
		FirebaseUid: pgtype.Text{String: "uid-img-1", Valid: true},
		CreatedAt:   db.Timestamptz(clk.Now()),
	})
	if err != nil {
		t.Fatalf("create actor: %v", err)
	}

	// R-IM1 validation errors.
	if _, _, err := svc.CreateUpload(ctx, actor, images.CreateUploadInput{
		ID:          "not-a-uuid",
		Purpose:     "actor_photo",
		ContentType: "image/jpeg",
		SizeBytes:   100,
	}); err == nil {
		t.Fatalf("expected error on invalid uuid")
	}
	if _, _, err := svc.CreateUpload(ctx, actor, images.CreateUploadInput{
		ID:          uuid.NewString(),
		Purpose:     "invalid",
		ContentType: "image/jpeg",
		SizeBytes:   100,
	}); err == nil {
		t.Fatalf("expected error on invalid purpose")
	}
	if _, _, err := svc.CreateUpload(ctx, actor, images.CreateUploadInput{
		ID:          uuid.NewString(),
		Purpose:     "actor_photo",
		ContentType: "image/svg+xml",
		SizeBytes:   100,
	}); err == nil {
		t.Fatalf("expected error on svg content type")
	}
	if _, _, err := svc.CreateUpload(ctx, actor, images.CreateUploadInput{
		ID:          uuid.NewString(),
		Purpose:     "actor_photo",
		ContentType: "image/jpeg",
		SizeBytes:   images.MaxImageBytes + 1,
	}); err == nil {
		t.Fatalf("expected error on >10MB image")
	}

	// R-IM1 idempotency + R-IM2 PNG -> JPEG conversion & resize.
	img := image.NewRGBA(image.Rect(0, 0, 1200, 600))
	img.Set(10, 10, color.RGBA{R: 255, G: 0, B: 0, A: 255})
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	imgID := uuid.NewString()
	res1, created1, err := svc.CreateUpload(ctx, actor, images.CreateUploadInput{
		ID:          imgID,
		Purpose:     "actor_photo",
		ContentType: "image/png",
		SizeBytes:   int64(pngBuf.Len()),
	})
	if err != nil || !created1 {
		t.Fatalf("create upload: err=%v created=%v", err, created1)
	}
	// Repeat with same payload -> idempotent (created=false).
	_, created2, err := svc.CreateUpload(ctx, actor, images.CreateUploadInput{
		ID:          imgID,
		Purpose:     "actor_photo",
		ContentType: "image/png",
		SizeBytes:   int64(pngBuf.Len()),
	})
	if err != nil || created2 {
		t.Fatalf("idempotent repeat: err=%v created=%v", err, created2)
	}
	// Repeat with different size -> 409 conflict.
	if _, _, err := svc.CreateUpload(ctx, actor, images.CreateUploadInput{
		ID:          imgID,
		Purpose:     "actor_photo",
		ContentType: "image/png",
		SizeBytes:   int64(pngBuf.Len()) + 10,
	}); err == nil {
		t.Fatalf("expected conflict on idempotency mismatch")
	}

	// Write incoming bytes directly to store and complete.
	if err := store.Write(ctx, "images/incoming/"+imgID, "image/png", pngBuf.Bytes()); err != nil {
		t.Fatalf("write incoming: %v", err)
	}
	ready, err := svc.CompleteUpload(ctx, actor, imgID)
	if err != nil {
		t.Fatalf("complete upload: %v", err)
	}
	if ready.Status != "ready" || ready.Width != 1024 || ready.Height != 512 || ready.URL == "" {
		t.Fatalf("unexpected ready view: %+v", ready)
	}
	// Completing again is idempotent.
	ready2, err := svc.CompleteUpload(ctx, actor, imgID)
	if err != nil || ready2.URL != ready.URL {
		t.Fatalf("repeat complete: err=%v url=%s vs %s", err, ready2.URL, ready.URL)
	}

	// ResolveActorPhotoURL falls back when photo_custom=false, returns signed URL when true.
	parsedID, _ := db.ParseUUID(res1.Image.ID)
	if got := images.ResolveActorPhotoURL(ctx, store, clk, parsedID, false, "https://google.test/p.jpg"); got != "https://google.test/p.jpg" {
		t.Fatalf("expected fallback URL when photo_custom=false, got %q", got)
	}
	if got := images.ResolveActorPhotoURL(ctx, store, clk, parsedID, true, "https://google.test/p.jpg"); got != ready.URL {
		t.Fatalf("expected signed URL when photo_custom=true, got %q vs %q", got, ready.URL)
	}

	// CompleteUpload failure branches: missing incoming object, size mismatch, fake image, non-owner forbidden, and exercise_image 800px resize.
	otherActor, err := db.New(pool).UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role: db.ActorRoleClient, DisplayName: "Other", Email: "other-img@example.com",
		FirebaseUid: pgtype.Text{String: "uid-img-other", Valid: true}, CreatedAt: db.Timestamptz(clk.Now()),
	})
	if err != nil {
		t.Fatalf("create other actor: %v", err)
	}
	if _, err := svc.CompleteUpload(ctx, otherActor, imgID); err == nil {
		t.Fatalf("expected forbidden for non-owner CompleteUpload")
	}
	if _, err := svc.CompleteUpload(ctx, actor, "bad-uuid"); err == nil {
		t.Fatalf("expected error on bad uuid CompleteUpload")
	}
	missingID := uuid.NewString()
	if _, _, err := svc.CreateUpload(ctx, actor, images.CreateUploadInput{
		ID: missingID, Purpose: "exercise_image", ContentType: "image/png", SizeBytes: int64(pngBuf.Len()),
	}); err != nil {
		t.Fatalf("create exercise upload: %v", err)
	}
	if _, err := svc.CompleteUpload(ctx, actor, missingID); err == nil {
		t.Fatalf("expected error when incoming object is missing")
	}
	if err := store.Write(ctx, "images/incoming/"+missingID, "image/png", []byte("short")); err != nil {
		t.Fatalf("write short: %v", err)
	}
	if _, err := svc.CompleteUpload(ctx, actor, missingID); err == nil {
		t.Fatalf("expected error on size mismatch")
	}
	// Fake bytes of matching size -> decode failure.
	fakeID := uuid.NewString()
	fakeBytes := []byte("not a real png image payload!!")
	if _, _, err := svc.CreateUpload(ctx, actor, images.CreateUploadInput{
		ID: fakeID, Purpose: "exercise_image", ContentType: "image/png", SizeBytes: int64(len(fakeBytes)),
	}); err != nil {
		t.Fatalf("create fake upload: %v", err)
	}
	if err := store.Write(ctx, "images/incoming/"+fakeID, "image/png", fakeBytes); err != nil {
		t.Fatalf("write fake: %v", err)
	}
	if _, err := svc.CompleteUpload(ctx, actor, fakeID); err == nil {
		t.Fatalf("expected error on corrupt image bytes")
	}
	// Valid exercise_image resizes longest side to 800px (1200x600 -> 800x400).
	if err := store.Write(ctx, "images/incoming/"+missingID, "image/png", pngBuf.Bytes()); err != nil {
		t.Fatalf("write exercise png: %v", err)
	}
	exReady, err := svc.CompleteUpload(ctx, actor, missingID)
	if err != nil || exReady.Width != 800 || exReady.Height != 400 {
		t.Fatalf("exercise_image resize: got %+v err=%v", exReady, err)
	}
}
