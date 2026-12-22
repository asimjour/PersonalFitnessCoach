package plans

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
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/provenance"
)

// Service implements session queue and plan management rules (R-Q1 to R-Q11).
type Service struct {
	pool       *pgxpool.Pool
	clock      clock.Clock
	dispatcher *events.Dispatcher
}

// NewService constructs a plans domain service.
func NewService(pool *pgxpool.Pool, clk clock.Clock, dispatcher *events.Dispatcher) *Service {
	return &Service{
		pool:       pool,
		clock:      clk,
		dispatcher: dispatcher,
	}
}

// ExerciseRef is the embedded exercise reference in a PlanExerciseView.
type ExerciseRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// PlanExerciseView represents one prescribed exercise in a session (docs/spec/05-api.md).
type PlanExerciseView struct {
	ID             string      `json:"id"`
	Exercise       ExerciseRef `json:"exercise"`
	Position       int32       `json:"position"`
	TargetSets     int32       `json:"target_sets"`
	TargetReps     string      `json:"target_reps"`
	TargetWeightKg *float64    `json:"target_weight_kg"`
	RestSeconds    *int32      `json:"rest_seconds"`
	Notes          string      `json:"notes"`
}

// SessionView represents a planned workout session with exercises and provenance.
type SessionView struct {
	ID          string                `json:"id"`
	LinkID      string                `json:"link_id"`
	Position    int32                 `json:"position"`
	Title       string                `json:"title"`
	Notes       string                `json:"notes"`
	Status      string                `json:"status"`
	VisibleFrom *time.Time            `json:"visible_from"`
	Visibility  *string               `json:"visibility,omitempty"`
	CompletedAt *time.Time            `json:"completed_at"`
	Exercises   []PlanExerciseView    `json:"exercises"`
	Provenance  provenance.Provenance `json:"provenance"`
}

// MySessionsView is the response for GET /v1/me/sessions (R-Q9).
type MySessionsView struct {
	Sessions     []SessionView `json:"sessions"`
	NextRevealAt *time.Time    `json:"next_reveal_at"`
}

// SessionListView is the response for coach-side session listings.
type SessionListView struct {
	Items []SessionView `json:"items"`
}

// ExerciseInput specifies one exercise within a create/update session request.
type ExerciseInput struct {
	ExerciseID     string   `json:"exercise_id"`
	TargetSets     int32    `json:"target_sets"`
	TargetReps     string   `json:"target_reps"`
	TargetWeightKg *float64 `json:"target_weight_kg"`
	RestSeconds    *int32   `json:"rest_seconds"`
	Notes          string   `json:"notes"`
}

// CreateSessionInput holds parameters for POST /v1/links/{link_id}/sessions.
type CreateSessionInput struct {
	Title     string
	Notes     string
	Position  *int32
	Exercises []ExerciseInput
}

// UpdateSessionInput holds partial fields for PATCH /v1/sessions/{id}.
type UpdateSessionInput struct {
	Title        *string
	Notes        *string
	Position     *int32
	Exercises    []ExerciseInput
	HasExercises bool
}

// GetMySessions returns visible queued sessions in position order plus next_reveal_at (R-Q9, R-X4).
func (s *Service) GetMySessions(ctx context.Context, caller db.Actor) (MySessionsView, error) {
	if caller.Kind != db.ActorKindHuman || caller.Role != db.ActorRoleClient {
		return MySessionsView{}, fmt.Errorf("%w: only clients can read /v1/me/sessions", domain.ErrForbidden)
	}

	q := db.New(s.pool)
	link, err := q.GetActiveLinkByClient(ctx, caller.ID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return MySessionsView{Sessions: []SessionView{}, NextRevealAt: nil}, nil
		}
		return MySessionsView{}, fmt.Errorf("load active link: %w", err)
	}

	queued, err := q.ListQueuedSessionsByLink(ctx, link.ID)
	if err != nil {
		return MySessionsView{}, fmt.Errorf("list queued sessions: %w", err)
	}

	now := s.clock.Now().UTC()
	items := toQueueItems(queued)
	nextReveal := NextRevealAt(items, now)

	visibleRows := make([]db.PlanSession, 0, len(queued))
	for _, row := range queued {
		if ClassifyVisibility(db.TimePtr(row.VisibleFrom), now) == VisibilityVisible {
			visibleRows = append(visibleRows, row)
		}
	}

	views, err := HydrateSessions(ctx, q, visibleRows, now, false)
	if err != nil {
		return MySessionsView{}, err
	}
	return MySessionsView{
		Sessions:     views,
		NextRevealAt: nextReveal,
	}, nil
}

