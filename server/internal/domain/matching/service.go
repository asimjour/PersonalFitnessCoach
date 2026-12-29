package matching

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/access"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/auth"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/clock"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/db"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/actors"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/escalations"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/events"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/images"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/profile"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/storage"
)

const (
	invitationTTL       = 14 * 24 * time.Hour
	inactivityThreshold = 7 * 24 * time.Hour
)

// Service implements coach directory, matching, invitations, and client listings (R-M1 to R-M6).
type Service struct {
	pool       *pgxpool.Pool
	clock      clock.Clock
	publicURL  string
	dispatcher *events.Dispatcher
	store      storage.Store
}

// NewService constructs a matching domain service.
func NewService(pool *pgxpool.Pool, clk clock.Clock, publicURL string, dispatcher *events.Dispatcher) *Service {
	return &Service{
		pool:       pool,
		clock:      clk,
		publicURL:  strings.TrimRight(strings.TrimSpace(publicURL), "/"),
		dispatcher: dispatcher,
	}
}

// SetStore attaches object storage so custom actor photos resolve to signed GET URLs (R-IM4).
func (s *Service) SetStore(store storage.Store) {
	s.store = store
}

// CoachProfileDetail is returned by GET /v1/coaches/{id} (R-M6).
type CoachProfileDetail struct {
	CoachCard
	SupervisorName *string `json:"supervisor_name"`
}

// CoachCard is the public coach directory representation (docs/spec/05-api.md §5.2).
type CoachCard struct {
	ID            string   `json:"id"`
	Kind          string   `json:"kind"`
	DisplayName   string   `json:"display_name"`
	PhotoURL      string   `json:"photo_url"`
	Bio           string   `json:"bio"`
	Specialties   []string `json:"specialties"`
	ActiveClients int32    `json:"active_clients"`
	MaxClients    int32    `json:"max_clients"`
}

// CoachCardPage is a cursor-paginated list of CoachCard.
type CoachCardPage struct {
	Items      []CoachCard `json:"items"`
	NextCursor *string     `json:"next_cursor"`
}

// ClientCoachRef identifies the coach assigned to a client link.
type ClientCoachRef struct {
	ID          string `json:"id"`
	DisplayName string `json:"display_name"`
	Kind        string `json:"kind"`
}

// ClientCheckInSummary represents the latest check-in returned on ClientSummary (F-3).
type ClientCheckInSummary struct {
	ID           string    `json:"id"`
	SessionLogID string    `json:"session_log_id"`
	Effort       int32     `json:"effort"`
	Feeling      int32     `json:"feeling"`
	Pain         bool      `json:"pain"`
	PainAreas    []string  `json:"pain_areas"`
	Note         string    `json:"note"`
	CreatedAt    time.Time `json:"created_at"`
}

// ClientSummary summarizes an active coached client (docs/spec/05-api.md §5.2).
type ClientSummary struct {
	LinkID            string                `json:"link_id"`
	Client            actors.ActorView      `json:"client"`
	Coach             ClientCoachRef        `json:"coach"`
	StartedAt         time.Time             `json:"started_at"`
	LastActiveAt      *time.Time            `json:"last_active_at"`
	VisibleCount      int32                 `json:"visible_count"`
	HiddenCount       int32                 `json:"hidden_count"`
	LastCheckIn       *ClientCheckInSummary `json:"last_check_in"`
	LowQueue          bool                  `json:"low_queue"`
	Inactive          bool                  `json:"inactive"`
	ProfileIncomplete bool                  `json:"profile_incomplete"`
}

// ClientSummaryPage is a cursor-paginated list of ClientSummary.
type ClientSummaryPage struct {
	Items      []ClientSummary `json:"items"`
	NextCursor *string         `json:"next_cursor"`
}

// InvitationView is returned when a coach creates or lists invitations.
type InvitationView struct {
	ID        string     `json:"id"`
	Token     string     `json:"token"`
	URL       string     `json:"url"`
	ExpiresAt time.Time  `json:"expires_at"`
	UsedBy    *string    `json:"used_by"`
	UsedAt    *time.Time `json:"used_at"`
	CreatedAt time.Time  `json:"created_at"`
}

// InvitationPage is a cursor-paginated list of InvitationView.
type InvitationPage struct {
	Items      []InvitationView `json:"items"`
	NextCursor *string          `json:"next_cursor"`
}

// InvitationDetailView is returned by GET /v1/invitations/{token}.
type InvitationDetailView struct {
	Coach     CoachCard `json:"coach"`
	ExpiresAt time.Time `json:"expires_at"`
	Expired   bool      `json:"expired"`
	Used      bool      `json:"used"`
}

// PatchCoachProfileInput holds optional coach profile updates.
type PatchCoachProfileInput struct {
	Bio              *string
	Specialties      []string
	HasSpecialties   bool
	AcceptingClients *bool
	MaxClients       *int32
	AIInstructions   *string
}

// LinkAIInstructionsView holds coach-only AI instructions for a specific coaching link (R-AI3, R-AI4, R-AI8).
type LinkAIInstructionsView struct {
	Text          string     `json:"text"`
	UpdatedAt     *time.Time `json:"updated_at"`
	UpdatedBy     *string    `json:"updated_by"`
	UpdatedByName string     `json:"updated_by_name"`
}

