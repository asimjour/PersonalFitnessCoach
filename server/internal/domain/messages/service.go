package messages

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
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/escalations"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/events"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/provenance"
)

// MessageView is the API representation of one conversation message (docs/spec/05-api.md).
type MessageView struct {
	ID         string                `json:"id"`
	Kind       string                `json:"kind"`
	Body       string                `json:"body"`
	RefID      *string               `json:"ref_id"`
	Provenance provenance.Provenance `json:"provenance"`
	CreatedAt  time.Time             `json:"created_at"`
}

// MessagePage is a cursor-paginated page of messages newest first (R-C1).
type MessagePage struct {
	Items      []MessageView `json:"items"`
	NextCursor *string       `json:"next_cursor"`
}

// PostInput holds parameters for POST /v1/links/{link_id}/messages.
type PostInput struct {
	ID             string
	Body           string
	DraftRationale string
}

type messageDraftPayload struct {
	ID   string `json:"id,omitempty"`
	Body string `json:"body"`
}

// Service implements per-link conversations and system/reference messages (R-C1, R-C2, R-I1, R-D1).
type Service struct {
	pool       *pgxpool.Pool
	clock      clock.Clock
	dispatcher *events.Dispatcher
}

// NewService constructs a messages domain service.
func NewService(pool *pgxpool.Pool, clk clock.Clock, dispatcher *events.Dispatcher) *Service {
	return &Service{
		pool:       pool,
		clock:      clk,
		dispatcher: dispatcher,
	}
}

// EscalationHook returns an escalations.SystemMessageHook that persists R-E3 system messages in the same tx.
func EscalationHook(clk clock.Clock) escalations.SystemMessageHook {
	return func(ctx context.Context, q *db.Queries, linkID pgtype.UUID, body string, _ time.Time) ([]db.InsertEventRow, error) {
		_, evs, err := PostSystemTx(ctx, q, clk, linkID, body, pgtype.UUID{})
		return evs, err
	}
}

// PostSystemTx inserts a system message (author=NULL, provenance label "Spotter") and emits message.posted.
func PostSystemTx(ctx context.Context, q *db.Queries, clk clock.Clock, linkID pgtype.UUID, body string, refID pgtype.UUID) (MessageView, []db.InsertEventRow, error) {
	msgID, _ := db.ParseUUID(uuid.NewString())
	nowTS := db.Timestamptz(clk.Now().UTC())
	row, err := q.CreateMessage(ctx, db.CreateMessageParams{
		ID:            msgID,
		CoachClientID: linkID,
		Kind:          db.MessageKindSystem,
		Body:          strings.TrimSpace(body),
		RefID:         refID,
		CreatedAt:     nowTS,
	})
	if err != nil {
		return MessageView{}, nil, fmt.Errorf("create system message: %w", err)
	}
	ev, err := events.Append(ctx, q, clk, events.NewEvent{
		Type:        events.TypeMessagePosted,
		LinkID:      linkID,
		ActorID:     pgtype.UUID{},
		SubjectType: "message",
		SubjectID:   row.ID,
		Payload:     map[string]any{"kind": string(row.Kind)},
	})
	if err != nil {
		return MessageView{}, nil, err
	}
	view, err := hydrateMessage(ctx, q, nil, row)
	if err != nil {
		return MessageView{}, nil, err
	}
	return view, []db.InsertEventRow{ev}, nil
}

// PostRefTx inserts a video_thread or meeting reference message with provenance and emits message.posted.
func PostRefTx(ctx context.Context, q *db.Queries, clk clock.Clock, linkID pgtype.UUID, kind db.MessageKind, body string, refID pgtype.UUID, prov provenance.Fields) (MessageView, []db.InsertEventRow, error) {
	msgID, _ := db.ParseUUID(uuid.NewString())
	nowTS := db.Timestamptz(clk.Now().UTC())
	row, err := q.CreateMessage(ctx, db.CreateMessageParams{
		ID:                   msgID,
		CoachClientID:        linkID,
		Kind:                 kind,
		Body:                 strings.TrimSpace(body),
		RefID:                refID,
		AuthorID:             prov.AuthorID,
		AuthorKind:           db.NullActorKind{ActorKind: prov.AuthorKind, Valid: prov.AuthorID.Valid},
		DraftID:              prov.DraftID,
		ApprovedBy:           prov.ApprovedBy,
		EditedBeforeApproval: prov.EditedBeforeApproval,
		CreatedAt:            nowTS,
	})
	if err != nil {
		return MessageView{}, nil, fmt.Errorf("create %s message: %w", kind, err)
	}
	ev, err := events.Append(ctx, q, clk, events.NewEvent{
		Type:        events.TypeMessagePosted,
		LinkID:      linkID,
		ActorID:     prov.AuthorID,
		SubjectType: "message",
		SubjectID:   row.ID,
		Payload:     map[string]any{"kind": string(row.Kind)},
	})
	if err != nil {
		return MessageView{}, nil, err
	}
	view, err := hydrateMessage(ctx, q, nil, row)
	if err != nil {
		return MessageView{}, nil, err
	}
	return view, []db.InsertEventRow{ev}, nil
}

