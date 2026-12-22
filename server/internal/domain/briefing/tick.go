package briefing

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/clock"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/db"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/events"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/videos"
)

const (
	inactivityWindow = 7 * 24 * time.Hour
	briefingHour     = 7
)

// TickResult reports the counts of actions performed by POST /internal/tick (R-T1, R-T2).
type TickResult struct {
	SessionsRevealed int `json:"sessions_revealed"`
	ClientsInactive  int `json:"clients_inactive"`
	VideosDeleted    int `json:"videos_deleted"`
	BriefingsReady   int `json:"briefings_ready"`
}

// Service implements scheduled tick jobs (R-T1, R-T2) and daily coach briefings (R-B1, R-B2).
type Service struct {
	pool       *pgxpool.Pool
	clock      clock.Clock
	videos     *videos.Service
	dispatcher *events.Dispatcher
}

// NewService constructs a briefing and tick Service.
func NewService(pool *pgxpool.Pool, clk clock.Clock, videosSvc *videos.Service, dispatcher *events.Dispatcher) *Service {
	return &Service{
		pool:       pool,
		clock:      clk,
		videos:     videosSvc,
		dispatcher: dispatcher,
	}
}

// RunTick executes all four idempotent scheduled jobs (R-T1, R-T2):
//  1. Emit session.revealed for scheduled sessions whose visible_from has passed.
//  2. Emit client.inactive for active links with no client activity for 7+ days since last alert.
//  3. Delete videos older than 180 days from storage (R-V7).
//  4. Emit briefing.ready for coaches/supervisors whose local time has passed 07:00 today.
func (s *Service) RunTick(ctx context.Context) (TickResult, error) {
	now := s.clock.Now().UTC()
	nowTS := db.Timestamptz(now)
	var res TickResult
	var emitted []db.InsertEventRow

	// 1. session.revealed (R-T1, R-T2)
	if err := db.InTx(ctx, s.pool, func(q *db.Queries) error {
		due, txErr := q.ListScheduledSessionsReadyToReveal(ctx, db.ListScheduledSessionsReadyToRevealParams{
			VisibleFrom: nowTS,
			Limit:       500,
		})
		if txErr != nil {
			return fmt.Errorf("list sessions ready to reveal: %w", txErr)
		}
		for _, sess := range due {
			updated, txErr := q.MarkSessionRevealedNotified(ctx, db.MarkSessionRevealedNotifiedParams{
				ID:                 sess.ID,
				RevealedNotifiedAt: nowTS,
			})
			if txErr != nil {
				return fmt.Errorf("mark session revealed notified: %w", txErr)
			}
			if updated == 0 {
				continue
			}
			ev, txErr := events.Append(ctx, q, s.clock, events.NewEvent{
				Type:        events.TypeSessionRevealed,
				LinkID:      sess.CoachClientID,
				ActorID:     pgtype.UUID{},
				SubjectType: "session",
				SubjectID:   sess.ID,
				Payload:     map[string]any{"visible_from": sess.VisibleFrom.Time.UTC().Format(time.RFC3339)},
			})
			if txErr != nil {
				return txErr
			}
			emitted = append(emitted, ev)
			res.SessionsRevealed++
		}
		return nil
	}); err != nil {
		return res, err
	}

	// 2. client.inactive (R-T1, R-T2)
	cutoff := db.Timestamptz(now.Add(-inactivityWindow))
	if err := db.InTx(ctx, s.pool, func(q *db.Queries) error {
		inactive, txErr := q.ListInactiveActiveLinks(ctx, db.ListInactiveActiveLinksParams{
			LastActiveAt: cutoff,
			Limit:        500,
		})
		if txErr != nil {
			return fmt.Errorf("list inactive active links: %w", txErr)
		}
		for _, row := range inactive {
			lastActivity := row.StartedAt
			if row.LastActiveAt.Valid {
				lastActivity = row.LastActiveAt
			}
			updated, txErr := q.MarkLinkInactiveAlerted(ctx, db.MarkLinkInactiveAlertedParams{
				ID:                  row.LinkID,
				InactiveAlertedAt:   nowTS,
				InactiveAlertedAt_2: lastActivity,
			})
			if txErr != nil {
				return fmt.Errorf("mark link inactive alerted: %w", txErr)
			}
			if updated == 0 {
				continue
			}
			var lastActiveVal any
			if row.LastActiveAt.Valid {
				lastActiveVal = row.LastActiveAt.Time.UTC().Format(time.RFC3339)
			}
			ev, txErr := events.Append(ctx, q, s.clock, events.NewEvent{
				Type:        events.TypeClientInactive,
				LinkID:      row.LinkID,
				ActorID:     pgtype.UUID{},
				SubjectType: "link",
				SubjectID:   row.LinkID,
				Payload:     map[string]any{"last_active_at": lastActiveVal},
			})
			if txErr != nil {
				return txErr
			}
			emitted = append(emitted, ev)
			res.ClientsInactive++
		}
		return nil
	}); err != nil {
		return res, err
	}

	// 3. Delete expired videos older than 180 days (R-V7, R-T1, R-T2)
	if s.videos != nil {
		deleted, err := s.videos.DeleteExpiredVideos(ctx)
		if err != nil {
			return res, err
		}
		res.VideosDeleted = deleted
	}

	// 4. briefing.ready at 07:00 local time per human coach / supervisor (R-T1, R-T2)
	if err := db.InTx(ctx, s.pool, func(q *db.Queries) error {
		coaches, txErr := q.ListHumanCoachesAndSupervisors(ctx)
		if txErr != nil {
			return fmt.Errorf("list coaches for briefing tick: %w", txErr)
		}
		for _, c := range coaches {
			loc := loadLocationOrUTC(c.Timezone)
			localNow := now.In(loc)
			if localNow.Hour() < briefingHour {
				continue
			}
			localDate := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), 0, 0, 0, 0, time.UTC)
			dateVal := pgtype.Date{Time: localDate, Valid: true}
			updated, txErr := q.MarkActorBriefingDate(ctx, db.MarkActorBriefingDateParams{
				ID:               c.ID,
				LastBriefingDate: dateVal,
			})
			if txErr != nil {
				return fmt.Errorf("mark briefing date: %w", txErr)
			}
			if updated == 0 {
				continue
			}
			ev, txErr := events.Append(ctx, q, s.clock, events.NewEvent{
				Type:        events.TypeBriefingReady,
				LinkID:      pgtype.UUID{},
				ActorID:     pgtype.UUID{},
				SubjectType: "actor",
				SubjectID:   c.ID,
				Payload:     map[string]any{},
			})
			if txErr != nil {
				return txErr
			}
			emitted = append(emitted, ev)
			res.BriefingsReady++
		}
		return nil
	}); err != nil {
		return res, err
	}

	s.dispatcher.Dispatch(ctx, emitted)
	return res, nil
}

func loadLocationOrUTC(tz string) *time.Location {
	if tz == "" || tz == "UTC" {
		return time.UTC
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return time.UTC
	}
	return loc
}