// ListCoaches lists coaches eligible to take new clients (R-M1).
func (s *Service) ListCoaches(ctx context.Context, cursor string, limit int) (CoachCardPage, error) {
	pageSize, err := domain.NormalizeLimit(limit, 50, 200)
	if err != nil {
		return CoachCardPage{}, err
	}

	params := db.ListEligibleCoachesParams{
		Limit: int32(pageSize + 1),
	}
	if cursor != "" {
		var c domain.TimeIDCursor
		if err := domain.DecodeCursor(cursor, &c); err != nil {
			return CoachCardPage{}, err
		}
		id, err := db.ParseUUID(c.ID)
		if err != nil {
			return CoachCardPage{}, domain.ValidationError("cursor", "invalid cursor id")
		}
		params.CursorCreatedAt = db.Timestamptz(c.Time)
		params.CursorID = id
	}

	rows, err := db.New(s.pool).ListEligibleCoaches(ctx, params)
	if err != nil {
		return CoachCardPage{}, fmt.Errorf("list eligible coaches: %w", err)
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
			return CoachCardPage{}, err
		}
		nextCursor = &enc
	}

	items := make([]CoachCard, 0, len(rows))
	for _, r := range rows {
		specs := r.Specialties
		if specs == nil {
			specs = []string{}
		}
		items = append(items, CoachCard{
			ID:            db.UUIDString(r.ID),
			Kind:          string(r.Kind),
			DisplayName:   r.DisplayName,
			PhotoURL:      images.ResolveActorPhotoURL(ctx, s.store, s.clock, r.PhotoImageID, r.PhotoCustom, r.PhotoUrl),
			Bio:           r.Bio,
			Specialties:   specs,
			ActiveClients: r.ActiveClients,
			MaxClients:    r.MaxClients,
		})
	}
	return CoachCardPage{Items: items, NextCursor: nextCursor}, nil
}

// GetCoachProfile returns a single coach's full profile for any signed-in actor (R-M6).
// Returns 404 unless the coach is listed (R-M1), is the caller's own current active coach,
// is the caller themselves, or the caller is an admin.
func (s *Service) GetCoachProfile(ctx context.Context, caller db.Actor, coachIDStr string) (CoachProfileDetail, error) {
	coachID, err := db.ParseUUID(coachIDStr)
	if err != nil {
		return CoachProfileDetail{}, domain.ErrNotFound
	}
	q := db.New(s.pool)
	card, err := q.GetCoachCardByID(ctx, coachID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return CoachProfileDetail{}, domain.ErrNotFound
		}
		return CoachProfileDetail{}, fmt.Errorf("load coach card: %w", err)
	}
	if card.Role != db.ActorRoleCoach {
		return CoachProfileDetail{}, domain.ErrNotFound
	}

	isListed := card.AcceptingClients &&
		card.ActiveClients < card.MaxClients &&
		(card.Kind == db.ActorKindHuman || card.SupervisorID.Valid)

	allowed := isListed || caller.Role == db.ActorRoleAdmin || caller.ID == card.ID
	if !allowed && caller.Kind == db.ActorKindHuman {
		if link, linkErr := q.GetActiveLinkByClient(ctx, caller.ID); linkErr == nil && link.CoachID == card.ID {
			allowed = true
		}
	}
	if !allowed {
		return CoachProfileDetail{}, domain.ErrNotFound
	}

	specs := card.Specialties
	if specs == nil {
		specs = []string{}
	}
	var supName *string
	if card.Kind == db.ActorKindAgent && strings.TrimSpace(card.SupervisorDisplayName) != "" {
		n := card.SupervisorDisplayName
		supName = &n
	}
	return CoachProfileDetail{
		CoachCard: CoachCard{
			ID:            db.UUIDString(card.ID),
			Kind:          string(card.Kind),
			DisplayName:   card.DisplayName,
			PhotoURL:      images.ResolveActorPhotoURL(ctx, s.store, s.clock, card.PhotoImageID, card.PhotoCustom, card.PhotoUrl),
			Bio:           card.Bio,
			Specialties:   specs,
			ActiveClients: card.ActiveClients,
			MaxClients:    card.MaxClients,
		},
		SupervisorName: supName,
	}, nil
}

