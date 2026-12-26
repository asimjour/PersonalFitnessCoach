package videos_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/clock"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/db"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/drafts"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/provenance"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/videos"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/storage"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/testkit"
)

type videosFixture struct {
	clk       *clock.Fake
	rootDir   string
	store     *storage.Local
	svc       *videos.Service
	draftsSvc *drafts.Service

	admin      db.Actor
	coach      db.Actor
	otherCoach db.Actor
	assistant  db.Actor
	aiCoach    db.Actor
	client     db.Actor
	aiClient   db.Actor

	link   db.CoachClient
	aiLink db.CoachClient
}

func (f *videosFixture) writeObject(t *testing.T, relPath string, data []byte) {
	t.Helper()
	full := filepath.Join(f.rootDir, filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		t.Fatalf("mkdir %s: %v", full, err)
	}
	if err := os.WriteFile(full, data, 0o600); err != nil {
		t.Fatalf("write %s: %v", full, err)
	}
}

func setupVideosFixture(t *testing.T) (*videosFixture, *db.Queries) {
	t.Helper()
	pool := testkit.NewDB(t)
	clk := clock.NewFake(time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC))
	rootDir := t.TempDir()
	store, err := storage.NewLocal(rootDir, "http://localhost:8080/dev-storage", clk)
	if err != nil {
		t.Fatalf("new local storage: %v", err)
	}
	svc := videos.NewService(pool, clk, store, nil)
	draftsSvc := drafts.NewService(pool, clk, nil)
	draftsSvc.RegisterPublisher(db.DraftKindVideoComment, svc.PublishCommentDraftTx)

	q := db.New(pool)
	ctx := context.Background()
	now := db.Timestamptz(clk.Now())

	admin, err := q.UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role: db.ActorRoleAdmin, DisplayName: "Admin", Email: "admin@v.test",
		FirebaseUid: pgtype.Text{String: "v-admin", Valid: true}, CreatedAt: now,
	})
	if err != nil {
		t.Fatalf("seed admin: %v", err)
	}
	coach, err := q.UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role: db.ActorRoleCoach, DisplayName: "Sara", Email: "sara@v.test",
		FirebaseUid: pgtype.Text{String: "v-sara", Valid: true}, CreatedAt: now,
	})
	if err != nil {
		t.Fatalf("seed coach: %v", err)
	}
	if _, err := q.UpsertCoachProfile(ctx, db.UpsertCoachProfileParams{
		ActorID: coach.ID, Specialties: []string{"strength"}, AcceptingClients: true, MaxClients: 20, CreatedAt: now,
	}); err != nil {
		t.Fatalf("seed coach profile: %v", err)
	}
	otherCoach, err := q.UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role: db.ActorRoleCoach, DisplayName: "Omid", Email: "omid@v.test",
		FirebaseUid: pgtype.Text{String: "v-omid", Valid: true}, CreatedAt: now,
	})
	if err != nil {
		t.Fatalf("seed other coach: %v", err)
	}
	if _, err := q.UpsertCoachProfile(ctx, db.UpsertCoachProfileParams{
		ActorID: otherCoach.ID, Specialties: []string{"cardio"}, AcceptingClients: true, MaxClients: 20, CreatedAt: now,
	}); err != nil {
		t.Fatalf("seed other coach profile: %v", err)
	}
	assistant, err := q.CreateAgentActor(ctx, db.CreateAgentActorParams{
		Role: db.ActorRoleCoach, DisplayName: "HelperBot", CreatedAt: now,
	})
	if err != nil {
		t.Fatalf("seed assistant: %v", err)
	}
	if err := q.LinkAssistant(ctx, db.LinkAssistantParams{
		AssistantID: assistant.ID, CoachID: coach.ID, CreatedAt: now,
	}); err != nil {
		t.Fatalf("link assistant: %v", err)
	}
	aiCoach, err := q.CreateAgentActor(ctx, db.CreateAgentActorParams{
		Role: db.ActorRoleCoach, DisplayName: "Max", CreatedAt: now,
	})
	if err != nil {
		t.Fatalf("seed ai coach: %v", err)
	}
	if _, err := q.UpsertCoachProfile(ctx, db.UpsertCoachProfileParams{
		ActorID: aiCoach.ID, Specialties: []string{"strength"}, AcceptingClients: true, MaxClients: 20, SupervisorID: coach.ID, CreatedAt: now,
	}); err != nil {
		t.Fatalf("seed ai coach profile: %v", err)
	}

	client, err := q.UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role: db.ActorRoleClient, DisplayName: "Amir", Email: "amir@v.test",
		FirebaseUid: pgtype.Text{String: "v-amir", Valid: true}, CreatedAt: now,
	})
	if err != nil {
		t.Fatalf("seed client: %v", err)
	}
	aiClient, err := q.UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role: db.ActorRoleClient, DisplayName: "Nadia", Email: "nadia@v.test",
		FirebaseUid: pgtype.Text{String: "v-nadia", Valid: true}, CreatedAt: now,
	})
	if err != nil {
		t.Fatalf("seed ai client: %v", err)
	}

	link, err := q.CreateCoachClientLink(ctx, db.CreateCoachClientLinkParams{
		CoachID: coach.ID, ClientID: client.ID, Source: db.LinkSourcePicked, StartedAt: now,
	})
	if err != nil {
		t.Fatalf("seed link: %v", err)
	}
	aiLink, err := q.CreateCoachClientLink(ctx, db.CreateCoachClientLinkParams{
		CoachID: aiCoach.ID, ClientID: aiClient.ID, Source: db.LinkSourcePicked, StartedAt: now,
	})
	if err != nil {
		t.Fatalf("seed ai link: %v", err)
	}

	return &videosFixture{
		clk:        clk,
		rootDir:    rootDir,
		store:      store,
		svc:        svc,
		draftsSvc:  draftsSvc,
		admin:      admin,
		coach:      coach,
		otherCoach: otherCoach,
		assistant:  assistant,
		aiCoach:    aiCoach,
		client:     client,
		aiClient:   aiClient,
		link:       link,
		aiLink:     aiLink,
	}, q
}

