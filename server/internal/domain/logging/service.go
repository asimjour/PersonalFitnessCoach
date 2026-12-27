package logging

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/access"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/clock"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/db"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/escalations"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/events"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/plans"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/storage"
)

const checkInWindow = 7 * 24 * time.Hour

// Service implements workout logging, skipping, check-ins, history, and progress (R-L1 to R-L6, R-I1, R-PR1).
type Service struct {
	pool                  *pgxpool.Pool
	clock                 clock.Clock
	dispatcher            *events.Dispatcher
	escalationMessageHook escalations.SystemMessageHook
	store                 storage.Store
}

// NewService constructs a logging domain service.
func NewService(pool *pgxpool.Pool, clk clock.Clock, dispatcher *events.Dispatcher) *Service {
	return &Service{
		pool:       pool,
		clock:      clk,
		dispatcher: dispatcher,
	}
}

// SetStore attaches object storage for signing custom exercise image URLs in history (R-EX3).
func (s *Service) SetStore(store storage.Store) {
	s.store = store
}

// SetEscalationMessageHook wires the S5 system-message writer hook for pain escalations (R-L5, R-E3).
func (s *Service) SetEscalationMessageHook(hook escalations.SystemMessageHook) {
	s.escalationMessageHook = hook
}

// SetLogInput describes one performed set inside a session log request.
type SetLogInput struct {
	ID              string   `json:"id"`
	ExerciseID      string   `json:"exercise_id"`
	SetNumber       int32    `json:"set_number"`
	Reps            *int32   `json:"reps"`
	WeightKg        *float64 `json:"weight_kg"`
	DurationSeconds *int32   `json:"duration_seconds"`
	RPE             *float64 `json:"rpe"`
}

// LogSessionInput holds the client request for POST /v1/sessions/{id}/log.
type LogSessionInput struct {
	ID          string
	StartedAt   *time.Time
	CompletedAt time.Time
	Notes       string
	Sets        []SetLogInput
}

// SetLogView is the API representation of a logged set.
type SetLogView struct {
	ID              string   `json:"id"`
	SessionLogID    string   `json:"session_log_id"`
	ExerciseID      string   `json:"exercise_id"`
	SetNumber       int32    `json:"set_number"`
	Reps            *int32   `json:"reps"`
	WeightKg        *float64 `json:"weight_kg"`
	DurationSeconds *int32   `json:"duration_seconds"`
	RPE             *float64 `json:"rpe"`
}

// SessionLogView is the API representation of a completed session log with its sets.
type SessionLogView struct {
	ID          string       `json:"id"`
	SessionID   string       `json:"session_id"`
	ClientID    string       `json:"client_id"`
	StartedAt   *time.Time   `json:"started_at"`
	CompletedAt time.Time    `json:"completed_at"`
	Notes       string       `json:"notes"`
	Sets        []SetLogView `json:"sets"`
	CreatedAt   time.Time    `json:"created_at"`
}

// CheckInInput holds the client request for POST /v1/session-logs/{id}/check-in.
type CheckInInput struct {
	ID        string
	Effort    int32
	Feeling   int32
	Pain      bool
	PainAreas []string
	Note      string
}

// CheckInView is the API representation of a post-session check-in.
type CheckInView struct {
	ID           string    `json:"id"`
	SessionLogID string    `json:"session_log_id"`
	Effort       int32     `json:"effort"`
	Feeling      int32     `json:"feeling"`
	Pain         bool      `json:"pain"`
	PainAreas    []string  `json:"pain_areas"`
	Note         string    `json:"note"`
	CreatedAt    time.Time `json:"created_at"`
}

// HistoryEntry combines a completed session, its log, sets, and optional check-in.
type HistoryEntry struct {
	Session plans.SessionView `json:"session"`
	Log     SessionLogView    `json:"log"`
	Sets    []SetLogView      `json:"sets"`
	CheckIn *CheckInView      `json:"check_in"`
}

// HistoryPage is a cursor-paginated history response (newest first).
type HistoryPage struct {
	Items      []HistoryEntry `json:"items"`
	NextCursor *string        `json:"next_cursor"`
}

