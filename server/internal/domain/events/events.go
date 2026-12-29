package events

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/access"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/clock"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/db"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain"
)

// Event types from docs/spec/06-events.md §6.4.
const (
	TypeLinkStarted         = "link.started"
	TypeLinkEnded           = "link.ended"
	TypeSessionCreated      = "session.created"
	TypeSessionUpdated      = "session.updated"
	TypeSessionDeleted      = "session.deleted"
	TypeSessionsReordered   = "sessions.reordered"
	TypeSessionRevealed     = "session.revealed"
	TypeSessionCompleted    = "session.completed"
	TypeSessionSkipped      = "session.skipped"
	TypeCheckinSubmitted    = "checkin.submitted"
	TypeProfileUpdated      = "profile.updated"
	TypeVideoReady          = "video.ready"
	TypeVideoThreadOpened   = "video_thread.opened"
	TypeVideoCommentPosted  = "video_comment.posted"
	TypeVideoThreadUpdated  = "video_thread.updated"
	TypeMessagePosted       = "message.posted"
	TypeMeetingRequested    = "meeting.requested"
	TypeMeetingUpdated      = "meeting.updated"
	TypeDraftCreated        = "draft.created"
	TypeDraftDecided        = "draft.decided"
	TypeEscalationOpened    = "escalation.opened"
	TypeEscalationUpdated   = "escalation.updated"
	TypeQueueLow            = "queue.low"
	TypeClientInactive      = "client.inactive"
	TypeBriefingReady       = "briefing.ready"
	TypeProposalCreated     = "proposal.created"
	TypeProposalRegenerated = "proposal.regenerated"
	TypeProposalDiscarded   = "proposal.discarded"
	TypeProposalAccepted    = "proposal.accepted"
)

// NewEvent describes an event to append inside a domain transaction (EV-1).
type NewEvent struct {
	Type        string
	LinkID      pgtype.UUID
	ActorID     pgtype.UUID
	SubjectType string
	SubjectID   pgtype.UUID
	Payload     any
}

// Append writes an event inside the caller's database transaction using clock.Clock (EV-1, EV-2).
func Append(ctx context.Context, q *db.Queries, clk clock.Clock, ev NewEvent) (db.InsertEventRow, error) {
	var payloadBytes []byte
	if ev.Payload == nil {
		payloadBytes = []byte("{}")
	} else {
		var err error
		payloadBytes, err = json.Marshal(ev.Payload)
		if err != nil {
			return db.InsertEventRow{}, fmt.Errorf("marshal event payload for %s: %w", ev.Type, err)
		}
	}

	row, err := q.InsertEvent(ctx, db.InsertEventParams{
		OccurredAt:    db.Timestamptz(clk.Now().UTC()),
		Type:          ev.Type,
		CoachClientID: ev.LinkID,
		ActorID:       ev.ActorID,
		SubjectType:   ev.SubjectType,
		SubjectID:     ev.SubjectID,
		Payload:       payloadBytes,
	})
	if err != nil {
		return db.InsertEventRow{}, fmt.Errorf("insert event %s: %w", ev.Type, err)
	}
	return row, nil
}

// FeedCursor encodes the commit-safe (txid, id) watermark (EV-5).
type FeedCursor struct {
	TxID string `json:"txid"`
	ID   int64  `json:"id"`
}

// EncodeFeedCursor encodes a (txid, id) cursor into an opaque URL-safe base64 string.
func EncodeFeedCursor(txid string, id int64) (string, error) {
	return domain.EncodeCursor(FeedCursor{TxID: txid, ID: id})
}

// DecodeFeedCursor decodes and validates a feed cursor string.
func DecodeFeedCursor(raw string) (FeedCursor, error) {
	var c FeedCursor
	if err := domain.DecodeCursor(raw, &c); err != nil {
		return FeedCursor{}, err
	}
	if c.TxID == "" {
		return FeedCursor{}, domain.ValidationError("after", "cursor missing txid")
	}
	if _, err := strconv.ParseUint(c.TxID, 10, 64); err != nil {
		return FeedCursor{}, domain.ValidationError("after", "invalid cursor txid")
	}
	if c.ID < 0 {
		return FeedCursor{}, domain.ValidationError("after", "invalid cursor id")
	}
	return c, nil
}

// EventActor is the actor reference embedded in an EventView (EV-7).
type EventActor struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
}

// EventSubject is the subject reference embedded in an EventView (EV-7).
type EventSubject struct {
	Type string  `json:"type"`
	ID   *string `json:"id"`
}

// EventView is a single item returned by GET /v1/events (EV-7).
type EventView struct {
	ID         int64           `json:"id"`
	Type       string          `json:"type"`
	OccurredAt time.Time       `json:"occurred_at"`
	LinkID     *string         `json:"link_id"`
	Actor      *EventActor     `json:"actor"`
	Subject    EventSubject    `json:"subject"`
	Payload    json.RawMessage `json:"payload"`
}

// FeedPage is the response shape for GET /v1/events (EV-7).
type FeedPage struct {
	Events     []EventView `json:"events"`
	NextCursor string      `json:"next_cursor"`
}

// ListInput holds query parameters for GET /v1/events (EV-6).
type ListInput struct {
	After  string
	Limit  int
	Types  []string
	LinkID string
}

// Service serves the commit-safe event feed (EV-4 to EV-7).
type Service struct {
	pool *pgxpool.Pool
}