// PickOrAutoAssign links a client to a chosen coach or the least-loaded eligible coach (R-M2, R-M4).
func (s *Service) PickOrAutoAssign(ctx context.Context, caller db.Actor, coachIDStr string, auto bool) (actors.LinkView, error) {
	if caller.Kind != db.ActorKindHuman || caller.Role != db.ActorRoleClient {
		return actors.LinkView{}, fmt.Errorf("%w: only clients can select a coach", domain.ErrForbidden)
	}
	coachIDStr = strings.TrimSpace(coachIDStr)
	if (coachIDStr == "") == (!auto) {
		return actors.LinkView{}, domain.ValidationError("coach_id", "provide either coach_id or auto=true")
	}

	now := db.Timestamptz(s.clock.Now())
	var resultLink db.CoachClient
	var coachActor db.Actor
	var emitted []db.InsertEventRow

	err := db.InTx(ctx, s.pool, func(q *db.Queries) error {
		// Serialize coach capacity and auto-assignment across concurrent requests (R-M2).
		if txErr := q.AcquireCoachAssignmentLock(ctx); txErr != nil {
			return fmt.Errorf("acquire assignment lock: %w", txErr)
		}

		existing, existingErr := q.GetActiveLinkByClient(ctx, caller.ID)
		hasExisting := existingErr == nil
		if existingErr != nil && !errors.Is(existingErr, pgx.ErrNoRows) {
			return fmt.Errorf("check active link: %w", existingErr)
		}

		var targetCoachID pgtype.UUID
		var source db.LinkSource

		if coachIDStr != "" {
			parsedID, txErr := db.ParseUUID(coachIDStr)
			if txErr != nil {
				return domain.ValidationError("coach_id", "invalid coach UUID")
			}
			// R-M4: re-linking to the current coach is a no-op.
			if hasExisting && existing.CoachID == parsedID {
				resultLink = existing
				coachActor, txErr = q.GetActorByID(ctx, existing.CoachID)
				return txErr
			}

			card, txErr := q.GetCoachCardByID(ctx, parsedID)
			if txErr != nil {
				if errors.Is(txErr, pgx.ErrNoRows) {
					return domain.ErrNotFound
				}
				return fmt.Errorf("load coach: %w", txErr)
			}
			if card.Role != db.ActorRoleCoach {
				return domain.ErrNotFound
			}
			if !card.AcceptingClients {
				return fmt.Errorf("%w: coach is not accepting new clients", domain.ErrConflict)
			}
			if card.Kind == db.ActorKindAgent && !card.SupervisorID.Valid {
				return fmt.Errorf("%w: AI coach has no supervisor assigned", domain.ErrConflict)
			}
			if card.ActiveClients >= card.MaxClients {
				return fmt.Errorf("%w: coach is at maximum client capacity", domain.ErrConflict)
			}
			targetCoachID = parsedID
			source = db.LinkSourcePicked
		} else {
			best, txErr := q.PickAutoAssignCoach(ctx)
			if txErr != nil {
				if errors.Is(txErr, pgx.ErrNoRows) {
					return fmt.Errorf("%w: no eligible coaches available", domain.ErrConflict)
				}
				return fmt.Errorf("pick auto-assign coach: %w", txErr)
			}
			if hasExisting && existing.CoachID == best.ID {
				resultLink = existing
				coachActor, txErr = q.GetActorByID(ctx, existing.CoachID)
				return txErr
			}
			targetCoachID = best.ID
			source = db.LinkSourceAssigned
		}

		// R-M4, R-M5: linking ends any previous active link and emits link.ended in the same tx.
		var endedLinkID pgtype.UUID
		if hasExisting {
			ended, txErr := q.EndActiveLinkForClient(ctx, db.EndActiveLinkForClientParams{
				ClientID: caller.ID,
				EndedAt:  now,
			})
			if txErr != nil {
				return fmt.Errorf("end previous link: %w", txErr)
			}
			endedLinkID = ended.ID
			discardEvs, txErr := discardOpenProposalsOnLinkEndTx(ctx, q, s.clock, ended.ID, caller.ID)
			if txErr != nil {
				return txErr
			}
			emitted = append(emitted, discardEvs...)
			ev, txErr := events.Append(ctx, q, s.clock, events.NewEvent{
				Type:        events.TypeLinkEnded,
				LinkID:      ended.ID,
				ActorID:     caller.ID,
				SubjectType: "link",
				SubjectID:   ended.ID,
				Payload:     map[string]any{},
			})
			if txErr != nil {
				return txErr
			}
			emitted = append(emitted, ev)
		}

		var txErr error
		resultLink, txErr = q.CreateCoachClientLink(ctx, db.CreateCoachClientLinkParams{
			CoachID:   targetCoachID,
			ClientID:  caller.ID,
			Source:    source,
			StartedAt: now,
		})
		if txErr != nil {
			return fmt.Errorf("create coach_client link: %w", txErr)
		}
		// R-E5: if a client changes coach, open escalations move to the new assignee.
		if endedLinkID.Valid {
			newAssignee, _, txErr := escalations.ResolveAssigneeTx(ctx, q, resultLink)
			if txErr != nil {
				return txErr
			}
			if txErr = q.ReassignOpenEscalationsForLink(ctx, db.ReassignOpenEscalationsForLinkParams{
				CoachClientID:   endedLinkID,
				CoachClientID_2: resultLink.ID,
				AssigneeID:      newAssignee,
				UpdatedAt:       now,
			}); txErr != nil {
				return fmt.Errorf("reassign open escalations: %w", txErr)
			}
		}
		// R-M5: linking emits link.started in the same transaction.
		ev, txErr := events.Append(ctx, q, s.clock, events.NewEvent{
			Type:        events.TypeLinkStarted,
			LinkID:      resultLink.ID,
			ActorID:     caller.ID,
			SubjectType: "link",
			SubjectID:   resultLink.ID,
			Payload:     map[string]any{"source": string(source)},
		})
		if txErr != nil {
			return txErr
		}
		emitted = append(emitted, ev)

		coachActor, txErr = q.GetActorByID(ctx, targetCoachID)
		if txErr != nil {
			return fmt.Errorf("load coach actor: %w", txErr)
		}
		return nil
	})
	if err != nil {
		return actors.LinkView{}, err
	}
	s.dispatcher.Dispatch(ctx, emitted)
	return s.toLinkView(ctx, resultLink, coachActor, caller), nil
}