// LogSession records a completed workout session with sets idempotently (R-L1, R-Q2, R-Q5, R-I1).
// Returns (view, created, err) where created=false indicates an idempotent replay (HTTP 200).
func (s *Service) LogSession(ctx context.Context, caller db.Actor, sessionIDStr string, in LogSessionInput) (SessionLogView, bool, error) {
	sessionID, err := db.ParseUUID(sessionIDStr)
	if err != nil {
		return SessionLogView{}, false, domain.ErrNotFound
	}
	logID, err := db.ParseUUID(in.ID)
	if err != nil {
		return SessionLogView{}, false, domain.ValidationError("id", "valid device-generated UUID is required")
	}
	if in.CompletedAt.IsZero() {
		return SessionLogView{}, false, domain.ValidationError("completed_at", "is required")
	}
	now := s.clock.Now().UTC()
	// R-L1: completed_at must not be in the future; may be in the past for offline sync.
	if in.CompletedAt.UTC().After(now) {
		return SessionLogView{}, false, domain.ValidationError("completed_at", "must not be in the future")
	}
	if in.StartedAt != nil && in.StartedAt.UTC().After(in.CompletedAt.UTC()) {
		return SessionLogView{}, false, domain.ValidationError("started_at", "must not be after completed_at")
	}

	parsedSets, err := validateSetLogs(in.Sets)
	if err != nil {
		return SessionLogView{}, false, err
	}

	notes := strings.TrimSpace(in.Notes)
	nowTS := db.Timestamptz(now)
	var out SessionLogView
	var created bool
	var emitted []db.InsertEventRow

	err = db.InTx(ctx, s.pool, func(q *db.Queries) error {
		session, txErr := q.GetPlanSessionByID(ctx, sessionID)
		if txErr != nil {
			if errors.Is(txErr, pgx.ErrNoRows) {
				return domain.ErrNotFound
			}
			return fmt.Errorf("load session: %w", txErr)
		}
		if _, txErr := access.Check(ctx, q, caller, session.CoachClientID, access.ActionLogWorkout); txErr != nil {
			return txErr
		}

		// R-I1: idempotency check by device-supplied session log id.
		existingLog, existErr := q.GetSessionLogByID(ctx, logID)
		if existErr == nil {
			if existingLog.ClientID != caller.ID || existingLog.SessionID != sessionID {
				return fmt.Errorf("%w: session log id already used for another session", domain.ErrConflict)
			}
			existingSets, txErr := q.ListSetLogsBySessionLog(ctx, existingLog.ID)
			if txErr != nil {
				return fmt.Errorf("load existing set logs: %w", txErr)
			}
			if !sessionLogMatches(existingLog, existingSets, in.StartedAt, in.CompletedAt, notes, parsedSets) {
				return fmt.Errorf("%w: session log id exists with different content", domain.ErrConflict)
			}
			out = toSessionLogView(existingLog, existingSets)
			created = false
			return nil
		}
		if !errors.Is(existErr, pgx.ErrNoRows) {
			return fmt.Errorf("check existing session log: %w", existErr)
		}

		link, txErr := q.LockCoachClient(ctx, session.CoachClientID)
		if txErr != nil {
			return fmt.Errorf("lock link: %w", txErr)
		}
		// Reload session under lock.
		session, txErr = q.GetPlanSessionByID(ctx, sessionID)
		if txErr != nil {
			return fmt.Errorf("reload session: %w", txErr)
		}

		// R-Q5: completing a hidden or scheduled session -> 404 for the client.
		if session.Status == db.SessionStatusQueued {
			if plans.ClassifyVisibility(db.TimePtr(session.VisibleFrom), now) != plans.VisibilityVisible {
				return domain.ErrNotFound
			}
		} else {
			return fmt.Errorf("%w: session is already %s", domain.ErrConflict, session.Status)
		}

		for _, st := range parsedSets {
			if _, txErr = q.GetExerciseByID(ctx, st.exerciseID); txErr != nil {
				if errors.Is(txErr, pgx.ErrNoRows) {
					return domain.ValidationErrorf("sets", "exercise %s not found", db.UUIDString(st.exerciseID))
				}
				return fmt.Errorf("verify set exercise: %w", txErr)
			}
		}

		completedTS := db.Timestamptz(in.CompletedAt.UTC())
		if _, txErr = q.MarkPlanSessionStatus(ctx, db.MarkPlanSessionStatusParams{
			ID:          session.ID,
			Status:      db.SessionStatusCompleted,
			CompletedAt: completedTS,
			UpdatedAt:   nowTS,
		}); txErr != nil {
			return fmt.Errorf("mark session completed: %w", txErr)
		}

		logRow, txErr := q.CreateSessionLog(ctx, db.CreateSessionLogParams{
			ID:          logID,
			SessionID:   session.ID,
			ClientID:    caller.ID,
			StartedAt:   db.NullableTimestamptz(in.StartedAt),
			CompletedAt: completedTS,
			Notes:       notes,
			CreatedAt:   nowTS,
		})
		if txErr != nil {
			return fmt.Errorf("create session log: %w", txErr)
		}

		insertedSets := make([]db.SetLog, 0, len(parsedSets))
		for _, st := range parsedSets {
			sr, txErr := q.CreateSetLog(ctx, db.CreateSetLogParams{
				ID:              st.id,
				SessionLogID:    logID,
				ExerciseID:      st.exerciseID,
				SetNumber:       st.setNumber,
				Reps:            st.reps,
				WeightKg:        st.weightKg,
				DurationSeconds: st.durationSeconds,
				Rpe:             st.rpe,
				CreatedAt:       nowTS,
			})
			if txErr != nil {
				return fmt.Errorf("create set log: %w", txErr)
			}
			insertedSets = append(insertedSets, sr)
		}

		// R-L1: update client's last_active_at.
		if txErr = q.TouchActorLastActive(ctx, db.TouchActorLastActiveParams{
			ID:        caller.ID,
			UpdatedAt: nowTS,
		}); txErr != nil {
			return fmt.Errorf("touch last_active_at: %w", txErr)
		}

		// R-Q2 & R-L1: reconcile remaining queue using completed_at + 24h.
		lowEvs, txErr := plans.ReconcileLinkQueueTx(ctx, q, s.clock, link, in.CompletedAt.UTC().Add(plans.RevealDelay))
		if txErr != nil {
			return txErr
		}

		ev, txErr := events.Append(ctx, q, s.clock, events.NewEvent{
			Type:        events.TypeSessionCompleted,
			LinkID:      session.CoachClientID,
			ActorID:     caller.ID,
			SubjectType: "session",
			SubjectID:   session.ID,
			Payload:     map[string]any{"session_log_id": db.UUIDString(logRow.ID)},
		})
		if txErr != nil {
			return txErr
		}
		emitted = append(emitted, ev)
		emitted = append(emitted, lowEvs...)

		out = toSessionLogView(logRow, insertedSets)
		created = true
		return nil
	})
	if err != nil {
		return SessionLogView{}, false, err
	}
	s.dispatcher.Dispatch(ctx, emitted)
	return out, created, nil
}