func TestVideosService_UploadCompleteDownload_R_V1_R_V2_R_V4(t *testing.T) {
	t.Parallel()
	f, q := setupVideosFixture(t)
	ctx := context.Background()

	// Non-client cannot upload.
	if _, _, err := f.svc.CreateUpload(ctx, f.coach, videos.CreateVideoInput{
		ID: uuid.NewString(), ContentType: "video/mp4", DurationMs: 5000, SizeBytes: 100,
	}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("coach CreateUpload = %v, want ErrForbidden", err)
	}

	// Validation: bad content type, duration > 180s, size > 500 MiB.
	if _, _, err := f.svc.CreateUpload(ctx, f.client, videos.CreateVideoInput{
		ID: uuid.NewString(), ContentType: "video/webm", DurationMs: 5000, SizeBytes: 100,
	}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("unsupported content_type = %v, want ErrValidation", err)
	}
	if _, _, err := f.svc.CreateUpload(ctx, f.client, videos.CreateVideoInput{
		ID: uuid.NewString(), ContentType: "video/mp4", DurationMs: videos.MaxDurationMs + 1, SizeBytes: 100,
	}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("duration > 180s = %v, want ErrValidation", err)
	}
	if _, _, err := f.svc.CreateUpload(ctx, f.client, videos.CreateVideoInput{
		ID: uuid.NewString(), ContentType: "video/mp4", DurationMs: 5000, SizeBytes: videos.MaxSizeBytes + 1,
	}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("size > 500MB = %v, want ErrValidation", err)
	}

	// Valid .mov upload (R-V1) + idempotent repeat + conflict on mismatch.
	movID := uuid.NewString()
	payload := []byte("quicktime-demo-payload")
	res, created, err := f.svc.CreateUpload(ctx, f.client, videos.CreateVideoInput{
		ID:          movID,
		ContentType: "video/quicktime",
		DurationMs:  12000,
		SizeBytes:   int64(len(payload)),
	})
	if err != nil {
		t.Fatalf("CreateUpload mov: %v", err)
	}
	if !created || res.Video.Status != "pending" || res.Video.ContentType != "video/quicktime" {
		t.Fatalf("unexpected create upload result: %+v created=%v", res, created)
	}
	vUUID, _ := db.ParseUUID(movID)
	vRow, err := q.GetVideoByID(ctx, vUUID)
	if err != nil {
		t.Fatalf("GetVideoByID: %v", err)
	}
	if !strings.HasSuffix(vRow.StoragePath, ".mov") {
		t.Fatalf("mov storage path = %q, want .mov suffix", vRow.StoragePath)
	}

	// Idempotent repeat returns created=false.
	_, created2, err := f.svc.CreateUpload(ctx, f.client, videos.CreateVideoInput{
		ID:          movID,
		ContentType: "video/quicktime",
		DurationMs:  12000,
		SizeBytes:   int64(len(payload)),
	})
	if err != nil || created2 {
		t.Fatalf("idempotent CreateUpload = created:%v err:%v, want false/nil", created2, err)
	}
	// Mismatched metadata returns ErrConflict.
	if _, _, err := f.svc.CreateUpload(ctx, f.client, videos.CreateVideoInput{
		ID:          movID,
		ContentType: "video/quicktime",
		DurationMs:  9000,
		SizeBytes:   int64(len(payload)),
	}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("mismatched CreateUpload = %v, want ErrConflict", err)
	}

	// Complete fails before object exists (R-V2) and download fails while pending (R-V4).
	if _, err := f.svc.CompleteUpload(ctx, f.client, movID); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("CompleteUpload missing object = %v, want ErrValidation", err)
	}
	if _, err := f.svc.DownloadURL(ctx, f.coach, movID); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("DownloadURL pending = %v, want ErrConflict", err)
	}

	// Upload wrong size -> CompleteUpload fails with ErrValidation.
	f.writeObject(t, vRow.StoragePath, []byte("short"))
	if _, err := f.svc.CompleteUpload(ctx, f.client, movID); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("CompleteUpload wrong size = %v, want ErrValidation", err)
	}

	// Upload exact size -> CompleteUpload succeeds, idempotent repeat stays ready.
	f.writeObject(t, vRow.StoragePath, payload)
	doneView, err := f.svc.CompleteUpload(ctx, f.client, movID)
	if err != nil || doneView.Status != "ready" {
		t.Fatalf("CompleteUpload = %+v, %v", doneView, err)
	}
	doneView2, err := f.svc.CompleteUpload(ctx, f.client, movID)
	if err != nil || doneView2.Status != "ready" {
		t.Fatalf("CompleteUpload repeat = %+v, %v", doneView2, err)
	}

	// DownloadURL works for client, coach, assistant; unrelated coach gets 404 (R-V4, R-X4).
	for _, actor := range []db.Actor{f.client, f.coach, f.assistant} {
		dl, err := f.svc.DownloadURL(ctx, actor, movID)
		if err != nil || dl.URL == "" {
			t.Fatalf("DownloadURL(%s) = %+v, %v", actor.DisplayName, dl, err)
		}
	}
	if _, err := f.svc.DownloadURL(ctx, f.otherCoach, movID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("DownloadURL(otherCoach) = %v, want ErrNotFound", err)
	}
}