// ListLinkSessions returns all sessions for a link with visibility status (coach side only).
func (s *Service) ListLinkSessions(ctx context.Context, caller db.Actor, linkIDStr, statusFilter string) (SessionListView, error) {
	linkID, err := db.ParseUUID(linkIDStr)
	if err != nil {
		return SessionListView{}, domain.ErrNotFound
	}
	q := db.New(s.pool)
	res, err := access.Check(ctx, q, caller, linkID, access.ActionReadLink)
	if err != nil {
		return SessionListView{}, err
	}
	// R-X4: clients must use GET /v1/me/sessions and never see hidden sessions.
	if res.Relation == access.RelationClient {
		return SessionListView{}, fmt.Errorf("%w: clients cannot view hidden sessions", domain.ErrForbidden)
	}

	var statusParam db.NullSessionStatus
	if trimmed := strings.TrimSpace(statusFilter); trimmed != "" {
		switch db.SessionStatus(trimmed) {
		case db.SessionStatusQueued, db.SessionStatusCompleted, db.SessionStatusSkipped:
			statusParam = db.NullSessionStatus{SessionStatus: db.SessionStatus(trimmed), Valid: true}
		default:
			return SessionListView{}, domain.ValidationError("status", "must be queued, completed, or skipped")
		}
	}

	rows, err := q.ListSessionsByLink(ctx, db.ListSessionsByLinkParams{
		CoachClientID: linkID,
		Status:        statusParam,
	})
	if err != nil {
		return SessionListView{}, fmt.Errorf("list link sessions: %w", err)
	}

	views, err := HydrateSessions(ctx, q, rows, s.clock.Now().UTC(), true)
	if err != nil {
		return SessionListView{}, err
	}
	return SessionListView{Items: views}, nil
}

