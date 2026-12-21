package events

import (
	"context"
	"encoding/json"
	"log/slog"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/db"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/notify"
)

// Dispatcher maps committed events to best-effort push notifications (docs/spec/06-events.md §6.5).
type Dispatcher struct {
	pool     *pgxpool.Pool
	notifier notify.Notifier
	logger   *slog.Logger
}

// NewDispatcher creates a post-commit notification dispatcher.
func NewDispatcher(pool *pgxpool.Pool, notifier notify.Notifier, logger *slog.Logger) *Dispatcher {
	if logger == nil {
		logger = slog.Default()
	}
	return &Dispatcher{
		pool:     pool,
		notifier: notifier,
		logger:   logger,
	}
}

// Dispatch delivers push notifications for committed events.
// Failures are logged and never returned to callers (docs/spec/06-events.md §6.5).
func (d *Dispatcher) Dispatch(ctx context.Context, rows []db.InsertEventRow) {
	if d == nil || d.notifier == nil || len(rows) == 0 {
		return
	}
	q := db.New(d.pool)
	for _, ev := range rows {
		recipientID, title, ok := d.resolvePush(ctx, q, ev)
		if !ok || !recipientID.Valid {
			continue
		}
		actor, err := q.GetActorByID(ctx, recipientID)
		if err != nil {
			d.logger.Error("load push recipient", "event_id", ev.ID, "error", err)
			continue
		}
		// Agents never receive push notifications; they poll the event feed (§6.4).
		if actor.Kind != db.ActorKindHuman {
			continue
		}

		devices, err := q.ListDevicesByActor(ctx, recipientID)
		if err != nil {
			d.logger.Error("load recipient devices", "event_id", ev.ID, "actor_id", db.UUIDString(recipientID), "error", err)
			continue
		}
		tokens := make([]string, 0, len(devices))
		for _, dev := range devices {
			tokens = append(tokens, dev.FcmToken)
		}

		msg := notify.Message{
			Type:    ev.Type,
			EventID: ev.ID,
			LinkID:  db.UUIDString(ev.CoachClientID),
			Title:   title,
		}
		if err := d.notifier.Send(ctx, db.UUIDString(recipientID), tokens, msg); err != nil {
			d.logger.Error("send push notification", "event_id", ev.ID, "actor_id", db.UUIDString(recipientID), "error", err)
		}
	}
}

// resolvePush implements the notification table in docs/spec/06-events.md §6.4.
func (d *Dispatcher) resolvePush(ctx context.Context, q *db.Queries, ev db.InsertEventRow) (pgtype.UUID, string, bool) {
	var payload map[string]any
	_ = json.Unmarshal(ev.Payload, &payload)

	switch ev.Type {
	case TypeLinkStarted:
		link, err := q.GetLinkByID(ctx, ev.CoachClientID)
		if err != nil {
			return pgtype.UUID{}, "", false
		}
		return link.CoachID, "New client joined", true

	case TypeSessionCreated:
		if v, _ := payload["visible"].(bool); !v {
			return pgtype.UUID{}, "", false
		}
		return d.linkClient(ctx, q, ev.CoachClientID), "New workout session added", true

	case TypeSessionUpdated:
		if v, _ := payload["visible_to_client"].(bool); !v {
			return pgtype.UUID{}, "", false
		}
		return d.linkClient(ctx, q, ev.CoachClientID), "Workout updated by your coach", true

	case TypeSessionRevealed:
		return d.linkClient(ctx, q, ev.CoachClientID), "New workout session unlocked", true

	case TypeSessionCompleted:
		return d.coachSide(ctx, q, ev.CoachClientID), "Client completed a workout", true

	case TypeSessionSkipped:
		return d.coachSide(ctx, q, ev.CoachClientID), "Client skipped a workout", true

	case TypeCheckinSubmitted:
		return d.coachSide(ctx, q, ev.CoachClientID), "New post-workout check-in", true

	case TypeVideoThreadOpened:
		return d.coachSide(ctx, q, ev.CoachClientID), "New training video shared", true

	case TypeVideoCommentPosted:
		return d.otherSide(ctx, q, ev.CoachClientID, ev.ActorID), "New feedback on your video", true

	case TypeMessagePosted:
		return d.otherSide(ctx, q, ev.CoachClientID, ev.ActorID), "New message", true

	case TypeMeetingRequested:
		return d.coachSide(ctx, q, ev.CoachClientID), "Client requested a meeting", true

	case TypeMeetingUpdated:
		return d.linkClient(ctx, q, ev.CoachClientID), "Your meeting request was updated", true

	case TypeDraftCreated:
		link, err := q.GetLinkByID(ctx, ev.CoachClientID)
		if err != nil {
			return pgtype.UUID{}, "", false
		}
		return link.CoachID, "New assistant draft to review", true

	case TypeEscalationOpened:
		if raw, ok := payload["assignee_id"].(string); ok {
			if id, err := db.ParseUUID(raw); err == nil {
				return id, "Escalation needs your attention", true
			}
		}
		return d.coachSide(ctx, q, ev.CoachClientID), "Escalation needs your attention", true

	case TypeQueueLow:
		return d.coachSide(ctx, q, ev.CoachClientID), "Client workout queue is running low", true

	case TypeClientInactive:
		return d.coachSide(ctx, q, ev.CoachClientID), "Client has been inactive for 7 days", true

	case TypeBriefingReady:
		return ev.SubjectID, "Your daily coaching briefing is ready", true

	default:
		return pgtype.UUID{}, "", false
	}
}

func (d *Dispatcher) linkClient(ctx context.Context, q *db.Queries, linkID pgtype.UUID) pgtype.UUID {
	link, err := q.GetLinkByID(ctx, linkID)
	if err != nil {
		return pgtype.UUID{}
	}
	return link.ClientID
}

// coachSide returns the human coach, or the supervisor if the coach is an AI coach (§6.4).
func (d *Dispatcher) coachSide(ctx context.Context, q *db.Queries, linkID pgtype.UUID) pgtype.UUID {
	link, err := q.GetLinkByID(ctx, linkID)
	if err != nil {
		return pgtype.UUID{}
	}
	coach, err := q.GetActorByID(ctx, link.CoachID)
	if err != nil {
		return pgtype.UUID{}
	}
	if coach.Kind == db.ActorKindHuman {
		return coach.ID
	}
	cp, err := q.GetCoachProfile(ctx, coach.ID)
	if err != nil {
		return pgtype.UUID{}
	}
	return cp.SupervisorID
}

// otherSide returns the client if a coach-side actor wrote, otherwise the coach side (§6.4).
func (d *Dispatcher) otherSide(ctx context.Context, q *db.Queries, linkID, actorID pgtype.UUID) pgtype.UUID {
	link, err := q.GetLinkByID(ctx, linkID)
	if err != nil {
		return pgtype.UUID{}
	}
	if actorID.Valid && actorID == link.ClientID {
		return d.coachSide(ctx, q, linkID)
	}
	return link.ClientID
}
