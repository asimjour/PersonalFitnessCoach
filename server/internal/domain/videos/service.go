package videos

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/access"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/clock"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/db"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/drafts"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/events"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/messages"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/provenance"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/storage"
)

const (
	MaxDurationMs   = 180000
	MaxSizeBytes    = 524288000 // 500 MiB (R-V1)
	MaxThreadVideos = 5
	RetentionWindow = 180 * 24 * time.Hour // R-V7
)

// VideoView is the API representation of one uploaded video clip.
type VideoView struct {
	ID           string    `json:"id"`
	LinkID       string    `json:"link_id"`
	ContentType  string    `json:"content_type"`
	DurationMs   int32     `json:"duration_ms"`
	SizeBytes    int64     `json:"size_bytes"`
	Status       string    `json:"status"`
	SessionLogID *string   `json:"session_log_id"`
	ExerciseID   *string   `json:"exercise_id"`
	CreatedAt    time.Time `json:"created_at"`
}

// CreateUploadResult is returned by POST /v1/videos (R-V1).
type CreateUploadResult struct {
	Video  VideoView            `json:"video"`
	Upload storage.SignedUpload `json:"upload"`
}

// CommentView is one comment inside a video thread (R-V5, R-V6).
type CommentView struct {
	ID          string                `json:"id"`
	ThreadID    string                `json:"thread_id"`
	VideoID     *string               `json:"video_id"`
	TimestampMs *int32                `json:"timestamp_ms"`
	Body        string                `json:"body"`
	Provenance  provenance.Provenance `json:"provenance"`
	CreatedAt   time.Time             `json:"created_at"`
}

// ThreadView is one video feedback thread with its clips and comments (R-V3).
type ThreadView struct {
	ID        string        `json:"id"`
	LinkID    string        `json:"link_id"`
	Question  string        `json:"question"`
	Status    string        `json:"status"`
	Videos    []VideoView   `json:"videos"`
	Comments  []CommentView `json:"comments"`
	CreatedAt time.Time     `json:"created_at"`
}

// ThreadPage is a cursor-paginated page of video threads.
type ThreadPage struct {
	Items      []ThreadView `json:"items"`
	NextCursor *string      `json:"next_cursor"`
}

// CreateVideoInput holds parameters for POST /v1/videos (R-V1).
type CreateVideoInput struct {
	ID           string
	ContentType  string
	DurationMs   int32
	SizeBytes    int64
	SessionLogID string
	ExerciseID   string
}

// CreateThreadInput holds parameters for POST /v1/links/{link_id}/video-threads (R-V3).
type CreateThreadInput struct {
	ID       string
	VideoIDs []string
	Question string
}

// PostCommentInput holds parameters for POST /v1/video-threads/{id}/comments (R-V5, R-V6).
type PostCommentInput struct {
	ID             string
	VideoID        string
	TimestampMs    *int32
	Body           string
	DraftRationale string
}

type commentDraftPayload struct {
	VideoID     string `json:"video_id,omitempty"`
	TimestampMs *int32 `json:"timestamp_ms,omitempty"`
	Body        string `json:"body"`
}

// Service implements video upload/download, video feedback threads, comments, and retention (R-V1 to R-V7).
type Service struct {
	pool       *pgxpool.Pool
	clock      clock.Clock
	store      storage.Store
	dispatcher *events.Dispatcher
}

// NewService creates a videos domain service.
func NewService(pool *pgxpool.Pool, clk clock.Clock, store storage.Store, dispatcher *events.Dispatcher) *Service {
	return &Service{
		pool:       pool,
		clock:      clk,
		store:      store,
		dispatcher: dispatcher,
	}
}