// PatchCoachProfile updates a coach's own profile settings.
func (s *Service) PatchCoachProfile(ctx context.Context, caller db.Actor, in PatchCoachProfileInput) (actors.CoachProfileView, error) {
	if caller.Role != db.ActorRoleCoach {
		return actors.CoachProfileView{}, fmt.Errorf("%w: coach role required", domain.ErrForbidden)
	}

	params := db.UpdateCoachProfileParams{
		ActorID:   caller.ID,
		UpdatedAt: db.Timestamptz(s.clock.Now()),
	}
	if in.Bio != nil {
		params.Bio = pgtype.Text{String: strings.TrimSpace(*in.Bio), Valid: true}
	}
	if in.HasSpecialties {
		specs := in.Specialties
		if specs == nil {
			specs = []string{}
		}
		params.Specialties = specs
	}
	if in.AcceptingClients != nil {
		params.AcceptingClients = pgtype.Bool{Bool: *in.AcceptingClients, Valid: true}
	}
	if in.MaxClients != nil {
		if *in.MaxClients < 0 {
			return actors.CoachProfileView{}, domain.ValidationError("max_clients", "must be >= 0")
		}
		params.MaxClients = pgtype.Int4{Int32: *in.MaxClients, Valid: true}
	}
	if in.AIInstructions != nil {
		trimmed := strings.TrimSpace(*in.AIInstructions)
		if utf8.RuneCountInString(trimmed) > 4000 {
			return actors.CoachProfileView{}, domain.ValidationError("ai_instructions", "must be at most 4000 characters")
		}
		params.AiInstructions = pgtype.Text{String: trimmed, Valid: true}
	}

	updated, err := db.New(s.pool).UpdateCoachProfile(ctx, params)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return actors.CoachProfileView{}, domain.ErrNotFound
		}
		return actors.CoachProfileView{}, fmt.Errorf("update coach profile: %w", err)
	}
	return actors.ToCoachProfileView(updated), nil
}

