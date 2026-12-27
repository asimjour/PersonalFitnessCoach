package profile_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/clock"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/db"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/profile"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/testkit"
)

func TestProfileService_VersioningConcurrencyAndPagination(t *testing.T) {
	t.Parallel()

	pool := testkit.NewDB(t)
	clk := clock.NewFake(time.Date(2026, 4, 10, 9, 0, 0, 0, time.UTC))
	svc := profile.NewService(pool, clk, nil)
	q := db.New(pool)
	ctx := context.Background()

	coach, err := q.UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role: db.ActorRoleCoach, DisplayName: "Coach", Email: "c@pr.test", FirebaseUid: pgtype.Text{String: "pr-coach", Valid: true}, CreatedAt: db.Timestamptz(clk.Now()),
	})
	if err != nil {
		t.Fatalf("seed coach: %v", err)
	}
	client, err := q.UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role: db.ActorRoleClient, DisplayName: "Client", Email: "cl@pr.test", FirebaseUid: pgtype.Text{String: "pr-client", Valid: true}, CreatedAt: db.Timestamptz(clk.Now()),
	})
	if err != nil {
		t.Fatalf("seed client: %v", err)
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
	link, err := q.CreateCoachClientLink(ctx, db.CreateCoachClientLinkParams{
		CoachID: coach.ID, ClientID: client.ID, Source: db.LinkSourceInvited, StartedAt: db.Timestamptz(clk.Now()),
	})
	if err != nil {
		t.Fatalf("seed link: %v", err)
	}
	linkID := db.UUIDString(link.ID)

	// Bad link UUID checks.
	if _, err := svc.GetLatest(ctx, coach, "bad"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("GetLatest bad = %v", err)
	}
	if _, _, err := svc.PatchProfile(ctx, coach, "bad", profile.PatchInput{}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("PatchProfile bad = %v", err)
	}
	if _, _, err := svc.PatchProfile(ctx, coach, linkID, profile.PatchInput{BaseVersion: -1}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("PatchProfile negative base_version = %v", err)
	}

	// Empty v0 before any patch.
	v0, err := svc.GetLatest(ctx, client, linkID)
	if err != nil || v0.Version != 0 {
		t.Fatalf("GetLatest v0 = (%+v, %v)", v0, err)
	}

	// Assistant draft mode creates a pending profile_update draft (R-D1); client summary forbidden (R-CP3).
	summary := "Coach summary"
	if _, dr, err := svc.PatchProfile(ctx, asst, linkID, profile.PatchInput{BaseVersion: 0, Summary: &summary, DraftRationale: "intake"}); err != nil || dr == nil || dr.Kind != "profile_update" {
		t.Fatalf("assistant PatchProfile = (%+v, %v), want pending draft", dr, err)
	}
	if _, _, err := svc.PatchProfile(ctx, client, linkID, profile.PatchInput{BaseVersion: 0, Summary: &summary}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("client summary PatchProfile = %v", err)
	}

	// Client writes v1, coach writes v2 with partial merge.
	goals := "Run 10k"
	v1, dr, err := svc.PatchProfile(ctx, client, linkID, profile.PatchInput{BaseVersion: 0, Goals: &goals})
	if err != nil || dr != nil || v1.Version != 1 || v1.Goals != goals {
		t.Fatalf("PatchProfile v1 = (%+v, %+v, %v)", v1, dr, err)
	}
	if _, _, err := svc.PatchProfile(ctx, coach, linkID, profile.PatchInput{BaseVersion: 0, Summary: &summary}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("stale base_version = %v, want ErrConflict", err)
	}
	clk.Advance(time.Minute)
	v2, dr, err := svc.PatchProfile(ctx, coach, linkID, profile.PatchInput{BaseVersion: 1, Summary: &summary})
	if err != nil || dr != nil || v2.Version != 2 || v2.Goals != goals || v2.Summary != summary {
		t.Fatalf("PatchProfile v2 = (%+v, %+v, %v)", v2, dr, err)
	}

	// Client cannot list version history; coach can paginate with cursor.
	if _, err := svc.ListVersions(ctx, client, linkID, "", 10); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("client ListVersions = %v, want ErrForbidden", err)
	}
	if _, err := svc.ListVersions(ctx, coach, "bad", "", 10); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("ListVersions bad link = %v", err)
	}
	if _, err := svc.ListVersions(ctx, coach, linkID, "not-valid-cursor", 10); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("ListVersions bad cursor = %v", err)
	}
	p1, err := svc.ListVersions(ctx, coach, linkID, "", 1)
	if err != nil || len(p1.Items) != 1 || p1.Items[0].Version != 2 || p1.NextCursor == nil {
		t.Fatalf("ListVersions p1 = (%+v, %v)", p1, err)
	}
	p2, err := svc.ListVersions(ctx, coach, linkID, *p1.NextCursor, 1)
	if err != nil || len(p2.Items) != 1 || p2.Items[0].Version != 1 || p2.NextCursor != nil {
		t.Fatalf("ListVersions p2 = (%+v, %v)", p2, err)
	}

	// W8 intake options, validation (R-CP6), and missing_fields computation (R-CP7).
	opts := profile.Options()
	if len(opts.ExperienceLevels) != 3 || len(opts.TrainingFocuses) != 8 || len(opts.InjuryAreas) == 0 {
		t.Fatalf("unexpected Options: %+v", opts)
	}
	badExp := "grandmaster"
	if _, _, err := svc.PatchProfile(ctx, client, linkID, profile.PatchInput{BaseVersion: 2, ExperienceLevel: &badExp}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for bad experience_level, got %v", err)
	}
	badDays := int32(9)
	if _, _, err := svc.PatchProfile(ctx, client, linkID, profile.PatchInput{BaseVersion: 2, DaysPerWeek: profile.OptionalInt32{Set: true, Value: &badDays}}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for days_per_week=9, got %v", err)
	}
	badMins := int32(5)
	if _, _, err := svc.PatchProfile(ctx, client, linkID, profile.PatchInput{BaseVersion: 2, SessionMinutes: profile.OptionalInt32{Set: true, Value: &badMins}}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for session_minutes=5, got %v", err)
	}
	badFocus := []string{"flying"}
	if _, _, err := svc.PatchProfile(ctx, client, linkID, profile.PatchInput{BaseVersion: 2, TrainingFocus: &badFocus}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for bad training_focus, got %v", err)
	}
	badInj := []string{"left_toe_99"}
	if _, _, err := svc.PatchProfile(ctx, client, linkID, profile.PatchInput{BaseVersion: 2, InjuryAreas: &badInj}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation for bad injury_areas, got %v", err)
	}

	about := "Desk worker wanting strength"
	exp := "intermediate"
	focus := []string{"strength", "mobility"}
	injAreas := []string{"knee_left"}
	days := int32(4)
	mins := int32(60)
	routine := "Upper/lower split"
	equip := "Barbell and dumbbells"
	sched := "M/T/Th/F mornings"
	v3, _, err := svc.PatchProfile(ctx, client, linkID, profile.PatchInput{
		BaseVersion:     2,
		About:           &about,
		ExperienceLevel: &exp,
		TrainingFocus:   &focus,
		InjuryAreas:     &injAreas,
		DaysPerWeek:     profile.OptionalInt32{Set: true, Value: &days},
		SessionMinutes:  profile.OptionalInt32{Set: true, Value: &mins},
		CurrentRoutine:  &routine,
		Equipment:       &equip,
		Schedule:        &sched,
	})
	if err != nil {
		t.Fatalf("full intake patch: %v", err)
	}
	if len(v3.MissingFields) != 0 || v3.About != about || v3.ExperienceLevel != exp || v3.DaysPerWeek == nil || *v3.DaysPerWeek != 4 || v3.SessionMinutes == nil || *v3.SessionMinutes != 60 {
		t.Fatalf("unexpected v3 intake fields: %+v", v3)
	}
}
