package briefing

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/db"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain"
)

const alertCheckInWindow = 48 * time.Hour

// Briefing item kind constants ordered strictly per R-B2.
const (
	ItemKindEscalation         = "escalation"
	ItemKindPainCheckIn        = "pain_checkin"
	ItemKindWaitingVideoThread = "waiting_video_thread"
	ItemKindWaitingMessage     = "waiting_message"
	ItemKindPendingDraft       = "pending_draft"
	ItemKindLowQueue           = "low_queue"
	ItemKindInactiveClient     = "inactive_client"
)

// BriefingItem represents one prioritized action item in GET /v1/coach/briefing (R-B1, R-B2).
type BriefingItem struct {
	Kind       string    `json:"kind"`
	LinkID     string    `json:"link_id"`
	ClientName string    `json:"client_name"`
	SubjectID  string    `json:"subject_id"`
	Summary    string    `json:"summary"`
	OccurredAt time.Time `json:"occurred_at"`
}

// BriefingView is the response payload for GET /v1/coach/briefing (R-B1, R-B2).
type BriefingView struct {
	GeneratedAt time.Time      `json:"generated_at"`
	Since       time.Time      `json:"since"`
	Items       []BriefingItem `json:"items"`
	EventCounts map[string]int `json:"event_counts"`
}