// CreateUpload registers a pending video upload and returns a signed upload URL valid 1h (R-V1, R-I1).
func (s *Service) CreateUpload(ctx context.Context, caller db.Actor, in CreateVideoInput) (CreateUploadResult, bool, error) {
	if caller.Kind != db.ActorKindHuman || caller.Role != db.ActorRoleClient {
		return CreateUploadResult{}, false, fmt.Errorf("%w: only clients can upload videos", domain.ErrForbidden)
	}
	videoID, err := db.ParseUUID(in.ID)
	if err != nil {
		return CreateUploadResult{}, false, domain.ValidationError("id", "valid device-generated UUID is required")
	}
	contentType := strings.TrimSpace(in.ContentType)
	var ext string
	switch contentType {
	case "video/mp4":
		ext = ".mp4"
	case "video/quicktime":
		ext = ".mov"
	default:
		return CreateUploadResult{}, false, domain.ValidationError("content_type", "must be video/mp4 or video/quicktime")
	}
	if in.DurationMs < 1 || in.DurationMs > MaxDurationMs {
		return CreateUploadResult{}, false, domain.ValidationError("duration_ms", "must be between 1 and 180000")
	}
	if in.SizeBytes < 1 || in.SizeBytes > MaxSizeBytes {
		return CreateUploadResult{}, false, domain.ValidationError("size_bytes", "must be between 1 and 524288000")
	}

	var sessionLogID pgtype.UUID
	if trimmed := strings.TrimSpace(in.SessionLogID); trimmed != "" {
		parsed, err := db.ParseUUID(trimmed)
		if err != nil {
			return CreateUploadResult{}, false, domain.ValidationError("session_log_id", "invalid UUID")
		}
		sessionLogID = parsed
	}
	var exerciseID pgtype.UUID
	if trimmed := strings.TrimSpace(in.ExerciseID); trimmed != "" {
		parsed, err := db.ParseUUID(trimmed)
		if err != nil {
			return CreateUploadResult{}, false, domain.ValidationError("exercise_id", "invalid UUID")
		}
		exerciseID = parsed
	}

	now := s.clock.Now().UTC()
	nowTS := db.Timestamptz(now)
	var row db.Video
	var created bool

	err = db.InTx(ctx, s.pool, func(q *db.Queries) error {
		link, txErr := q.GetActiveLinkByClient(ctx, caller.ID)
		if txErr != nil {
			if errors.Is(txErr, pgx.ErrNoRows) {
				return fmt.Errorf("%w: client has no active coaching link", domain.ErrConflict)
			}
			return fmt.Errorf("load active link: %w", txErr)
		}

		// R-I1: idempotency check by device-generated video id.
		existing, existErr := q.GetVideoByID(ctx, videoID)
		if existErr == nil {
			if existing.OwnerID != caller.ID ||
				existing.CoachClientID != link.ID ||
				existing.ContentType != contentType ||
				existing.DurationMs != in.DurationMs ||
				existing.SizeBytes != in.SizeBytes ||
				existing.SessionLogID != sessionLogID ||
				existing.ExerciseID != exerciseID {
				return fmt.Errorf("%w: video id exists with different metadata", domain.ErrConflict)
			}
			row = existing
			created = false
			return nil
		}
		if !errors.Is(existErr, pgx.ErrNoRows) {
			return fmt.Errorf("check existing video: %w", existErr)
		}

		storagePath := fmt.Sprintf("videos/%s/%s%s", db.UUIDString(link.ID), db.UUIDString(videoID), ext)
		v, txErr := q.CreateVideo(ctx, db.CreateVideoParams{
			ID:            videoID,
			OwnerID:       caller.ID,
			CoachClientID: link.ID,
			StoragePath:   storagePath,
			ContentType:   contentType,
			DurationMs:    in.DurationMs,
			SizeBytes:     in.SizeBytes,
			SessionLogID:  sessionLogID,
			ExerciseID:    exerciseID,
			CreatedAt:     nowTS,
		})
		if txErr != nil {
			return fmt.Errorf("create video: %w", txErr)
		}
		row = v
		created = true
		return nil
	})
	if err != nil {
		return CreateUploadResult{}, false, err
	}

	signed, err := s.store.SignedUploadURL(ctx, row.StoragePath, row.ContentType, row.SizeBytes, now)
	if err != nil {
		return CreateUploadResult{}, false, fmt.Errorf("sign upload url: %w", err)
	}
	return CreateUploadResult{
		Video:  toVideoView(row),
		Upload: signed,
	}, created, nil
}

// CompleteUpload verifies the uploaded object exists and matches size_bytes, sets status=ready, and emits video.ready (R-V2).
func (s *Service) CompleteUpload(ctx context.Context, caller db.Actor, videoIDStr string) (VideoView, error) {
	videoID, err := db.ParseUUID(videoIDStr)
	if err != nil {
		return VideoView{}, domain.ErrNotFound
	}

	q := db.New(s.pool)
	row, err := q.GetVideoByID(ctx, videoID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return VideoView{}, domain.ErrNotFound
		}
		return VideoView{}, fmt.Errorf("load video: %w", err)
	}
	if _, err := access.Check(ctx, q, caller, row.CoachClientID, access.ActionUploadVideo); err != nil {
		return VideoView{}, err
	}
	if row.OwnerID != caller.ID {
		return VideoView{}, fmt.Errorf("%w: only the video owner can complete upload", domain.ErrForbidden)
	}
	if row.Status == db.VideoStatusReady {
		return toVideoView(row), nil
	}
	if row.Status != db.VideoStatusPending {
		return VideoView{}, fmt.Errorf("%w: video is %s", domain.ErrConflict, row.Status)
	}

	info, err := s.store.Stat(ctx, row.StoragePath)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			return VideoView{}, domain.ValidationError("upload", "uploaded object not found in storage")
		}
		return VideoView{}, fmt.Errorf("stat uploaded video: %w", err)
	}
	if info.SizeBytes != row.SizeBytes {
		return VideoView{}, domain.ValidationErrorf("size_bytes", "uploaded size %d does not match declared size %d", info.SizeBytes, row.SizeBytes)
	}

	nowTS := db.Timestamptz(s.clock.Now().UTC())
	var updated db.Video
	var emitted []db.InsertEventRow

	err = db.InTx(ctx, s.pool, func(txQ *db.Queries) error {
		u, txErr := txQ.UpdateVideoStatus(ctx, db.UpdateVideoStatusParams{
			ID:        row.ID,
			Status:    db.VideoStatusReady,
			UpdatedAt: nowTS,
		})
		if txErr != nil {
			return fmt.Errorf("mark video ready: %w", txErr)
		}
		ev, txErr := events.Append(ctx, txQ, s.clock, events.NewEvent{
			Type:        events.TypeVideoReady,
			LinkID:      row.CoachClientID,
			ActorID:     caller.ID,
			SubjectType: "video",
			SubjectID:   row.ID,
			Payload:     map[string]any{},
		})
		if txErr != nil {
			return txErr
		}
		updated = u
		emitted = append(emitted, ev)
		return nil
	})
	if err != nil {
		return VideoView{}, err
	}

	s.dispatcher.Dispatch(ctx, emitted)
	return toVideoView(updated), nil
}