// SkipSession marks a visible queued session as skipped and applies R-Q2 using now + 24h (R-L2).
func (s *Service) SkipSession(ctx context.Context, caller db.Actor, sessionIDStr, reason string) (plans.SessionView, error) {
	sessionID, err := db.ParseUUID(sessionIDStr)
	if err != nil {
		return plans.SessionView{}, domain.ErrNotFound
	}

	now := s.clock.Now().UTC()
	nowTS := db.Timestamptz(now)
	var out plans.SessionView
	var emitted []db.InsertEventRow

	err = db.InTx(ctx, s.pool, func(q *db.Queries) error {
		session, txErr := q.GetPlanSessionByID(ctx, sessionID)
		if txErr != nil {
			if errors.Is(txErr, pgx.ErrNoRows) {
				return domain.ErrNotFound
			}
			return fmt.Errorf("load session: %w", txErr)
		}
		if _, txErr := access.Check(ctx, q, caller, session.CoachClientID, access.ActionLogWorkout); txErr != nil {
			return txErr
		}

		link, txErr := q.LockCoachClient(ctx, session.CoachClientID)
		if txErr != nil {
			return fmt.Errorf("lock link: %w", txErr)
		}
		session, txErr = q.GetPlanSessionByID(ctx, sessionID)
		if txErr != nil {
			return fmt.Errorf("reload session: %w", txErr)
		}

		if session.Status == db.SessionStatusQueued {
			if plans.ClassifyVisibility(db.TimePtr(session.VisibleFrom), now) != plans.VisibilityVisible {
				return domain.ErrNotFound
			}
		} else {
			return fmt.Errorf("%w: session is already %s", domain.ErrConflict, session.Status)
		}

		updated, txErr := q.MarkPlanSessionStatus(ctx, db.MarkPlanSessionStatusParams{
			ID:          session.ID,
			Status:      db.SessionStatusSkipped,
			CompletedAt: nowTS,
			UpdatedAt:   nowTS,
		})
		if txErr != nil {
			return fmt.Errorf("mark session skipped: %w", txErr)
		}

		lowEvs, txErr := plans.ReconcileLinkQueueTx(ctx, q, s.clock, link, now.Add(plans.RevealDelay))
		if txErr != nil {
			return txErr
		}

		payload := map[string]any{}
		if r := strings.TrimSpace(reason); r != "" {
			payload["reason"] = r
		}
		ev, txErr := events.Append(ctx, q, s.clock, events.NewEvent{
			Type:        events.TypeSessionSkipped,
			LinkID:      session.CoachClientID,
			ActorID:     caller.ID,
			SubjectType: "session",
			SubjectID:   session.ID,
			Payload:     payload,
		})
		if txErr != nil {
			return txErr
		}
		emitted = append(emitted, ev)
		emitted = append(emitted, lowEvs...)

		views, txErr := plans.HydrateSessionsWithStore(ctx, q, s.store, s.clock, []db.PlanSession{updated}, now, false)
		if txErr != nil {
			return txErr
		}
		out = views[0]
		return nil
	})
	if err != nil {
		return plans.SessionView{}, err
	}
	s.dispatcher.Dispatch(ctx, emitted)
	return out, nil
}

