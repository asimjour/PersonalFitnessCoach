package escalations

import (
	"context"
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
)

// EscalationView is the API representation of an escalation (docs/spec/05-api.md).
type EscalationView struct {
	ID             string    `json:"id"`
	LinkID         string    `json:"link_id"`
	Reason         string    `json:"reason"`
	AssigneeID     string    `json:"assignee_id"`
	SourceType     string    `json:"source_type"`
	SourceID       *string   `json:"source_id"`
	Note           string    `json:"note"`
	Status         string    `json:"status"`
	ResolvedBy     *string   `json:"resolved_by"`
	ResolutionNote string    `json:"resolution_note"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// EscalationPage is a cursor-paginated page of escalations.
type EscalationPage struct {
	Items      []EscalationView `json:"items"`
	NextCursor *string          `json:"next_cursor"`
}

// SystemMessageHook is invoked in S5+ inside OpenTx to persist the R-E3 system message in the conversation.
type SystemMessageHook func(ctx context.Context, q *db.Queries, linkID pgtype.UUID, body string, now time.Time) ([]db.InsertEventRow, error)

// SystemMessageText returns the R-E3 user-facing system message wording for opening an escalation.
func SystemMessageText(isAICoach bool) string {
	if isAICoach {
		return "Your coach has asked a human to take a look"
	}
	return "Flagged for your coach"
}

// ResolveAssigneeTx resolves the human escalation assignee for a link (R-E1):
// human coach → the coach; AI coach → its supervisor.
func ResolveAssigneeTx(ctx context.Context, q *db.Queries, link db.CoachClient) (pgtype.UUID, bool, error) {
	coach, err := q.GetActorByID(ctx, link.CoachID)
	if err != nil {
		return pgtype.UUID{}, false, fmt.Errorf("load link coach for escalation assignee: %w", err)
	}
	if coach.Kind == db.ActorKindHuman {
		return coach.ID, false, nil
	}
	cp, err := q.GetCoachProfile(ctx, coach.ID)
	if err != nil {
		return pgtype.UUID{}, true, fmt.Errorf("load AI coach profile for supervisor: %w", err)
	}
	if !cp.SupervisorID.Valid {
		return pgtype.UUID{}, true, fmt.Errorf("%w: AI coach has no supervisor assigned", domain.ErrConflict)
	}
	return cp.SupervisorID, true, nil
}

// OpenTxParams holds parameters for creating an escalation inside an active transaction (R-E1 to R-E3, R-L5).
type OpenTxParams struct {
	Link        db.CoachClient
	ActorID     pgtype.UUID
	Reason      db.EscalationReason
	SourceType  string
	SourceID    pgtype.UUID
	Note        string
	MessageHook SystemMessageHook
}

// OpenTx inserts an escalation, optionally persists the R-E3 system message, and appends escalation.opened.
func OpenTx(ctx context.Context, q *db.Queries, clk clock.Clock, in OpenTxParams) (EscalationView, []db.InsertEventRow, error) {
	assigneeID, isAICoach, err := ResolveAssigneeTx(ctx, q, in.Link)
	if err != nil {
		return EscalationView{}, nil, err
	}

	now := clk.Now().UTC()
	nowTS := db.Timestamptz(now)

	row, err := q.InsertEscalation(ctx, db.InsertEscalationParams{
		CoachClientID: in.Link.ID,
		Reason:        in.Reason,
		AssigneeID:    assigneeID,
		SourceType:    in.SourceType,
		SourceID:      in.SourceID,
		Note:          strings.TrimSpace(in.Note),
		CreatedAt:     nowTS,
	})
	if err != nil {
		return EscalationView{}, nil, fmt.Errorf("insert escalation: %w", err)
	}

	var emitted []db.InsertEventRow
	if in.MessageHook != nil {
		msgEvents, err := in.MessageHook(ctx, q, in.Link.ID, SystemMessageText(isAICoach), now)
		if err != nil {
			return EscalationView{}, nil, err
		}
		emitted = append(emitted, msgEvents...)
	}

	ev, err := events.Append(ctx, q, clk, events.NewEvent{
		Type:        events.TypeEscalationOpened,
		LinkID:      in.Link.ID,
		ActorID:     in.ActorID,
		SubjectType: "escalation",
		SubjectID:   row.ID,
		Payload: map[string]any{
			"reason":      string(row.Reason),
			"assignee_id": db.UUIDString(row.AssigneeID),
		},
	})
	if err != nil {
		return EscalationView{}, nil, err
	}
	emitted = append(emitted, ev)

	return ToEscalationView(row), emitted, nil
}

// Service handles explicit escalation creation, listing, and acknowledgement/resolution (R-E1 to R-E5).
type Service struct {
	pool        *pgxpool.Pool
	clock       clock.Clock
	dispatcher  *events.Dispatcher
	messageHook SystemMessageHook
}

// NewService creates an escalations Service.
func NewService(pool *pgxpool.Pool, clk clock.Clock, dispatcher *events.Dispatcher) *Service {
	return &Service{
		pool:       pool,
		clock:      clk,
		dispatcher: dispatcher,
	}
}

// SetMessageHook configures the S5 system-message writer hook called when opening escalations (R-E3).
func (s *Service) SetMessageHook(hook SystemMessageHook) {
	s.messageHook = hook
}

// CreateInput is the request body for POST /v1/links/{link_id}/escalations.
type CreateInput struct {
	Reason     string
	Note       string
	SourceType string
	SourceID   string
}

// Create explicitly opens an escalation on a link (R-E2, R-E3).
func (s *Service) Create(ctx context.Context, caller db.Actor, linkIDStr string, in CreateInput) (EscalationView, error) {
	linkID, err := db.ParseUUID(linkIDStr)
	if err != nil {
		return EscalationView{}, domain.ErrNotFound
	}

	var reason db.EscalationReason
	switch db.EscalationReason(strings.TrimSpace(in.Reason)) {
	case db.EscalationReasonHealth, db.EscalationReasonAgentRequest:
		reason = db.EscalationReason(strings.TrimSpace(in.Reason))
	default:
		return EscalationView{}, domain.ValidationError("reason", "must be health or agent_request")
	}

	note := strings.TrimSpace(in.Note)
	if note == "" || len(note) > 4000 {
		return EscalationView{}, domain.ValidationError("note", "must be between 1 and 4000 characters")
	}

	sourceType := strings.TrimSpace(in.SourceType)
	if sourceType == "" {
		if caller.Kind == db.ActorKindAgent {
			sourceType = "agent"
		} else {
			sourceType = "coach"
		}
	}
	switch sourceType {
	case "check_in", "meeting", "message", "agent", "coach":
	default:
		return EscalationView{}, domain.ValidationError("source_type", "must be check_in, meeting, message, agent, or coach")
	}

	var sourceID pgtype.UUID
	if trimmed := strings.TrimSpace(in.SourceID); trimmed != "" {
		parsed, err := db.ParseUUID(trimmed)
		if err != nil {
			return EscalationView{}, domain.ValidationError("source_id", "must be a valid UUID")
		}
		sourceID = parsed
	}

	var out EscalationView
	var emitted []db.InsertEventRow

	err = db.InTx(ctx, s.pool, func(q *db.Queries) error {
		res, txErr := access.Check(ctx, q, caller, linkID, access.ActionOpenEscalation)
		if txErr != nil {
			return txErr
		}
		view, evs, txErr := OpenTx(ctx, q, s.clock, OpenTxParams{
			Link:        res.Link,
			ActorID:     caller.ID,
			Reason:      reason,
			SourceType:  sourceType,
			SourceID:    sourceID,
			Note:        note,
			MessageHook: s.messageHook,
		})
		if txErr != nil {
			return txErr
		}
		out = view
		emitted = evs
		return nil
	})
	if err != nil {
		return EscalationView{}, err
	}

	s.dispatcher.Dispatch(ctx, emitted)
	return out, nil
}

// ListInput filters GET /v1/escalations.
type ListInput struct {
	Status string
	LinkID string
	Cursor string
	Limit  int
}

// List returns escalations visible to the caller (coach side and admins; clients get 403 per R-X4).
func (s *Service) List(ctx context.Context, caller db.Actor, in ListInput) (EscalationPage, error) {
	if caller.Role == db.ActorRoleClient {
		return EscalationPage{}, fmt.Errorf("%w: clients cannot read escalations", domain.ErrForbidden)
	}

	pageSize, err := domain.NormalizeLimit(in.Limit, 50, 200)
	if err != nil {
		return EscalationPage{}, err
	}

	var statusFilter db.NullEscalationStatus
	if st := strings.TrimSpace(in.Status); st != "" {
		switch db.EscalationStatus(st) {
		case db.EscalationStatusOpen, db.EscalationStatusAcknowledged, db.EscalationStatusResolved:
			statusFilter = db.NullEscalationStatus{EscalationStatus: db.EscalationStatus(st), Valid: true}
		default:
			return EscalationPage{}, domain.ValidationError("status", "must be open, acknowledged, or resolved")
		}
	}

	q := db.New(s.pool)
	var linkFilter pgtype.UUID
	if trimmed := strings.TrimSpace(in.LinkID); trimmed != "" {
		parsed, err := db.ParseUUID(trimmed)
		if err != nil {
			return EscalationPage{}, domain.ErrNotFound
		}
		if _, err := access.Check(ctx, q, caller, parsed, access.ActionReadLink); err != nil {
			return EscalationPage{}, err
		}
		linkFilter = parsed
	}

	var cursorTime pgtype.Timestamptz
	var cursorID pgtype.UUID
	if in.Cursor != "" {
		var c domain.TimeIDCursor
		if err := domain.DecodeCursor(in.Cursor, &c); err != nil {
			return EscalationPage{}, err
		}
		id, err := db.ParseUUID(c.ID)
		if err != nil {
			return EscalationPage{}, domain.ValidationError("cursor", "invalid cursor id")
		}
		cursorTime = db.Timestamptz(c.Time)
		cursorID = id
	}

	var rows []db.Escalation
	if caller.Role == db.ActorRoleAdmin {
		rows, err = q.ListEscalationsForAdmin(ctx, db.ListEscalationsForAdminParams{
			Limit:           int32(pageSize + 1),
			Status:          statusFilter,
			LinkID:          linkFilter,
			CursorCreatedAt: cursorTime,
			CursorID:        cursorID,
		})
	} else {
		rows, err = q.ListEscalationsForCoachSide(ctx, db.ListEscalationsForCoachSideParams{
			Limit:           int32(pageSize + 1),
			ViewerID:        caller.ID,
			Status:          statusFilter,
			LinkID:          linkFilter,
			CursorCreatedAt: cursorTime,
			CursorID:        cursorID,
		})
	}
	if err != nil {
		return EscalationPage{}, fmt.Errorf("list escalations: %w", err)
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
			return EscalationPage{}, err
		}
		nextCursor = &enc
	}

	items := make([]EscalationView, 0, len(rows))
	for _, r := range rows {
		items = append(items, ToEscalationView(r))
	}
	return EscalationPage{Items: items, NextCursor: nextCursor}, nil
}

// UpdateInput is the request body for PATCH /v1/escalations/{id}.
type UpdateInput struct {
	Status         string
	ResolutionNote string
}

// Update acknowledges or resolves an escalation (R-E4). Only the assignee or an admin may do so.
func (s *Service) Update(ctx context.Context, caller db.Actor, escalationIDStr string, in UpdateInput) (EscalationView, error) {
	escalationID, err := db.ParseUUID(escalationIDStr)
	if err != nil {
		return EscalationView{}, domain.ErrNotFound
	}

	var targetStatus db.EscalationStatus
	switch db.EscalationStatus(strings.TrimSpace(in.Status)) {
	case db.EscalationStatusAcknowledged, db.EscalationStatusResolved:
		targetStatus = db.EscalationStatus(strings.TrimSpace(in.Status))
	default:
		return EscalationView{}, domain.ValidationError("status", "must be acknowledged or resolved")
	}

	note := strings.TrimSpace(in.ResolutionNote)
	if len(note) > 4000 {
		return EscalationView{}, domain.ValidationError("resolution_note", "must be at most 4000 characters")
	}
	if targetStatus == db.EscalationStatusResolved && note == "" {
		return EscalationView{}, domain.ValidationError("resolution_note", "is required when resolving an escalation")
	}

	nowTS := db.Timestamptz(s.clock.Now().UTC())
	var out EscalationView
	var emitted []db.InsertEventRow

	err = db.InTx(ctx, s.pool, func(q *db.Queries) error {
		esc, txErr := q.GetEscalationByIDForUpdate(ctx, escalationID)
		if txErr != nil {
			if errors.Is(txErr, pgx.ErrNoRows) {
				return domain.ErrNotFound
			}
			return fmt.Errorf("load escalation: %w", txErr)
		}

		res, txErr := access.Check(ctx, q, caller, esc.CoachClientID, access.ActionResolveEscalation)
		if txErr != nil {
			return txErr
		}
		// R-E4: only the assignee or an admin can acknowledge or resolve.
		if res.Relation != access.RelationAdmin && esc.AssigneeID != caller.ID {
			return fmt.Errorf("%w: only the escalation assignee or an admin can update it", domain.ErrForbidden)
		}
		if esc.Status == db.EscalationStatusResolved {
			return fmt.Errorf("%w: escalation is already resolved", domain.ErrConflict)
		}

		var resolvedBy pgtype.UUID
		if targetStatus == db.EscalationStatusResolved {
			resolvedBy = caller.ID
		}
		updated, txErr := q.UpdateEscalationStatus(ctx, db.UpdateEscalationStatusParams{
			ID:             esc.ID,
			Status:         targetStatus,
			ResolvedBy:     resolvedBy,
			ResolutionNote: note,
			UpdatedAt:      nowTS,
		})
		if txErr != nil {
			return fmt.Errorf("update escalation status: %w", txErr)
		}

		ev, txErr := events.Append(ctx, q, s.clock, events.NewEvent{
			Type:        events.TypeEscalationUpdated,
			LinkID:      updated.CoachClientID,
			ActorID:     caller.ID,
			SubjectType: "escalation",
			SubjectID:   updated.ID,
			Payload:     map[string]any{"status": string(updated.Status)},
		})
		if txErr != nil {
			return txErr
		}
		emitted = append(emitted, ev)
		out = ToEscalationView(updated)
		return nil
	})
	if err != nil {
		return EscalationView{}, err
	}

	s.dispatcher.Dispatch(ctx, emitted)
	return out, nil
}

// ToEscalationView maps a db.Escalation row to EscalationView.
func ToEscalationView(e db.Escalation) EscalationView {
	var srcID *string
	if e.SourceID.Valid {
		s := db.UUIDString(e.SourceID)
		srcID = &s
	}
	var resolvedBy *string
	if e.ResolvedBy.Valid {
		s := db.UUIDString(e.ResolvedBy)
		resolvedBy = &s
	}
	return EscalationView{
		ID:             db.UUIDString(e.ID),
		LinkID:         db.UUIDString(e.CoachClientID),
		Reason:         string(e.Reason),
		AssigneeID:     db.UUIDString(e.AssigneeID),
		SourceType:     e.SourceType,
		SourceID:       srcID,
		Note:           e.Note,
		Status:         string(e.Status),
		ResolvedBy:     resolvedBy,
		ResolutionNote: e.ResolutionNote,
		CreatedAt:      e.CreatedAt.Time.UTC(),
		UpdatedAt:      e.UpdatedAt.Time.UTC(),
	}
}
