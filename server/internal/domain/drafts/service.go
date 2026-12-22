package drafts

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/access"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/clock"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/db"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/events"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/provenance"
)

// DraftView is the API representation of a draft (docs/spec/05-api.md).
type DraftView struct {
	ID          string          `json:"id"`
	LinkID      string          `json:"link_id"`
	CreatedBy   string          `json:"created_by"`
	Kind        string          `json:"kind"`
	TargetID    *string         `json:"target_id"`
	Payload     json.RawMessage `json:"payload"`
	Rationale   string          `json:"rationale"`
	Status      string          `json:"status"`
	CreatedAt   time.Time       `json:"created_at"`
	DecidedBy   *string         `json:"decided_by"`
	DecidedAt   *time.Time      `json:"decided_at"`
	PublishedID *string         `json:"published_id"`
}

// DraftEnvelope wraps a draft for 202 Accepted assistant write responses (R-D1).
type DraftEnvelope struct {
	Draft DraftView `json:"draft"`
}

// DraftPage is a cursor-paginated page of drafts.
type DraftPage struct {
	Items      []DraftView `json:"items"`
	NextCursor *string     `json:"next_cursor"`
}

// ApproveResult is returned by POST /v1/drafts/{id}/approve (R-D3).
type ApproveResult struct {
	Draft     DraftView `json:"draft"`
	Published any       `json:"published"`
}

// PublishResult is returned by a domain Publisher when approving a draft inside the approval transaction.
type PublishResult struct {
	PublishedID pgtype.UUID
	Published   any
	Events      []db.InsertEventRow
}

// PublishFunc executes the underlying domain write inside the draft approval transaction (R-D3, R-D4).
type PublishFunc func(ctx context.Context, q *db.Queries, link db.CoachClient, draft db.Draft, payload json.RawMessage, prov provenance.Fields) (PublishResult, error)

// CreateTxParams holds parameters for storing a new assistant draft inside an active transaction.
type CreateTxParams struct {
	LinkID    pgtype.UUID
	CreatedBy pgtype.UUID
	Kind      db.DraftKind
	TargetID  pgtype.UUID
	Payload   any
	Rationale string
}

// CreateTx stores a pending draft, supersedes any older pending draft for the same (link, kind, target_id)
// per R-D2, and appends draft.decided (superseded) + draft.created events in the caller's transaction (R-D1).
func CreateTx(ctx context.Context, q *db.Queries, clk clock.Clock, in CreateTxParams) (DraftView, []db.InsertEventRow, error) {
	rationale := strings.TrimSpace(in.Rationale)
	if len(rationale) > 2000 {
		return DraftView{}, nil, domain.ValidationError("rationale", "must be at most 2000 characters")
	}

	var payloadBytes []byte
	switch p := in.Payload.(type) {
	case json.RawMessage:
		payloadBytes = p
	case []byte:
		payloadBytes = p
	default:
		var err error
		payloadBytes, err = json.Marshal(in.Payload)
		if err != nil {
			return DraftView{}, nil, fmt.Errorf("marshal draft payload: %w", err)
		}
	}
	if len(bytes.TrimSpace(payloadBytes)) == 0 {
		payloadBytes = []byte("{}")
	}

	nowTS := db.Timestamptz(clk.Now().UTC())
	var emitted []db.InsertEventRow

	// R-D2: supersede any older pending draft with the same (coach_client_id, kind, target_id).
	if in.TargetID.Valid {
		superseded, err := q.SupersedePendingDraftsForTarget(ctx, db.SupersedePendingDraftsForTargetParams{
			CoachClientID: in.LinkID,
			Kind:          in.Kind,
			TargetID:      in.TargetID,
			DecidedAt:     nowTS,
		})
		if err != nil {
			return DraftView{}, nil, fmt.Errorf("supersede pending drafts: %w", err)
		}
		for _, old := range superseded {
			ev, err := events.Append(ctx, q, clk, events.NewEvent{
				Type:        events.TypeDraftDecided,
				LinkID:      old.CoachClientID,
				ActorID:     in.CreatedBy,
				SubjectType: "draft",
				SubjectID:   old.ID,
				Payload: map[string]any{
					"outcome":      "superseded",
					"published_id": nil,
				},
			})
			if err != nil {
				return DraftView{}, nil, err
			}
			emitted = append(emitted, ev)
		}
	}

	created, err := q.InsertDraft(ctx, db.InsertDraftParams{
		CoachClientID: in.LinkID,
		CreatedBy:     in.CreatedBy,
		Kind:          in.Kind,
		TargetID:      in.TargetID,
		Payload:       payloadBytes,
		Rationale:     rationale,
		CreatedAt:     nowTS,
	})
	if err != nil {
		return DraftView{}, nil, fmt.Errorf("insert draft: %w", err)
	}

	var targetVal any
	if created.TargetID.Valid {
		targetVal = db.UUIDString(created.TargetID)
	}
	ev, err := events.Append(ctx, q, clk, events.NewEvent{
		Type:        events.TypeDraftCreated,
		LinkID:      created.CoachClientID,
		ActorID:     in.CreatedBy,
		SubjectType: "draft",
		SubjectID:   created.ID,
		Payload: map[string]any{
			"kind":      string(created.Kind),
			"target_id": targetVal,
		},
	})
	if err != nil {
		return DraftView{}, nil, err
	}
	emitted = append(emitted, ev)

	return ToDraftView(created), emitted, nil
}