// SubmitCheckIn records a post-workout check-in idempotently (R-L3, R-L4, R-I1).
// Note: automatic pain escalations (R-L5) are wired in Milestone S4.
func (s *Service) SubmitCheckIn(ctx context.Context, caller db.Actor, sessionLogIDStr string, in CheckInInput) (CheckInView, bool, error) {
	sessionLogID, err := db.ParseUUID(sessionLogIDStr)
	if err != nil {
		return CheckInView{}, false, domain.ErrNotFound
	}
	checkInID, err := db.ParseUUID(in.ID)
	if err != nil {
		return CheckInView{}, false, domain.ValidationError("id", "valid device-generated UUID is required")
	}
	if in.Effort < 1 || in.Effort > 10 {
		return CheckInView{}, false, domain.ValidationError("effort", "must be between 1 and 10")
	}
	if in.Feeling < 1 || in.Feeling > 5 {
		return CheckInView{}, false, domain.ValidationError("feeling", "must be between 1 and 5")
	}

	areas := make([]string, 0, len(in.PainAreas))
	seenArea := make(map[string]struct{}, len(in.PainAreas))
	for _, raw := range in.PainAreas {
		a := strings.TrimSpace(raw)
		if _, ok := AllowedPainAreas[a]; !ok {
			return CheckInView{}, false, domain.ValidationErrorf("pain_areas", "unknown pain area %q", a)
		}
		if _, dup := seenArea[a]; !dup {
			seenArea[a] = struct{}{}
			areas = append(areas, a)
		}
	}
	// R-L4: pain=true requires at least one area.
	if in.Pain && len(areas) == 0 {
		return CheckInView{}, false, domain.ValidationError("pain_areas", "at least one pain area is required when pain is true")
	}
	if !in.Pain && len(areas) > 0 {
		return CheckInView{}, false, domain.ValidationError("pain_areas", "must be empty when pain is false")
	}

	note := strings.TrimSpace(in.Note)
	now := s.clock.Now().UTC()
	nowTS := db.Timestamptz(now)
	var out CheckInView
	var created bool
	var emitted []db.InsertEventRow

	err = db.InTx(ctx, s.pool, func(q *db.Queries) error {
		logRow, txErr := q.GetSessionLogByID(ctx, sessionLogID)
		if txErr != nil {
			if errors.Is(txErr, pgx.ErrNoRows) {
				return domain.ErrNotFound
			}
			return fmt.Errorf("load session log: %w", txErr)
		}
		session, txErr := q.GetPlanSessionByID(ctx, logRow.SessionID)
		if txErr != nil {
			return fmt.Errorf("load log session: %w", txErr)
		}
		res, txErr := access.Check(ctx, q, caller, session.CoachClientID, access.ActionLogWorkout)
		if txErr != nil {
			return txErr
		}

		// R-I1: idempotency check by device-supplied check-in id.
		existing, existErr := q.GetCheckInByID(ctx, checkInID)
		if existErr == nil {
			if existing.SessionLogID != sessionLogID || !checkInMatches(existing, in.Effort, in.Feeling, in.Pain, areas, note) {
				return fmt.Errorf("%w: check-in id exists with different content", domain.ErrConflict)
			}
			out = toCheckInView(existing)
			created = false
			return nil
		}
		if !errors.Is(existErr, pgx.ErrNoRows) {
			return fmt.Errorf("check existing check-in: %w", existErr)
		}

		// R-L3: once per session log.
		if _, dupErr := q.GetCheckInBySessionLogID(ctx, sessionLogID); dupErr == nil {
			return fmt.Errorf("%w: check-in already submitted for this session log", domain.ErrConflict)
		} else if !errors.Is(dupErr, pgx.ErrNoRows) {
			return fmt.Errorf("check duplicate check-in: %w", dupErr)
		}

		// R-L3: within 7 days of the session log.
		if now.Sub(logRow.CompletedAt.Time.UTC()) > checkInWindow {
			return fmt.Errorf("%w: check-in must be submitted within 7 days of completing the session", domain.ErrConflict)
		}

		row, txErr := q.CreateCheckIn(ctx, db.CreateCheckInParams{
			ID:           checkInID,
			SessionLogID: sessionLogID,
			Effort:       in.Effort,
			Feeling:      in.Feeling,
			Pain:         in.Pain,
			PainAreas:    areas,
			Note:         note,
			CreatedAt:    nowTS,
		})
		if txErr != nil {
			return fmt.Errorf("create check-in: %w", txErr)
		}

		if txErr = q.TouchActorLastActive(ctx, db.TouchActorLastActiveParams{
			ID:        caller.ID,
			UpdatedAt: nowTS,
		}); txErr != nil {
			return fmt.Errorf("touch last_active_at: %w", txErr)
		}

		ev, txErr := events.Append(ctx, q, s.clock, events.NewEvent{
			Type:        events.TypeCheckinSubmitted,
			LinkID:      session.CoachClientID,
			ActorID:     caller.ID,
			SubjectType: "check_in",
			SubjectID:   row.ID,
			Payload: map[string]any{
				"session_id": db.UUIDString(session.ID),
				"pain":       row.Pain,
				"effort":     row.Effort,
			},
		})
		if txErr != nil {
			return txErr
		}
		emitted = append(emitted, ev)

		// R-L5: a check-in with pain = true opens an escalation (reason 'pain') in the same transaction.
		if row.Pain {
			escNote := "Pain reported in: " + strings.Join(areas, ", ")
			if note != "" {
				escNote += " — " + note
			}
			_, escEvs, txErr := escalations.OpenTx(ctx, q, s.clock, escalations.OpenTxParams{
				Link:        res.Link,
				ActorID:     caller.ID,
				Reason:      db.EscalationReasonPain,
				SourceType:  "check_in",
				SourceID:    row.ID,
				Note:        escNote,
				MessageHook: s.escalationMessageHook,
			})
			if txErr != nil {
				return txErr
			}
			emitted = append(emitted, escEvs...)
		}

		out = toCheckInView(row)
		created = true
		return nil
	})
	if err != nil {
		return CheckInView{}, false, err
	}
	s.dispatcher.Dispatch(ctx, emitted)
	return out, created, nil
}