// ListClients returns active clients visible to a coach, assistant, or supervisor.
func (s *Service) ListClients(ctx context.Context, caller db.Actor, cursor string, limit int) (ClientSummaryPage, error) {
	if caller.Role == db.ActorRoleClient {
		return ClientSummaryPage{}, fmt.Errorf("%w: clients cannot list coached clients", domain.ErrForbidden)
	}

	pageSize, err := domain.NormalizeLimit(limit, 50, 200)
	if err != nil {
		return ClientSummaryPage{}, err
	}

	now := s.clock.Now().UTC()
	params := db.ListActiveClientsForActorParams{
		CoachID: caller.ID,
		Limit:   int32(pageSize + 1),
		Now:     db.Timestamptz(now),
	}
	if cursor != "" {
		var c domain.TimeIDCursor
		if err := domain.DecodeCursor(cursor, &c); err != nil {
			return ClientSummaryPage{}, err
		}
		id, err := db.ParseUUID(c.ID)
		if err != nil {
			return ClientSummaryPage{}, domain.ValidationError("cursor", "invalid cursor id")
		}
		params.CursorStartedAt = db.Timestamptz(c.Time)
		params.CursorID = id
	}

	q := db.New(s.pool)
	rows, err := q.ListActiveClientsForActor(ctx, params)
	if err != nil {
		return ClientSummaryPage{}, fmt.Errorf("list clients: %w", err)
	}

	var nextCursor *string
	if len(rows) > pageSize {
		rows = rows[:pageSize]
		last := rows[len(rows)-1]
		enc, err := domain.EncodeCursor(domain.TimeIDCursor{
			Time: last.StartedAt.Time.UTC(),
			ID:   db.UUIDString(last.LinkID),
		})
		if err != nil {
			return ClientSummaryPage{}, err
		}
		nextCursor = &enc
	}

	linkIDs := make([]pgtype.UUID, 0, len(rows))
	clientIDs := make([]pgtype.UUID, 0, len(rows))
	for _, r := range rows {
		linkIDs = append(linkIDs, r.LinkID)
		clientIDs = append(clientIDs, r.ClientID)
	}
	latestCheckIns := make(map[string]*ClientCheckInSummary, len(rows))
	latestProfiles := make(map[string]db.ClientProfileVersion, len(rows))
	if len(linkIDs) > 0 {
		ciRows, err := q.ListLatestCheckInsForLinks(ctx, linkIDs)
		if err != nil {
			return ClientSummaryPage{}, fmt.Errorf("load latest check-ins: %w", err)
		}
		for _, ci := range ciRows {
			areas := ci.PainAreas
			if areas == nil {
				areas = []string{}
			}
			latestCheckIns[db.UUIDString(ci.LinkID)] = &ClientCheckInSummary{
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

		profRows, err := q.ListLatestClientProfileVersionsByClientIDs(ctx, clientIDs)
		if err != nil {
			return ClientSummaryPage{}, fmt.Errorf("load latest client profiles: %w", err)
		}
		for _, pv := range profRows {
			latestProfiles[db.UUIDString(pv.ClientID)] = pv
		}
	}

	inactiveCutoff := now.Add(-inactivityThreshold)
	items := make([]ClientSummary, 0, len(rows))
	for _, r := range rows {
		linkIDStr := db.UUIDString(r.LinkID)
		clientIDStr := db.UUIDString(r.ClientID)
		startedAt := r.StartedAt.Time.UTC()
		lastActive := db.TimePtr(r.ClientLastActiveAt)
		activityAnchor := startedAt
		if lastActive != nil {
			activityAnchor = *lastActive
		}
		var profPtr *db.ClientProfileVersion
		if pv, ok := latestProfiles[clientIDStr]; ok {
			pvCopy := pv
			profPtr = &pvCopy
		}
		items = append(items, ClientSummary{
			LinkID: linkIDStr,
			Client: actors.ActorView{
				ID:                clientIDStr,
				Kind:              string(r.ClientKind),
				Role:              string(r.ClientRole),
				DisplayName:       r.ClientDisplayName,
				Email:             r.ClientEmail,
				PhotoURL:          images.ResolveActorPhotoURL(ctx, s.store, s.clock, r.ClientPhotoImageID, r.ClientPhotoCustom, r.ClientPhotoUrl),
				UnitPref:          string(r.ClientUnitPref),
				Timezone:          r.ClientTimezone,
				AIPlanningConsent: db.BoolPtr(r.ClientAiPlanningConsent),
				LastActiveAt:      lastActive,
				CreatedAt:         r.ClientCreatedAt.Time.UTC(),
			},
			Coach: ClientCoachRef{
				ID:          db.UUIDString(r.CoachID),
				DisplayName: r.CoachDisplayName,
				Kind:        string(r.CoachKind),
			},
			StartedAt:         startedAt,
			LastActiveAt:      lastActive,
			VisibleCount:      r.VisibleCount,
			HiddenCount:       r.HiddenCount,
			LastCheckIn:       latestCheckIns[linkIDStr],
			LowQueue:          r.HiddenCount == 0,
			Inactive:          !activityAnchor.After(inactiveCutoff),
			ProfileIncomplete: profile.IsIncomplete(profPtr),
		})
	}
	return ClientSummaryPage{Items: items, NextCursor: nextCursor}, nil
}

// GetLink loads a coaching link gated by internal/access (R-X1, R-X2).
func (s *Service) GetLink(ctx context.Context, caller db.Actor, linkIDStr string) (actors.LinkView, error) {
	linkID, err := db.ParseUUID(linkIDStr)
	if err != nil {
		return actors.LinkView{}, domain.ErrNotFound
	}
	q := db.New(s.pool)
	res, err := access.Check(ctx, q, caller, linkID, access.ActionReadLink)
	if err != nil {
		return actors.LinkView{}, err
	}
	coach, err := q.GetActorByID(ctx, res.Link.CoachID)
	if err != nil {
		return actors.LinkView{}, fmt.Errorf("load link coach: %w", err)
	}
	client, err := q.GetActorByID(ctx, res.Link.ClientID)
	if err != nil {
		return actors.LinkView{}, fmt.Errorf("load link client: %w", err)
	}
	return s.toLinkView(ctx, res.Link, coach, client), nil
}

// GetLinkAIInstructions returns coach-only AI instructions for a link (R-AI4, R-AI8).
func (s *Service) GetLinkAIInstructions(ctx context.Context, caller db.Actor, linkIDStr string) (LinkAIInstructionsView, error) {
	linkID, err := db.ParseUUID(linkIDStr)
	if err != nil {
		return LinkAIInstructionsView{}, domain.ErrNotFound
	}
	q := db.New(s.pool)
	res, err := access.Check(ctx, q, caller, linkID, access.ActionReadLink)
	if err != nil {
		return LinkAIInstructionsView{}, err
	}
	// R-AI4: members never see link AI instructions; R-AI8: human coach (or admin) only.
	if res.Relation == access.RelationClient {
		return LinkAIInstructionsView{}, domain.ErrNotFound
	}
	if res.Relation != access.RelationAdmin && (res.Relation != access.RelationCoach || caller.Kind != db.ActorKindHuman) {
		return LinkAIInstructionsView{}, fmt.Errorf("%w: only the human coach can read client AI instructions", domain.ErrForbidden)
	}
	row, err := q.GetLinkAIInstructions(ctx, linkID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return LinkAIInstructionsView{}, domain.ErrNotFound
		}
		return LinkAIInstructionsView{}, fmt.Errorf("load link ai instructions: %w", err)
	}
	var updatedBy *string
	if row.AiInstructionsUpdatedBy.Valid {
		u := db.UUIDString(row.AiInstructionsUpdatedBy)
		updatedBy = &u
	}
	return LinkAIInstructionsView{
		Text:          row.AiInstructions,
		UpdatedAt:     db.TimePtr(row.AiInstructionsUpdatedAt),
		UpdatedBy:     updatedBy,
		UpdatedByName: row.UpdatedByName,
	}, nil
}

// UpdateLinkAIInstructions sets coach-only AI instructions for an active link (R-AI3, R-AI4, R-AI8).
func (s *Service) UpdateLinkAIInstructions(ctx context.Context, caller db.Actor, linkIDStr, text string) (LinkAIInstructionsView, error) {
	linkID, err := db.ParseUUID(linkIDStr)
	if err != nil {
		return LinkAIInstructionsView{}, domain.ErrNotFound
	}
	trimmed := strings.TrimSpace(text)
	if utf8.RuneCountInString(trimmed) > 4000 {
		return LinkAIInstructionsView{}, domain.ValidationError("text", "must be at most 4000 characters")
	}

	q := db.New(s.pool)
	res, err := access.Check(ctx, q, caller, linkID, access.ActionReadLink)
	if err != nil {
		return LinkAIInstructionsView{}, err
	}
	if res.Relation == access.RelationClient {
		return LinkAIInstructionsView{}, domain.ErrNotFound
	}
	if res.Relation != access.RelationCoach || caller.Kind != db.ActorKindHuman {
		return LinkAIInstructionsView{}, fmt.Errorf("%w: only the human coach can update client AI instructions", domain.ErrForbidden)
	}
	if res.Link.Status != db.LinkStatusActive {
		return LinkAIInstructionsView{}, fmt.Errorf("%w: coaching link has ended", domain.ErrForbidden)
	}

	now := s.clock.Now().UTC()
	if _, err := q.UpdateLinkAIInstructions(ctx, db.UpdateLinkAIInstructionsParams{
		ID:                      linkID,
		AiInstructions:          trimmed,
		AiInstructionsUpdatedAt: db.Timestamptz(now),
		AiInstructionsUpdatedBy: caller.ID,
	}); err != nil {
		return LinkAIInstructionsView{}, fmt.Errorf("update link ai instructions: %w", err)
	}
	uid := db.UUIDString(caller.ID)
	return LinkAIInstructionsView{
		Text:          trimmed,
		UpdatedAt:     &now,
		UpdatedBy:     &uid,
		UpdatedByName: caller.DisplayName,
	}, nil
}

// CreateInvitation generates a single-use 14-day invitation token for a coach (R-M3).
func (s *Service) CreateInvitation(ctx context.Context, caller db.Actor) (InvitationView, error) {
	if caller.Role != db.ActorRoleCoach {
		return InvitationView{}, fmt.Errorf("%w: coach role required", domain.ErrForbidden)
	}

	q := db.New(s.pool)
	if caller.Kind == db.ActorKindAgent {
		cp, err := q.GetCoachProfile(ctx, caller.ID)
		if err != nil {
			return InvitationView{}, fmt.Errorf("load ai coach profile: %w", err)
		}
		if !cp.SupervisorID.Valid {
			return InvitationView{}, fmt.Errorf("%w: AI coach must have a supervisor before creating invitations", domain.ErrConflict)
		}
	}

	token, err := auth.RandomToken(32)
	if err != nil {
		return InvitationView{}, err
	}

	now := s.clock.Now().UTC()
	inv, err := q.CreateInvitation(ctx, db.CreateInvitationParams{
		CoachID:   caller.ID,
		Token:     token,
		ExpiresAt: db.Timestamptz(now.Add(invitationTTL)),
		CreatedAt: db.Timestamptz(now),
	})
	if err != nil {
		return InvitationView{}, fmt.Errorf("create invitation: %w", err)
	}
	return s.toInvitationView(inv), nil
}

// ListInvitations lists invitations created by the calling coach.
func (s *Service) ListInvitations(ctx context.Context, caller db.Actor, cursor string, limit int) (InvitationPage, error) {
	if caller.Role != db.ActorRoleCoach {
		return InvitationPage{}, fmt.Errorf("%w: coach role required", domain.ErrForbidden)
	}
	pageSize, err := domain.NormalizeLimit(limit, 50, 200)
	if err != nil {
		return InvitationPage{}, err
	}

	params := db.ListInvitationsByCoachParams{
		CoachID: caller.ID,
		Limit:   int32(pageSize + 1),
	}
	if cursor != "" {
		var c domain.TimeIDCursor
		if err := domain.DecodeCursor(cursor, &c); err != nil {
			return InvitationPage{}, err
		}
		id, err := db.ParseUUID(c.ID)
		if err != nil {
			return InvitationPage{}, domain.ValidationError("cursor", "invalid cursor id")
		}
		params.CursorCreatedAt = db.Timestamptz(c.Time)
		params.CursorID = id
	}

	rows, err := db.New(s.pool).ListInvitationsByCoach(ctx, params)
	if err != nil {
		return InvitationPage{}, fmt.Errorf("list invitations: %w", err)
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
			return InvitationPage{}, err
		}
		nextCursor = &enc
	}

	items := make([]InvitationView, 0, len(rows))
	for _, inv := range rows {
		items = append(items, s.toInvitationView(inv))
	}
	return InvitationPage{Items: items, NextCursor: nextCursor}, nil
}