// Service manages listing, approving, and rejecting AI assistant drafts (R-D1 to R-D5).
type Service struct {
	pool       *pgxpool.Pool
	clock      clock.Clock
	dispatcher *events.Dispatcher
	publishers map[db.DraftKind]PublishFunc
}

// NewService creates a drafts Service.
func NewService(pool *pgxpool.Pool, clk clock.Clock, dispatcher *events.Dispatcher) *Service {
	return &Service{
		pool:       pool,
		clock:      clk,
		dispatcher: dispatcher,
		publishers: make(map[db.DraftKind]PublishFunc),
	}
}

// RegisterPublisher registers the transactional publish handler for a draft kind.
func (s *Service) RegisterPublisher(kind db.DraftKind, fn PublishFunc) {
	s.publishers[kind] = fn
}

// ListInput filters GET /v1/drafts.
type ListInput struct {
	Status string
	LinkID string
	Cursor string
	Limit  int
}

// List returns drafts visible to the caller: human coach's links, assistant's own drafts, or all for admins (R-D5).
func (s *Service) List(ctx context.Context, caller db.Actor, in ListInput) (DraftPage, error) {
	// R-D5: clients can never read drafts.
	if caller.Role == db.ActorRoleClient {
		return DraftPage{}, fmt.Errorf("%w: clients cannot read drafts", domain.ErrForbidden)
	}

	pageSize, err := domain.NormalizeLimit(in.Limit, 50, 200)
	if err != nil {
		return DraftPage{}, err
	}

	var statusFilter db.NullDraftStatus
	if st := strings.TrimSpace(in.Status); st != "" {
		switch db.DraftStatus(st) {
		case db.DraftStatusPending, db.DraftStatusApproved, db.DraftStatusRejected, db.DraftStatusSuperseded:
			statusFilter = db.NullDraftStatus{DraftStatus: db.DraftStatus(st), Valid: true}
		default:
			return DraftPage{}, domain.ValidationError("status", "must be pending, approved, rejected, or superseded")
		}
	}

	q := db.New(s.pool)
	var linkFilter pgtype.UUID
	if trimmed := strings.TrimSpace(in.LinkID); trimmed != "" {
		parsed, err := db.ParseUUID(trimmed)
		if err != nil {
			return DraftPage{}, domain.ErrNotFound
		}
		if _, err := access.Check(ctx, q, caller, parsed, access.ActionReadLink); err != nil {
			return DraftPage{}, err
		}
		linkFilter = parsed
	}

	var cursorTime pgtype.Timestamptz
	var cursorID pgtype.UUID
	if in.Cursor != "" {
		var c domain.TimeIDCursor
		if err := domain.DecodeCursor(in.Cursor, &c); err != nil {
			return DraftPage{}, err
		}
		id, err := db.ParseUUID(c.ID)
		if err != nil {
			return DraftPage{}, domain.ValidationError("cursor", "invalid cursor id")
		}
		cursorTime = db.Timestamptz(c.Time)
		cursorID = id
	}

	var rows []db.Draft
	switch {
	case caller.Role == db.ActorRoleAdmin:
		rows, err = q.ListDraftsForAdmin(ctx, db.ListDraftsForAdminParams{
			Limit:           int32(pageSize + 1),
			Status:          statusFilter,
			LinkID:          linkFilter,
			CursorCreatedAt: cursorTime,
			CursorID:        cursorID,
		})
	case caller.Kind == db.ActorKindAgent && caller.Role == db.ActorRoleNone:
		rows, err = q.ListDraftsForAssistant(ctx, db.ListDraftsForAssistantParams{
			Limit:           int32(pageSize + 1),
			ViewerID:        caller.ID,
			Status:          statusFilter,
			LinkID:          linkFilter,
			CursorCreatedAt: cursorTime,
			CursorID:        cursorID,
		})
	default:
		rows, err = q.ListDraftsForCoach(ctx, db.ListDraftsForCoachParams{
			Limit:           int32(pageSize + 1),
			ViewerID:        caller.ID,
			Status:          statusFilter,
			LinkID:          linkFilter,
			CursorCreatedAt: cursorTime,
			CursorID:        cursorID,
		})
	}
	if err != nil {
		return DraftPage{}, fmt.Errorf("list drafts: %w", err)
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
			return DraftPage{}, err
		}
		nextCursor = &enc
	}

	items := make([]DraftView, 0, len(rows))
	for _, r := range rows {
		items = append(items, ToDraftView(r))
	}
	return DraftPage{Items: items, NextCursor: nextCursor}, nil
}

