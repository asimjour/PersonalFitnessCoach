package briefing_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/clock"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/db"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/briefing"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/escalations"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/logging"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/messages"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/plans"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/videos"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/storage"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/testkit"
)

func TestBriefingAndTick_R_B1_R_B2_R_T1_R_T2(t *testing.T) {
	t.Parallel()
	pool := testkit.NewDB(t)
	clk := clock.NewFake(time.Date(2026, 7, 1, 6, 30, 0, 0, time.UTC))
	rootDir := t.TempDir()
	store, err := storage.NewLocal(rootDir, "http://localhost:8080/dev-storage", clk)
	if err != nil {
		t.Fatalf("new local storage: %v", err)
	}
	q := db.New(pool)
	ctx := context.Background()
	now := db.Timestamptz(clk.Now())

	sara, err := q.UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role: db.ActorRoleCoach, DisplayName: "Sara", Email: "sara@b.test",
		FirebaseUid: pgtype.Text{String: "b-sara", Valid: true}, CreatedAt: now,
	})
	if err != nil {
		t.Fatalf("seed sara: %v", err)
	}
	if _, err := q.UpsertCoachProfile(ctx, db.UpsertCoachProfileParams{
		ActorID: sara.ID, Specialties: []string{"strength"}, AcceptingClients: true, MaxClients: 20, CreatedAt: now,
	}); err != nil {
		t.Fatalf("seed sara profile: %v", err)
	}

	assistant, err := q.CreateAgentActor(ctx, db.CreateAgentActorParams{
		Role: db.ActorRoleCoach, DisplayName: "Helper", CreatedAt: now,
	})
	if err != nil {
		t.Fatalf("seed assistant: %v", err)
	}
	if err := q.LinkAssistant(ctx, db.LinkAssistantParams{
		AssistantID: assistant.ID, CoachID: sara.ID, CreatedAt: now,
	}); err != nil {
		t.Fatalf("link assistant: %v", err)
	}

	max, err := q.CreateAgentActor(ctx, db.CreateAgentActorParams{
		Role: db.ActorRoleCoach, DisplayName: "Max", CreatedAt: now,
	})
	if err != nil {
		t.Fatalf("seed ai coach: %v", err)
	}
	if _, err := q.UpsertCoachProfile(ctx, db.UpsertCoachProfileParams{
		ActorID: max.ID, Specialties: []string{"strength"}, AcceptingClients: true, MaxClients: 20, SupervisorID: sara.ID, CreatedAt: now,
	}); err != nil {
		t.Fatalf("seed ai coach profile: %v", err)
	}

	amir, err := q.UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role: db.ActorRoleClient, DisplayName: "Amir", Email: "amir@b.test",
		FirebaseUid: pgtype.Text{String: "b-amir", Valid: true}, CreatedAt: now,
	})
	if err != nil {
		t.Fatalf("seed amir: %v", err)
	}
	nadia, err := q.UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role: db.ActorRoleClient, DisplayName: "Nadia", Email: "nadia@b.test",
		FirebaseUid: pgtype.Text{String: "b-nadia", Valid: true}, CreatedAt: now,
	})
	if err != nil {
		t.Fatalf("seed nadia: %v", err)
	}

	linkAmir, err := q.CreateCoachClientLink(ctx, db.CreateCoachClientLinkParams{
		CoachID: sara.ID, ClientID: amir.ID, Source: db.LinkSourcePicked, StartedAt: now,
	})
	if err != nil {
		t.Fatalf("seed linkAmir: %v", err)
	}
	linkNadia, err := q.CreateCoachClientLink(ctx, db.CreateCoachClientLinkParams{
		CoachID: max.ID, ClientID: nadia.ID, Source: db.LinkSourcePicked, StartedAt: now,
	})
	if err != nil {
		t.Fatalf("seed linkNadia: %v", err)
	}

	// Seed an exercise for plan sessions.
	ex, err := q.CreateExercise(ctx, db.CreateExerciseParams{
		Name: "Squat", MuscleGroup: "legs", Equipment: "barbell", CreatedAt: now,
	})
	if err != nil {
		t.Fatalf("seed exercise: %v", err)
	}

	plansSvc := plans.NewService(pool, clk, nil)
	logSvc := logging.NewService(pool, clk, nil)
	msgSvc := messages.NewService(pool, clk, nil)
	vidSvc := videos.NewService(pool, clk, store, nil)
	escSvc := escalations.NewService(pool, clk, nil)
	escSvc.SetMessageHook(messages.EscalationHook(clk))
	svc := briefing.NewService(pool, clk, vidSvc, nil)

	linkAmirID := db.UUIDString(linkAmir.ID)
	linkNadiaID := db.UUIDString(linkNadia.ID)
	exID := db.UUIDString(ex.ID)

	// Client is forbidden from reading /v1/coach/briefing.
	if _, err := svc.GetBriefing(ctx, amir, nil); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("client GetBriefing = %v, want ErrForbidden", err)
	}

	// Before 07:00 UTC, RunTick should emit 0 briefings_ready.
	tickEarly, err := svc.RunTick(ctx)
	if err != nil {
		t.Fatalf("RunTick early: %v", err)
	}
	if tickEarly.BriefingsReady != 0 || tickEarly.SessionsRevealed != 0 || tickEarly.ClientsInactive != 0 {
		t.Fatalf("unexpected early tick: %+v", tickEarly)
	}

	// Create 5 sessions for Amir -> 4 visible, 1 hidden; complete session 1 -> schedules session 5 (+24h) and triggers low_queue!
	var firstSessID string
	for i := 0; i < 5; i++ {
		s, _, err := plansSvc.CreateSession(ctx, sara, linkAmirID, plans.CreateSessionInput{
			Title: "Workout",
			Exercises: []plans.ExerciseInput{
				{ExerciseID: exID, TargetSets: 3, TargetReps: "8"},
			},
		})
		if err != nil {
			t.Fatalf("create session %d: %v", i, err)
		}
		if i == 0 {
			firstSessID = s.ID
		}
	}

	logID := uuid.NewString()
	_, _, err = logSvc.LogSession(ctx, amir, firstSessID, logging.LogSessionInput{
		ID:          logID,
		CompletedAt: clk.Now(),
		Sets: []logging.SetLogInput{
			{ID: uuid.NewString(), ExerciseID: exID, SetNumber: 1, Reps: ptrInt32(8), WeightKg: ptrFloat64(80)},
		},
	})
	if err != nil {
		t.Fatalf("LogSession: %v", err)
	}

	// Submit pain check-in -> opens escalation AND pain_checkin in briefing!
	_, _, err = logSvc.SubmitCheckIn(ctx, amir, logID, logging.CheckInInput{
		ID:        uuid.NewString(),
		Effort:    9,
		Feeling:   2,
		Pain:      true,
		PainAreas: []string{"knee_left"},
		Note:      "Tight left knee",
	})
	if err != nil {
		t.Fatalf("SubmitCheckIn: %v", err)
	}

	// Open a video thread (waiting_video_thread), post a client message (waiting_message), and create an assistant draft (pending_draft).
	vidID := uuid.NewString()
	vidBytes := []byte("demo-video-bytes")
	if _, _, err := vidSvc.CreateUpload(ctx, amir, videos.CreateVideoInput{
		ID: vidID, ContentType: "video/mp4", DurationMs: 3000, SizeBytes: int64(len(vidBytes)),
	}); err != nil {
		t.Fatalf("CreateUpload: %v", err)
	}
	vUUID, _ := db.ParseUUID(vidID)
	vRow, _ := q.GetVideoByID(ctx, vUUID)
	fullPath := filepath.Join(rootDir, filepath.FromSlash(vRow.StoragePath))
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o750); err != nil {
		t.Fatalf("mkdir video: %v", err)
	}
	if err := os.WriteFile(fullPath, vidBytes, 0o600); err != nil {
		t.Fatalf("write video: %v", err)
	}
	if _, err := vidSvc.CompleteUpload(ctx, amir, vidID); err != nil {
		t.Fatalf("CompleteUpload: %v", err)
	}
	if _, _, err := vidSvc.CreateThread(ctx, amir, linkAmirID, videos.CreateThreadInput{
		ID: uuid.NewString(), VideoIDs: []string{vidID}, Question: "Squat check",
	}); err != nil {
		t.Fatalf("CreateThread: %v", err)
	}
	if _, _, _, err := msgSvc.Post(ctx, amir, linkAmirID, messages.PostInput{
		ID: uuid.NewString(), Body: "Quick question about warm-up",
	}); err != nil {
		t.Fatalf("Post client message: %v", err)
	}
	if _, _, _, err := msgSvc.Post(ctx, assistant, linkAmirID, messages.PostInput{
		Body: "Try 5 minutes of light rowing", DraftRationale: "warm-up suggestion",
	}); err != nil {
		t.Fatalf("Post assistant draft: %v", err)
	}

	// Also add an explicit escalation on supervised AI coach link (Nadia -> Max, supervised by Sara).
	if _, err := escSvc.Create(ctx, max, linkNadiaID, escalations.CreateInput{
		Reason: "agent_request", Note: "Please check Nadia's schedule",
	}); err != nil {
		t.Fatalf("create supervised escalation: %v", err)
	}

	// Advance clock by 25 hours (now 07:30 next day): reveals scheduled session 5 + triggers briefing.ready!
	clk.Advance(25 * time.Hour)
	tickDay2, err := svc.RunTick(ctx)
	if err != nil {
		t.Fatalf("RunTick day 2: %v", err)
	}
	if tickDay2.SessionsRevealed != 1 {
		t.Fatalf("SessionsRevealed = %d, want 1", tickDay2.SessionsRevealed)
	}
	if tickDay2.BriefingsReady != 1 {
		t.Fatalf("BriefingsReady = %d, want 1", tickDay2.BriefingsReady)
	}
	// R-T2: running tick again immediately is a no-op.
	tickRepeat, err := svc.RunTick(ctx)
	if err != nil {
		t.Fatalf("RunTick repeat: %v", err)
	}
	if tickRepeat.SessionsRevealed != 0 || tickRepeat.BriefingsReady != 0 || tickRepeat.ClientsInactive != 0 || tickRepeat.VideosDeleted != 0 {
		t.Fatalf("repeat tick should produce 0 actions, got %+v", tickRepeat)
	}

	// Check briefing order (R-B2) while check-in is still within 48h window.
	// Make Nadia inactive by advancing 8 days? First check all 6 active items before 48h expires!
	brief1, err := svc.GetBriefing(ctx, sara, nil)
	if err != nil {
		t.Fatalf("GetBriefing(sara): %v", err)
	}
	expectedOrder := []string{
		briefing.ItemKindEscalation,
		briefing.ItemKindPainCheckIn,
		briefing.ItemKindWaitingVideoThread,
		briefing.ItemKindWaitingMessage,
		briefing.ItemKindPendingDraft,
		briefing.ItemKindLowQueue,
	}
	seenKinds := make([]string, 0, len(brief1.Items))
	for _, it := range brief1.Items {
		if len(seenKinds) == 0 || seenKinds[len(seenKinds)-1] != it.Kind {
			seenKinds = append(seenKinds, it.Kind)
		}
	}
	if len(seenKinds) != len(expectedOrder) {
		t.Fatalf("briefing kinds = %v, want %v (items=%+v)", seenKinds, expectedOrder, brief1.Items)
	}
	for i, want := range expectedOrder {
		if seenKinds[i] != want {
			t.Fatalf("briefing kind[%d] = %q, want %q (all=%v)", i, seenKinds[i], want, seenKinds)
		}
	}
	// Verify Sara sees Nadia's supervised escalation too.
	sawNadia := false
	for _, it := range brief1.Items {
		if it.Kind == briefing.ItemKindEscalation && it.ClientName == "Nadia" {
			sawNadia = true
		}
	}
	if !sawNadia {
		t.Fatalf("expected supervisor Sara briefing to include Nadia's escalation, items=%+v", brief1.Items)
	}

	// Advance 8 days -> RunTick emits client.inactive for Amir & Nadia and briefing shows inactive_client last!
	clk.Advance(8 * 24 * time.Hour)
	tickInactive, err := svc.RunTick(ctx)
	if err != nil {
		t.Fatalf("RunTick inactive: %v", err)
	}
	if tickInactive.ClientsInactive != 2 {
		t.Fatalf("ClientsInactive = %d, want 2", tickInactive.ClientsInactive)
	}
	// R-T2: repeat tick emits 0 client.inactive.
	tickInactive2, err := svc.RunTick(ctx)
	if err != nil {
		t.Fatalf("RunTick inactive repeat: %v", err)
	}
	if tickInactive2.ClientsInactive != 0 {
		t.Fatalf("repeat ClientsInactive = %d, want 0", tickInactive2.ClientsInactive)
	}

	since := clk.Now().Add(-30 * 24 * time.Hour)
	brief2, err := svc.GetBriefing(ctx, sara, &since)
	if err != nil {
		t.Fatalf("GetBriefing after 8d: %v", err)
	}
	hasInactive := false
	for _, it := range brief2.Items {
		if it.Kind == briefing.ItemKindInactiveClient {
			hasInactive = true
		}
	}
	if !hasInactive {
		t.Fatalf("expected inactive_client item in briefing, got %+v", brief2.Items)
	}
	if brief2.Items[len(brief2.Items)-1].Kind != briefing.ItemKindInactiveClient {
		t.Fatalf("inactive_client must be last per R-B2, got %q", brief2.Items[len(brief2.Items)-1].Kind)
	}
	if len(brief2.EventCounts) == 0 {
		t.Fatalf("expected non-empty EventCounts since %v", since)
	}

	// Advance 180 more days -> RunTick deletes expired video (R-V7).
	clk.Advance(180 * 24 * time.Hour)
	tickExpired, err := svc.RunTick(ctx)
	if err != nil {
		t.Fatalf("RunTick expired videos: %v", err)
	}
	if tickExpired.VideosDeleted != 1 {
		t.Fatalf("VideosDeleted = %d, want 1", tickExpired.VideosDeleted)
	}
}

func ptrInt32(v int32) *int32       { return &v }
func ptrFloat64(v float64) *float64 { return &v }