// CreateSession creates a queued session, reconciles the reveal window, and emits events (R-Q1, R-Q3, R-Q8, R-Q10).
func (s *Service) CreateSession(ctx context.Context, caller db.Actor, linkIDStr string, in CreateSessionInput) (SessionView, error) {
	linkID, err := db.ParseUUID(linkIDStr)
	if err != nil {
		return SessionView{}, domain.ErrNotFound
	}
	title := strings.TrimSpace(in.Title)
	if title == "" || len(title) > 200 {
		return SessionView{}, domain.ValidationError("title", "must be between 1 and 200 characters")
	}
	if in.Position != nil && *in.Position < 1 {
		return SessionView{}, domain.ValidationError("position", "must be >= 1")
	}
	parsedExs, err := validateExercises(in.Exercises)
	if err != nil {
		return SessionView{}, err
	}

	now := s.clock.Now().UTC()
	nowTS := db.Timestamptz(now)
	var createdView SessionView
	var emitted []db.InsertEventRow

	err = db.InTx(ctx, s.pool, func(q *db.Queries) error {
		res, txErr := access.Check(ctx, q, caller, linkID, access.ActionWriteSession)
		if txErr != nil {
			return txErr
		}
		if res.Decision == access.Draft {
			return fmt.Errorf("%w: assistant drafts are implemented in S4", domain.ErrForbidden)
		}

		link, txErr := q.LockCoachClient(ctx, linkID)
		if txErr != nil {
			return fmt.Errorf("lock coach_client: %w", txErr)
		}

		queued, txErr := q.ListQueuedSessionsByLink(ctx, linkID)
		if txErr != nil {
			return fmt.Errorf("list queued sessions: %w", txErr)
		}

		// Verify all referenced exercises exist.
		for _, ex := range parsedExs {
			if _, txErr = q.GetExerciseByID(ctx, ex.exerciseID); txErr != nil {
				if errors.Is(txErr, pgx.ErrNoRows) {
					return domain.ValidationErrorf("exercises", "exercise %s not found", db.UUIDString(ex.exerciseID))
				}
				return fmt.Errorf("verify exercise: %w", txErr)
			}
		}

		prov := provenance.Direct(caller)
		created, txErr := q.CreatePlanSession(ctx, db.CreatePlanSessionParams{
			CoachClientID:        linkID,
			Position:             int32(len(queued) + 1),
			Title:                title,
			Notes:                strings.TrimSpace(in.Notes),
			VisibleFrom:          pgtype.Timestamptz{},
			AuthorID:             prov.AuthorID,
			AuthorKind:           prov.AuthorKind,
			DraftID:              prov.DraftID,
			ApprovedBy:           prov.ApprovedBy,
			EditedBeforeApproval: prov.EditedBeforeApproval,
			CreatedAt:            nowTS,
		})
		if txErr != nil {
			return fmt.Errorf("create plan session: %w", txErr)
		}

		for i, ex := range parsedExs {
			if _, txErr = q.InsertPlanExercise(ctx, db.InsertPlanExerciseParams{
				SessionID:      created.ID,
				ExerciseID:     ex.exerciseID,
				Position:       int32(i + 1),
				TargetSets:     ex.targetSets,
				TargetReps:     ex.targetReps,
				TargetWeightKg: ex.targetWeightKg,
				RestSeconds:    ex.restSeconds,
				Notes:          ex.notes,
				CreatedAt:      nowTS,
			}); txErr != nil {
				return fmt.Errorf("insert plan exercise: %w", txErr)
			}
		}

		items := InsertItem(toQueueItems(queued), QueueItem{ID: db.UUIDString(created.ID)}, in.Position)
		rec, lowEvs, txErr := applyReconcileTx(ctx, q, s.clock, link, items, now)
		if txErr != nil {
			return txErr
		}

		refreshed, txErr := q.GetPlanSessionByID(ctx, created.ID)
		if txErr != nil {
			return fmt.Errorf("reload created session: %w", txErr)
		}
		isVisible := ClassifyVisibility(db.TimePtr(refreshed.VisibleFrom), now) == VisibilityVisible

		ev, txErr := events.Append(ctx, q, s.clock, events.NewEvent{
			Type:        events.TypeSessionCreated,
			LinkID:      linkID,
			ActorID:     caller.ID,
			SubjectType: "session",
			SubjectID:   created.ID,
			Payload:     map[string]any{"visible": isVisible},
		})
		if txErr != nil {
			return txErr
		}
		emitted = append(emitted, ev)
		emitted = append(emitted, lowEvs...)

		_ = rec
		views, txErr := HydrateSessions(ctx, q, []db.PlanSession{refreshed}, now, true)
		if txErr != nil {
			return txErr
		}
		createdView = views[0]
		return nil
	})
	if err != nil {
		return SessionView{}, err
	}
	s.dispatcher.Dispatch(ctx, emitted)
	return createdView, nil
}

// GetSession returns one session if visible to the caller (R-Q5, R-X1, R-X4).
func (s *Service) GetSession(ctx context.Context, caller db.Actor, sessionIDStr string) (SessionView, error) {
	sessionID, err := db.ParseUUID(sessionIDStr)
	if err != nil {
		return SessionView{}, domain.ErrNotFound
	}
	q := db.New(s.pool)
	row, err := q.GetPlanSessionByID(ctx, sessionID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return SessionView{}, domain.ErrNotFound
		}
		return SessionView{}, fmt.Errorf("load session: %w", err)
	}
	res, err := access.Check(ctx, q, caller, row.CoachClientID, access.ActionReadLink)
	if err != nil {
		return SessionView{}, err
	}

	now := s.clock.Now().UTC()
	// R-X4 & R-Q5: clients never see hidden or scheduled queued sessions.
	if res.Relation == access.RelationClient && row.Status == db.SessionStatusQueued {
		if ClassifyVisibility(db.TimePtr(row.VisibleFrom), now) != VisibilityVisible {
			return SessionView{}, domain.ErrNotFound
		}
	}

	includeVis := res.Relation != access.RelationClient
	views, err := HydrateSessions(ctx, q, []db.PlanSession{row}, now, includeVis)
	if err != nil {
		return SessionView{}, err
	}
	return views[0], nil
}

