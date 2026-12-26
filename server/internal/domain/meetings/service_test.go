package meetings_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/clock"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/db"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/escalations"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/meetings"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/messages"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/testkit"
)

func TestMeetingsService_RequestScheduleDeclineCancelAndAICoachEscalation_R_MT1_R_MT2(t *testing.T) {
	t.Parallel()
	pool := testkit.NewDB(t)
	clk := clock.NewFake(time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC))
	q := db.New(pool)
	ctx := context.Background()
	now := db.Timestamptz(clk.Now())

	admin, err := q.UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role: db.ActorRoleAdmin, DisplayName: "Admin", Email: "admin@mt.test",
		FirebaseUid: pgtype.Text{String: "mt-admin", Valid: true}, CreatedAt: now,
	})
	if err != nil {
		t.Fatalf("seed admin: %v", err)
	}
	sara, err := q.UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role: db.ActorRoleCoach, DisplayName: "Sara", Email: "sara@mt.test",
		FirebaseUid: pgtype.Text{String: "mt-sara", Valid: true}, CreatedAt: now,
	})
	if err != nil {
		t.Fatalf("seed sara: %v", err)
	}
	if _, err := q.UpsertCoachProfile(ctx, db.UpsertCoachProfileParams{
		ActorID: sara.ID, Specialties: []string{"strength"}, AcceptingClients: true, MaxClients: 10, CreatedAt: now,
	}); err != nil {
		t.Fatalf("seed sara profile: %v", err)
	}
	max, err := q.CreateAgentActor(ctx, db.CreateAgentActorParams{
		Role: db.ActorRoleCoach, DisplayName: "Max", CreatedAt: now,
	})
	if err != nil {
		t.Fatalf("seed max: %v", err)
	}
	if _, err := q.UpsertCoachProfile(ctx, db.UpsertCoachProfileParams{
		ActorID: max.ID, Specialties: []string{"strength"}, AcceptingClients: true, MaxClients: 10, SupervisorID: sara.ID, CreatedAt: now,
	}); err != nil {
		t.Fatalf("seed max profile: %v", err)
	}
	amir, err := q.UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role: db.ActorRoleClient, DisplayName: "Amir", Email: "amir@mt.test",
		FirebaseUid: pgtype.Text{String: "mt-amir", Valid: true}, CreatedAt: now,
	})
	if err != nil {
		t.Fatalf("seed amir: %v", err)
	}
	nadia, err := q.UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role: db.ActorRoleClient, DisplayName: "Nadia", Email: "nadia@mt.test",
		FirebaseUid: pgtype.Text{String: "mt-nadia", Valid: true}, CreatedAt: now,
	})
	if err != nil {
		t.Fatalf("seed nadia: %v", err)
	}

	humanLink, err := q.CreateCoachClientLink(ctx, db.CreateCoachClientLinkParams{
		CoachID: sara.ID, ClientID: amir.ID, Source: db.LinkSourcePicked, StartedAt: now,
	})
	if err != nil {
		t.Fatalf("seed humanLink: %v", err)
	}
	aiLink, err := q.CreateCoachClientLink(ctx, db.CreateCoachClientLinkParams{
		CoachID: max.ID, ClientID: nadia.ID, Source: db.LinkSourcePicked, StartedAt: now,
	})
	if err != nil {
		t.Fatalf("seed aiLink: %v", err)
	}

	svc := meetings.NewService(pool, clk, nil)
	msgSvc := messages.NewService(pool, clk, nil)
	escSvc := escalations.NewService(pool, clk, nil)

	humanLinkID := db.UUIDString(humanLink.ID)
	aiLinkID := db.UUIDString(aiLink.ID)

	// Non-client cannot request a meeting.
	if _, err := svc.Request(ctx, sara, humanLinkID, meetings.RequestInput{Note: "coach"}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("coach Request = %v, want ErrForbidden", err)
	}

	// Human-coached client requests a meeting (R-MT1) -> no escalation, posts meeting ref message.
	m1, err := svc.Request(ctx, amir, humanLinkID, meetings.RequestInput{
		Note:           "Review squat block",
		PreferredTimes: "Tomorrow 18:00",
	})
	if err != nil || m1.Status != "requested" {
		t.Fatalf("Request humanLink = %+v, %v", m1, err)
	}
	msgs, err := msgSvc.List(ctx, amir, humanLinkID, "", 10)
	if err != nil || len(msgs.Items) != 1 || msgs.Items[0].Kind != "meeting" {
		t.Fatalf("expected 1 meeting message on humanLink, got %+v err=%v", msgs.Items, err)
	}

	// Schedule validation: past time rejected, non-Meet URL rejected (R-MT2).
	past := clk.Now().Add(-time.Hour)
	future := clk.Now().Add(24 * time.Hour)
	if _, err := svc.Update(ctx, sara, m1.ID, meetings.UpdateInput{
		Action: "schedule", ScheduledAt: &past, MeetURL: "https://meet.google.com/abc-defg-hij",
	}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("past schedule = %v, want ErrValidation", err)
	}
	if _, err := svc.Update(ctx, sara, m1.ID, meetings.UpdateInput{
		Action: "schedule", ScheduledAt: &future, MeetURL: "https://zoom.us/j/123",
	}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("non-meet URL = %v, want ErrValidation", err)
	}
	// Client cannot schedule.
	if _, err := svc.Update(ctx, amir, m1.ID, meetings.UpdateInput{
		Action: "schedule", ScheduledAt: &future, MeetURL: "https://meet.google.com/abc-defg-hij",
	}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("client schedule = %v, want ErrForbidden", err)
	}

	// Human coach schedules m1, then cancels it.
	clk.Advance(time.Minute)
	sched, err := svc.Update(ctx, sara, m1.ID, meetings.UpdateInput{
		Action:      "schedule",
		ScheduledAt: &future,
		MeetURL:     "https://meet.google.com/abc-defg-hij",
	})
	if err != nil || sched.Status != "scheduled" || sched.MeetURL == nil || *sched.MeetURL != "https://meet.google.com/abc-defg-hij" {
		t.Fatalf("schedule m1 = %+v, %v", sched, err)
	}
	cancelled, err := svc.Update(ctx, sara, m1.ID, meetings.UpdateInput{
		Action: "cancel",
		Note:   "Rescheduling to Friday",
	})
	if err != nil || cancelled.Status != "cancelled" {
		t.Fatalf("cancel m1 = %+v, %v", cancelled, err)
	}
	// Cannot update an already-cancelled meeting -> 409.
	if _, err := svc.Update(ctx, admin, m1.ID, meetings.UpdateInput{Action: "cancel"}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("cancel already cancelled = %v, want ErrConflict", err)
	}

	// Decline requires a note, and succeeds with note.
	clk.Advance(time.Minute)
	m2, err := svc.Request(ctx, amir, humanLinkID, meetings.RequestInput{Note: "Quick call"})
	if err != nil {
		t.Fatalf("Request m2: %v", err)
	}
	if _, err := svc.Update(ctx, sara, m2.ID, meetings.UpdateInput{Action: "decline", Note: "  "}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("decline without note = %v, want ErrValidation", err)
	}
	declined, err := svc.Update(ctx, sara, m2.ID, meetings.UpdateInput{Action: "decline", Note: "Traveling this week"})
	if err != nil || declined.Status != "declined" {
		t.Fatalf("decline m2 = %+v, %v", declined, err)
	}

	// List pagination on humanLink (2 meetings newest first).
	page1, err := svc.List(ctx, sara, humanLinkID, "", 1)
	if err != nil || len(page1.Items) != 1 || page1.Items[0].ID != m2.ID || page1.NextCursor == nil {
		t.Fatalf("List page1 = %+v, %v", page1, err)
	}
	page2, err := svc.List(ctx, sara, humanLinkID, *page1.NextCursor, 1)
	if err != nil || len(page2.Items) != 1 || page2.Items[0].ID != m1.ID || page2.NextCursor != nil {
		t.Fatalf("List page2 = %+v, %v", page2, err)
	}

	// AI-coached client requests a meeting -> auto-opens escalation assigned to supervisor Sara (R-MT1, R-E2).
	clk.Advance(time.Minute)
	aiMtg, err := svc.Request(ctx, nadia, aiLinkID, meetings.RequestInput{
		Note:           "Need a human check-in",
		PreferredTimes: "Weekdays after 5pm",
	})
	if err != nil || aiMtg.Status != "requested" {
		t.Fatalf("Request aiLink = %+v, %v", aiMtg, err)
	}
	escs, err := escSvc.List(ctx, sara, escalations.ListInput{Status: "open", LinkID: aiLinkID, Limit: 10})
	if err != nil || len(escs.Items) != 1 || escs.Items[0].Reason != "meeting" || escs.Items[0].AssigneeID != db.UUIDString(sara.ID) {
		t.Fatalf("expected 1 meeting escalation assigned to Sara, got %+v err=%v", escs.Items, err)
	}
	// AI coach cannot schedule its own meeting; supervisor Sara CAN schedule it (R-MT2).
	future2 := clk.Now().Add(48 * time.Hour)
	if _, err := svc.Update(ctx, max, aiMtg.ID, meetings.UpdateInput{
		Action: "schedule", ScheduledAt: &future2, MeetURL: "https://meet.google.com/sup-meet-123",
	}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("AI coach schedule = %v, want ErrForbidden", err)
	}
	supSched, err := svc.Update(ctx, sara, aiMtg.ID, meetings.UpdateInput{
		Action: "schedule", ScheduledAt: &future2, MeetURL: "https://meet.google.com/sup-meet-123",
	})
	if err != nil || supSched.Status != "scheduled" {
		t.Fatalf("supervisor schedule = %+v, %v", supSched, err)
	}
}
