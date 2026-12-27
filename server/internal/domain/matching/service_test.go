package matching_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/clock"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/db"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/matching"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/storage"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/testkit"
)

func mustActor(t *testing.T, q *db.Queries, clk *clock.Fake, role db.ActorRole, uid, name string) db.Actor {
	t.Helper()
	a, err := q.UpsertHumanActor(context.Background(), db.UpsertHumanActorParams{
		Role: role, DisplayName: name, Email: uid + "@m.test", FirebaseUid: pgtype.Text{String: uid, Valid: true}, CreatedAt: db.Timestamptz(clk.Now()),
	})
	if err != nil {
		t.Fatalf("seed actor %s: %v", uid, err)
	}
	if role == db.ActorRoleCoach {
		if _, err := q.UpsertCoachProfile(context.Background(), db.UpsertCoachProfileParams{
			ActorID: a.ID, Specialties: []string{"strength"}, AcceptingClients: true, MaxClients: 10, CreatedAt: db.Timestamptz(clk.Now()),
		}); err != nil {
			t.Fatalf("seed profile %s: %v", uid, err)
		}
	}
	return a
}

func TestMatchingService_PaginationAndEdgeCases(t *testing.T) {
	t.Parallel()

	pool := testkit.NewDB(t)
	clk := clock.NewFake(time.Date(2026, 4, 1, 8, 0, 0, 0, time.UTC))
	svc := matching.NewService(pool, clk, "https://spotter.test/", nil)
	q := db.New(pool)
	ctx := context.Background()

	c1 := mustActor(t, q, clk, db.ActorRoleCoach, "c1", "Coach 1")
	clk.Advance(time.Minute)
	c2 := mustActor(t, q, clk, db.ActorRoleCoach, "c2", "Coach 2")
	clk.Advance(time.Minute)
	client1 := mustActor(t, q, clk, db.ActorRoleClient, "cl1", "Client 1")
	clk.Advance(time.Minute)
	client2 := mustActor(t, q, clk, db.ActorRoleClient, "cl2", "Client 2")

	// Unsupervised AI coach cannot create invitations or be picked.
	aiNoSup, err := q.CreateAgentActor(ctx, db.CreateAgentActorParams{
		Role: db.ActorRoleCoach, DisplayName: "UnsupAI", CreatedAt: db.Timestamptz(clk.Now()),
	})
	if err != nil {
		t.Fatalf("create ai: %v", err)
	}
	if _, err := q.UpsertCoachProfile(ctx, db.UpsertCoachProfileParams{
		ActorID: aiNoSup.ID, Specialties: []string{}, AcceptingClients: true, MaxClients: 10, CreatedAt: db.Timestamptz(clk.Now()),
	}); err != nil {
		t.Fatalf("create ai profile: %v", err)
	}
	if _, err := svc.CreateInvitation(ctx, aiNoSup); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("expected ErrConflict for unsupervised AI CreateInvitation, got %v", err)
	}
	if _, err := svc.PickOrAutoAssign(ctx, client1, db.UUIDString(aiNoSup.ID), false); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("expected ErrConflict picking unsupervised AI coach, got %v", err)
	}

	// ListCoaches pagination & bad cursor.
	if _, err := svc.ListCoaches(ctx, "bad-cursor", 10); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for bad cursor, got %v", err)
	}
	cp1, err := svc.ListCoaches(ctx, "", 1)
	if err != nil || len(cp1.Items) != 1 || cp1.NextCursor == nil {
		t.Fatalf("ListCoaches page 1: %+v err=%v", cp1, err)
	}
	cp2, err := svc.ListCoaches(ctx, *cp1.NextCursor, 10)
	if err != nil || len(cp2.Items) != 1 || cp2.NextCursor != nil {
		t.Fatalf("ListCoaches page 2: %+v err=%v", cp2, err)
	}

	// PickOrAutoAssign validation & forbidden & not accepting.
	if _, err := svc.PickOrAutoAssign(ctx, c1, db.UUIDString(c2.ID), false); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for coach picking coach, got %v", err)
	}
	if _, err := svc.PickOrAutoAssign(ctx, client1, "", false); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for neither coach_id nor auto, got %v", err)
	}
	if _, err := svc.PickOrAutoAssign(ctx, client1, db.UUIDString(c1.ID), true); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for both coach_id and auto, got %v", err)
	}
	if _, err := svc.PickOrAutoAssign(ctx, client1, "bad-uuid", false); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for invalid coach uuid, got %v", err)
	}
	if _, err := svc.PickOrAutoAssign(ctx, client1, "00000000-0000-0000-0000-000000000099", false); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing coach, got %v", err)
	}

	// PatchCoachProfile validation & forbidden.
	neg := int32(-1)
	if _, err := svc.PatchCoachProfile(ctx, client1, matching.PatchCoachProfileInput{}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for client PatchCoachProfile, got %v", err)
	}
	if _, err := svc.PatchCoachProfile(ctx, c1, matching.PatchCoachProfileInput{MaxClients: &neg}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for negative max_clients, got %v", err)
	}

	// Link both clients to c1 and paginate ListClients.
	link1, err := svc.PickOrAutoAssign(ctx, client1, db.UUIDString(c1.ID), false)
	if err != nil {
		t.Fatalf("link client1: %v", err)
	}
	clk.Advance(time.Minute)
	if _, err := svc.PickOrAutoAssign(ctx, client2, db.UUIDString(c1.ID), false); err != nil {
		t.Fatalf("link client2: %v", err)
	}

	if _, err := svc.ListClients(ctx, c1, "bad-cursor", 10); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for bad cursor, got %v", err)
	}
	lp1, err := svc.ListClients(ctx, c1, "", 1)
	if err != nil || len(lp1.Items) != 1 || lp1.NextCursor == nil {
		t.Fatalf("ListClients page 1: %+v err=%v", lp1, err)
	}
	lp2, err := svc.ListClients(ctx, c1, *lp1.NextCursor, 10)
	if err != nil || len(lp2.Items) != 1 || lp2.NextCursor != nil {
		t.Fatalf("ListClients page 2: %+v err=%v", lp2, err)
	}

	// GetLink invalid uuid -> ErrNotFound.
	if _, err := svc.GetLink(ctx, c1, "not-a-uuid"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for bad link uuid, got %v", err)
	}
	if got, err := svc.GetLink(ctx, c1, link1.ID); err != nil || got.ID != link1.ID {
		t.Fatalf("GetLink valid: %+v err=%v", got, err)
	}

	// Invitations pagination, not found, forbidden.
	if _, err := svc.CreateInvitation(ctx, client1); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for client CreateInvitation, got %v", err)
	}
	if _, err := svc.ListInvitations(ctx, client1, "", 10); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for client ListInvitations, got %v", err)
	}
	if _, err := svc.GetInvitation(ctx, "unknown-token"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for unknown invitation, got %v", err)
	}
	if _, err := svc.AcceptInvitation(ctx, c1, "tok"); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for coach AcceptInvitation, got %v", err)
	}
	if _, err := svc.AcceptInvitation(ctx, client1, "unknown-token"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for unknown AcceptInvitation, got %v", err)
	}

	inv1, err := svc.CreateInvitation(ctx, c2)
	if err != nil {
		t.Fatalf("inv1: %v", err)
	}
	clk.Advance(time.Second)
	if _, err := svc.CreateInvitation(ctx, c2); err != nil {
		t.Fatalf("inv2: %v", err)
	}
	ip1, err := svc.ListInvitations(ctx, c2, "", 1)
	if err != nil || len(ip1.Items) != 1 || ip1.NextCursor == nil {
		t.Fatalf("ListInvitations page 1: %+v err=%v", ip1, err)
	}
	ip2, err := svc.ListInvitations(ctx, c2, *ip1.NextCursor, 10)
	if err != nil || len(ip2.Items) != 1 {
		t.Fatalf("ListInvitations page 2: %+v err=%v", ip2, err)
	}

	// Accept c2's invitation while client1 is linked to c1 -> switches link cleanly.
	invPreview, err := svc.GetInvitation(ctx, inv1.Token)
	if err != nil || invPreview.Coach.ID != db.UUIDString(c2.ID) {
		t.Fatalf("GetInvitation valid: %+v err=%v", invPreview, err)
	}
	switched, err := svc.AcceptInvitation(ctx, client1, inv1.Token)
	if err != nil || switched.Coach.ID != db.UUIDString(c2.ID) || switched.Source != "invited" {
		t.Fatalf("AcceptInvitation switch: %+v err=%v", switched, err)
	}
	// Used invitation reports Used=true on GetInvitation, and is idempotent for the same client.
	usedPreview, err := svc.GetInvitation(ctx, inv1.Token)
	if err != nil || !usedPreview.Used {
		t.Fatalf("GetInvitation used = %+v err=%v", usedPreview, err)
	}
	if _, err := svc.AcceptInvitation(ctx, client1, inv1.Token); err != nil {
		t.Fatalf("AcceptInvitation idempotent replay = %v", err)
	}

	// PatchCoachProfile updates bio, specialties, accepting_clients, max_clients.
	newBio := "Updated strength bio"
	accepting := true
	maxClients := int32(25)
	patched, err := svc.PatchCoachProfile(ctx, c2, matching.PatchCoachProfileInput{
		Bio:              &newBio,
		Specialties:      []string{"strength", "mobility"},
		HasSpecialties:   true,
		AcceptingClients: &accepting,
		MaxClients:       &maxClients,
	})
	if err != nil || patched.Bio != newBio || patched.MaxClients != 25 {
		t.Fatalf("PatchCoachProfile = %+v err=%v", patched, err)
	}

	// W9 GetCoachProfile visibility (R-M6) & SetStore.
	store, err := storage.NewLocal(t.TempDir(), "http://localhost:8080", clk)
	if err != nil {
		t.Fatalf("local store: %v", err)
	}
	svc.SetStore(store)
	if _, err := svc.GetCoachProfile(ctx, client1, "bad-uuid"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("GetCoachProfile bad uuid = %v, want ErrNotFound", err)
	}
	profListed, err := svc.GetCoachProfile(ctx, client2, db.UUIDString(c2.ID))
	if err != nil || profListed.Bio != newBio || profListed.Kind != "human" {
		t.Fatalf("GetCoachProfile listed = (%+v, %v)", profListed, err)
	}
	// Unlist c2 -> client1 (linked to c2) still sees c2; client2 (not linked to c2) gets 404.
	notAccepting := false
	if _, err := svc.PatchCoachProfile(ctx, c2, matching.PatchCoachProfileInput{AcceptingClients: &notAccepting}); err != nil {
		t.Fatalf("unlist c2: %v", err)
	}
	if _, err := svc.GetCoachProfile(ctx, client1, db.UUIDString(c2.ID)); err != nil {
		t.Fatalf("GetCoachProfile current unlisted coach = %v", err)
	}
	if _, err := svc.GetCoachProfile(ctx, client2, db.UUIDString(c2.ID)); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("GetCoachProfile other unlisted coach = %v, want ErrNotFound", err)
	}
	// Supervised AI coach exposes supervisor display name.
	if _, err := q.SetCoachSupervisor(ctx, db.SetCoachSupervisorParams{ActorID: aiNoSup.ID, SupervisorID: c1.ID, UpdatedAt: db.Timestamptz(clk.Now())}); err != nil {
		t.Fatalf("set supervisor: %v", err)
	}
	aiProf, err := svc.GetCoachProfile(ctx, client2, db.UUIDString(aiNoSup.ID))
	if err != nil || aiProf.SupervisorName == nil || *aiProf.SupervisorName != "Coach 1" {
		t.Fatalf("GetCoachProfile supervised AI = (%+v, %v)", aiProf, err)
	}
}