// ListHistory returns completed session logs (with session, sets, and check-in) newest first.
func (s *Service) ListHistory(ctx context.Context, caller db.Actor, linkIDStr, cursor string, limit int) (HistoryPage, error) {
	linkID, err := db.ParseUUID(linkIDStr)
	if err != nil {
		return HistoryPage{}, domain.ErrNotFound
	}
	pageSize, err := domain.NormalizeLimit(limit, 50, 200)
	if err != nil {
		return HistoryPage{}, err
	}

	q := db.New(s.pool)
	if _, err := access.Check(ctx, q, caller, linkID, access.ActionReadLink); err != nil {
		return HistoryPage{}, err
	}

	params := db.ListLinkHistoryParams{
		CoachClientID: linkID,
		Limit:         int32(pageSize + 1),
	}
	if cursor != "" {
		var c domain.TimeIDCursor
		if err := domain.DecodeCursor(cursor, &c); err != nil {
			return HistoryPage{}, err
		}
		id, err := db.ParseUUID(c.ID)
		if err != nil {
			return HistoryPage{}, domain.ValidationError("cursor", "invalid cursor id")
		}
		params.CursorCompletedAt = db.Timestamptz(c.Time)
		params.CursorID = id
	}

	rows, err := q.ListLinkHistory(ctx, params)
	if err != nil {
		return HistoryPage{}, fmt.Errorf("list link history: %w", err)
	}

	var nextCursor *string
	if len(rows) > pageSize {
		rows = rows[:pageSize]
		last := rows[len(rows)-1]
		enc, err := domain.EncodeCursor(domain.TimeIDCursor{
			Time: last.CompletedAt.Time.UTC(),
			ID:   db.UUIDString(last.LogID),
		})
		if err != nil {
			return HistoryPage{}, err
		}
		nextCursor = &enc
	}

	if len(rows) == 0 {
		return HistoryPage{Items: []HistoryEntry{}, NextCursor: nil}, nil
	}

	logIDs := make([]pgtype.UUID, len(rows))
	sessionRows := make([]db.PlanSession, len(rows))
	for i, r := range rows {
		logIDs[i] = r.LogID
		sr, err := q.GetPlanSessionByID(ctx, r.SessionID)
		if err != nil {
			return HistoryPage{}, fmt.Errorf("load history session: %w", err)
		}
		sessionRows[i] = sr
	}

	sessionViews, err := plans.HydrateSessionsWithStore(ctx, q, s.store, s.clock, sessionRows, s.clock.Now().UTC(), false)
	if err != nil {
		return HistoryPage{}, err
	}

	allSets, err := q.ListSetLogsBySessionLogIDs(ctx, logIDs)
	if err != nil {
		return HistoryPage{}, fmt.Errorf("load history sets: %w", err)
	}
	setsByLog := make(map[string][]db.SetLog, len(rows))
	for _, st := range allSets {
		lid := db.UUIDString(st.SessionLogID)
		setsByLog[lid] = append(setsByLog[lid], st)
	}

	allCheckIns, err := q.ListCheckInsBySessionLogIDs(ctx, logIDs)
	if err != nil {
		return HistoryPage{}, fmt.Errorf("load history check-ins: %w", err)
	}
	ciByLog := make(map[string]CheckInView, len(allCheckIns))
	for _, ci := range allCheckIns {
		ciByLog[db.UUIDString(ci.SessionLogID)] = toCheckInView(ci)
	}

	items := make([]HistoryEntry, 0, len(rows))
	for i, r := range rows {
		lid := db.UUIDString(r.LogID)
		logModel := db.SessionLog{
			ID:          r.LogID,
			SessionID:   r.SessionID,
			ClientID:    r.ClientID,
			StartedAt:   r.StartedAt,
			CompletedAt: r.CompletedAt,
			Notes:       r.LogNotes,
			CreatedAt:   r.LogCreatedAt,
		}
		logView := toSessionLogView(logModel, setsByLog[lid])
		var ciPtr *CheckInView
		if ci, ok := ciByLog[lid]; ok {
			v := ci
			ciPtr = &v
		}
		items = append(items, HistoryEntry{
			Session: sessionViews[i],
			Log:     logView,
			Sets:    logView.Sets,
			CheckIn: ciPtr,
		})
	}

	return HistoryPage{Items: items, NextCursor: nextCursor}, nil
}