// List returns messages for a coaching link newest first with cursor pagination (R-C1).
func (s *Service) List(ctx context.Context, caller db.Actor, linkIDStr, cursor string, limit int) (MessagePage, error) {
	linkID, err := db.ParseUUID(linkIDStr)
	if err != nil {
		return MessagePage{}, domain.ErrNotFound
	}
	pageSize, err := domain.NormalizeLimit(limit, 50, 200)
	if err != nil {
		return MessagePage{}, err
	}

	q := db.New(s.pool)
	if _, err := access.Check(ctx, q, caller, linkID, access.ActionReadLink); err != nil {
		return MessagePage{}, err
	}

	params := db.ListMessagesByLinkParams{
		CoachClientID: linkID,
		Limit:         int32(pageSize + 1),
	}
	if cursor != "" {
		var c domain.TimeIDCursor
		if err := domain.DecodeCursor(cursor, &c); err != nil {
			return MessagePage{}, err
		}
		id, err := db.ParseUUID(c.ID)
		if err != nil {
			return MessagePage{}, domain.ValidationError("cursor", "invalid cursor id")
		}
		params.CursorCreatedAt = db.Timestamptz(c.Time)
		params.CursorID = id
	}

	rows, err := q.ListMessagesByLink(ctx, params)
	if err != nil {
		return MessagePage{}, fmt.Errorf("list messages: %w", err)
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
			return MessagePage{}, err
		}
		nextCursor = &enc
	}

	cache := make(map[string]db.Actor)
	items := make([]MessageView, 0, len(rows))
	for _, r := range rows {
		v, err := hydrateMessage(ctx, q, cache, r)
		if err != nil {
			return MessagePage{}, err
		}
		items = append(items, v)
	}
	return MessagePage{Items: items, NextCursor: nextCursor}, nil
}