// DownloadURL returns a 15-minute signed download URL for any authorized relation on the link, including agents (R-V4).
func (s *Service) DownloadURL(ctx context.Context, caller db.Actor, videoIDStr string) (storage.SignedDownload, error) {
	videoID, err := db.ParseUUID(videoIDStr)
	if err != nil {
		return storage.SignedDownload{}, domain.ErrNotFound
	}
	q := db.New(s.pool)
	row, err := q.GetVideoByID(ctx, videoID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return storage.SignedDownload{}, domain.ErrNotFound
		}
		return storage.SignedDownload{}, fmt.Errorf("load video: %w", err)
	}
	if _, err := access.Check(ctx, q, caller, row.CoachClientID, access.ActionReadLink); err != nil {
		return storage.SignedDownload{}, err
	}
	switch row.Status {
	case db.VideoStatusReady:
		return s.store.SignedDownloadURL(ctx, row.StoragePath, row.ContentType, s.clock.Now().UTC())
	case db.VideoStatusDeleted:
		return storage.SignedDownload{}, fmt.Errorf("%w: video expired and was deleted", domain.ErrExpired)
	default:
		return storage.SignedDownload{}, fmt.Errorf("%w: video is not ready (status=%s)", domain.ErrConflict, row.Status)
	}
}

// CreateThread opens a video feedback thread (1..5 videos, idempotent by id) and posts a video_thread message (R-V3, R-I1).
func (s *Service) CreateThread(ctx context.Context, caller db.Actor, linkIDStr string, in CreateThreadInput) (ThreadView, bool, error) {
	linkID, err := db.ParseUUID(linkIDStr)
	if err != nil {
		return ThreadView{}, false, domain.ErrNotFound
	}
	threadID, err := db.ParseUUID(in.ID)
	if err != nil {
		return ThreadView{}, false, domain.ValidationError("id", "valid device-generated UUID is required")
	}
	if len(in.VideoIDs) < 1 || len(in.VideoIDs) > MaxThreadVideos {
		return ThreadView{}, false, domain.ValidationError("video_ids", "must contain between 1 and 5 video UUIDs")
	}
	question := strings.TrimSpace(in.Question)
	if len(question) > 4000 {
		return ThreadView{}, false, domain.ValidationError("question", "must be at most 4000 characters")
	}

	videoUUIDs := make([]pgtype.UUID, 0, len(in.VideoIDs))
	seen := make(map[string]struct{}, len(in.VideoIDs))
	for i, rawID := range in.VideoIDs {
		u, err := db.ParseUUID(rawID)
		if err != nil {
			return ThreadView{}, false, domain.ValidationError(fmt.Sprintf("video_ids[%d]", i), "invalid UUID")
		}
		key := db.UUIDString(u)
		if _, dup := seen[key]; dup {
			return ThreadView{}, false, domain.ValidationError(fmt.Sprintf("video_ids[%d]", i), "duplicate video_id")
		}
		seen[key] = struct{}{}
		videoUUIDs = append(videoUUIDs, u)
	}

	nowTS := db.Timestamptz(s.clock.Now().UTC())
	var out ThreadView
	var created bool
	var emitted []db.InsertEventRow

	err = db.InTx(ctx, s.pool, func(q *db.Queries) error {
		if _, txErr := access.Check(ctx, q, caller, linkID, access.ActionUploadVideo); txErr != nil {
			return txErr
		}

		// R-I1: idempotency check by device-generated thread id.
		existing, existErr := q.GetVideoThreadByID(ctx, threadID)
		if existErr == nil {
			if existing.CoachClientID != linkID || existing.Question != question {
				return fmt.Errorf("%w: video thread id exists with different content", domain.ErrConflict)
			}
			existingVids, vErr := q.ListVideosByThreadID(ctx, threadID)
			if vErr != nil {
				return fmt.Errorf("load existing thread videos: %w", vErr)
			}
			if len(existingVids) != len(videoUUIDs) {
				return fmt.Errorf("%w: video thread id exists with different video_ids", domain.ErrConflict)
			}
			for i, ev := range existingVids {
				if ev.ID != videoUUIDs[i] {
					return fmt.Errorf("%w: video thread id exists with different video_ids", domain.ErrConflict)
				}
			}
			tv, hErr := hydrateThread(ctx, q, existing)
			if hErr != nil {
				return hErr
			}
			out = tv
			created = false
			return nil
		}
		if !errors.Is(existErr, pgx.ErrNoRows) {
			return fmt.Errorf("check existing thread: %w", existErr)
		}

		// R-V3: verify all videos belong to caller on this link (may still be pending).
		vids := make([]db.Video, 0, len(videoUUIDs))
		for _, vidID := range videoUUIDs {
			v, vErr := q.GetVideoByID(ctx, vidID)
			if vErr != nil {
				if errors.Is(vErr, pgx.ErrNoRows) {
					return domain.ValidationErrorf("video_ids", "video %s not found", db.UUIDString(vidID))
				}
				return fmt.Errorf("load thread video: %w", vErr)
			}
			if v.OwnerID != caller.ID || v.CoachClientID != linkID {
				return domain.ValidationErrorf("video_ids", "video %s does not belong to this link", db.UUIDString(vidID))
			}
			vids = append(vids, v)
		}

		threadRow, txErr := q.CreateVideoThread(ctx, db.CreateVideoThreadParams{
			ID:            threadID,
			CoachClientID: linkID,
			Question:      question,
			CreatedAt:     nowTS,
		})
		if txErr != nil {
			return fmt.Errorf("create video thread: %w", txErr)
		}
		for i, vidID := range videoUUIDs {
			if txErr = q.AddVideoToThread(ctx, db.AddVideoToThreadParams{
				ThreadID: threadRow.ID,
				VideoID:  vidID,
				Position: int32(i + 1),
			}); txErr != nil {
				return fmt.Errorf("attach video to thread: %w", txErr)
			}
		}

		if txErr = q.TouchActorLastActive(ctx, db.TouchActorLastActiveParams{
			ID:        caller.ID,
			UpdatedAt: nowTS,
		}); txErr != nil {
			return fmt.Errorf("touch client last_active_at: %w", txErr)
		}

		// R-V3: post a video_thread message in the conversation.
		msgBody := question
		if msgBody == "" {
			msgBody = "Shared training video"
		}
		_, msgEvs, txErr := messages.PostRefTx(ctx, q, s.clock, linkID, db.MessageKindVideoThread, msgBody, threadRow.ID, provenance.Direct(caller))
		if txErr != nil {
			return txErr
		}
		emitted = append(emitted, msgEvs...)

		ev, txErr := events.Append(ctx, q, s.clock, events.NewEvent{
			Type:        events.TypeVideoThreadOpened,
			LinkID:      linkID,
			ActorID:     caller.ID,
			SubjectType: "video_thread",
			SubjectID:   threadRow.ID,
			Payload: map[string]any{
				"video_count":  len(vids),
				"has_question": question != "",
			},
		})
		if txErr != nil {
			return txErr
		}
		emitted = append(emitted, ev)

		vViews := make([]VideoView, 0, len(vids))
		for _, v := range vids {
			vViews = append(vViews, toVideoView(v))
		}
		out = ThreadView{
			ID:        db.UUIDString(threadRow.ID),
			LinkID:    db.UUIDString(threadRow.CoachClientID),
			Question:  threadRow.Question,
			Status:    string(threadRow.Status),
			Videos:    vViews,
			Comments:  []CommentView{},
			CreatedAt: threadRow.CreatedAt.Time.UTC(),
		}
		created = true
		return nil
	})
	if err != nil {
		return ThreadView{}, false, err
	}

	s.dispatcher.Dispatch(ctx, emitted)
	return out, created, nil
}