// GetInvitation returns details for an invitation token (any authenticated actor).
func (s *Service) GetInvitation(ctx context.Context, token string) (InvitationDetailView, error) {
	q := db.New(s.pool)
	inv, err := q.GetInvitationByToken(ctx, strings.TrimSpace(token))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return InvitationDetailView{}, domain.ErrNotFound
		}
		return InvitationDetailView{}, fmt.Errorf("get invitation: %w", err)
	}

	card, err := q.GetCoachCardByID(ctx, inv.CoachID)
	if err != nil {
		return InvitationDetailView{}, fmt.Errorf("load invitation coach: %w", err)
	}

	specs := card.Specialties
	if specs == nil {
		specs = []string{}
	}
	now := s.clock.Now().UTC()
	return InvitationDetailView{
		Coach: CoachCard{
			ID:            db.UUIDString(card.ID),
			Kind:          string(card.Kind),
			DisplayName:   card.DisplayName,
			PhotoURL:      images.ResolveActorPhotoURL(ctx, s.store, s.clock, card.PhotoImageID, card.PhotoCustom, card.PhotoUrl),
			Bio:           card.Bio,
			Specialties:   specs,
			ActiveClients: card.ActiveClients,
			MaxClients:    card.MaxClients,
		},
		ExpiresAt: inv.ExpiresAt.Time.UTC(),
		Expired:   !inv.ExpiresAt.Time.UTC().After(now),
		Used:      inv.UsedBy.Valid,
	}, nil
}