// UpdateSession edits a queued session (R-Q6, R-Q7).
func (s *Service) UpdateSession(ctx context.Context, caller db.Actor, sessionIDStr string, in UpdateSessionInput) (SessionView, error) {
	sessionID, err := db.ParseUUID(sessionIDStr)
	if err != nil {
		return SessionView{}, domain.ErrNotFound
	}
	if in.Title != nil {
		t := strings.TrimSpace(*in.Title)
		if t == "" || len(t) > 200 {
			return SessionView{}, domain.ValidationError("title", "must be between 1 and 200 characters")
		}
	}
	if in.Position != nil && *in.Position < 1 {
		return SessionView{}, domain.ValidationError("position", "must be >= 1")
	}
	var parsedExs []validatedExercise
	if in.HasExercises {
		parsedExs, err = validateExercises(in.Exercises)
		if err != nil {
			return SessionView{}, err
		}
	}

	now := s.clock.Now().UTC()
	nowTS := db.Timestamptz(now)
	var updatedView SessionView
	var emitted []db.InsertEventRow

	err = db.InTx(ctx, s.pool, func(q *db.Queries) error {
		row, txErr := q.GetPlanSessionByID(ctx, sessionID)
		if txErr != nil {
			if errors.Is(txErr, pgx.ErrNoRows) {
				return domain.ErrNotFound
			}
			return fmt.Errorf("load session: %w", txErr)
		}
		res, txErr := access.Check(ctx, q, caller, row.CoachClientID, access.ActionWriteSession)
		if txErr != nil {
			return txErr
		}
		if res.Decision == access.Draft {
			return fmt.Errorf("%w: assistant drafts are implemented in S4", domain.ErrForbidden)
		}
		// R-Q6: completed and skipped sessions cannot be edited (409).
		if row.Status != db.SessionStatusQueued {
			return fmt.Errorf("%w: cannot edit a %s session", domain.ErrConflict, row.Status)
		}

		link, txErr := q.LockCoachClient(ctx, row.CoachClientID)
		if txErr != nil {
			return fmt.Errorf("lock link: %w", txErr)
		}

		title := row.Title
		if in.Title != nil {
			title = strings.TrimSpace(*in.Title)
		}
		notes := row.Notes
		if in.Notes != nil {
			notes = strings.TrimSpace(*in.Notes)
		}

		prov := provenance.Direct(caller)
		if _, txErr = q.UpdatePlanSessionDetails(ctx, db.UpdatePlanSessionDetailsParams{
			ID:                   row.ID,
			Title:                title,
			Notes:                notes,
			AuthorID:             prov.AuthorID,
			AuthorKind:           prov.AuthorKind,
			DraftID:              prov.DraftID,
			ApprovedBy:           prov.ApprovedBy,
			EditedBeforeApproval: prov.EditedBeforeApproval,
			UpdatedAt:            nowTS,
		}); txErr != nil {
			return fmt.Errorf("update session details: %w", txErr)
		}

		if in.HasExercises {
			for _, ex := range parsedExs {
				if _, txErr = q.GetExerciseByID(ctx, ex.exerciseID); txErr != nil {
					if errors.Is(txErr, pgx.ErrNoRows) {
						return domain.ValidationErrorf("exercises", "exercise %s not found", db.UUIDString(ex.exerciseID))
					}
					return fmt.Errorf("verify exercise: %w", txErr)
				}
			}
			if txErr = q.DeletePlanExercisesBySession(ctx, row.ID); txErr != nil {
				return fmt.Errorf("clear session exercises: %w", txErr)
			}
			for i, ex := range parsedExs {
				if _, txErr = q.InsertPlanExercise(ctx, db.InsertPlanExerciseParams{
					SessionID:      row.ID,
					ExerciseID:     ex.exerciseID,
					Position:       int32(i + 1),
					TargetSets:     ex.targetSets,
					TargetReps:     ex.targetReps,
					TargetWeightKg: ex.targetWeightKg,
					RestSeconds:    ex.restSeconds,
					Notes:          ex.notes,
					CreatedAt:      nowTS,
				}); txErr != nil {
					return fmt.Errorf("insert plan exercise: %w", txErr)
				}
			}
		}

		if in.Position != nil {
			queued, txErr := q.ListQueuedSessionsByLink(ctx, row.CoachClientID)
			if txErr != nil {
				return fmt.Errorf("list queued sessions: %w", txErr)
			}
			items := toQueueItems(queued)
			idStr := db.UUIDString(row.ID)
			var targetItem QueueItem
			for _, it := range items {
				if it.ID == idStr {
					targetItem = it
					break
				}
			}
			without, _ := RemoveItem(items, idStr)
			moved := InsertItem(without, targetItem, in.Position)
			_, lowEvs, txErr := applyReconcileTx(ctx, q, s.clock, link, moved, now)
			if txErr != nil {
				return txErr
			}
			emitted = append(emitted, lowEvs...)
		}

		refreshed, txErr := q.GetPlanSessionByID(ctx, row.ID)
		if txErr != nil {
			return fmt.Errorf("reload updated session: %w", txErr)
		}
		// R-Q7: editing a visible session emits session.updated with visible_to_client: true.
		visibleToClient := ClassifyVisibility(db.TimePtr(refreshed.VisibleFrom), now) == VisibilityVisible
		ev, txErr := events.Append(ctx, q, s.clock, events.NewEvent{
			Type:        events.TypeSessionUpdated,
			LinkID:      row.CoachClientID,
			ActorID:     caller.ID,
			SubjectType: "session",
			SubjectID:   row.ID,
			Payload:     map[string]any{"visible_to_client": visibleToClient},
		})
		if txErr != nil {
			return txErr
		}
		emitted = append(emitted, ev)

		views, txErr := HydrateSessions(ctx, q, []db.PlanSession{refreshed}, now, true)
		if txErr != nil {
			return txErr
		}
		updatedView = views[0]
		return nil
	})
	if err != nil {
		return SessionView{}, err
	}
	s.dispatcher.Dispatch(ctx, emitted)
	return updatedView, nil
}

