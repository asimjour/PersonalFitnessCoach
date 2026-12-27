package actors_test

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
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/actors"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/images"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/storage"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/testkit"
	"github.com/google/uuid"
)

func seedHuman(t *testing.T, q *db.Queries, clk *clock.Fake, role db.ActorRole, uid, email, name string) db.Actor {
	t.Helper()
	a, err := q.UpsertHumanActor(context.Background(), db.UpsertHumanActorParams{
		Role:        role,
		DisplayName: name,
		Email:       email,
		FirebaseUid: pgtype.Text{String: uid, Valid: true},
		CreatedAt:   db.Timestamptz(clk.Now()),
	})
	if err != nil {
		t.Fatalf("seed human %s: %v", uid, err)
	}
	if role == db.ActorRoleCoach {
		if _, err := q.UpsertCoachProfile(context.Background(), db.UpsertCoachProfileParams{
			ActorID: a.ID, Specialties: []string{}, AcceptingClients: true, MaxClients: 10, CreatedAt: db.Timestamptz(clk.Now()),
		}); err != nil {
			t.Fatalf("seed coach profile %s: %v", uid, err)
		}
	}
	return a
}

func TestActorsService_ValidationAndBranches(t *testing.T) {
	t.Parallel()

	pool := testkit.NewDB(t)
	clk := clock.NewFake(time.Date(2026, 4, 1, 8, 0, 0, 0, time.UTC))
	ctrl := clock.NewControllable(clk, pool, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	svc := actors.NewService(pool, clk, ctrl)
	svcNoClock := actors.NewService(pool, clk, nil)
	q := db.New(pool)
	ctx := context.Background()

	admin := seedHuman(t, q, clk, db.ActorRoleAdmin, "u-admin", "admin@d.test", "Admin")
	clk.Advance(time.Second)
	coach := seedHuman(t, q, clk, db.ActorRoleCoach, "u-coach", "coach@d.test", "Sara")
	clk.Advance(time.Second)
	client := seedHuman(t, q, clk, db.ActorRoleClient, "u-client", "client@d.test", "Amir")

	// Link client to coach so GetMe exercises active link hydration.
	if _, err := q.CreateCoachClientLink(ctx, db.CreateCoachClientLinkParams{
		CoachID: coach.ID, ClientID: client.ID, Source: db.LinkSourcePicked, StartedAt: db.Timestamptz(clk.Now()),
	}); err != nil {
		t.Fatalf("create link: %v", err)
	}

	me, err := svc.GetMe(ctx, client)
	if err != nil || me.Link == nil || me.Link.Coach.ID != db.UUIDString(coach.ID) {
		t.Fatalf("GetMe client with link: got %+v err=%v", me, err)
	}
	coachMe, err := svc.GetMe(ctx, coach)
	if err != nil || coachMe.CoachProfile == nil {
		t.Fatalf("GetMe coach profile: got %+v err=%v", coachMe, err)
	}

	// PatchMe validation branches.
	empty := "   "
	badUnit := "stone"
	badTZ := "Mars/Olympus"
	goodName := "Amir Updated"
	goodUnit := "lb"
	goodTZ := "America/New_York"

	if _, err := svc.PatchMe(ctx, client, actors.PatchMeInput{DisplayName: &empty}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for empty display_name, got %v", err)
	}
	if _, err := svc.PatchMe(ctx, client, actors.PatchMeInput{UnitPref: &badUnit}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for bad unit_pref, got %v", err)
	}
	if _, err := svc.PatchMe(ctx, client, actors.PatchMeInput{Timezone: &badTZ}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for bad timezone, got %v", err)
	}
	if _, err := svc.PatchMe(ctx, client, actors.PatchMeInput{Timezone: &empty}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for empty timezone, got %v", err)
	}
	patched, err := svc.PatchMe(ctx, client, actors.PatchMeInput{DisplayName: &goodName, UnitPref: &goodUnit, Timezone: &goodTZ})
	if err != nil || patched.Actor.DisplayName != goodName || patched.Actor.UnitPref != goodUnit || patched.Actor.Timezone != goodTZ {
		t.Fatalf("PatchMe valid: got %+v err=%v", patched, err)
	}

	// Device validation branches.
	if err := svc.UpsertDevice(ctx, client, "", "ios"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for empty fcm_token, got %v", err)
	}
	if err := svc.UpsertDevice(ctx, client, "tok-1", "symbian"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for bad platform, got %v", err)
	}
	if err := svc.UpsertDevice(ctx, client, "tok-1", "ios"); err != nil {
		t.Fatalf("UpsertDevice valid: %v", err)
	}
	if err := svc.DeleteDevice(ctx, client, ""); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for empty delete token, got %v", err)
	}
	if err := svc.DeleteDevice(ctx, client, "tok-1"); err != nil {
		t.Fatalf("DeleteDevice valid: %v", err)
	}

	// CreateAgent validation & R-R2/R-R4 branches.
	if _, err := svc.CreateAgent(ctx, client, actors.CreateAgentInput{DisplayName: "Bot", Role: "coach"}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for non-admin CreateAgent, got %v", err)
	}
	if _, err := svc.CreateAgent(ctx, admin, actors.CreateAgentInput{DisplayName: "", Role: "coach"}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for empty agent name, got %v", err)
	}
	if _, err := svc.CreateAgent(ctx, admin, actors.CreateAgentInput{DisplayName: "Bot", Role: "admin"}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for agent role=admin, got %v", err)
	}
	aiCoach, err := svc.CreateAgent(ctx, admin, actors.CreateAgentInput{DisplayName: "Max", Role: "coach", Bio: "AI"})
	if err != nil {
		t.Fatalf("CreateAgent coach: %v", err)
	}
	asst, err := svc.CreateAgent(ctx, admin, actors.CreateAgentInput{DisplayName: "Helper", Role: "none"})
	if err != nil {
		t.Fatalf("CreateAgent none: %v", err)
	}

	// IssueAPIKey & RevokeAPIKey validation/not-found branches.
	if _, err := svc.IssueAPIKey(ctx, admin, "bad-uuid", ""); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for bad uuid, got %v", err)
	}
	if _, err := svc.IssueAPIKey(ctx, admin, "00000000-0000-0000-0000-000000000099", ""); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	if _, err := svc.IssueAPIKey(ctx, admin, db.UUIDString(client.ID), ""); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation issuing key to human, got %v", err)
	}
	newKey, err := svc.IssueAPIKey(ctx, admin, aiCoach.Actor.ID, "secondary")
	if err != nil || newKey.Key == "" {
		t.Fatalf("IssueAPIKey valid: got %+v err=%v", newKey, err)
	}
	if err := svc.RevokeAPIKey(ctx, admin, "bad-uuid"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for bad key uuid, got %v", err)
	}
	if err := svc.RevokeAPIKey(ctx, admin, "00000000-0000-0000-0000-000000000099"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for unknown key, got %v", err)
	}
	if err := svc.RevokeAPIKey(ctx, admin, newKey.ID); err != nil {
		t.Fatalf("RevokeAPIKey valid: %v", err)
	}

	// SetActorRole validation branches.
	if _, err := svc.SetActorRole(ctx, admin, "bad-uuid", "coach"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation, got %v", err)
	}
	if _, err := svc.SetActorRole(ctx, admin, "00000000-0000-0000-0000-000000000099", "coach"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	if _, err := svc.SetActorRole(ctx, admin, db.UUIDString(client.ID), "none"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for human role=none, got %v", err)
	}
	if _, err := svc.SetActorRole(ctx, admin, aiCoach.Actor.ID, "admin"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for agent role=admin, got %v", err)
	}
	if _, err := svc.SetActorRole(ctx, admin, db.UUIDString(client.ID), "coach"); err != nil {
		t.Fatalf("promote human client to coach: %v", err)
	}

	// SetCoachSupervisor branches.
	if _, err := svc.SetCoachSupervisor(ctx, admin, "bad", db.UUIDString(coach.ID)); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation, got %v", err)
	}
	if _, err := svc.SetCoachSupervisor(ctx, admin, aiCoach.Actor.ID, "bad"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation, got %v", err)
	}
	if _, err := svc.SetCoachSupervisor(ctx, admin, db.UUIDString(coach.ID), db.UUIDString(admin.ID)); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation targeting human coach, got %v", err)
	}
	if _, err := svc.SetCoachSupervisor(ctx, admin, aiCoach.Actor.ID, "00000000-0000-0000-0000-000000000099"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for missing supervisor, got %v", err)
	}
	if _, err := svc.SetCoachSupervisor(ctx, admin, aiCoach.Actor.ID, db.UUIDString(coach.ID)); err != nil {
		t.Fatalf("SetCoachSupervisor valid: %v", err)
	}

	// LinkAssistant & UnlinkAssistant branches.
	if err := svc.LinkAssistant(ctx, admin, "bad", db.UUIDString(coach.ID)); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation, got %v", err)
	}
	if err := svc.LinkAssistant(ctx, admin, asst.Actor.ID, "bad"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation, got %v", err)
	}
	if err := svc.LinkAssistant(ctx, admin, db.UUIDString(admin.ID), db.UUIDString(coach.ID)); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation linking human as assistant, got %v", err)
	}
	if err := svc.LinkAssistant(ctx, admin, asst.Actor.ID, aiCoach.Actor.ID); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation linking assistant to AI coach, got %v", err)
	}
	if err := svc.LinkAssistant(ctx, admin, asst.Actor.ID, db.UUIDString(coach.ID)); err != nil {
		t.Fatalf("LinkAssistant valid: %v", err)
	}
	if err := svc.UnlinkAssistant(ctx, admin, "bad", db.UUIDString(coach.ID)); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation, got %v", err)
	}
	if err := svc.UnlinkAssistant(ctx, admin, asst.Actor.ID, "bad"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation, got %v", err)
	}
	if err := svc.UnlinkAssistant(ctx, admin, asst.Actor.ID, db.UUIDString(coach.ID)); err != nil {
		t.Fatalf("UnlinkAssistant valid: %v", err)
	}
	if err := svc.UnlinkAssistant(ctx, admin, asst.Actor.ID, db.UUIDString(coach.ID)); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound on second unlink, got %v", err)
	}

	// ListActors pagination & filter validation.
	if _, err := svc.ListActors(ctx, admin, "badrole", "", "", 10); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for bad role filter, got %v", err)
	}
	if _, err := svc.ListActors(ctx, admin, "", "badkind", "", 10); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for bad kind filter, got %v", err)
	}
	if _, err := svc.ListActors(ctx, admin, "", "", "bad-cursor", 10); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for bad cursor, got %v", err)
	}
	p1, err := svc.ListActors(ctx, admin, "coach", "", "", 1)
	if err != nil || len(p1.Items) != 1 || p1.NextCursor == nil {
		t.Fatalf("ListActors page 1: got %+v err=%v", p1, err)
	}
	p2, err := svc.ListActors(ctx, admin, "coach", "", *p1.NextCursor, 10)
	if err != nil || len(p2.Items) == 0 {
		t.Fatalf("ListActors page 2: got %+v err=%v", p2, err)
	}

	// AdvanceClock branches.
	if _, err := svcNoClock.AdvanceClock(ctx, admin, 60); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound when clock disabled, got %v", err)
	}
	if _, err := svc.AdvanceClock(ctx, admin, 0); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for seconds=0, got %v", err)
	}
	if _, err := svc.AdvanceClock(ctx, admin, 3600); err != nil {
		t.Fatalf("AdvanceClock valid: %v", err)
	}

	// W9 custom actor photos & admin AI coach photo (R-A3, R-IM1..R-IM4).
	store, err := storage.NewLocal(t.TempDir(), "http://localhost:8080", clk)
	if err != nil {
		t.Fatalf("local store: %v", err)
	}
	svc.SetStore(store)
	if _, err := svc.SetMyPhoto(ctx, client, "bad-uuid"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for bad image_id, got %v", err)
	}
	if _, err := svc.SetMyPhoto(ctx, client, uuid.NewString()); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing image, got %v", err)
	}
	// Seed ready actor_photo owned by client and exercise_image owned by client.
	readyID, _ := db.ParseUUID(uuid.NewString())
	if _, err := q.CreateImage(ctx, db.CreateImageParams{
		ID: readyID, OwnerID: client.ID, Purpose: db.ImagePurposeActorPhoto,
		ContentType: "image/jpeg", SizeBytes: 100, IncomingPath: "images/incoming/" + db.UUIDString(readyID), CreatedAt: db.Timestamptz(clk.Now()),
	}); err != nil {
		t.Fatalf("create image: %v", err)
	}
	if _, err := q.MarkImageReady(ctx, db.MarkImageReadyParams{
		ID: readyID, StoragePath: "images/" + db.UUIDString(readyID) + ".jpg", Width: 200, Height: 200, SizeBytes: 100, UpdatedAt: db.Timestamptz(clk.Now()),
	}); err != nil {
		t.Fatalf("mark ready: %v", err)
	}
	exImgID, _ := db.ParseUUID(uuid.NewString())
	if _, err := q.CreateImage(ctx, db.CreateImageParams{
		ID: exImgID, OwnerID: client.ID, Purpose: db.ImagePurposeExerciseImage,
		ContentType: "image/jpeg", SizeBytes: 100, IncomingPath: "images/incoming/" + db.UUIDString(exImgID), CreatedAt: db.Timestamptz(clk.Now()),
	}); err != nil {
		t.Fatalf("create exercise image: %v", err)
	}
	if _, err := q.MarkImageReady(ctx, db.MarkImageReadyParams{
		ID: exImgID, StoragePath: "images/" + db.UUIDString(exImgID) + ".jpg", Width: 200, Height: 200, SizeBytes: 100, UpdatedAt: db.Timestamptz(clk.Now()),
	}); err != nil {
		t.Fatalf("mark ex ready: %v", err)
	}
	if _, err := svc.SetMyPhoto(ctx, client, db.UUIDString(exImgID)); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for wrong purpose, got %v", err)
	}
	if _, err := svc.SetMyPhoto(ctx, coach, db.UUIDString(readyID)); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for non-owner photo, got %v", err)
	}
	meWithPhoto, err := svc.SetMyPhoto(ctx, client, db.UUIDString(readyID))
	if err != nil || meWithPhoto.Actor.PhotoURL == "" {
		t.Fatalf("SetMyPhoto valid: got %+v err=%v", meWithPhoto, err)
	}
	meCleared, err := svc.DeleteMyPhoto(ctx, client)
	if err != nil || meCleared.Actor.PhotoURL != "" {
		t.Fatalf("DeleteMyPhoto valid: got %+v err=%v", meCleared, err)
	}
	// Admin setting AI coach photo.
	if _, err := svc.AdminSetActorPhoto(ctx, client, db.UUIDString(coach.ID), db.UUIDString(readyID)); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for non-admin AdminSetActorPhoto, got %v", err)
	}
	if _, err := svc.AdminSetActorPhoto(ctx, admin, "bad", db.UUIDString(readyID)); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for bad actor_id, got %v", err)
	}
	adminImgID, _ := db.ParseUUID(uuid.NewString())
	if _, err := q.CreateImage(ctx, db.CreateImageParams{
		ID: adminImgID, OwnerID: admin.ID, Purpose: db.ImagePurposeActorPhoto,
		ContentType: "image/jpeg", SizeBytes: 100, IncomingPath: "images/incoming/" + db.UUIDString(adminImgID), CreatedAt: db.Timestamptz(clk.Now()),
	}); err != nil {
		t.Fatalf("create admin image: %v", err)
	}
	if _, err := q.MarkImageReady(ctx, db.MarkImageReadyParams{
		ID: adminImgID, StoragePath: "images/" + db.UUIDString(adminImgID) + ".jpg", Width: 200, Height: 200, SizeBytes: 100, UpdatedAt: db.Timestamptz(clk.Now()),
	}); err != nil {
		t.Fatalf("mark admin image ready: %v", err)
	}
	aiPhotoBot, err := svc.CreateAgent(ctx, admin, actors.CreateAgentInput{DisplayName: "AI Photo Bot", Role: "coach"})
	if err != nil {
		t.Fatalf("create ai coach: %v", err)
	}
	updatedAI, err := svc.AdminSetActorPhoto(ctx, admin, aiPhotoBot.Actor.ID, db.UUIDString(adminImgID))
	if err != nil || updatedAI.PhotoURL == "" {
		t.Fatalf("AdminSetActorPhoto valid: got %+v err=%v", updatedAI, err)
	}
	_ = images.ResolveActorPhotoURL
}