// GetProgress returns per-day exercise metrics and all-time PRs for a link (R-PR1).
func (s *Service) GetProgress(ctx context.Context, caller db.Actor, linkIDStr, exerciseIDStr string) (ProgressReport, error) {
	linkID, err := db.ParseUUID(linkIDStr)
	if err != nil {
		return ProgressReport{}, domain.ErrNotFound
	}
	exID, err := db.ParseUUID(strings.TrimSpace(exerciseIDStr))
	if err != nil {
		return ProgressReport{}, domain.ValidationError("exercise_id", "valid exercise UUID is required")
	}

	q := db.New(s.pool)
	if _, err := access.Check(ctx, q, caller, linkID, access.ActionReadLink); err != nil {
		return ProgressReport{}, err
	}

	rows, err := q.ListProgressSets(ctx, db.ListProgressSetsParams{
		CoachClientID: linkID,
		ExerciseID:    exID,
	})
	if err != nil {
		return ProgressReport{}, fmt.Errorf("list progress sets: %w", err)
	}

	sets := make([]ProgressSet, 0, len(rows))
	for _, r := range rows {
		sets = append(sets, ProgressSet{
			CompletedAt: r.CompletedAt.Time.UTC(),
			Reps:        db.Int4Ptr(r.Reps),
			WeightKg:    db.Float64PtrFromNumeric(r.WeightKg),
		})
	}
	return ComputeProgress(db.UUIDString(exID), sets), nil
}

