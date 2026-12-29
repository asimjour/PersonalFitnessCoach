package plans

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/access"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/ai"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/db"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/events"
)

const (
	maxProposalNoteRunes = 1000
	aiHistoryWindowDays  = 90
)

// CreateProposal generates a new AI session proposal for an active link (R-AI1 to R-AI12).
func (s *Service) CreateProposal(ctx context.Context, caller db.Actor, linkIDStr, note string) (SessionView, error) {
	linkID, err := db.ParseUUID(linkIDStr)
	if err != nil {
		return SessionView{}, domain.ErrNotFound
	}
	trimmedNote := strings.TrimSpace(note)
	if utf8.RuneCountInString(trimmedNote) > maxProposalNoteRunes {
		return SessionView{}, domain.ValidationErrorf("note", "must be at most %d characters", maxProposalNoteRunes)
	}

	q := db.New(s.pool)
	link, err := requireHumanCoachOnActiveLink(ctx, q, caller, linkID, false)
	if err != nil {
		return SessionView{}, err
	}

	now := s.clock.Now().UTC()
	if err := s.checkConsentAndQuotas(ctx, q, caller.ID, link, true, now); err != nil {
		return SessionView{}, err
	}

	aiCtx, err := s.buildAIContext(ctx, q, link, caller.ID, trimmedNote, now)
	if err != nil {
		return SessionView{}, err
	}
	if len(aiCtx.ExerciseLibrary) < 5 {
		return SessionView{}, fmt.Errorf("%w: at least 5 exercises are required in the library to generate a proposal", domain.ErrConflict)
	}

	// Record daily usage attempt before calling the model so quota protects Vertex AI spend (R-AI9).
	if err := q.InsertAIProposalUsage(ctx, db.InsertAIProposalUsageParams{
		CoachID:       caller.ID,
		CoachClientID: link.ID,
		CreatedAt:     db.Timestamptz(now),
	}); err != nil {
		return SessionView{}, fmt.Errorf("record ai proposal usage: %w", err)
	}

	res, err := ai.GenerateWithRetry(ctx, s.proposer, aiCtx, s.logger)
	if err != nil {
		return SessionView{}, err
	}

	contextJSON, err := json.Marshal(aiCtx)
	if err != nil {
		return SessionView{}, fmt.Errorf("marshal ai context: %w", err)
	}
	spotterID, err := db.ParseUUID(ai.SpotterAIActorID)
	if err != nil {
		return SessionView{}, fmt.Errorf("parse spotter ai actor id: %w", err)
	}
	parsedExs, err := proposedExercisesToValidated(res.Output.Exercises)
	if err != nil {
		return SessionView{}, err
	}

	var createdView SessionView
	var emitted []db.InsertEventRow

	err = db.InTx(ctx, s.pool, func(txQ *db.Queries) error {
		lockedLink, txErr := txQ.LockCoachClient(ctx, link.ID)
		if txErr != nil {
			return fmt.Errorf("lock coach_client: %w", txErr)
		}
		if lockedLink.Status != db.LinkStatusActive {
			return fmt.Errorf("%w: coaching link has ended", domain.ErrForbidden)
		}
		openCount, txErr := txQ.CountOpenProposalsByLink(ctx, link.ID)
		if txErr != nil {
			return fmt.Errorf("count open proposals: %w", txErr)
		}
		if openCount >= s.maxOpenProposals {
			return fmt.Errorf("%w: client already has %d open session proposals (max %d)", domain.ErrConflict, openCount, s.maxOpenProposals)
		}

		writeNow := s.clock.Now().UTC()
		nowTS := db.Timestamptz(writeNow)
		created, txErr := txQ.CreateProposedSession(ctx, db.CreateProposedSessionParams{
			CoachClientID: link.ID,
			Title:         strings.TrimSpace(res.Output.Title),
			Notes:         strings.TrimSpace(res.Output.Notes),
			AuthorID:      spotterID,
			AiRationale:   strings.TrimSpace(res.Output.Rationale),
			AiModel:       res.Model,
			AiContext:     contextJSON,
			AiRequestedBy: caller.ID,
			CreatedAt:     nowTS,
		})
		if txErr != nil {
			return fmt.Errorf("create proposed session: %w", txErr)
		}
		for i, ex := range parsedExs {
			if _, txErr = txQ.InsertPlanExercise(ctx, db.InsertPlanExerciseParams{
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
				return fmt.Errorf("insert proposed exercise: %w", txErr)
			}
		}

		ev, txErr := events.Append(ctx, txQ, s.clock, events.NewEvent{
			Type:        events.TypeProposalCreated,
			LinkID:      link.ID,
			ActorID:     caller.ID,
			SubjectType: "session",
			SubjectID:   created.ID,
			Payload:     map[string]any{"model": res.Model},
		})
		if txErr != nil {
			return txErr
		}
		emitted = append(emitted, ev)

		views, txErr := HydrateSessionsWithStore(ctx, txQ, s.store, s.clock, []db.PlanSession{created}, writeNow, true)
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

// RegenerateProposal replaces an existing proposed session in place (R-AI7, R-AI8, R-AI9, R-AI10, R-AI11).
func (s *Service) RegenerateProposal(ctx context.Context, caller db.Actor, sessionIDStr, note string) (SessionView, error) {
	sessionID, err := db.ParseUUID(sessionIDStr)
	if err != nil {
		return SessionView{}, domain.ErrNotFound
	}
	trimmedNote := strings.TrimSpace(note)
	if utf8.RuneCountInString(trimmedNote) > maxProposalNoteRunes {
		return SessionView{}, domain.ValidationErrorf("note", "must be at most %d characters", maxProposalNoteRunes)
	}

	q := db.New(s.pool)
	row, err := q.GetPlanSessionByID(ctx, sessionID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return SessionView{}, domain.ErrNotFound
		}
		return SessionView{}, fmt.Errorf("load session: %w", err)
	}
	link, err := requireHumanCoachOnActiveLink(ctx, q, caller, row.CoachClientID, row.Status == db.SessionStatusProposed)
	if err != nil {
		return SessionView{}, err
	}
	if row.Status != db.SessionStatusProposed {
		return SessionView{}, fmt.Errorf("%w: only proposed sessions can be regenerated", domain.ErrConflict)
	}

	now := s.clock.Now().UTC()
	if err := s.checkConsentAndQuotas(ctx, q, caller.ID, link, false, now); err != nil {
		return SessionView{}, err
	}

	aiCtx, err := s.buildAIContext(ctx, q, link, caller.ID, trimmedNote, now)
	if err != nil {
		return SessionView{}, err
	}
	if len(aiCtx.ExerciseLibrary) < 5 {
		return SessionView{}, fmt.Errorf("%w: at least 5 exercises are required in the library to generate a proposal", domain.ErrConflict)
	}

	if err := q.InsertAIProposalUsage(ctx, db.InsertAIProposalUsageParams{
		CoachID:       caller.ID,
		CoachClientID: link.ID,
		CreatedAt:     db.Timestamptz(now),
	}); err != nil {
		return SessionView{}, fmt.Errorf("record ai proposal usage: %w", err)
	}

	res, err := ai.GenerateWithRetry(ctx, s.proposer, aiCtx, s.logger)
	if err != nil {
		return SessionView{}, err
	}

	contextJSON, err := json.Marshal(aiCtx)
	if err != nil {
		return SessionView{}, fmt.Errorf("marshal ai context: %w", err)
	}
	spotterID, err := db.ParseUUID(ai.SpotterAIActorID)
	if err != nil {
		return SessionView{}, fmt.Errorf("parse spotter ai actor id: %w", err)
	}
	parsedExs, err := proposedExercisesToValidated(res.Output.Exercises)
	if err != nil {
		return SessionView{}, err
	}

	var updatedView SessionView
	var emitted []db.InsertEventRow

	err = db.InTx(ctx, s.pool, func(txQ *db.Queries) error {
		lockedLink, txErr := txQ.LockCoachClient(ctx, link.ID)
		if txErr != nil {
			return fmt.Errorf("lock coach_client: %w", txErr)
		}
		if lockedLink.Status != db.LinkStatusActive {
			return fmt.Errorf("%w: coaching link has ended", domain.ErrForbidden)
		}

		writeNow := s.clock.Now().UTC()
		nowTS := db.Timestamptz(writeNow)
		replaced, txErr := txQ.ReplaceProposedSessionInPlace(ctx, db.ReplaceProposedSessionInPlaceParams{
			ID:            row.ID,
			Title:         strings.TrimSpace(res.Output.Title),
			Notes:         strings.TrimSpace(res.Output.Notes),
			AuthorID:      spotterID,
			AiRationale:   strings.TrimSpace(res.Output.Rationale),
			AiModel:       res.Model,
			AiContext:     contextJSON,
			AiRequestedBy: caller.ID,
			UpdatedAt:     nowTS,
		})
		if txErr != nil {
			if errors.Is(txErr, pgx.ErrNoRows) {
				return fmt.Errorf("%w: session is no longer proposed", domain.ErrConflict)
			}
			return fmt.Errorf("replace proposed session: %w", txErr)
		}

		if txErr = txQ.DeletePlanExercisesBySession(ctx, row.ID); txErr != nil {
			return fmt.Errorf("clear proposed exercises: %w", txErr)
		}
		for i, ex := range parsedExs {
			if _, txErr = txQ.InsertPlanExercise(ctx, db.InsertPlanExerciseParams{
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
				return fmt.Errorf("insert regenerated exercise: %w", txErr)
			}
		}

		ev, txErr := events.Append(ctx, txQ, s.clock, events.NewEvent{
			Type:        events.TypeProposalRegenerated,
			LinkID:      link.ID,
			ActorID:     caller.ID,
			SubjectType: "session",
			SubjectID:   row.ID,
			Payload:     map[string]any{"model": res.Model},
		})
		if txErr != nil {
			return txErr
		}
		emitted = append(emitted, ev)

		views, txErr := HydrateSessionsWithStore(ctx, txQ, s.store, s.clock, []db.PlanSession{replaced}, writeNow, true)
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

// AcceptProposal moves a proposed session into the client's queue with R-Q1/R-Q3 reconciliation
// and provenance approval, emitting session.created and proposal.accepted (R-AI7, R-AI8, R-AI11).
func (s *Service) AcceptProposal(ctx context.Context, caller db.Actor, sessionIDStr string, position *int32) (SessionView, error) {
	sessionID, err := db.ParseUUID(sessionIDStr)
	if err != nil {
		return SessionView{}, domain.ErrNotFound
	}
	if position != nil && *position < 1 {
		return SessionView{}, domain.ValidationError("position", "must be >= 1")
	}

	now := s.clock.Now().UTC()
	var acceptedView SessionView
	var emitted []db.InsertEventRow

	err = db.InTx(ctx, s.pool, func(q *db.Queries) error {
		row, txErr := q.GetPlanSessionByID(ctx, sessionID)
		if txErr != nil {
			if errors.Is(txErr, pgx.ErrNoRows) {
				return domain.ErrNotFound
			}
			return fmt.Errorf("load session: %w", txErr)
		}
		if _, txErr := requireHumanCoachOnActiveLink(ctx, q, caller, row.CoachClientID, row.Status == db.SessionStatusProposed); txErr != nil {
			return txErr
		}
		if row.Status != db.SessionStatusProposed {
			return fmt.Errorf("%w: only proposed sessions can be accepted", domain.ErrConflict)
		}

		link, txErr := q.LockCoachClient(ctx, row.CoachClientID)
		if txErr != nil {
			return fmt.Errorf("lock coach_client: %w", txErr)
		}
		queued, txErr := q.ListQueuedSessionsByLink(ctx, link.ID)
		if txErr != nil {
			return fmt.Errorf("list queued sessions: %w", txErr)
		}

		nowTS := db.Timestamptz(now)
		accepted, txErr := q.AcceptProposedSession(ctx, db.AcceptProposedSessionParams{
			ID:         row.ID,
			Position:   int32(len(queued) + 1),
			ApprovedBy: caller.ID,
			UpdatedAt:  nowTS,
		})
		if txErr != nil {
			if errors.Is(txErr, pgx.ErrNoRows) {
				return fmt.Errorf("%w: session is no longer proposed", domain.ErrConflict)
			}
			return fmt.Errorf("accept proposed session: %w", txErr)
		}

		items := InsertItem(toQueueItems(queued), QueueItem{ID: db.UUIDString(accepted.ID)}, position)
		_, lowEvs, txErr := applyReconcileTx(ctx, q, s.clock, link, items, now)
		if txErr != nil {
			return txErr
		}

		refreshed, txErr := q.GetPlanSessionByID(ctx, accepted.ID)
		if txErr != nil {
			return fmt.Errorf("reload accepted session: %w", txErr)
		}
		isVisible := ClassifyVisibility(db.TimePtr(refreshed.VisibleFrom), now) == VisibilityVisible

		evCreated, txErr := events.Append(ctx, q, s.clock, events.NewEvent{
			Type:        events.TypeSessionCreated,
			LinkID:      link.ID,
			ActorID:     caller.ID,
			SubjectType: "session",
			SubjectID:   refreshed.ID,
			Payload:     map[string]any{"visible": isVisible},
		})
		if txErr != nil {
			return txErr
		}
		evAccepted, txErr := events.Append(ctx, q, s.clock, events.NewEvent{
			Type:        events.TypeProposalAccepted,
			LinkID:      link.ID,
			ActorID:     caller.ID,
			SubjectType: "session",
			SubjectID:   refreshed.ID,
			Payload:     map[string]any{"visible": isVisible, "edited": refreshed.EditedBeforeApproval},
		})
		if txErr != nil {
			return txErr
		}
		emitted = append(emitted, evCreated, evAccepted)
		emitted = append(emitted, lowEvs...)

		views, txErr := HydrateSessionsWithStore(ctx, q, s.store, s.clock, []db.PlanSession{refreshed}, now, true)
		if txErr != nil {
			return txErr
		}
		acceptedView = views[0]
		return nil
	})
	if err != nil {
		return SessionView{}, err
	}
	s.dispatcher.Dispatch(ctx, emitted)
	return acceptedView, nil
}

func (s *Service) updateProposedSessionTx(
	ctx context.Context,
	q *db.Queries,
	caller db.Actor,
	row db.PlanSession,
	in UpdateSessionInput,
	parsedExs []validatedExercise,
	now time.Time,
) (SessionView, error) {
	if _, err := requireHumanCoachOnActiveLink(ctx, q, caller, row.CoachClientID, true); err != nil {
		return SessionView{}, err
	}
	nowTS := db.Timestamptz(now)
	title := row.Title
	if in.Title != nil {
		title = strings.TrimSpace(*in.Title)
	}
	notes := row.Notes
	if in.Notes != nil {
		notes = strings.TrimSpace(*in.Notes)
	}

	// R-AI7: keep Spotter AI as author_id/author_kind, keep approved_by NULL, mark edited_before_approval = true.
	if _, err := q.UpdatePlanSessionDetails(ctx, db.UpdatePlanSessionDetailsParams{
		ID:                   row.ID,
		Title:                title,
		Notes:                notes,
		AuthorID:             row.AuthorID,
		AuthorKind:           row.AuthorKind,
		DraftID:              row.DraftID,
		ApprovedBy:           pgtype.UUID{},
		EditedBeforeApproval: true,
		UpdatedAt:            nowTS,
	}); err != nil {
		return SessionView{}, fmt.Errorf("update proposed session details: %w", err)
	}

	if in.HasExercises {
		if err := verifyExercisesExist(ctx, q, parsedExs); err != nil {
			return SessionView{}, err
		}
		if err := q.DeletePlanExercisesBySession(ctx, row.ID); err != nil {
			return SessionView{}, fmt.Errorf("clear proposed session exercises: %w", err)
		}
		for i, ex := range parsedExs {
			if _, err := q.InsertPlanExercise(ctx, db.InsertPlanExerciseParams{
				SessionID:      row.ID,
				ExerciseID:     ex.exerciseID,
				Position:       int32(i + 1),
				TargetSets:     ex.targetSets,
				TargetReps:     ex.targetReps,
				TargetWeightKg: ex.targetWeightKg,
				RestSeconds:    ex.restSeconds,
				Notes:          ex.notes,
				CreatedAt:      nowTS,
			}); err != nil {
				return SessionView{}, fmt.Errorf("insert proposed plan exercise: %w", err)
			}
		}
	}

	refreshed, err := q.GetPlanSessionByID(ctx, row.ID)
	if err != nil {
		return SessionView{}, fmt.Errorf("reload proposed session: %w", err)
	}
	views, err := HydrateSessionsWithStore(ctx, q, s.store, s.clock, []db.PlanSession{refreshed}, now, true)
	if err != nil {
		return SessionView{}, err
	}
	return views[0], nil
}

func (s *Service) discardProposedSessionTx(
	ctx context.Context,
	q *db.Queries,
	caller db.Actor,
	row db.PlanSession,
) ([]db.InsertEventRow, error) {
	if _, err := requireHumanCoachOnActiveLink(ctx, q, caller, row.CoachClientID, true); err != nil {
		return nil, err
	}
	if err := q.DeletePlanSession(ctx, row.ID); err != nil {
		return nil, fmt.Errorf("delete proposed session: %w", err)
	}
	ev, err := events.Append(ctx, q, s.clock, events.NewEvent{
		Type:        events.TypeProposalDiscarded,
		LinkID:      row.CoachClientID,
		ActorID:     caller.ID,
		SubjectType: "session",
		SubjectID:   row.ID,
		Payload:     map[string]any{},
	})
	if err != nil {
		return nil, err
	}
	return []db.InsertEventRow{ev}, nil
}

// requireHumanCoachOnActiveLink enforces R-AI8:
// - unrelated actors -> 404 (R-X1)
// - client -> 404 when clientNotFound is true (proposed session resources), else 403/404 (404 to avoid leaking)
// - AI coach, assistant, supervisor, admin -> 403
// - ended link -> 403
func requireHumanCoachOnActiveLink(
	ctx context.Context,
	q *db.Queries,
	caller db.Actor,
	linkID pgtype.UUID,
	clientNotFound bool,
) (db.CoachClient, error) {
	res, err := access.Check(ctx, q, caller, linkID, access.ActionReadLink)
	if err != nil {
		return db.CoachClient{}, err
	}
	if res.Relation == access.RelationClient {
		if clientNotFound {
			return db.CoachClient{}, domain.ErrNotFound
		}
		return db.CoachClient{}, fmt.Errorf("%w: clients cannot manage AI session proposals", domain.ErrForbidden)
	}
	if res.Relation != access.RelationCoach || caller.Kind != db.ActorKindHuman {
		return db.CoachClient{}, fmt.Errorf("%w: only the human coach can manage AI session proposals", domain.ErrForbidden)
	}
	if res.Link.Status != db.LinkStatusActive {
		return db.CoachClient{}, fmt.Errorf("%w: coaching link has ended", domain.ErrForbidden)
	}
	return res.Link, nil
}

func (s *Service) checkConsentAndQuotas(
	ctx context.Context,
	q *db.Queries,
	coachID pgtype.UUID,
	link db.CoachClient,
	checkOpenLimit bool,
	now time.Time,
) error {
	client, err := q.GetActorByID(ctx, link.ClientID)
	if err != nil {
		return fmt.Errorf("load client actor: %w", err)
	}
	// R-AI10: proposals allowed only when ai_planning_consent is explicitly true.
	if !client.AiPlanningConsent.Valid || !client.AiPlanningConsent.Bool {
		return fmt.Errorf("%w: This client hasn't allowed AI-assisted planning", domain.ErrConflict)
	}

	if checkOpenLimit {
		openCount, err := q.CountOpenProposalsByLink(ctx, link.ID)
		if err != nil {
			return fmt.Errorf("count open proposals: %w", err)
		}
		if openCount >= s.maxOpenProposals {
			return fmt.Errorf("%w: client already has %d open session proposals (max %d)", domain.ErrConflict, openCount, s.maxOpenProposals)
		}
	}

	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	dayEnd := dayStart.Add(24 * time.Hour)
	dailyCount, err := q.CountCoachDailyProposalUsage(ctx, db.CountCoachDailyProposalUsageParams{
		CoachID:     coachID,
		CreatedAt:   db.Timestamptz(dayStart),
		CreatedAt_2: db.Timestamptz(dayEnd),
	})
	if err != nil {
		return fmt.Errorf("count daily coach proposal usage: %w", err)
	}
	if dailyCount >= s.maxDailyProposalsPerCoach {
		return fmt.Errorf("%w: daily AI proposal limit (%d) reached for today", domain.ErrRateLimited, s.maxDailyProposalsPerCoach)
	}
	return nil
}

// buildAIContext assembles the strictly PII-free ai.Context stored in ai_context and sent to Gemini (R-AI3).
func (s *Service) buildAIContext(
	ctx context.Context,
	q *db.Queries,
	link db.CoachClient,
	coachID pgtype.UUID,
	note string,
	now time.Time,
) (ai.Context, error) {
	// 1. Latest client profile version (including coach-only summary).
	profCtx := ai.ProfileContext{
		TrainingFocus: []string{},
		InjuryAreas:   []string{},
	}
	pv, err := q.GetLatestClientProfileVersion(ctx, link.ClientID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return ai.Context{}, fmt.Errorf("load client profile for ai context: %w", err)
	}
	if err == nil {
		tf := pv.TrainingFocus
		if tf == nil {
			tf = []string{}
		}
		ia := pv.InjuryAreas
		if ia == nil {
			ia = []string{}
		}
		profCtx = ai.ProfileContext{
			About:           pv.About,
			ExperienceLevel: pv.ExperienceLevel,
			TrainingFocus:   tf,
			Goals:           pv.Goals,
			Injuries:        pv.Injuries,
			InjuryAreas:     ia,
			CurrentRoutine:  pv.CurrentRoutine,
			DaysPerWeek:     db.Int4Ptr(pv.DaysPerWeek),
			SessionMinutes:  db.Int4Ptr(pv.SessionMinutes),
			Equipment:       pv.Equipment,
			Schedule:        pv.Schedule,
			Preferences:     pv.Preferences,
			Summary:         pv.Summary,
		}
	}

	// 2. Coach standing instructions (or default template when empty).
	coachInstr := ai.DefaultCoachInstructions
	cp, err := q.GetCoachProfile(ctx, coachID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return ai.Context{}, fmt.Errorf("load coach profile for ai context: %w", err)
	}
	if err == nil && strings.TrimSpace(cp.AiInstructions) != "" {
		coachInstr = cp.AiInstructions
	}

	// 3. Exercise library available to the coach (shared + coach's own).
	library, err := loadCoachExerciseLibrary(ctx, q, coachID)
	if err != nil {
		return ai.Context{}, err
	}
	exNameByID := make(map[string]string, len(library))
	for _, ex := range library {
		exNameByID[ex.ID] = ex.Name
	}

	// 4. Recent history: last 8 completed or skipped sessions in the past 90 days, newest first.
	cutoff := now.Add(-time.Duration(aiHistoryWindowDays) * 24 * time.Hour)
	recentRows, err := q.ListRecentCompletedOrSkippedForAI(ctx, db.ListRecentCompletedOrSkippedForAIParams{
		CoachClientID: link.ID,
		CompletedAt:   db.Timestamptz(cutoff),
	})
	if err != nil {
		return ai.Context{}, fmt.Errorf("load recent sessions for ai context: %w", err)
	}
	history, err := buildRecentHistoryContext(ctx, q, recentRows, exNameByID, now)
	if err != nil {
		return ai.Context{}, err
	}

	// 5. Already-queued sessions (titles and exercise names) so the proposal avoids repetition.
	queuedRows, err := q.ListQueuedSessionsByLink(ctx, link.ID)
	if err != nil {
		return ai.Context{}, fmt.Errorf("load queued sessions for ai context: %w", err)
	}
	queuedCtx, err := buildQueuedSessionsContext(ctx, q, queuedRows)
	if err != nil {
		return ai.Context{}, err
	}

	return ai.Context{
		Profile:            profCtx,
		CoachInstructions:  coachInstr,
		ClientInstructions: link.AiInstructions,
		RecentHistory:      history,
		QueuedSessions:     queuedCtx,
		ExerciseLibrary:    library,
		Note:               note,
	}, nil
}

func loadCoachExerciseLibrary(ctx context.Context, q *db.Queries, coachID pgtype.UUID) ([]ai.LibraryExerciseContext, error) {
	const pageSize = 200
	var out []ai.LibraryExerciseContext
	var cursorName pgtype.Text
	var cursorID pgtype.UUID

	for {
		rows, err := q.ListExercises(ctx, db.ListExercisesParams{
			Limit:        pageSize,
			OwnerCoachID: coachID,
			Q:            pgtype.Text{},
			CursorName:   cursorName,
			CursorID:     cursorID,
		})
		if err != nil {
			return nil, fmt.Errorf("load exercise library for ai context: %w", err)
		}
		for _, r := range rows {
			out = append(out, ai.LibraryExerciseContext{
				ID:          db.UUIDString(r.ID),
				Name:        r.Name,
				MuscleGroup: r.MuscleGroup,
				Equipment:   r.Equipment,
			})
		}
		if len(rows) < pageSize {
			break
		}
		last := rows[len(rows)-1]
		cursorName = pgtype.Text{String: last.Name, Valid: true}
		cursorID = last.ID
	}
	if out == nil {
		out = []ai.LibraryExerciseContext{}
	}
	return out, nil
}

func buildRecentHistoryContext(
	ctx context.Context,
	q *db.Queries,
	recentRows []db.PlanSession,
	exNameByID map[string]string,
	now time.Time,
) ([]ai.HistorySessionContext, error) {
	if len(recentRows) == 0 {
		return []ai.HistorySessionContext{}, nil
	}

	sessionIDs := make([]pgtype.UUID, len(recentRows))
	for i, r := range recentRows {
		sessionIDs[i] = r.ID
	}

	planExRows, err := q.ListPlanExercisesBySessionIDs(ctx, sessionIDs)
	if err != nil {
		return nil, fmt.Errorf("load plan exercises for ai history: %w", err)
	}
	planExBySession := make(map[string][]db.ListPlanExercisesBySessionIDsRow, len(recentRows))
	for _, pe := range planExRows {
		sid := db.UUIDString(pe.SessionID)
		planExBySession[sid] = append(planExBySession[sid], pe)
		exNameByID[db.UUIDString(pe.ExerciseID)] = pe.ExerciseName
	}

	logBySession := make(map[string]db.SessionLog, len(recentRows))
	var logIDs []pgtype.UUID
	for _, r := range recentRows {
		if r.Status != db.SessionStatusCompleted {
			continue
		}
		sl, err := q.GetSessionLogBySessionID(ctx, r.ID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			return nil, fmt.Errorf("load session log for ai history: %w", err)
		}
		logBySession[db.UUIDString(r.ID)] = sl
		logIDs = append(logIDs, sl.ID)
	}

	setsByLog := make(map[string][]db.SetLog, len(logIDs))
	checkInByLog := make(map[string]db.CheckIn, len(logIDs))
	if len(logIDs) > 0 {
		setRows, err := q.ListSetLogsBySessionLogIDs(ctx, logIDs)
		if err != nil {
			return nil, fmt.Errorf("load set logs for ai history: %w", err)
		}
		for _, st := range setRows {
			lid := db.UUIDString(st.SessionLogID)
			setsByLog[lid] = append(setsByLog[lid], st)
		}

		ciRows, err := q.ListCheckInsBySessionLogIDs(ctx, logIDs)
		if err != nil {
			return nil, fmt.Errorf("load check-ins for ai history: %w", err)
		}
		for _, ci := range ciRows {
			checkInByLog[db.UUIDString(ci.SessionLogID)] = ci
		}
	}

	history := make([]ai.HistorySessionContext, 0, len(recentRows))
	for _, r := range recentRows {
		sid := db.UUIDString(r.ID)
		daysAgo := 0
		if r.CompletedAt.Valid {
			d := int(now.Sub(r.CompletedAt.Time.UTC()).Hours() / 24)
			if d > 0 {
				daysAgo = d
			}
		}

		entry := ai.HistorySessionContext{
			Status:    string(r.Status),
			Title:     r.Title,
			DaysAgo:   daysAgo,
			Exercises: []ai.HistoryExerciseContext{},
		}

		if sl, hasLog := logBySession[sid]; hasLog {
			lid := db.UUIDString(sl.ID)
			setsForEx := make(map[string][]ai.HistorySetContext)
			var extraExOrder []string
			for _, st := range setsByLog[lid] {
				eid := db.UUIDString(st.ExerciseID)
				if _, seen := setsForEx[eid]; !seen {
					extraExOrder = append(extraExOrder, eid)
				}
				setsForEx[eid] = append(setsForEx[eid], ai.HistorySetContext{
					SetNumber: st.SetNumber,
					Reps:      db.Int4Ptr(st.Reps),
					WeightKg:  db.Float64PtrFromNumeric(st.WeightKg),
					RPE:       db.Float64PtrFromNumeric(st.Rpe),
				})
			}

			usedEx := make(map[string]bool)
			for _, pe := range planExBySession[sid] {
				eid := db.UUIDString(pe.ExerciseID)
				usedEx[eid] = true
				sets := setsForEx[eid]
				if sets == nil {
					sets = []ai.HistorySetContext{}
				}
				entry.Exercises = append(entry.Exercises, ai.HistoryExerciseContext{
					Name: pe.ExerciseName,
					Sets: sets,
				})
			}
			for _, eid := range extraExOrder {
				if usedEx[eid] {
					continue
				}
				name := exNameByID[eid]
				if name == "" {
					if exID, err := db.ParseUUID(eid); err == nil {
						if exRow, err := q.GetExerciseByID(ctx, exID); err == nil {
							name = exRow.Name
							exNameByID[eid] = name
						}
					}
				}
				if name == "" {
					name = "Exercise"
				}
				entry.Exercises = append(entry.Exercises, ai.HistoryExerciseContext{
					Name: name,
					Sets: setsForEx[eid],
				})
			}

			if ci, hasCI := checkInByLog[lid]; hasCI {
				areas := ci.PainAreas
				if areas == nil {
					areas = []string{}
				}
				entry.CheckIn = &ai.HistoryCheckInContext{
					Effort:    ci.Effort,
					Feeling:   ci.Feeling,
					Pain:      ci.Pain,
					PainAreas: areas,
					Note:      ci.Note,
				}
			}
		} else {
			for _, pe := range planExBySession[sid] {
				entry.Exercises = append(entry.Exercises, ai.HistoryExerciseContext{
					Name: pe.ExerciseName,
					Sets: []ai.HistorySetContext{},
				})
			}
		}

		history = append(history, entry)
	}
	return history, nil
}

func buildQueuedSessionsContext(ctx context.Context, q *db.Queries, queuedRows []db.PlanSession) ([]ai.QueuedSessionContext, error) {
	if len(queuedRows) == 0 {
		return []ai.QueuedSessionContext{}, nil
	}
	ids := make([]pgtype.UUID, len(queuedRows))
	for i, r := range queuedRows {
		ids[i] = r.ID
	}
	exRows, err := q.ListPlanExercisesBySessionIDs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("load queued exercises for ai context: %w", err)
	}
	namesBySession := make(map[string][]string, len(queuedRows))
	for _, pe := range exRows {
		sid := db.UUIDString(pe.SessionID)
		namesBySession[sid] = append(namesBySession[sid], pe.ExerciseName)
	}

	out := make([]ai.QueuedSessionContext, 0, len(queuedRows))
	for _, r := range queuedRows {
		names := namesBySession[db.UUIDString(r.ID)]
		if names == nil {
			names = []string{}
		}
		out = append(out, ai.QueuedSessionContext{
			Title:     r.Title,
			Exercises: names,
		})
	}
	return out, nil
}

func proposedExercisesToValidated(exs []ai.ProposedExercise) ([]validatedExercise, error) {
	out := make([]validatedExercise, 0, len(exs))
	for _, e := range exs {
		exID, err := db.ParseUUID(e.ExerciseID)
		if err != nil {
			return nil, fmt.Errorf("invalid proposed exercise_id: %w", err)
		}
		weightNum, err := db.NumericFromFloat64Ptr(e.TargetWeightKg, 2)
		if err != nil {
			return nil, fmt.Errorf("invalid proposed weight: %w", err)
		}
		rest := int32(e.RestSeconds)
		out = append(out, validatedExercise{
			exerciseID:     exID,
			targetSets:     int32(e.TargetSets),
			targetReps:     strconv.Itoa(e.TargetReps),
			targetWeightKg: weightNum,
			restSeconds:    pgtype.Int4{Int32: rest, Valid: true},
			notes:          strings.TrimSpace(e.Notes),
		})
	}
	return out, nil
}