// ListThreads lists video threads for a link filtered by optional status.
func (s *Service) ListThreads(ctx context.Context, caller db.Actor, linkIDStr, statusFilter, cursor string, limit int) (ThreadPage, error) {
	linkID, err := db.ParseUUID(linkIDStr)
	if err != nil {
		return ThreadPage{}, domain.ErrNotFound
	}
	pageSize, err := domain.NormalizeLimit(limit, 50, 200)
	if err != nil {
		return ThreadPage{}, err
	}

	var statusParam db.NullThreadStatus
	if st := strings.TrimSpace(statusFilter); st != "" {
		switch db.ThreadStatus(st) {
		case db.ThreadStatusOpen, db.ThreadStatusAnswered, db.ThreadStatusClosed:
			statusParam = db.NullThreadStatus{ThreadStatus: db.ThreadStatus(st), Valid: true}
		default:
			return ThreadPage{}, domain.ValidationError("status", "must be open, answered, or closed")
		}
	}

	q := db.New(s.pool)
	if _, err := access.Check(ctx, q, caller, linkID, access.ActionReadLink); err != nil {
		return ThreadPage{}, err
	}

	params := db.ListVideoThreadsByLinkParams{
		CoachClientID: linkID,
		Limit:         int32(pageSize + 1),
		Status:        statusParam,
	}
	if cursor != "" {
		var c domain.TimeIDCursor
		if err := domain.DecodeCursor(cursor, &c); err != nil {
			return ThreadPage{}, err
		}
		id, err := db.ParseUUID(c.ID)
		if err != nil {
			return ThreadPage{}, domain.ValidationError("cursor", "invalid cursor id")
		}
		params.CursorCreatedAt = db.Timestamptz(c.Time)
		params.CursorID = id
	}

	rows, err := q.ListVideoThreadsByLink(ctx, params)
	if err != nil {
		return ThreadPage{}, fmt.Errorf("list video threads: %w", err)
	}

	var nextCursor *string
	if len(rows) > pageSize {
		rows = rows[:pageSize]
		last := rows[len(rows)-1]
		enc, err := domain.EncodeCursor(domain.TimeIDCursor{
			Time: last.CreatedAt.Time.UTC(),
			ID:   db.UUIDString(last.ID),
		})
		if err != nil {
			return ThreadPage{}, err
		}
		nextCursor = &enc
	}

	items := make([]ThreadView, 0, len(rows))
	for _, r := range rows {
		tv, err := hydrateThread(ctx, q, r)
		if err != nil {
			return ThreadPage{}, err
		}
		items = append(items, tv)
	}
	return ThreadPage{Items: items, NextCursor: nextCursor}, nil
}

type allThreadsCursor struct {
	Rank int32     `json:"r"`
	Time time.Time `json:"t"`
	ID   string    `json:"i"`
}

func threadStatusRank(st db.ThreadStatus) int32 {
	switch st {
	case db.ThreadStatusOpen:
		return 0
	case db.ThreadStatusAnswered:
		return 1
	default:
		return 2
	}
}