// NewService creates an events feed Service.
func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

// List reads visible committed events strictly after the cursor in (txid, id) order (EV-4 to EV-7).
func (s *Service) List(ctx context.Context, caller db.Actor, in ListInput) (FeedPage, error) {
	pageSize, err := domain.NormalizeLimit(in.Limit, 100, 500)
	if err != nil {
		return FeedPage{}, err
	}

	var cursorTx pgtype.Text
	var cursorID pgtype.Int8
	after := strings.TrimSpace(in.After)
	if after != "" {
		c, err := DecodeFeedCursor(after)
		if err != nil {
			return FeedPage{}, err
		}
		cursorTx = pgtype.Text{String: c.TxID, Valid: true}
		cursorID = pgtype.Int8{Int64: c.ID, Valid: true}
	}

	q := db.New(s.pool)

	var linkFilter pgtype.UUID
	if trimmed := strings.TrimSpace(in.LinkID); trimmed != "" {
		parsed, err := db.ParseUUID(trimmed)
		if err != nil {
			return FeedPage{}, domain.ErrNotFound
		}
		// Enforce R-X1: relation none gets 404 not_found rather than revealing existence.
		if _, err := access.Check(ctx, q, caller, parsed, access.ActionReadLink); err != nil {
			return FeedPage{}, err
		}
		linkFilter = parsed
	}

	var typesFilter []string
	for _, t := range in.Types {
		if trimmed := strings.TrimSpace(t); trimmed != "" {
			typesFilter = append(typesFilter, trimmed)
		}
	}

	events := make([]EventView, 0)
	lastTxID := ""
	var lastID int64

	if caller.Role == db.ActorRoleAdmin {
		rows, err := q.ListEventsForAdmin(ctx, db.ListEventsForAdminParams{
			Limit:      int32(pageSize),
			CursorTxid: cursorTx,
			CursorID:   cursorID,
			LinkID:     linkFilter,
			Types:      typesFilter,
		})
		if err != nil {
			return FeedPage{}, fmt.Errorf("list admin events: %w", err)
		}
		for _, r := range rows {
			events = append(events, toEventView(r.ID, r.Type, r.OccurredAt, r.CoachClientID, r.ActorID, r.ActorKind, r.SubjectType, r.SubjectID, r.Payload))
			lastTxID = r.Txid
			lastID = r.ID
		}
	} else {
		rows, err := q.ListEventsForActor(ctx, db.ListEventsForActorParams{
			Limit:      int32(pageSize),
			CursorTxid: cursorTx,
			CursorID:   cursorID,
			LinkID:     linkFilter,
			Types:      typesFilter,
			ViewerID:   caller.ID,
		})
		if err != nil {
			return FeedPage{}, fmt.Errorf("list actor events: %w", err)
		}
		for _, r := range rows {
			events = append(events, toEventView(r.ID, r.Type, r.OccurredAt, r.CoachClientID, r.ActorID, r.ActorKind, r.SubjectType, r.SubjectID, r.Payload))
			lastTxID = r.Txid
			lastID = r.ID
		}
	}

	nextCursor := after
	if len(events) > 0 {
		enc, err := EncodeFeedCursor(lastTxID, lastID)
		if err != nil {
			return FeedPage{}, err
		}
		nextCursor = enc
	}

	return FeedPage{
		Events:     events,
		NextCursor: nextCursor,
	}, nil
}

// GetCursor returns an opaque cursor for the latest committed event visible to caller,
// or "" if no visible committed event exists yet (EV-8, W-E1).
func (s *Service) GetCursor(ctx context.Context, caller db.Actor) (string, error) {
	q := db.New(s.pool)
	if caller.Role == db.ActorRoleAdmin {
		row, err := q.GetLatestEventCursorForAdmin(ctx)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return "", nil
			}
			return "", fmt.Errorf("get latest admin event cursor: %w", err)
		}
		return EncodeFeedCursor(row.Txid, row.ID)
	}
	row, err := q.GetLatestEventCursorForActor(ctx, caller.ID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", nil
		}
		return "", fmt.Errorf("get latest actor event cursor: %w", err)
	}
	return EncodeFeedCursor(row.Txid, row.ID)
}

func toEventView(
	id int64,
	evType string,
	occurredAt pgtype.Timestamptz,
	linkID pgtype.UUID,
	actorID pgtype.UUID,
	actorKind db.NullActorKind,
	subjectType string,
	subjectID pgtype.UUID,
	payload []byte,
) EventView {
	var linkPtr *string
	if linkID.Valid {
		s := db.UUIDString(linkID)
		linkPtr = &s
	}
	var actorPtr *EventActor
	if actorID.Valid && actorKind.Valid {
		actorPtr = &EventActor{
			ID:   db.UUIDString(actorID),
			Kind: string(actorKind.ActorKind),
		}
	}
	var subjIDPtr *string
	if subjectID.Valid {
		s := db.UUIDString(subjectID)
		subjIDPtr = &s
	}
	if len(payload) == 0 {
		payload = []byte("{}")
	}
	return EventView{
		ID:         id,
		Type:       evType,
		OccurredAt: occurredAt.Time.UTC(),
		LinkID:     linkPtr,
		Actor:      actorPtr,
		Subject: EventSubject{
			Type: subjectType,
			ID:   subjIDPtr,
		},
		Payload: json.RawMessage(payload),
	}
}