// DeleteSession deletes a queued session and reconciles the remaining queue (R-Q1, R-Q3, R-Q6, R-Q8, R-Q10).
func (s *Service) DeleteSession(ctx context.Context, caller db.Actor, sessionIDStr string) error {
	sessionID, err := db.ParseUUID(sessionIDStr)
	if err != nil {
		return domain.ErrNotFound
	}

	now := s.clock.Now().UTC()
	var emitted []db.InsertEventRow

	err = db.InTx(ctx, s.pool, func(q *db.Queries) error {
		row, txErr := q.GetPlanSessionByID(ctx, sessionID)
		if txErr != nil {
			if errors.Is(txErr, pgx.ErrNoRows) {
				return domain.ErrNotFound
			}
			return fmt.Errorf("load session: %w", txErr)
		}
		if _, txErr := access.Check(ctx, q, caller, row.CoachClientID, access.ActionDeleteReorderSession); txErr != nil {
			return txErr
		}
		// R-Q6: completed and skipped sessions cannot be deleted (409).
		if row.Status != db.SessionStatusQueued {
			return fmt.Errorf("%w: cannot delete a %s session", domain.ErrConflict, row.Status)
		}

		link, txErr := q.LockCoachClient(ctx, row.CoachClientID)
		if txErr != nil {
			return fmt.Errorf("lock link: %w", txErr)
		}

		if txErr = q.DeletePlanSession(ctx, row.ID); txErr != nil {
			return fmt.Errorf("delete plan session: %w", txErr)
		}

		ev, txErr := events.Append(ctx, q, s.clock, events.NewEvent{
			Type:        events.TypeSessionDeleted,
			LinkID:      row.CoachClientID,
			ActorID:     caller.ID,
			SubjectType: "session",
			SubjectID:   row.ID,
			Payload:     map[string]any{},
		})
		if txErr != nil {
			return txErr
		}
		emitted = append(emitted, ev)

		lowEvs, txErr := ReconcileLinkQueueTx(ctx, q, s.clock, link, now)
		if txErr != nil {
			return txErr
		}
		emitted = append(emitted, lowEvs...)
		return nil
	})
	if err != nil {
		return err
	}
	s.dispatcher.Dispatch(ctx, emitted)
	return nil
}