type validatedSetLog struct {
	id              pgtype.UUID
	exerciseID      pgtype.UUID
	setNumber       int32
	reps            pgtype.Int4
	weightKg        pgtype.Numeric
	durationSeconds pgtype.Int4
	rpe             pgtype.Numeric
	weightFloat     *float64
	rpeFloat        *float64
}

func validateSetLogs(sets []SetLogInput) ([]validatedSetLog, error) {
	seenIDs := make(map[string]struct{}, len(sets))
	out := make([]validatedSetLog, 0, len(sets))
	for i, st := range sets {
		id, err := db.ParseUUID(st.ID)
		if err != nil {
			return nil, domain.ValidationError(fmt.Sprintf("sets[%d].id", i), "valid device-generated UUID is required")
		}
		idStr := db.UUIDString(id)
		if _, dup := seenIDs[idStr]; dup {
			return nil, domain.ValidationError(fmt.Sprintf("sets[%d].id", i), "duplicate set log id in request")
		}
		seenIDs[idStr] = struct{}{}

		exID, err := db.ParseUUID(st.ExerciseID)
		if err != nil {
			return nil, domain.ValidationError(fmt.Sprintf("sets[%d].exercise_id", i), "invalid exercise UUID")
		}
		if st.SetNumber < 1 {
			return nil, domain.ValidationError(fmt.Sprintf("sets[%d].set_number", i), "must be >= 1")
		}
		if st.Reps != nil && *st.Reps < 0 {
			return nil, domain.ValidationError(fmt.Sprintf("sets[%d].reps", i), "must be >= 0")
		}
		if st.WeightKg != nil && (*st.WeightKg < 0 || *st.WeightKg > 9999.99) {
			return nil, domain.ValidationError(fmt.Sprintf("sets[%d].weight_kg", i), "must be between 0 and 9999.99")
		}
		if st.DurationSeconds != nil && *st.DurationSeconds < 0 {
			return nil, domain.ValidationError(fmt.Sprintf("sets[%d].duration_seconds", i), "must be >= 0")
		}
		if st.RPE != nil && (*st.RPE < 1 || *st.RPE > 10) {
			return nil, domain.ValidationError(fmt.Sprintf("sets[%d].rpe", i), "must be between 1 and 10")
		}

		wNum, err := db.NumericFromFloat64Ptr(st.WeightKg, 2)
		if err != nil {
			return nil, domain.ValidationError(fmt.Sprintf("sets[%d].weight_kg", i), "invalid numeric value")
		}
		rpeNum, err := db.NumericFromFloat64Ptr(st.RPE, 1)
		if err != nil {
			return nil, domain.ValidationError(fmt.Sprintf("sets[%d].rpe", i), "invalid numeric value")
		}

		out = append(out, validatedSetLog{
			id:              id,
			exerciseID:      exID,
			setNumber:       st.SetNumber,
			reps:            db.NullableInt4(st.Reps),
			weightKg:        wNum,
			durationSeconds: db.NullableInt4(st.DurationSeconds),
			rpe:             rpeNum,
			weightFloat:     st.WeightKg,
			rpeFloat:        st.RPE,
		})
	}
	return out, nil
}