// Approve publishes a pending draft (with optional edited payload) as the human coach of the link (R-D3, R-D4).
func (s *Service) Approve(ctx context.Context, caller db.Actor, draftIDStr string, editedPayload json.RawMessage) (ApproveResult, error) {
	draftID, err := db.ParseUUID(draftIDStr)
	if err != nil {
		return ApproveResult{}, domain.ErrNotFound
	}

	trimmedEdited := bytes.TrimSpace(editedPayload)
	edited := len(trimmedEdited) > 0 && !bytes.Equal(trimmedEdited, []byte("null"))
	if edited && !json.Valid(trimmedEdited) {
		return ApproveResult{}, domain.ValidationError("payload", "must be valid JSON")
	}

	nowTS := db.Timestamptz(s.clock.Now().UTC())
	var result ApproveResult
	var emitted []db.InsertEventRow

	err = db.InTx(ctx, s.pool, func(q *db.Queries) error {
		d, txErr := q.GetDraftByIDForUpdate(ctx, draftID)
		if txErr != nil {
			if errors.Is(txErr, pgx.ErrNoRows) {
				return domain.ErrNotFound
			}
			return fmt.Errorf("load draft: %w", txErr)
		}

		res, txErr := access.Check(ctx, q, caller, d.CoachClientID, access.ActionDecideDraft)
		if txErr != nil {
			return txErr
		}
		if d.Status != db.DraftStatusPending {
			return fmt.Errorf("%w: draft is already %s", domain.ErrConflict, d.Status)
		}

		pub, ok := s.publishers[d.Kind]
		if !ok {
			return fmt.Errorf("%w: unsupported draft kind %s", domain.ErrValidation, d.Kind)
		}

		payload := json.RawMessage(d.Payload)
		outcome := "approved"
		if edited {
			payload = trimmedEdited
			outcome = "edited"
		}

		// R-D3: provenance records the assistant as author and the human coach as approver.
		prov := provenance.Fields{
			AuthorID:             d.CreatedBy,
			AuthorKind:           db.ActorKindAgent,
			DraftID:              d.ID,
			ApprovedBy:           caller.ID,
			EditedBeforeApproval: edited,
		}

		pubRes, txErr := pub(ctx, q, res.Link, d, payload, prov)
		if txErr != nil {
			// R-D4: if target rejects the write (e.g., 409 conflict), rollback keeps draft pending.
			return txErr
		}

		decided, txErr := q.DecideDraft(ctx, db.DecideDraftParams{
			ID:          d.ID,
			Status:      db.DraftStatusApproved,
			DecidedBy:   caller.ID,
			DecidedAt:   nowTS,
			PublishedID: pubRes.PublishedID,
		})
		if txErr != nil {
			return fmt.Errorf("mark draft approved: %w", txErr)
		}

		var pubIDVal any
		if decided.PublishedID.Valid {
			pubIDVal = db.UUIDString(decided.PublishedID)
		}
		ev, txErr := events.Append(ctx, q, s.clock, events.NewEvent{
			Type:        events.TypeDraftDecided,
			LinkID:      decided.CoachClientID,
			ActorID:     caller.ID,
			SubjectType: "draft",
			SubjectID:   decided.ID,
			Payload: map[string]any{
				"outcome":      outcome,
				"published_id": pubIDVal,
			},
		})
		if txErr != nil {
			return txErr
		}

		emitted = append(emitted, ev)
		emitted = append(emitted, pubRes.Events...)

		result = ApproveResult{
			Draft:     ToDraftView(decided),
			Published: pubRes.Published,
		}
		return nil
	})
	if err != nil {
		return ApproveResult{}, err
	}

	s.dispatcher.Dispatch(ctx, emitted)
	return result, nil
}