// ReorderSessions reorders all queued sessions on a link without hiding visible/scheduled ones (R-Q4, R-Q10).
func (s *Service) ReorderSessions(ctx context.Context, caller db.Actor, linkIDStr string, sessionIDs []string) (SessionListView, error) {
	linkID, err := db.ParseUUID(linkIDStr)
	if err != nil {
		return SessionListView{}, domain.ErrNotFound
	}

	now := s.clock.Now().UTC()
	var views []SessionView
	var emitted []db.InsertEventRow

	err = db.InTx(ctx, s.pool, func(q *db.Queries) error {
		if _, txErr := access.Check(ctx, q, caller, linkID, access.ActionDeleteReorderSession); txErr != nil {
			return txErr
		}
		link, txErr := q.LockCoachClient(ctx, linkID)
		if txErr != nil {
			return fmt.Errorf("lock link: %w", txErr)
		}

		queued, txErr := q.ListQueuedSessionsByLink(ctx, linkID)
		if txErr != nil {
			return fmt.Errorf("list queued sessions: %w", txErr)
		}

		reordered, ok := ReorderItems(toQueueItems(queued), sessionIDs)
		if !ok {
			return domain.ValidationError("session_ids", "must include every queued session id exactly once")
		}

		_, lowEvs, txErr := applyReconcileTx(ctx, q, s.clock, link, reordered, now)
		if txErr != nil {
			return txErr
		}

		ev, txErr := events.Append(ctx, q, s.clock, events.NewEvent{
			Type:        events.TypeSessionsReordered,
			LinkID:      linkID,
			ActorID:     caller.ID,
			SubjectType: "link",
			SubjectID:   linkID,
			Payload:     map[string]any{},
		})
		if txErr != nil {
			return txErr
		}
		emitted = append(emitted, ev)
		emitted = append(emitted, lowEvs...)

		refreshed, txErr := q.ListQueuedSessionsByLink(ctx, linkID)
		if txErr != nil {
			return fmt.Errorf("reload reordered sessions: %w", txErr)
		}
		views, txErr = HydrateSessions(ctx, q, refreshed, now, true)
		return txErr
	})
	if err != nil {
		return SessionListView{}, err
	}
	s.dispatcher.Dispatch(ctx, emitted)
	return SessionListView{Items: views}, nil
}

// CopySession copies a session (title, notes, exercises) to the end of the target link's queue (R-Q11).
func (s *Service) CopySession(ctx context.Context, caller db.Actor, sessionIDStr, targetLinkIDStr string) (SessionView, error) {
	sessionID, err := db.ParseUUID(sessionIDStr)
	if err != nil {
		return SessionView{}, domain.ErrNotFound
	}
	targetLinkID, err := db.ParseUUID(targetLinkIDStr)
	if err != nil {
		return SessionView{}, domain.ValidationError("link_id", "invalid target link UUID")
	}

	q := db.New(s.pool)
	src, err := q.GetPlanSessionByID(ctx, sessionID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return SessionView{}, domain.ErrNotFound
		}
		return SessionView{}, fmt.Errorf("load source session: %w", err)
	}
	srcRes, err := access.Check(ctx, q, caller, src.CoachClientID, access.ActionReadLink)
	if err != nil {
		return SessionView{}, err
	}
	if srcRes.Relation == access.RelationClient || srcRes.Relation == access.RelationAssistant {
		return SessionView{}, fmt.Errorf("%w: caller cannot copy sessions", domain.ErrForbidden)
	}
	// Target link must allow coach-side non-assistant queue writes.
	if _, err := access.Check(ctx, q, caller, targetLinkID, access.ActionDeleteReorderSession); err != nil {
		return SessionView{}, err
	}

	srcExs, err := q.ListPlanExercisesBySession(ctx, src.ID)
	if err != nil {
		return SessionView{}, fmt.Errorf("load source exercises: %w", err)
	}

	exs := make([]ExerciseInput, 0, len(srcExs))
	for _, e := range srcExs {
		exs = append(exs, ExerciseInput{
			ExerciseID:     db.UUIDString(e.ExerciseID),
			TargetSets:     e.TargetSets,
			TargetReps:     e.TargetReps,
			TargetWeightKg: db.Float64PtrFromNumeric(e.TargetWeightKg),
			RestSeconds:    db.Int4Ptr(e.RestSeconds),
			Notes:          e.Notes,
		})
	}
	return s.CreateSession(ctx, caller, targetLinkIDStr, CreateSessionInput{
		Title:     src.Title,
		Notes:     src.Notes,
		Exercises: exs,
	})
}