// AcceptInvitation accepts a single-use invitation and links the client to the inviting coach (R-M3, R-M4).
func (s *Service) AcceptInvitation(ctx context.Context, caller db.Actor, token string) (actors.LinkView, error) {
	if caller.Kind != db.ActorKindHuman || caller.Role != db.ActorRoleClient {
		return actors.LinkView{}, fmt.Errorf("%w: only clients can accept invitations", domain.ErrForbidden)
	}

	now := s.clock.Now().UTC()
	nowTS := db.Timestamptz(now)
	var resultLink db.CoachClient
	var coachActor db.Actor
	var emitted []db.InsertEventRow

	err := db.InTx(ctx, s.pool, func(q *db.Queries) error {
		if txErr := q.AcquireCoachAssignmentLock(ctx); txErr != nil {
			return fmt.Errorf("acquire assignment lock: %w", txErr)
		}

		inv, txErr := q.GetInvitationByToken(ctx, strings.TrimSpace(token))
		if txErr != nil {
			if errors.Is(txErr, pgx.ErrNoRows) {
				return domain.ErrNotFound
			}
			return fmt.Errorf("load invitation: %w", txErr)
		}

		if inv.UsedBy.Valid {
			// R-M3: accepting your own used invitation again is a no-op; anyone else gets 409.
			if inv.UsedBy != caller.ID {
				return fmt.Errorf("%w: invitation has already been used", domain.ErrConflict)
			}
			existing, existingErr := q.GetActiveLinkByClient(ctx, caller.ID)
			if existingErr != nil {
				return fmt.Errorf("load existing link for accepted invitation: %w", existingErr)
			}
			resultLink = existing
			coachActor, txErr = q.GetActorByID(ctx, existing.CoachID)
			return txErr
		}

		// R-M3: expired invitation -> 410 expired.
		if !inv.ExpiresAt.Time.UTC().After(now) {
			return fmt.Errorf("%w: invitation has expired", domain.ErrExpired)
		}

		card, txErr := q.GetCoachCardByID(ctx, inv.CoachID)
		if txErr != nil {
			return fmt.Errorf("load inviting coach: %w", txErr)
		}
		if card.Kind == db.ActorKindAgent && !card.SupervisorID.Valid {
			return fmt.Errorf("%w: AI coach has no supervisor assigned", domain.ErrConflict)
		}

		if _, txErr = q.MarkInvitationUsed(ctx, db.MarkInvitationUsedParams{
			ID:     inv.ID,
			UsedBy: caller.ID,
			UsedAt: nowTS,
		}); txErr != nil {
			return fmt.Errorf("mark invitation used: %w", txErr)
		}

		existing, existingErr := q.GetActiveLinkByClient(ctx, caller.ID)
		hasExisting := existingErr == nil
		if existingErr != nil && !errors.Is(existingErr, pgx.ErrNoRows) {
			return fmt.Errorf("check active link: %w", existingErr)
		}

		if hasExisting && existing.CoachID == inv.CoachID {
			resultLink = existing
			coachActor, txErr = q.GetActorByID(ctx, inv.CoachID)
			return txErr
		}

		var endedLinkID pgtype.UUID
		if hasExisting {
			ended, txErr := q.EndActiveLinkForClient(ctx, db.EndActiveLinkForClientParams{
				ClientID: caller.ID,
				EndedAt:  nowTS,
			})
			if txErr != nil {
				return fmt.Errorf("end previous link: %w", txErr)
			}
			endedLinkID = ended.ID
			discardEvs, txErr := discardOpenProposalsOnLinkEndTx(ctx, q, s.clock, ended.ID, caller.ID)
			if txErr != nil {
				return txErr
			}
			emitted = append(emitted, discardEvs...)
			ev, txErr := events.Append(ctx, q, s.clock, events.NewEvent{
				Type:        events.TypeLinkEnded,
				LinkID:      ended.ID,
				ActorID:     caller.ID,
				SubjectType: "link",
				SubjectID:   ended.ID,
				Payload:     map[string]any{},
			})
			if txErr != nil {
				return txErr
			}
			emitted = append(emitted, ev)
		}

		// R-M3: accepting an invitation links even if coach is not accepting new clients.
		resultLink, txErr = q.CreateCoachClientLink(ctx, db.CreateCoachClientLinkParams{
			CoachID:   inv.CoachID,
			ClientID:  caller.ID,
			Source:    db.LinkSourceInvited,
			StartedAt: nowTS,
		})
		if txErr != nil {
			return fmt.Errorf("create invited link: %w", txErr)
		}
		// R-E5: if a client changes coach, open escalations move to the new assignee.
		if endedLinkID.Valid {
			newAssignee, _, txErr := escalations.ResolveAssigneeTx(ctx, q, resultLink)
			if txErr != nil {
				return txErr
			}
			if txErr = q.ReassignOpenEscalationsForLink(ctx, db.ReassignOpenEscalationsForLinkParams{
				CoachClientID:   endedLinkID,
				CoachClientID_2: resultLink.ID,
				AssigneeID:      newAssignee,
				UpdatedAt:       nowTS,
			}); txErr != nil {
				return fmt.Errorf("reassign open escalations: %w", txErr)
			}
		}
		ev, txErr := events.Append(ctx, q, s.clock, events.NewEvent{
			Type:        events.TypeLinkStarted,
			LinkID:      resultLink.ID,
			ActorID:     caller.ID,
			SubjectType: "link",
			SubjectID:   resultLink.ID,
			Payload:     map[string]any{"source": string(db.LinkSourceInvited)},
		})
		if txErr != nil {
			return txErr
		}
		emitted = append(emitted, ev)

		coachActor, txErr = q.GetActorByID(ctx, inv.CoachID)
		return txErr
	})
	if err != nil {
		return actors.LinkView{}, err
	}
	s.dispatcher.Dispatch(ctx, emitted)
	return s.toLinkView(ctx, resultLink, coachActor, caller), nil
}