// Reject rejects a pending draft without publishing anything (R-D3).
func (s *Service) Reject(ctx context.Context, caller db.Actor, draftIDStr, reason string) (DraftView, error) {
	draftID, err := db.ParseUUID(draftIDStr)
	if err != nil {
		return DraftView{}, domain.ErrNotFound
	}
	trimmedReason := strings.TrimSpace(reason)
	if len(trimmedReason) > 1000 {
		return DraftView{}, domain.ValidationError("reason", "must be at most 1000 characters")
	}

	nowTS := db.Timestamptz(s.clock.Now().UTC())
	var out DraftView
	var emitted []db.InsertEventRow

	err = db.InTx(ctx, s.pool, func(q *db.Queries) error {
		d, txErr := q.GetDraftByIDForUpdate(ctx, draftID)
		if txErr != nil {
			if errors.Is(txErr, pgx.ErrNoRows) {
				return domain.ErrNotFound
			}
			return fmt.Errorf("load draft: %w", txErr)
		}
		if _, txErr := access.Check(ctx, q, caller, d.CoachClientID, access.ActionDecideDraft); txErr != nil {
			return txErr
		}
		if d.Status != db.DraftStatusPending {
			return fmt.Errorf("%w: draft is already %s", domain.ErrConflict, d.Status)
		}

		decided, txErr := q.DecideDraft(ctx, db.DecideDraftParams{
			ID:        d.ID,
			Status:    db.DraftStatusRejected,
			DecidedBy: caller.ID,
			DecidedAt: nowTS,
		})
		if txErr != nil {
			return fmt.Errorf("mark draft rejected: %w", txErr)
		}

		payload := map[string]any{
			"outcome":      "rejected",
			"published_id": nil,
		}
		if trimmedReason != "" {
			payload["reason"] = trimmedReason
		}
		ev, txErr := events.Append(ctx, q, s.clock, events.NewEvent{
			Type:        events.TypeDraftDecided,
			LinkID:      decided.CoachClientID,
			ActorID:     caller.ID,
			SubjectType: "draft",
			SubjectID:   decided.ID,
			Payload:     payload,
		})
		if txErr != nil {
			return txErr
		}
		emitted = append(emitted, ev)
		out = ToDraftView(decided)
		return nil
	})
	if err != nil {
		return DraftView{}, err
	}

	s.dispatcher.Dispatch(ctx, emitted)
	return out, nil
}

// ToDraftView maps a db.Draft row to DraftView.
func ToDraftView(d db.Draft) DraftView {
	var targetPtr *string
	if d.TargetID.Valid {
		s := db.UUIDString(d.TargetID)
		targetPtr = &s
	}
	var decidedByPtr *string
	if d.DecidedBy.Valid {
		s := db.UUIDString(d.DecidedBy)
		decidedByPtr = &s
	}
	var publishedIDPtr *string
	if d.PublishedID.Valid {
		s := db.UUIDString(d.PublishedID)
		publishedIDPtr = &s
	}
	payload := json.RawMessage(d.Payload)
	if len(payload) == 0 {
		payload = json.RawMessage("{}")
	}
	return DraftView{
		ID:          db.UUIDString(d.ID),
		LinkID:      db.UUIDString(d.CoachClientID),
		CreatedBy:   db.UUIDString(d.CreatedBy),
		Kind:        string(d.Kind),
		TargetID:    targetPtr,
		Payload:     payload,
		Rationale:   d.Rationale,
		Status:      string(d.Status),
		CreatedAt:   d.CreatedAt.Time.UTC(),
		DecidedBy:   decidedByPtr,
		DecidedAt:   db.TimePtr(d.DecidedAt),
		PublishedID: publishedIDPtr,
	}
}