// ReconcileLinkQueueTx reloads queued sessions for link, applies R-Q1/R-Q2/R-Q3/R-Q8/R-Q10,
// persists updates, and returns any emitted queue.low events. Caller must hold LockCoachClient.
func ReconcileLinkQueueTx(ctx context.Context, q *db.Queries, clk clock.Clock, link db.CoachClient, revealAt time.Time) ([]db.InsertEventRow, error) {
	queued, err := q.ListQueuedSessionsByLink(ctx, link.ID)
	if err != nil {
		return nil, fmt.Errorf("list queued sessions: %w", err)
	}
	_, lowEvs, err := applyReconcileTx(ctx, q, clk, link, toQueueItems(queued), revealAt)
	return lowEvs, err
}

func applyReconcileTx(
	ctx context.Context,
	q *db.Queries,
	clk clock.Clock,
	link db.CoachClient,
	items []QueueItem,
	revealAt time.Time,
) (ReconcileResult, []db.InsertEventRow, error) {
	res := ReconcileQueue(items, revealAt, link.LowQueueAlerted)
	nowTS := db.Timestamptz(clk.Now())

	for _, it := range res.Items {
		uid, err := db.ParseUUID(it.ID)
		if err != nil {
			return ReconcileResult{}, nil, err
		}
		if err := q.UpdatePlanSessionQueueState(ctx, db.UpdatePlanSessionQueueStateParams{
			ID:          uid,
			Position:    it.Position,
			VisibleFrom: db.NullableTimestamptz(it.VisibleFrom),
			UpdatedAt:   nowTS,
		}); err != nil {
			return ReconcileResult{}, nil, fmt.Errorf("update session queue state: %w", err)
		}
	}

	if res.NewLowQueueAlerted != link.LowQueueAlerted {
		if err := q.SetLinkLowQueueAlerted(ctx, db.SetLinkLowQueueAlertedParams{
			ID:              link.ID,
			LowQueueAlerted: res.NewLowQueueAlerted,
			UpdatedAt:       nowTS,
		}); err != nil {
			return ReconcileResult{}, nil, fmt.Errorf("update low_queue_alerted: %w", err)
		}
	}

	var emitted []db.InsertEventRow
	if res.EmitLowQueue {
		ev, err := events.Append(ctx, q, clk, events.NewEvent{
			Type:        events.TypeQueueLow,
			LinkID:      link.ID,
			SubjectType: "link",
			SubjectID:   link.ID,
			Payload:     map[string]any{"queued_count": len(res.Items)},
		})
		if err != nil {
			return ReconcileResult{}, nil, err
		}
		emitted = append(emitted, ev)
	}
	return res, emitted, nil
}