// ListAllThreads lists video threads across all links visible to a coach-side caller (or admin),
// ordered waiting (open) first, then answered, then closed, newest first within each status.
func (s *Service) ListAllThreads(ctx context.Context, caller db.Actor, statusFilter, cursor string, limit int) (ThreadPage, error) {
	if caller.Role == db.ActorRoleClient {
		return ThreadPage{}, fmt.Errorf("%w: clients must list video threads via their coaching link", domain.ErrForbidden)
	}
	pageSize, err := domain.NormalizeLimit(limit, 50, 200)
	if err != nil {
		return ThreadPage{}, err
	}
	var statusParam db.NullThreadStatus
	if st := strings.TrimSpace(statusFilter); st != "" {
		switch db.ThreadStatus(st) {
		case db.ThreadStatusOpen, db.ThreadStatusAnswered, db.ThreadStatusClosed:
			statusParam = db.NullThreadStatus{ThreadStatus: db.ThreadStatus(st), Valid: true}
		default:
			return ThreadPage{}, domain.ValidationError("status", "must be open, answered, or closed")
		}
	}

	var cursorRank pgtype.Int4
	var cursorCreatedAt pgtype.Timestamptz
	var cursorID pgtype.UUID
	if cursor != "" {
		var c allThreadsCursor
		if err := domain.DecodeCursor(cursor, &c); err != nil {
			return ThreadPage{}, err
		}
		id, err := db.ParseUUID(c.ID)
		if err != nil {
			return ThreadPage{}, domain.ValidationError("cursor", "invalid cursor id")
		}
		cursorRank = pgtype.Int4{Int32: c.Rank, Valid: true}
		cursorCreatedAt = db.Timestamptz(c.Time)
		cursorID = id
	}

	q := db.New(s.pool)
	var rows []db.VideoThread
	if caller.Role == db.ActorRoleAdmin {
		rows, err = q.ListVideoThreadsForAdmin(ctx, db.ListVideoThreadsForAdminParams{
			Limit:           int32(pageSize + 1),
			Status:          statusParam,
			CursorRank:      cursorRank,
			CursorCreatedAt: cursorCreatedAt,
			CursorID:        cursorID,
		})
	} else {
		rows, err = q.ListVideoThreadsForCoachSide(ctx, db.ListVideoThreadsForCoachSideParams{
			Limit:           int32(pageSize + 1),
			ViewerID:        caller.ID,
			Status:          statusParam,
			CursorRank:      cursorRank,
			CursorCreatedAt: cursorCreatedAt,
			CursorID:        cursorID,
		})
	}
	if err != nil {
		return ThreadPage{}, fmt.Errorf("list all video threads: %w", err)
	}

	var nextCursor *string
	if len(rows) > pageSize {
		rows = rows[:pageSize]
		last := rows[len(rows)-1]
		enc, err := domain.EncodeCursor(allThreadsCursor{
			Rank: threadStatusRank(last.Status),
			Time: last.CreatedAt.Time.UTC(),
			ID:   db.UUIDString(last.ID),
		})
		if err != nil {
			return ThreadPage{}, err
		}
		nextCursor = &enc
	}

	items := make([]ThreadView, 0, len(rows))
	for _, r := range rows {
		tv, err := hydrateThread(ctx, q, r)
		if err != nil {
			return ThreadPage{}, err
		}
		items = append(items, tv)
	}
	return ThreadPage{Items: items, NextCursor: nextCursor}, nil
}

// GetThread returns one hydrated video thread with its videos and comments.
func (s *Service) GetThread(ctx context.Context, caller db.Actor, threadIDStr string) (ThreadView, error) {
	threadID, err := db.ParseUUID(threadIDStr)
	if err != nil {
		return ThreadView{}, domain.ErrNotFound
	}
	q := db.New(s.pool)
	row, err := q.GetVideoThreadByID(ctx, threadID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ThreadView{}, domain.ErrNotFound
		}
		return ThreadView{}, fmt.Errorf("load video thread: %w", err)
	}
	if _, err := access.Check(ctx, q, caller, row.CoachClientID, access.ActionReadLink); err != nil {
		return ThreadView{}, err
	}
	return hydrateThread(ctx, q, row)
}

