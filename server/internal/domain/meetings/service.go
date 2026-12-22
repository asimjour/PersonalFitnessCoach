package meetings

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
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/escalations"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/events"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/messages"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/provenance"
)

const meetURLPrefix = "https://meet.google.com/"

// MeetingView is the API representation of a coaching meeting request/schedule (R-MT1, R-MT2).
type MeetingView struct {
	ID             string     `json:"id"`
	LinkID         string     `json:"link_id"`
	RequestedBy    string     `json:"requested_by"`
	Note           string     `json:"note"`
	PreferredTimes string     `json:"preferred_times"`
	Status         string     `json:"status"`
	ScheduledAt    *time.Time `json:"scheduled_at"`
	MeetURL        *string    `json:"meet_url"`
	HandledBy      *string    `json:"handled_by"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

// MeetingPage is a cursor-paginated page of meetings.
type MeetingPage struct {
	Items      []MeetingView `json:"items"`
	NextCursor *string       `json:"next_cursor"`
}

// RequestInput holds parameters for POST /v1/links/{link_id}/meetings (R-MT1).
type RequestInput struct {
	Note           string
	PreferredTimes string
}

// UpdateInput holds parameters for PATCH /v1/meetings/{id} (R-MT2).
type UpdateInput struct {
	Action      string
	ScheduledAt *time.Time
	MeetURL     string
	Note        string
}

// Service implements meeting requests and scheduling (R-MT1, R-MT2, R-E2).
type Service struct {
	pool                  *pgxpool.Pool
	clock                 clock.Clock
	dispatcher            *events.Dispatcher
	escalationMessageHook escalations.SystemMessageHook
}

// NewService constructs a meetings domain service.
func NewService(pool *pgxpool.Pool, clk clock.Clock, dispatcher *events.Dispatcher) *Service {
	return &Service{
		pool:                  pool,
		clock:                 clk,
		dispatcher:            dispatcher,
		escalationMessageHook: messages.EscalationHook(clk),
	}
}

// Request creates a client meeting request, posts a meeting message, and opens a supervisor escalation if coached by an AI coach (R-MT1, R-E2).
func (s *Service) Request(ctx context.Context, caller db.Actor, linkIDStr string, in RequestInput) (MeetingView, error) {
	linkID, err := db.ParseUUID(linkIDStr)
	if err != nil {
		return MeetingView{}, domain.ErrNotFound
	}
	note := strings.TrimSpace(in.Note)
	if len(note) > 2000 {
		return MeetingView{}, domain.ValidationError("note", "must be at most 2000 characters")
	}
	pref := strings.TrimSpace(in.PreferredTimes)
	if len(pref) > 500 {
		return MeetingView{}, domain.ValidationError("preferred_times", "must be at most 500 characters")
	}

	nowTS := db.Timestamptz(s.clock.Now().UTC())
	var out MeetingView
	var emitted []db.InsertEventRow

	err = db.InTx(ctx, s.pool, func(q *db.Queries) error {
		res, txErr := access.Check(ctx, q, caller, linkID, access.ActionRequestMeeting)
		if txErr != nil {
			return txErr
		}

		row, txErr := q.CreateMeeting(ctx, db.CreateMeetingParams{
			CoachClientID:  linkID,
			RequestedBy:    caller.ID,
			Note:           note,
			PreferredTimes: pref,
			CreatedAt:      nowTS,
		})
		if txErr != nil {
			return fmt.Errorf("create meeting: %w", txErr)
		}

		if txErr = q.TouchActorLastActive(ctx, db.TouchActorLastActiveParams{
			ID:        caller.ID,
			UpdatedAt: nowTS,
		}); txErr != nil {
			return fmt.Errorf("touch client last_active_at: %w", txErr)
		}

		msgBody := "Requested a meeting"
		if note != "" {
			msgBody += ": " + note
		}
		_, msgEvs, txErr := messages.PostRefTx(ctx, q, s.clock, linkID, db.MessageKindMeeting, msgBody, row.ID, provenance.Direct(caller))
		if txErr != nil {
			return txErr
		}
		emitted = append(emitted, msgEvs...)

		ev, txErr := events.Append(ctx, q, s.clock, events.NewEvent{
			Type:        events.TypeMeetingRequested,
			LinkID:      linkID,
			ActorID:     caller.ID,
			SubjectType: "meeting",
			SubjectID:   row.ID,
			Payload:     map[string]any{},
		})
		if txErr != nil {
			return txErr
		}
		emitted = append(emitted, ev)

		// R-MT1 / R-E2: if the coach is an AI coach, open an escalation to its supervisor in the same transaction.
		coachActor, txErr := q.GetActorByID(ctx, res.Link.CoachID)
		if txErr != nil {
			return fmt.Errorf("load coach actor: %w", txErr)
		}
		if coachActor.Kind == db.ActorKindAgent {
			escNote := "Client requested a meeting"
			if note != "" {
				escNote += ": " + note
			}
			_, escEvs, txErr := escalations.OpenTx(ctx, q, s.clock, escalations.OpenTxParams{
				Link:        res.Link,
				ActorID:     caller.ID,
				Reason:      db.EscalationReasonMeeting,
				SourceType:  "meeting",
				SourceID:    row.ID,
				Note:        escNote,
				MessageHook: s.escalationMessageHook,
			})
			if txErr != nil {
				return txErr
			}
			emitted = append(emitted, escEvs...)
		}

		out = toMeetingView(row)
		return nil
	})
	if err != nil {
		return MeetingView{}, err
	}

	s.dispatcher.Dispatch(ctx, emitted)
	return out, nil
}

// List returns meetings for a link newest first with cursor pagination.
func (s *Service) List(ctx context.Context, caller db.Actor, linkIDStr, cursor string, limit int) (MeetingPage, error) {
	linkID, err := db.ParseUUID(linkIDStr)
	if err != nil {
		return MeetingPage{}, domain.ErrNotFound
	}
	pageSize, err := domain.NormalizeLimit(limit, 50, 200)
	if err != nil {
		return MeetingPage{}, err
	}

	q := db.New(s.pool)
	if _, err := access.Check(ctx, q, caller, linkID, access.ActionReadLink); err != nil {
		return MeetingPage{}, err
	}

	params := db.ListMeetingsByLinkParams{
		CoachClientID: linkID,
		Limit:         int32(pageSize + 1),
	}
	if cursor != "" {
		var c domain.TimeIDCursor
		if err := domain.DecodeCursor(cursor, &c); err != nil {
			return MeetingPage{}, err
		}
		id, err := db.ParseUUID(c.ID)
		if err != nil {
			return MeetingPage{}, domain.ValidationError("cursor", "invalid cursor id")
		}
		params.CursorCreatedAt = db.Timestamptz(c.Time)
		params.CursorID = id
	}

	rows, err := q.ListMeetingsByLink(ctx, params)
	if err != nil {
		return MeetingPage{}, fmt.Errorf("list meetings: %w", err)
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
			return MeetingPage{}, err
		}
		nextCursor = &enc
	}

	items := make([]MeetingView, 0, len(rows))
	for _, r := range rows {
		items = append(items, toMeetingView(r))
	}
	return MeetingPage{Items: items, NextCursor: nextCursor}, nil
}

// Update schedules, declines, or cancels a meeting (human coach, supervisor, or admin per R-MT2).
func (s *Service) Update(ctx context.Context, caller db.Actor, meetingIDStr string, in UpdateInput) (MeetingView, error) {
	meetingID, err := db.ParseUUID(meetingIDStr)
	if err != nil {
		return MeetingView{}, domain.ErrNotFound
	}

	action := strings.TrimSpace(in.Action)
	now := s.clock.Now().UTC()
	nowTS := db.Timestamptz(now)
	note := strings.TrimSpace(in.Note)
	meetURL := strings.TrimSpace(in.MeetURL)

	var targetStatus db.MeetingStatus
	var scheduledAt pgtype.Timestamptz
	var meetURLVal pgtype.Text
	var msgBody string

	switch action {
	case "schedule":
		if in.ScheduledAt == nil || !in.ScheduledAt.UTC().After(now) {
			return MeetingView{}, domain.ValidationError("scheduled_at", "must be in the future")
		}
		if !strings.HasPrefix(meetURL, meetURLPrefix) || len(meetURL) <= len(meetURLPrefix) {
			return MeetingView{}, domain.ValidationError("meet_url", "must start with https://meet.google.com/")
		}
		targetStatus = db.MeetingStatusScheduled
		scheduledAt = db.Timestamptz(in.ScheduledAt.UTC())
		meetURLVal = pgtype.Text{String: meetURL, Valid: true}
		msgBody = fmt.Sprintf("Meeting scheduled for %s (%s)", in.ScheduledAt.UTC().Format(time.RFC3339), meetURL)
	case "decline":
		if note == "" {
			return MeetingView{}, domain.ValidationError("note", "is required when declining a meeting")
		}
		if len(note) > 2000 {
			return MeetingView{}, domain.ValidationError("note", "must be at most 2000 characters")
		}
		targetStatus = db.MeetingStatusDeclined
		msgBody = "Meeting declined: " + note
	case "cancel":
		targetStatus = db.MeetingStatusCancelled
		msgBody = "Meeting cancelled"
		if note != "" {
			msgBody += ": " + note
		}
	default:
		return MeetingView{}, domain.ValidationError("action", "must be schedule, decline, or cancel")
	}

	var out MeetingView
	var emitted []db.InsertEventRow

	err = db.InTx(ctx, s.pool, func(q *db.Queries) error {
		m, txErr := q.GetMeetingByIDForUpdate(ctx, meetingID)
		if txErr != nil {
			if errors.Is(txErr, pgx.ErrNoRows) {
				return domain.ErrNotFound
			}
			return fmt.Errorf("load meeting: %w", txErr)
		}
		if _, txErr := access.Check(ctx, q, caller, m.CoachClientID, access.ActionManageMeeting); txErr != nil {
			return txErr
		}
		if m.Status != db.MeetingStatusRequested && m.Status != db.MeetingStatusScheduled {
			return fmt.Errorf("%w: meeting is already %s", domain.ErrConflict, m.Status)
		}

		updated, txErr := q.UpdateMeeting(ctx, db.UpdateMeetingParams{
			ID:          m.ID,
			Status:      targetStatus,
			ScheduledAt: scheduledAt,
			MeetUrl:     meetURLVal,
			HandledBy:   caller.ID,
			UpdatedAt:   nowTS,
			Note:        note,
		})
		if txErr != nil {
			return fmt.Errorf("update meeting: %w", txErr)
		}

		_, msgEvs, txErr := messages.PostRefTx(ctx, q, s.clock, m.CoachClientID, db.MessageKindMeeting, msgBody, updated.ID, provenance.Direct(caller))
		if txErr != nil {
			return txErr
		}
		emitted = append(emitted, msgEvs...)

		ev, txErr := events.Append(ctx, q, s.clock, events.NewEvent{
			Type:        events.TypeMeetingUpdated,
			LinkID:      m.CoachClientID,
			ActorID:     caller.ID,
			SubjectType: "meeting",
			SubjectID:   updated.ID,
			Payload:     map[string]any{"status": string(updated.Status)},
		})
		if txErr != nil {
			return txErr
		}
		emitted = append(emitted, ev)

		out = toMeetingView(updated)
		return nil
	})
	if err != nil {
		return MeetingView{}, err
	}

	s.dispatcher.Dispatch(ctx, emitted)
	return out, nil
}

func toMeetingView(m db.Meeting) MeetingView {
	var meetURL *string
	if m.MeetUrl.Valid {
		s := m.MeetUrl.String
		meetURL = &s
	}
	var handledBy *string
	if m.HandledBy.Valid {
		s := db.UUIDString(m.HandledBy)
		handledBy = &s
	}
	return MeetingView{
		ID:             db.UUIDString(m.ID),
		LinkID:         db.UUIDString(m.CoachClientID),
		RequestedBy:    db.UUIDString(m.RequestedBy),
		Note:           m.Note,
		PreferredTimes: m.PreferredTimes,
		Status:         string(m.Status),
		ScheduledAt:    db.TimePtr(m.ScheduledAt),
		MeetURL:        meetURL,
		HandledBy:      handledBy,
		CreatedAt:      m.CreatedAt.Time.UTC(),
		UpdatedAt:      m.UpdatedAt.Time.UTC(),
	}
}