func TestVideosService_ThreadsCommentsDraftsAndRetention_R_V3_R_V5_R_V6_R_V7(t *testing.T) {
	t.Parallel()
	f, q := setupVideosFixture(t)
	ctx := context.Background()
	linkID := db.UUIDString(f.link.ID)
	aiLinkID := db.UUIDString(f.aiLink.ID)

	// Helper to register & optionally complete a video.
	mkVideo := func(owner db.Actor, ct string, dur int32, complete bool) string {
		t.Helper()
		id := uuid.NewString()
		data := []byte("video-bytes-" + id)
		_, _, err := f.svc.CreateUpload(ctx, owner, videos.CreateVideoInput{
			ID: id, ContentType: ct, DurationMs: dur, SizeBytes: int64(len(data)),
		})
		if err != nil {
			t.Fatalf("CreateUpload: %v", err)
		}
		if complete {
			u, _ := db.ParseUUID(id)
			row, _ := q.GetVideoByID(ctx, u)
			f.writeObject(t, row.StoragePath, data)
			if _, err := f.svc.CompleteUpload(ctx, owner, id); err != nil {
				t.Fatalf("CompleteUpload: %v", err)
			}
		}
		return id
	}

	v1 := mkVideo(f.client, "video/mp4", 4000, true)
	v2 := mkVideo(f.client, "video/quicktime", 5000, false) // pending allowed in R-V3
	aiVid := mkVideo(f.aiClient, "video/mp4", 3000, true)

	// >5 clips rejected, duplicate video rejected, foreign video rejected.
	if _, _, err := f.svc.CreateThread(ctx, f.client, linkID, videos.CreateThreadInput{
		ID: uuid.NewString(), VideoIDs: []string{v1, v1}, Question: "dup",
	}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("duplicate video_ids = %v, want ErrValidation", err)
	}
	if _, _, err := f.svc.CreateThread(ctx, f.client, linkID, videos.CreateThreadInput{
		ID: uuid.NewString(), VideoIDs: []string{aiVid}, Question: "foreign",
	}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("foreign video_id = %v, want ErrValidation", err)
	}
	if _, _, err := f.svc.CreateThread(ctx, f.client, linkID, videos.CreateThreadInput{
		ID: uuid.NewString(), VideoIDs: []string{v1, v2, uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()},
	}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("6 video_ids = %v, want ErrValidation", err)
	}

	// Open thread with 1 ready + 1 pending clip (R-V3).
	threadID := uuid.NewString()
	th, created, err := f.svc.CreateThread(ctx, f.client, linkID, videos.CreateThreadInput{
		ID:       threadID,
		VideoIDs: []string{v1, v2},
		Question: "Check my squat depth",
	})
	if err != nil || !created || th.Status != "open" || len(th.Videos) != 2 {
		t.Fatalf("CreateThread = %+v created=%v err=%v", th, created, err)
	}
	// Idempotent repeat returns created=false.
	_, created2, err := f.svc.CreateThread(ctx, f.client, linkID, videos.CreateThreadInput{
		ID:       threadID,
		VideoIDs: []string{v1, v2},
		Question: "Check my squat depth",
	})
	if err != nil || created2 {
		t.Fatalf("idempotent CreateThread = created:%v err:%v", created2, err)
	}

	// Open a second thread on AI coach link (supervised by Sara) to test ListAllThreads.
	f.clk.Advance(time.Minute)
	aiThread, _, err := f.svc.CreateThread(ctx, f.aiClient, aiLinkID, videos.CreateThreadInput{
		ID:       uuid.NewString(),
		VideoIDs: []string{aiVid},
		Question: "Deadlift lockout?",
	})
	if err != nil {
		t.Fatalf("CreateThread aiClient: %v", err)
	}

	// Client cannot post timestamped comment (R-X3).
	ts1500 := int32(1500)
	if _, _, _, err := f.svc.PostComment(ctx, f.client, threadID, videos.PostCommentInput{
		VideoID: v1, TimestampMs: &ts1500, Body: "At 1.5s",
	}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("client timestamp comment = %v, want ErrForbidden", err)
	}

	// Timestamp beyond video duration rejected (R-V5).
	tsTooBig := int32(9999)
	if _, _, _, err := f.svc.PostComment(ctx, f.coach, threadID, videos.PostCommentInput{
		VideoID: v1, TimestampMs: &tsTooBig, Body: "Too late",
	}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("timestamp > duration = %v, want ErrValidation", err)
	}

	// Assistant comment becomes a pending draft (R-D1), second comment supersedes first (R-D2).
	_, draft1, _, err := f.svc.PostComment(ctx, f.assistant, threadID, videos.PostCommentInput{
		VideoID: v1, TimestampMs: &ts1500, Body: "Draft 1", DraftRationale: "initial",
	})
	if err != nil || draft1 == nil || draft1.Kind != "video_comment" {
		t.Fatalf("assistant comment draft1 = %+v, %v", draft1, err)
	}
	_, draft2, _, err := f.svc.PostComment(ctx, f.assistant, threadID, videos.PostCommentInput{
		VideoID: v1, TimestampMs: &ts1500, Body: "Draft 2", DraftRationale: "refined",
	})
	if err != nil || draft2 == nil {
		t.Fatalf("assistant comment draft2 = %+v, %v", draft2, err)
	}
	// Approve draft2 with edits -> sets thread answered (R-V6) and provenance edited_before_approval=true (R-D3).
	editedPayload, _ := json.Marshal(map[string]any{
		"video_id":     v1,
		"timestamp_ms": 1500,
		"body":         "Brace harder at the bottom",
	})
	approved, err := f.draftsSvc.Approve(ctx, f.coach, draft2.ID, editedPayload)
	if err != nil {
		t.Fatalf("approve video comment draft: %v", err)
	}
	if approved.Draft.Status != "approved" {
		t.Fatalf("approved draft status = %q", approved.Draft.Status)
	}

	afterApprove, err := f.svc.GetThread(ctx, f.client, threadID)
	if err != nil {
		t.Fatalf("GetThread after approve: %v", err)
	}
	if afterApprove.Status != "answered" || len(afterApprove.Comments) != 1 {
		t.Fatalf("thread after coach-side comment = status:%s comments:%d", afterApprove.Status, len(afterApprove.Comments))
	}
	if afterApprove.Comments[0].Provenance.Label != "Drafted by AI, edited and approved by Sara" {
		t.Fatalf("comment provenance label = %q", afterApprove.Comments[0].Provenance.Label)
	}

	// ListAllThreads: coach sees both own answered thread and supervised open thread, with open (waiting) FIRST.
	if _, err := f.svc.ListAllThreads(ctx, f.client, "", "", 50); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("client ListAllThreads = %v, want ErrForbidden", err)
	}
	allForSara, err := f.svc.ListAllThreads(ctx, f.coach, "", "", 50)
	if err != nil {
		t.Fatalf("ListAllThreads(Sara): %v", err)
	}
	if len(allForSara.Items) != 2 {
		t.Fatalf("ListAllThreads(Sara) count = %d, want 2", len(allForSara.Items))
	}
	if allForSara.Items[0].ID != aiThread.ID || allForSara.Items[0].Status != "open" {
		t.Fatalf("first thread should be open aiThread, got %+v", allForSara.Items[0])
	}
	if allForSara.Items[1].ID != threadID || allForSara.Items[1].Status != "answered" {
		t.Fatalf("second thread should be answered threadID, got %+v", allForSara.Items[1])
	}
	// Cursor pagination on ListAllThreads (limit=1) + admin visibility.
	p1, err := f.svc.ListAllThreads(ctx, f.coach, "", "", 1)
	if err != nil || len(p1.Items) != 1 || p1.NextCursor == nil {
		t.Fatalf("ListAllThreads page1 = %+v, %v", p1, err)
	}
	p2, err := f.svc.ListAllThreads(ctx, f.coach, "", *p1.NextCursor, 1)
	if err != nil || len(p2.Items) != 1 || p2.Items[0].ID != threadID {
		t.Fatalf("ListAllThreads page2 = %+v, %v", p2, err)
	}
	adminAll, err := f.svc.ListAllThreads(ctx, f.admin, "", "", 50)
	if err != nil || len(adminAll.Items) != 2 {
		t.Fatalf("ListAllThreads(admin) = %+v, %v", adminAll, err)
	}
	// Per-link ListThreads + status filter + cursor pagination.
	linkList, err := f.svc.ListThreads(ctx, f.client, linkID, "answered", "", 10)
	if err != nil || len(linkList.Items) != 1 || linkList.Items[0].ID != threadID {
		t.Fatalf("ListThreads(answered) = %+v, %v", linkList, err)
	}
	if _, err := f.svc.ListThreads(ctx, f.client, linkID, "bogus", "", 10); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("ListThreads invalid status = %v, want ErrValidation", err)
	}
	if _, err := f.svc.ListThreads(ctx, f.otherCoach, linkID, "", "", 10); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("ListThreads unrelated coach = %v, want ErrNotFound", err)
	}
	// Filter by status=open.
	openOnly, err := f.svc.ListAllThreads(ctx, f.coach, "open", "", 50)
	if err != nil || len(openOnly.Items) != 1 || openOnly.Items[0].ID != aiThread.ID {
		t.Fatalf("ListAllThreads(open) = %+v, %v", openOnly, err)
	}
	// Other coach sees none.
	otherThreads, err := f.svc.ListAllThreads(ctx, f.otherCoach, "", "", 50)
	if err != nil || len(otherThreads.Items) != 0 {
		t.Fatalf("ListAllThreads(otherCoach) = %+v, %v", otherThreads, err)
	}

	// Client posts general reply without timestamp.
	reply, _, createdReply, err := f.svc.PostComment(ctx, f.client, threadID, videos.PostCommentInput{
		ID:   uuid.NewString(),
		Body: "Thanks Sara, will try next session!",
	})
	if err != nil || !createdReply || reply.TimestampMs != nil || reply.VideoID != nil {
		t.Fatalf("client general reply = %+v created=%v err=%v", reply, createdReply, err)
	}

	// Assistant creates another draft before thread is closed; closing thread causes approval to 409 (R-D4).
	_, draftBeforeClose, _, err := f.svc.PostComment(ctx, f.assistant, threadID, videos.PostCommentInput{
		Body: "Late draft",
	})
	if err != nil || draftBeforeClose == nil {
		t.Fatalf("assistant draft before close: %v", err)
	}
	// Assistant cannot close thread.
	if _, err := f.svc.CloseThread(ctx, f.assistant, threadID); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("assistant CloseThread = %v, want ErrForbidden", err)
	}
	closed, err := f.svc.CloseThread(ctx, f.client, threadID)
	if err != nil || closed.Status != "closed" {
		t.Fatalf("CloseThread = %+v, %v", closed, err)
	}
	// Closed thread rejects new comments and draft approval (R-D4).
	if _, _, _, err := f.svc.PostComment(ctx, f.coach, threadID, videos.PostCommentInput{Body: "After close"}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("PostComment closed = %v, want ErrConflict", err)
	}
	if _, err := f.draftsSvc.Approve(ctx, f.coach, draftBeforeClose.ID, nil); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("Approve draft on closed thread = %v, want ErrConflict", err)
	}

	// R-V7: Advance 181 days and run DeleteExpiredVideos -> videos deleted, 410 on download, comments preserved.
	f.clk.Advance(181 * 24 * time.Hour)
	deletedCount, err := f.svc.DeleteExpiredVideos(ctx)
	if err != nil || deletedCount != 3 {
		t.Fatalf("DeleteExpiredVideos = %d, %v (want 3)", deletedCount, err)
	}
	// Idempotent second run deletes 0.
	deletedAgain, err := f.svc.DeleteExpiredVideos(ctx)
	if err != nil || deletedAgain != 0 {
		t.Fatalf("DeleteExpiredVideos second run = %d, %v (want 0)", deletedAgain, err)
	}
	if _, err := f.svc.DownloadURL(ctx, f.client, v1); !errors.Is(err, domain.ErrExpired) {
		t.Fatalf("DownloadURL expired = %v, want ErrExpired", err)
	}
	preserved, err := f.svc.GetThread(ctx, f.client, threadID)
	if err != nil {
		t.Fatalf("GetThread after retention delete: %v", err)
	}
	if len(preserved.Comments) != 2 {
		t.Fatalf("comments preserved = %d, want 2", len(preserved.Comments))
	}
	if preserved.Videos[0].Status != "deleted" || preserved.Videos[1].Status != "deleted" {
		t.Fatalf("expected deleted video statuses, got %+v", preserved.Videos)
	}

	// Ensure unused import provenance is exercised cleanly via direct publish check.
	_ = provenance.Direct(f.coach)
}