// PostComment adds a comment to a video thread (or creates a pending video_comment draft for assistants) (R-V5, R-V6, R-D1, R-D2, R-I1).
func (s *Service) PostComment(ctx context.Context, caller db.Actor, threadIDStr string, in PostCommentInput) (CommentView, *drafts.DraftView, bool, error) {
	threadID, err := db.ParseUUID(threadIDStr)
	if err != nil {
		return CommentView{}, nil, false, domain.ErrNotFound
	}
	body := strings.TrimSpace(in.Body)
	if body == "" || len(body) > 4000 {
		return CommentView{}, nil, false, domain.ValidationError("body", "must be between 1 and 4000 characters")
	}

	var suppliedID pgtype.UUID
	hasSuppliedID := strings.TrimSpace(in.ID) != ""
	if hasSuppliedID {
		parsed, err := db.ParseUUID(in.ID)
		if err != nil {
			return CommentView{}, nil, false, domain.ValidationError("id", "must be a valid UUID")
		}
		suppliedID = parsed
	} else {
		suppliedID, _ = db.ParseUUID(uuid.NewString())
	}

	var videoID pgtype.UUID
	if trimmed := strings.TrimSpace(in.VideoID); trimmed != "" {
		parsed, err := db.ParseUUID(trimmed)
		if err != nil {
			return CommentView{}, nil, false, domain.ValidationError("video_id", "invalid UUID")
		}
		videoID = parsed
	}
	if in.TimestampMs != nil && !videoID.Valid {
		return CommentView{}, nil, false, domain.ValidationError("video_id", "is required when timestamp_ms is set")
	}
	if in.TimestampMs != nil && *in.TimestampMs < 0 {
		return CommentView{}, nil, false, domain.ValidationError("timestamp_ms", "must be >= 0")
	}

	var out CommentView
	var draftView *drafts.DraftView
	var created bool
	var emitted []db.InsertEventRow

	err = db.InTx(ctx, s.pool, func(q *db.Queries) error {
		thread, txErr := q.GetVideoThreadByIDForUpdate(ctx, threadID)
		if txErr != nil {
			if errors.Is(txErr, pgx.ErrNoRows) {
				return domain.ErrNotFound
			}
			return fmt.Errorf("load video thread: %w", txErr)
		}
		res, txErr := access.Check(ctx, q, caller, thread.CoachClientID, access.ActionPostVideoComment)
		if txErr != nil {
			return txErr
		}
		// R-X3: clients may only post general replies (no timestamp_ms or video_id).
		if res.Relation == access.RelationClient && (in.TimestampMs != nil || videoID.Valid) {
			return fmt.Errorf("%w: clients can only post general replies without timestamps", domain.ErrForbidden)
		}
		if thread.Status == db.ThreadStatusClosed {
			return fmt.Errorf("%w: cannot comment on a closed video thread", domain.ErrConflict)
		}

		// R-V5: verify video belongs to thread and timestamp <= duration_ms.
		if videoID.Valid {
			if txErr = validateThreadVideoTimestamp(ctx, q, thread.ID, videoID, in.TimestampMs); txErr != nil {
				return txErr
			}
		}

		// R-D1, R-D2: assistant comment becomes a pending draft targeting thread.ID (supersedes older pending draft on same thread).
		if res.Decision == access.Draft {
			dv, evs, txErr := drafts.CreateTx(ctx, q, s.clock, drafts.CreateTxParams{
				LinkID:    thread.CoachClientID,
				CreatedBy: caller.ID,
				Kind:      db.DraftKindVideoComment,
				TargetID:  thread.ID,
				Payload: commentDraftPayload{
					VideoID:     strings.TrimSpace(in.VideoID),
					TimestampMs: in.TimestampMs,
					Body:        body,
				},
				Rationale: in.DraftRationale,
			})
			if txErr != nil {
				return txErr
			}
			draftView = &dv
			emitted = append(emitted, evs...)
			return nil
		}

		// R-I1: idempotency check by optional comment id.
		if hasSuppliedID {
			existing, existErr := q.GetVideoCommentByID(ctx, suppliedID)
			if existErr == nil {
				if existing.ThreadID != thread.ID || existing.VideoID != videoID || existing.TimestampMs != db.NullableInt4(in.TimestampMs) || existing.Body != body || existing.AuthorID != caller.ID {
					return fmt.Errorf("%w: comment id exists with different content", domain.ErrConflict)
				}
				cv, hErr := hydrateComment(ctx, q, nil, existing)
				if hErr != nil {
					return hErr
				}
				out = cv
				created = false
				return nil
			}
			if !errors.Is(existErr, pgx.ErrNoRows) {
				return fmt.Errorf("check existing comment: %w", existErr)
			}
		}

		isCoachSide := res.Relation != access.RelationClient
		view, evs, txErr := s.postCommentTx(ctx, q, thread, suppliedID, videoID, in.TimestampMs, body, caller.ID, isCoachSide, provenance.Direct(caller))
		if txErr != nil {
			return txErr
		}
		out = view
		created = true
		emitted = append(emitted, evs...)
		return nil
	})
	if err != nil {
		return CommentView{}, nil, false, err
	}

	s.dispatcher.Dispatch(ctx, emitted)
	return out, draftView, created, nil
}

// PublishCommentDraftTx executes a video_comment draft inside the draft approval transaction (R-D3, R-D4).
func (s *Service) PublishCommentDraftTx(ctx context.Context, q *db.Queries, _ db.CoachClient, d db.Draft, payload json.RawMessage, prov provenance.Fields) (drafts.PublishResult, error) {
	if !d.TargetID.Valid {
		return drafts.PublishResult{}, fmt.Errorf("%w: draft missing target thread", domain.ErrConflict)
	}
	var p commentDraftPayload
	dec := json.NewDecoder(bytes.NewReader(payload))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return drafts.PublishResult{}, domain.ValidationErrorf("payload", "invalid payload: %v", err)
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return drafts.PublishResult{}, domain.ValidationError("payload", "unexpected trailing JSON data")
	}
	body := strings.TrimSpace(p.Body)
	if body == "" || len(body) > 4000 {
		return drafts.PublishResult{}, domain.ValidationError("body", "must be between 1 and 4000 characters")
	}
	var videoID pgtype.UUID
	if trimmed := strings.TrimSpace(p.VideoID); trimmed != "" {
		parsed, err := db.ParseUUID(trimmed)
		if err != nil {
			return drafts.PublishResult{}, domain.ValidationError("video_id", "invalid UUID")
		}
		videoID = parsed
	}
	if p.TimestampMs != nil && !videoID.Valid {
		return drafts.PublishResult{}, domain.ValidationError("video_id", "is required when timestamp_ms is set")
	}
	if p.TimestampMs != nil && *p.TimestampMs < 0 {
		return drafts.PublishResult{}, domain.ValidationError("timestamp_ms", "must be >= 0")
	}

	thread, err := q.GetVideoThreadByIDForUpdate(ctx, d.TargetID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return drafts.PublishResult{}, fmt.Errorf("%w: target video thread no longer exists", domain.ErrConflict)
		}
		return drafts.PublishResult{}, fmt.Errorf("load draft target thread: %w", err)
	}
	// R-D4: closed thread rejects approval with 409 leaving draft pending.
	if thread.Status == db.ThreadStatusClosed {
		return drafts.PublishResult{}, fmt.Errorf("%w: target video thread is closed", domain.ErrConflict)
	}
	if videoID.Valid {
		if err := validateThreadVideoTimestamp(ctx, q, thread.ID, videoID, p.TimestampMs); err != nil {
			return drafts.PublishResult{}, err
		}
	}

	commentID, _ := db.ParseUUID(uuid.NewString())
	view, evs, err := s.postCommentTx(ctx, q, thread, commentID, videoID, p.TimestampMs, body, prov.ApprovedBy, true, prov)
	if err != nil {
		return drafts.PublishResult{}, err
	}
	return drafts.PublishResult{
		PublishedID: commentID,
		Published:   view,
		Events:      evs,
	}, nil
}