// GetBriefing builds the daily prioritized coaching briefing for a coach or supervisor (R-B1, R-B2).
func (s *Service) GetBriefing(ctx context.Context, caller db.Actor, since *time.Time) (BriefingView, error) {
	q := db.New(s.pool)

	allowed := caller.Role == db.ActorRoleCoach || caller.Role == db.ActorRoleAdmin
	if !allowed && caller.Kind == db.ActorKindHuman {
		isSup, err := q.IsSupervisorOfAnyAICoach(ctx, caller.ID)
		if err != nil {
			return BriefingView{}, fmt.Errorf("check supervisor status: %w", err)
		}
		allowed = isSup
	}
	if !allowed {
		return BriefingView{}, fmt.Errorf("%w: only coaches and supervisors can read /v1/coach/briefing", domain.ErrForbidden)
	}

	now := s.clock.Now().UTC()
	sinceTime := now.Add(-24 * time.Hour)
	if since != nil {
		sinceTime = since.UTC()
	}

	links, err := q.ListBriefingLinksForActor(ctx, caller.ID)
	if err != nil {
		return BriefingView{}, fmt.Errorf("list briefing links: %w", err)
	}

	linkIDs := make([]pgtype.UUID, 0, len(links))
	linkByID := make(map[string]db.ListBriefingLinksForActorRow, len(links))
	for _, l := range links {
		linkIDs = append(linkIDs, l.LinkID)
		linkByID[db.UUIDString(l.LinkID)] = l
	}

	items := make([]BriefingItem, 0)
	eventCounts := make(map[string]int)

	// 1. Open/acknowledged escalations assigned to caller (R-B2 #1).
	escs, err := q.ListOpenEscalationsAssignedTo(ctx, caller.ID)
	if err != nil {
		return BriefingView{}, fmt.Errorf("list briefing escalations: %w", err)
	}
	for _, e := range escs {
		lid := db.UUIDString(e.CoachClientID)
		clientName := ""
		if l, ok := linkByID[lid]; ok {
			clientName = l.ClientName
		}
		summary := fmt.Sprintf("[%s] %s", e.Reason, e.Note)
		items = append(items, BriefingItem{
			Kind:       ItemKindEscalation,
			LinkID:     lid,
			ClientName: clientName,
			SubjectID:  db.UUIDString(e.ID),
			Summary:    strings.TrimSpace(summary),
			OccurredAt: e.CreatedAt.Time.UTC(),
		})
	}

	if len(linkIDs) > 0 {
		// 2. Check-ins in the last 48h with pain or effort >= 9 or feeling <= 2 (R-B2 #2).
		alertCheckIns, err := q.ListAlertCheckInsForLinks(ctx, db.ListAlertCheckInsForLinksParams{
			LinkIds: linkIDs,
			Since:   db.Timestamptz(now.Add(-alertCheckInWindow)),
		})
		if err != nil {
			return BriefingView{}, fmt.Errorf("list briefing alert check-ins: %w", err)
		}
		for _, ci := range alertCheckIns {
			lid := db.UUIDString(ci.LinkID)
			l := linkByID[lid]
			parts := make([]string, 0, 3)
			if ci.Pain {
				parts = append(parts, "pain ("+strings.Join(ci.PainAreas, ", ")+")")
			}
			if ci.Effort >= 9 {
				parts = append(parts, fmt.Sprintf("effort %d/10", ci.Effort))
			}
			if ci.Feeling <= 2 {
				parts = append(parts, fmt.Sprintf("feeling %d/5", ci.Feeling))
			}
			items = append(items, BriefingItem{
				Kind:       ItemKindPainCheckIn,
				LinkID:     lid,
				ClientName: l.ClientName,
				SubjectID:  db.UUIDString(ci.ID),
				Summary:    strings.Join(parts, ", "),
				OccurredAt: ci.CreatedAt.Time.UTC(),
			})
		}

		// 3. Waiting video threads (open) (R-B2 #3).
		threads, err := q.ListWaitingVideoThreadsForLinks(ctx, linkIDs)
		if err != nil {
			return BriefingView{}, fmt.Errorf("list briefing video threads: %w", err)
		}
		for _, th := range threads {
			lid := db.UUIDString(th.CoachClientID)
			l := linkByID[lid]
			summary := th.Question
			if summary == "" {
				summary = "Video thread awaiting review"
			}
			items = append(items, BriefingItem{
				Kind:       ItemKindWaitingVideoThread,
				LinkID:     lid,
				ClientName: l.ClientName,
				SubjectID:  db.UUIDString(th.ID),
				Summary:    summary,
				OccurredAt: th.CreatedAt.Time.UTC(),
			})
		}

		// 4. Waiting client messages (latest text message on link is from client) (R-B2 #4).
		latestMsgs, err := q.ListWaitingClientMessagesForLinks(ctx, linkIDs)
		if err != nil {
			return BriefingView{}, fmt.Errorf("list briefing waiting messages: %w", err)
		}
		for _, m := range latestMsgs {
			if !m.AuthorID.Valid || m.AuthorID != m.ClientID {
				continue
			}
			lid := db.UUIDString(m.LinkID)
			l := linkByID[lid]
			items = append(items, BriefingItem{
				Kind:       ItemKindWaitingMessage,
				LinkID:     lid,
				ClientName: l.ClientName,
				SubjectID:  db.UUIDString(m.ID),
				Summary:    m.Body,
				OccurredAt: m.CreatedAt.Time.UTC(),
			})
		}

		// 5. Pending drafts for human coaches (R-B2 #5).
		if caller.Kind == db.ActorKindHuman {
			pendingDrafts, err := q.ListPendingDraftsForCoachLinks(ctx, caller.ID)
			if err != nil {
				return BriefingView{}, fmt.Errorf("list briefing pending drafts: %w", err)
			}
			for _, d := range pendingDrafts {
				lid := db.UUIDString(d.CoachClientID)
				l := linkByID[lid]
				summary := fmt.Sprintf("Pending %s draft", d.Kind)
				if d.Rationale != "" {
					summary += ": " + d.Rationale
				}
				items = append(items, BriefingItem{
					Kind:       ItemKindPendingDraft,
					LinkID:     lid,
					ClientName: l.ClientName,
					SubjectID:  db.UUIDString(d.ID),
					Summary:    summary,
					OccurredAt: d.CreatedAt.Time.UTC(),
				})
			}
		}

		// 6. Low queues (R-B2 #6).
		for _, l := range links {
			if !l.LowQueueAlerted {
				continue
			}
			lid := db.UUIDString(l.LinkID)
			items = append(items, BriefingItem{
				Kind:       ItemKindLowQueue,
				LinkID:     lid,
				ClientName: l.ClientName,
				SubjectID:  lid,
				Summary:    "No hidden sessions remaining in queue",
				OccurredAt: now,
			})
		}

		// 7. Inactive clients (7+ days since last_active_at or started_at) (R-B2 #7).
		inactiveCutoff := now.Add(-inactivityWindow)
		for _, l := range links {
			lastAct := l.StartedAt.Time.UTC()
			if l.ClientLastActiveAt.Valid {
				lastAct = l.ClientLastActiveAt.Time.UTC()
			}
			if lastAct.After(inactiveCutoff) {
				continue
			}
			lid := db.UUIDString(l.LinkID)
			items = append(items, BriefingItem{
				Kind:       ItemKindInactiveClient,
				LinkID:     lid,
				ClientName: l.ClientName,
				SubjectID:  lid,
				Summary:    fmt.Sprintf("No client activity since %s", lastAct.Format(time.RFC3339)),
				OccurredAt: lastAct,
			})
		}

		// Event counts since ?since= (R-B1).
		counts, err := q.CountEventsByTypeForLinksSince(ctx, db.CountEventsByTypeForLinksSinceParams{
			LinkIds: linkIDs,
			Since:   db.Timestamptz(sinceTime),
		})
		if err != nil {
			return BriefingView{}, fmt.Errorf("count briefing events: %w", err)
		}
		for _, c := range counts {
			eventCounts[c.Type] = int(c.Total)
		}
	}

	return BriefingView{
		GeneratedAt: now,
		Since:       sinceTime,
		Items:       items,
		EventCounts: eventCounts,
	}, nil
}