// HydrateSessions builds API SessionView objects with exercises and provenance for rows.
func HydrateSessions(ctx context.Context, q *db.Queries, rows []db.PlanSession, now time.Time, includeVisibility bool) ([]SessionView, error) {
	if len(rows) == 0 {
		return []SessionView{}, nil
	}

	ids := make([]pgtype.UUID, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}

	exRows, err := q.ListPlanExercisesBySessionIDs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("load plan exercises: %w", err)
	}
	exBySession := make(map[string][]PlanExerciseView, len(rows))
	for _, e := range exRows {
		sid := db.UUIDString(e.SessionID)
		exBySession[sid] = append(exBySession[sid], PlanExerciseView{
			ID:             db.UUIDString(e.ID),
			Exercise:       ExerciseRef{ID: db.UUIDString(e.ExerciseID), Name: e.ExerciseName},
			Position:       e.Position,
			TargetSets:     e.TargetSets,
			TargetReps:     e.TargetReps,
			TargetWeightKg: db.Float64PtrFromNumeric(e.TargetWeightKg),
			RestSeconds:    db.Int4Ptr(e.RestSeconds),
			Notes:          e.Notes,
		})
	}

	actorCache := make(map[string]db.Actor)
	out := make([]SessionView, 0, len(rows))
	for _, r := range rows {
		prov, err := provenance.Hydrate(ctx, q, actorCache, provenance.Fields{
			AuthorID:             r.AuthorID,
			AuthorKind:           r.AuthorKind,
			DraftID:              r.DraftID,
			ApprovedBy:           r.ApprovedBy,
			EditedBeforeApproval: r.EditedBeforeApproval,
		})
		if err != nil {
			return nil, err
		}

		sid := db.UUIDString(r.ID)
		exs := exBySession[sid]
		if exs == nil {
			exs = []PlanExerciseView{}
		}

		var visPtr *string
		if includeVisibility && r.Status == db.SessionStatusQueued {
			v := string(ClassifyVisibility(db.TimePtr(r.VisibleFrom), now))
			visPtr = &v
		}

		out = append(out, SessionView{
			ID:          sid,
			LinkID:      db.UUIDString(r.CoachClientID),
			Position:    r.Position,
			Title:       r.Title,
			Notes:       r.Notes,
			Status:      string(r.Status),
			VisibleFrom: db.TimePtr(r.VisibleFrom),
			Visibility:  visPtr,
			CompletedAt: db.TimePtr(r.CompletedAt),
			Exercises:   exs,
			Provenance:  prov,
		})
	}
	return out, nil
}

type validatedExercise struct {
	exerciseID     pgtype.UUID
	targetSets     int32
	targetReps     string
	targetWeightKg pgtype.Numeric
	restSeconds    pgtype.Int4
	notes          string
}

func validateExercises(exs []ExerciseInput) ([]validatedExercise, error) {
	out := make([]validatedExercise, 0, len(exs))
	for i, e := range exs {
		exID, err := db.ParseUUID(e.ExerciseID)
		if err != nil {
			return nil, domain.ValidationError(fmt.Sprintf("exercises[%d].exercise_id", i), "invalid exercise UUID")
		}
		if e.TargetSets < 1 || e.TargetSets > 20 {
			return nil, domain.ValidationError(fmt.Sprintf("exercises[%d].target_sets", i), "must be between 1 and 20")
		}
		reps := strings.TrimSpace(e.TargetReps)
		if reps == "" || len(reps) > 40 {
			return nil, domain.ValidationError(fmt.Sprintf("exercises[%d].target_reps", i), "must be between 1 and 40 characters")
		}
		if e.TargetWeightKg != nil && (*e.TargetWeightKg < 0 || *e.TargetWeightKg > 9999.99) {
			return nil, domain.ValidationError(fmt.Sprintf("exercises[%d].target_weight_kg", i), "must be between 0 and 9999.99")
		}
		weightNum, err := db.NumericFromFloat64Ptr(e.TargetWeightKg, 2)
		if err != nil {
			return nil, domain.ValidationError(fmt.Sprintf("exercises[%d].target_weight_kg", i), "invalid numeric value")
		}
		if e.RestSeconds != nil && *e.RestSeconds < 0 {
			return nil, domain.ValidationError(fmt.Sprintf("exercises[%d].rest_seconds", i), "must be >= 0")
		}
		out = append(out, validatedExercise{
			exerciseID:     exID,
			targetSets:     e.TargetSets,
			targetReps:     reps,
			targetWeightKg: weightNum,
			restSeconds:    db.NullableInt4(e.RestSeconds),
			notes:          strings.TrimSpace(e.Notes),
		})
	}
	return out, nil
}

func toQueueItems(rows []db.PlanSession) []QueueItem {
	items := make([]QueueItem, len(rows))
	for i, r := range rows {
		items[i] = QueueItem{
			ID:          db.UUIDString(r.ID),
			Position:    r.Position,
			VisibleFrom: db.TimePtr(r.VisibleFrom),
		}
	}
	return items
}