func (s *Service) postCommentTx(
	ctx context.Context,
	q *db.Queries,
	thread db.VideoThread,
	commentID pgtype.UUID,
	videoID pgtype.UUID,
	timestampMs *int32,
	body string,
	eventActorID pgtype.UUID,
	isCoachSide bool,
	prov provenance.Fields,
) (CommentView, []db.InsertEventRow, error) {
	nowTS := db.Timestamptz(s.clock.Now().UTC())
	row, err := q.CreateVideoComment(ctx, db.CreateVideoCommentParams{
		ID:                   commentID,
		ThreadID:             thread.ID,
		VideoID:              videoID,
		TimestampMs:          db.NullableInt4(timestampMs),
		Body:                 body,
		AuthorID:             prov.AuthorID,
		AuthorKind:           prov.AuthorKind,
		DraftID:              prov.DraftID,
		ApprovedBy:           prov.ApprovedBy,
		EditedBeforeApproval: prov.EditedBeforeApproval,
		CreatedAt:            nowTS,
	})
	if err != nil {
		return CommentView{}, nil, fmt.Errorf("create video comment: %w", err)
	}

	var emitted []db.InsertEventRow
	// R-V6: first coach-side comment on an open thread sets status = answered.
	if isCoachSide && thread.Status == db.ThreadStatusOpen {
		if _, err := q.UpdateVideoThreadStatus(ctx, db.UpdateVideoThreadStatusParams{
			ID:        thread.ID,
			Status:    db.ThreadStatusAnswered,
			UpdatedAt: nowTS,
		}); err != nil {
			return CommentView{}, nil, fmt.Errorf("mark thread answered: %w", err)
		}
		upEv, err := events.Append(ctx, q, s.clock, events.NewEvent{
			Type:        events.TypeVideoThreadUpdated,
			LinkID:      thread.CoachClientID,
			ActorID:     eventActorID,
			SubjectType: "video_thread",
			SubjectID:   thread.ID,
			Payload:     map[string]any{"status": string(db.ThreadStatusAnswered)},
		})
		if err != nil {
			return CommentView{}, nil, err
		}
		emitted = append(emitted, upEv)
	}

	if !isCoachSide && prov.AuthorID.Valid {
		if err := q.TouchActorLastActive(ctx, db.TouchActorLastActiveParams{
			ID:        prov.AuthorID,
			UpdatedAt: nowTS,
		}); err != nil {
			return CommentView{}, nil, fmt.Errorf("touch client last_active_at: %w", err)
		}
	}

	ev, err := events.Append(ctx, q, s.clock, events.NewEvent{
		Type:        events.TypeVideoCommentPosted,
		LinkID:      thread.CoachClientID,
		ActorID:     eventActorID,
		SubjectType: "video_comment",
		SubjectID:   row.ID,
		Payload: map[string]any{
			"thread_id":     db.UUIDString(thread.ID),
			"has_timestamp": timestampMs != nil,
		},
	})
	if err != nil {
		return CommentView{}, nil, err
	}
	emitted = append(emitted, ev)

	view, err := hydrateComment(ctx, q, nil, row)
	if err != nil {
		return CommentView{}, nil, err
	}
	return view, emitted, nil
}

// CloseThread marks a video thread closed (client, coach, supervisor, admin; not assistant).
func (s *Service) CloseThread(ctx context.Context, caller db.Actor, threadIDStr string) (ThreadView, error) {
	threadID, err := db.ParseUUID(threadIDStr)
	if err != nil {
		return ThreadView{}, domain.ErrNotFound
	}
	nowTS := db.Timestamptz(s.clock.Now().UTC())
	var out ThreadView
	var emitted []db.InsertEventRow

	err = db.InTx(ctx, s.pool, func(q *db.Queries) error {
		thread, txErr := q.GetVideoThreadByIDForUpdate(ctx, threadID)
		if txErr != nil {
			if errors.Is(txErr, pgx.ErrNoRows) {
				return domain.ErrNotFound
			}
			return fmt.Errorf("load video thread: %w", txErr)
		}
		if _, txErr := access.Check(ctx, q, caller, thread.CoachClientID, access.ActionCloseVideoThread); txErr != nil {
			return txErr
		}
		if thread.Status == db.ThreadStatusClosed {
			tv, hErr := hydrateThread(ctx, q, thread)
			if hErr != nil {
				return hErr
			}
			out = tv
			return nil
		}
		updated, txErr := q.UpdateVideoThreadStatus(ctx, db.UpdateVideoThreadStatusParams{
			ID:        thread.ID,
			Status:    db.ThreadStatusClosed,
			UpdatedAt: nowTS,
		})
		if txErr != nil {
			return fmt.Errorf("close video thread: %w", txErr)
		}
		ev, txErr := events.Append(ctx, q, s.clock, events.NewEvent{
			Type:        events.TypeVideoThreadUpdated,
			LinkID:      updated.CoachClientID,
			ActorID:     caller.ID,
			SubjectType: "video_thread",
			SubjectID:   updated.ID,
			Payload:     map[string]any{"status": string(updated.Status)},
		})
		if txErr != nil {
			return txErr
		}
		emitted = append(emitted, ev)
		tv, hErr := hydrateThread(ctx, q, updated)
		if hErr != nil {
			return hErr
		}
		out = tv
		return nil
	})
	if err != nil {
		return ThreadView{}, err
	}
	s.dispatcher.Dispatch(ctx, emitted)
	return out, nil
}