// Post posts a text message (or creates a pending message draft when called by an assistant) (R-C2, R-I1, R-D1).
// Returns (view, draft, created, err).
func (s *Service) Post(ctx context.Context, caller db.Actor, linkIDStr string, in PostInput) (MessageView, *drafts.DraftView, bool, error) {
	linkID, err := db.ParseUUID(linkIDStr)
	if err != nil {
		return MessageView{}, nil, false, domain.ErrNotFound
	}
	body := strings.TrimSpace(in.Body)
	if body == "" || len(body) > 4000 {
		return MessageView{}, nil, false, domain.ValidationError("body", "must be between 1 and 4000 characters")
	}

	var suppliedID pgtype.UUID
	hasSuppliedID := strings.TrimSpace(in.ID) != ""
	if hasSuppliedID {
		parsed, err := db.ParseUUID(in.ID)
		if err != nil {
			return MessageView{}, nil, false, domain.ValidationError("id", "must be a valid UUID")
		}
		suppliedID = parsed
	} else {
		suppliedID, _ = db.ParseUUID(uuid.NewString())
	}

	var out MessageView
	var draftView *drafts.DraftView
	var created bool
	var emitted []db.InsertEventRow

	err = db.InTx(ctx, s.pool, func(q *db.Queries) error {
		res, txErr := access.Check(ctx, q, caller, linkID, access.ActionPostMessage)
		if txErr != nil {
			return txErr
		}

		// R-D1: assistant messages become drafts (target_id = NULL so new messages never supersede each other per R-D2).
		if res.Decision == access.Draft {
			dv, evs, txErr := drafts.CreateTx(ctx, q, s.clock, drafts.CreateTxParams{
				LinkID:    linkID,
				CreatedBy: caller.ID,
				Kind:      db.DraftKindMessage,
				Payload: messageDraftPayload{
					Body: body,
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

		// R-I1: idempotency when client/caller supplies an explicit UUID.
		if hasSuppliedID {
			existing, existErr := q.GetMessageByID(ctx, suppliedID)
			if existErr == nil {
				if existing.CoachClientID != linkID || existing.Kind != db.MessageKindText || existing.Body != body || existing.AuthorID != caller.ID {
					return fmt.Errorf("%w: message id exists with different content", domain.ErrConflict)
				}
				v, hErr := hydrateMessage(ctx, q, nil, existing)
				if hErr != nil {
					return hErr
				}
				out = v
				created = false
				return nil
			}
			if !errors.Is(existErr, pgx.ErrNoRows) {
				return fmt.Errorf("check existing message: %w", existErr)
			}
		}

		view, evs, txErr := s.postTextTx(ctx, q, linkID, suppliedID, caller.ID, body, res.Relation == access.RelationClient, provenance.Direct(caller))
		if txErr != nil {
			return txErr
		}
		out = view
		created = true
		emitted = append(emitted, evs...)
		return nil
	})
	if err != nil {
		return MessageView{}, nil, false, err
	}

	s.dispatcher.Dispatch(ctx, emitted)
	return out, draftView, created, nil
}

// PublishMessageDraftTx publishes a pending message draft inside the draft approval transaction (R-D3).
func (s *Service) PublishMessageDraftTx(ctx context.Context, q *db.Queries, link db.CoachClient, _ db.Draft, payload json.RawMessage, prov provenance.Fields) (drafts.PublishResult, error) {
	var p messageDraftPayload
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
	msgID, _ := db.ParseUUID(uuid.NewString())
	view, evs, err := s.postTextTx(ctx, q, link.ID, msgID, prov.ApprovedBy, body, false, prov)
	if err != nil {
		return drafts.PublishResult{}, err
	}
	return drafts.PublishResult{
		PublishedID: msgID,
		Published:   view,
		Events:      evs,
	}, nil
}

func (s *Service) postTextTx(
	ctx context.Context,
	q *db.Queries,
	linkID pgtype.UUID,
	msgID pgtype.UUID,
	eventActorID pgtype.UUID,
	body string,
	isClient bool,
	prov provenance.Fields,
) (MessageView, []db.InsertEventRow, error) {
	nowTS := db.Timestamptz(s.clock.Now().UTC())
	row, err := q.CreateMessage(ctx, db.CreateMessageParams{
		ID:                   msgID,
		CoachClientID:        linkID,
		Kind:                 db.MessageKindText,
		Body:                 body,
		AuthorID:             prov.AuthorID,
		AuthorKind:           db.NullActorKind{ActorKind: prov.AuthorKind, Valid: prov.AuthorID.Valid},
		DraftID:              prov.DraftID,
		ApprovedBy:           prov.ApprovedBy,
		EditedBeforeApproval: prov.EditedBeforeApproval,
		CreatedAt:            nowTS,
	})
	if err != nil {
		return MessageView{}, nil, fmt.Errorf("create message: %w", err)
	}

	// R-C2: client posting updates last_active_at.
	if isClient && prov.AuthorID.Valid {
		if err := q.TouchActorLastActive(ctx, db.TouchActorLastActiveParams{
			ID:        prov.AuthorID,
			UpdatedAt: nowTS,
		}); err != nil {
			return MessageView{}, nil, fmt.Errorf("touch client last_active_at: %w", err)
		}
	}

	ev, err := events.Append(ctx, q, s.clock, events.NewEvent{
		Type:        events.TypeMessagePosted,
		LinkID:      linkID,
		ActorID:     eventActorID,
		SubjectType: "message",
		SubjectID:   row.ID,
		Payload:     map[string]any{"kind": string(row.Kind)},
	})
	if err != nil {
		return MessageView{}, nil, err
	}
	view, err := hydrateMessage(ctx, q, nil, row)
	if err != nil {
		return MessageView{}, nil, err
	}
	return view, []db.InsertEventRow{ev}, nil
}

func hydrateMessage(ctx context.Context, q *db.Queries, cache map[string]db.Actor, r db.Message) (MessageView, error) {
	var prov provenance.Provenance
	if r.Kind == db.MessageKindSystem || !r.AuthorID.Valid {
		prov = provenance.System()
	} else {
		var err error
		prov, err = provenance.Hydrate(ctx, q, cache, provenance.Fields{
			AuthorID:             r.AuthorID,
			AuthorKind:           r.AuthorKind.ActorKind,
			DraftID:              r.DraftID,
			ApprovedBy:           r.ApprovedBy,
			EditedBeforeApproval: r.EditedBeforeApproval,
		})
		if err != nil {
			return MessageView{}, err
		}
	}
	var refPtr *string
	if r.RefID.Valid {
		s := db.UUIDString(r.RefID)
		refPtr = &s
	}
	return MessageView{
		ID:         db.UUIDString(r.ID),
		Kind:       string(r.Kind),
		Body:       r.Body,
		RefID:      refPtr,
		Provenance: prov,
		CreatedAt:  r.CreatedAt.Time.UTC(),
	}, nil
}