func (s *Service) toInvitationView(inv db.Invitation) InvitationView {
	var usedBy *string
	if inv.UsedBy.Valid {
		u := db.UUIDString(inv.UsedBy)
		usedBy = &u
	}
	return InvitationView{
		ID:        db.UUIDString(inv.ID),
		Token:     inv.Token,
		URL:       s.publicURL + "/invite/" + inv.Token,
		ExpiresAt: inv.ExpiresAt.Time.UTC(),
		UsedBy:    usedBy,
		UsedAt:    db.TimePtr(inv.UsedAt),
		CreatedAt: inv.CreatedAt.Time.UTC(),
	}
}

func (s *Service) toLinkView(ctx context.Context, link db.CoachClient, coach, client db.Actor) actors.LinkView {
	return actors.LinkView{
		ID:        db.UUIDString(link.ID),
		Coach:     actors.ToActorViewWithStore(ctx, s.store, s.clock, coach),
		Client:    actors.ToActorViewWithStore(ctx, s.store, s.clock, client),
		Status:    string(link.Status),
		Source:    string(link.Source),
		StartedAt: link.StartedAt.Time.UTC(),
		EndedAt:   db.TimePtr(link.EndedAt),
	}
}

// discardOpenProposalsOnLinkEndTx deletes any open AI proposals (including ai_context) for an ended link
// inside the link-ending transaction and emits proposal.discarded for each (R-AI10).
func discardOpenProposalsOnLinkEndTx(
	ctx context.Context,
	q *db.Queries,
	clk clock.Clock,
	linkID pgtype.UUID,
	actorID pgtype.UUID,
) ([]db.InsertEventRow, error) {
	deletedIDs, err := q.DeleteOpenProposalsByLink(ctx, linkID)
	if err != nil {
		return nil, fmt.Errorf("delete open proposals for ended link: %w", err)
	}
	emitted := make([]db.InsertEventRow, 0, len(deletedIDs))
	for _, propID := range deletedIDs {
		ev, err := events.Append(ctx, q, clk, events.NewEvent{
			Type:        events.TypeProposalDiscarded,
			LinkID:      linkID,
			ActorID:     actorID,
			SubjectType: "session",
			SubjectID:   propID,
			Payload:     map[string]any{"reason": "link_ended"},
		})
		if err != nil {
			return nil, err
		}
		emitted = append(emitted, ev)
	}
	return emitted, nil
}