// DeleteExpiredVideos removes storage objects and marks videos older than 180 days deleted (R-V7, R-T1, R-T2).
// Threads and comments are preserved. Idempotent when run repeatedly.
func (s *Service) DeleteExpiredVideos(ctx context.Context) (int, error) {
	cutoff := db.Timestamptz(s.clock.Now().UTC().Add(-RetentionWindow))
	nowTS := db.Timestamptz(s.clock.Now().UTC())
	q := db.New(s.pool)
	expired, err := q.ListExpiredVideos(ctx, db.ListExpiredVideosParams{
		CreatedAt: cutoff,
		Limit:     500,
	})
	if err != nil {
		return 0, fmt.Errorf("list expired videos: %w", err)
	}
	deleted := 0
	for _, v := range expired {
		if err := s.store.Delete(ctx, v.StoragePath); err != nil {
			return deleted, fmt.Errorf("delete expired video object %s: %w", db.UUIDString(v.ID), err)
		}
		if _, err := q.UpdateVideoStatus(ctx, db.UpdateVideoStatusParams{
			ID:        v.ID,
			Status:    db.VideoStatusDeleted,
			UpdatedAt: nowTS,
		}); err != nil {
			return deleted, fmt.Errorf("mark expired video deleted %s: %w", db.UUIDString(v.ID), err)
		}
		deleted++
	}
	return deleted, nil
}

func validateThreadVideoTimestamp(ctx context.Context, q *db.Queries, threadID, videoID pgtype.UUID, timestampMs *int32) error {
	vids, err := q.ListVideosByThreadID(ctx, threadID)
	if err != nil {
		return fmt.Errorf("load thread videos for comment validation: %w", err)
	}
	for _, v := range vids {
		if v.ID == videoID {
			if timestampMs != nil && *timestampMs > v.DurationMs {
				return domain.ValidationErrorf("timestamp_ms", "must be <= video duration_ms (%d)", v.DurationMs)
			}
			return nil
		}
	}
	return domain.ValidationError("video_id", "video does not belong to this thread")
}

func hydrateThread(ctx context.Context, q *db.Queries, t db.VideoThread) (ThreadView, error) {
	vids, err := q.ListVideosByThreadID(ctx, t.ID)
	if err != nil {
		return ThreadView{}, fmt.Errorf("load thread videos: %w", err)
	}
	comments, err := q.ListVideoCommentsByThreadID(ctx, t.ID)
	if err != nil {
		return ThreadView{}, fmt.Errorf("load thread comments: %w", err)
	}

	vViews := make([]VideoView, 0, len(vids))
	for _, v := range vids {
		vViews = append(vViews, toVideoView(v))
	}
	cache := make(map[string]db.Actor)
	cViews := make([]CommentView, 0, len(comments))
	for _, c := range comments {
		cv, err := hydrateComment(ctx, q, cache, c)
		if err != nil {
			return ThreadView{}, err
		}
		cViews = append(cViews, cv)
	}
	return ThreadView{
		ID:        db.UUIDString(t.ID),
		LinkID:    db.UUIDString(t.CoachClientID),
		Question:  t.Question,
		Status:    string(t.Status),
		Videos:    vViews,
		Comments:  cViews,
		CreatedAt: t.CreatedAt.Time.UTC(),
	}, nil
}

func hydrateComment(ctx context.Context, q *db.Queries, cache map[string]db.Actor, c db.VideoComment) (CommentView, error) {
	prov, err := provenance.Hydrate(ctx, q, cache, provenance.Fields{
		AuthorID:             c.AuthorID,
		AuthorKind:           c.AuthorKind,
		DraftID:              c.DraftID,
		ApprovedBy:           c.ApprovedBy,
		EditedBeforeApproval: c.EditedBeforeApproval,
	})
	if err != nil {
		return CommentView{}, err
	}
	var vidPtr *string
	if c.VideoID.Valid {
		s := db.UUIDString(c.VideoID)
		vidPtr = &s
	}
	return CommentView{
		ID:          db.UUIDString(c.ID),
		ThreadID:    db.UUIDString(c.ThreadID),
		VideoID:     vidPtr,
		TimestampMs: db.Int4Ptr(c.TimestampMs),
		Body:        c.Body,
		Provenance:  prov,
		CreatedAt:   c.CreatedAt.Time.UTC(),
	}, nil
}

func toVideoView(v db.Video) VideoView {
	var logPtr *string
	if v.SessionLogID.Valid {
		s := db.UUIDString(v.SessionLogID)
		logPtr = &s
	}
	var exPtr *string
	if v.ExerciseID.Valid {
		s := db.UUIDString(v.ExerciseID)
		exPtr = &s
	}
	return VideoView{
		ID:           db.UUIDString(v.ID),
		LinkID:       db.UUIDString(v.CoachClientID),
		ContentType:  v.ContentType,
		DurationMs:   v.DurationMs,
		SizeBytes:    v.SizeBytes,
		Status:       string(v.Status),
		SessionLogID: logPtr,
		ExerciseID:   exPtr,
		CreatedAt:    v.CreatedAt.Time.UTC(),
	}
}