func sessionLogMatches(existing db.SessionLog, existingSets []db.SetLog, startedAt *time.Time, completedAt time.Time, notes string, reqSets []validatedSetLog) bool {
	if existing.Notes != notes {
		return false
	}
	if !sameTime(existing.CompletedAt.Time, completedAt) {
		return false
	}
	if existing.StartedAt.Valid != (startedAt != nil) {
		return false
	}
	if startedAt != nil && !sameTime(existing.StartedAt.Time, *startedAt) {
		return false
	}
	if len(existingSets) != len(reqSets) {
		return false
	}
	byID := make(map[string]db.SetLog, len(existingSets))
	for _, s := range existingSets {
		byID[db.UUIDString(s.ID)] = s
	}
	for _, rs := range reqSets {
		es, ok := byID[db.UUIDString(rs.id)]
		if !ok {
			return false
		}
		if es.ExerciseID != rs.exerciseID || es.SetNumber != rs.setNumber {
			return false
		}
		if es.Reps != rs.reps || es.DurationSeconds != rs.durationSeconds {
			return false
		}
		if !sameOptFloat(db.Float64PtrFromNumeric(es.WeightKg), rs.weightFloat, 2) {
			return false
		}
		if !sameOptFloat(db.Float64PtrFromNumeric(es.Rpe), rs.rpeFloat, 1) {
			return false
		}
	}
	return true
}

func checkInMatches(existing db.CheckIn, effort, feeling int32, pain bool, areas []string, note string) bool {
	if existing.Effort != effort || existing.Feeling != feeling || existing.Pain != pain || existing.Note != note {
		return false
	}
	a := append([]string(nil), existing.PainAreas...)
	b := append([]string(nil), areas...)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}

func sameTime(a, b time.Time) bool {
	return a.UTC().Truncate(time.Microsecond).Equal(b.UTC().Truncate(time.Microsecond))
}

func sameOptFloat(a, b *float64, scale int) bool {
	if (a == nil) != (b == nil) {
		return false
	}
	if a == nil {
		return true
	}
	p := math.Pow10(scale)
	return math.Round(*a*p) == math.Round(*b*p)
}

func toSessionLogView(logRow db.SessionLog, sets []db.SetLog) SessionLogView {
	setViews := make([]SetLogView, 0, len(sets))
	for _, st := range sets {
		setViews = append(setViews, SetLogView{
			ID:              db.UUIDString(st.ID),
			SessionLogID:    db.UUIDString(st.SessionLogID),
			ExerciseID:      db.UUIDString(st.ExerciseID),
			SetNumber:       st.SetNumber,
			Reps:            db.Int4Ptr(st.Reps),
			WeightKg:        db.Float64PtrFromNumeric(st.WeightKg),
			DurationSeconds: db.Int4Ptr(st.DurationSeconds),
			RPE:             db.Float64PtrFromNumeric(st.Rpe),
		})
	}
	return SessionLogView{
		ID:          db.UUIDString(logRow.ID),
		SessionID:   db.UUIDString(logRow.SessionID),
		ClientID:    db.UUIDString(logRow.ClientID),
		StartedAt:   db.TimePtr(logRow.StartedAt),
		CompletedAt: logRow.CompletedAt.Time.UTC(),
		Notes:       logRow.Notes,
		Sets:        setViews,
		CreatedAt:   logRow.CreatedAt.Time.UTC(),
	}
}

func toCheckInView(ci db.CheckIn) CheckInView {
	areas := ci.PainAreas
	if areas == nil {
		areas = []string{}
	}
	return CheckInView{
		ID:           db.UUIDString(ci.ID),
		SessionLogID: db.UUIDString(ci.SessionLogID),
		Effort:       ci.Effort,
		Feeling:      ci.Feeling,
		Pain:         ci.Pain,
		PainAreas:    areas,
		Note:         ci.Note,
		CreatedAt:    ci.CreatedAt.Time.UTC(),
	}
}
