package actors

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/ai"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/auth"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/clock"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/db"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/events"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/images"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/storage"
)

// Service implements actor, device, and admin business rules (R-A4, R-R1 to R-R4, R-IM4, R-AI10).
type Service struct {
	pool         *pgxpool.Pool
	clock        clock.Clock
	controllable *clock.Controllable
	store        storage.Store
	dispatcher   *events.Dispatcher
}

// NewService creates an actors domain service. controllable may be nil when disabled.
func NewService(pool *pgxpool.Pool, clk clock.Clock, controllable *clock.Controllable) *Service {
	return &Service{
		pool:         pool,
		clock:        clk,
		controllable: controllable,
	}
}

// SetStore attaches object storage so custom actor photos resolve to signed GET URLs (R-IM4).
func (s *Service) SetStore(store storage.Store) {
	s.store = store
}

// SetDispatcher attaches the event dispatcher so consent withdrawal notifies subscribers (R-AI10).
func (s *Service) SetDispatcher(d *events.Dispatcher) {
	s.dispatcher = d
}

// ActorView is the public representation of an actor.
type ActorView struct {
	ID                string     `json:"id"`
	Kind              string     `json:"kind"`
	Role              string     `json:"role"`
	DisplayName       string     `json:"display_name"`
	Email             string     `json:"email"`
	PhotoURL          string     `json:"photo_url"`
	UnitPref          string     `json:"unit_pref"`
	Timezone          string     `json:"timezone"`
	AIPlanningConsent *bool      `json:"ai_planning_consent"`
	LastActiveAt      *time.Time `json:"last_active_at"`
	CreatedAt         time.Time  `json:"created_at"`
}

// CoachProfileView is the coach-facing representation of a coach profile (never returned to members, R-AI4).
type CoachProfileView struct {
	ActorID               string   `json:"actor_id"`
	Bio                   string   `json:"bio"`
	Specialties           []string `json:"specialties"`
	AcceptingClients      bool     `json:"accepting_clients"`
	MaxClients            int32    `json:"max_clients"`
	SupervisorID          *string  `json:"supervisor_id"`
	AIInstructions        string   `json:"ai_instructions"`
	DefaultAIInstructions string   `json:"default_ai_instructions"`
}

// LinkView represents a coaching link with hydrated coach and client actors.
type LinkView struct {
	ID        string     `json:"id"`
	Coach     ActorView  `json:"coach"`
	Client    ActorView  `json:"client"`
	Status    string     `json:"status"`
	Source    string     `json:"source"`
	StartedAt time.Time  `json:"started_at"`
	EndedAt   *time.Time `json:"ended_at"`
}

// MeView is the response payload for GET/PATCH /v1/me.
type MeView struct {
	Actor        ActorView         `json:"actor"`
	Link         *LinkView         `json:"link,omitempty"`
	CoachProfile *CoachProfileView `json:"coach_profile,omitempty"`
}

// CreatedAPIKey holds a newly minted API key (full key shown once per R-A4).
type CreatedAPIKey struct {
	ID     string `json:"id"`
	Prefix string `json:"prefix"`
	Key    string `json:"key"`
}

// CreatedAgent holds a newly created agent actor and its initial API key.
type CreatedAgent struct {
	Actor  ActorView     `json:"actor"`
	APIKey CreatedAPIKey `json:"api_key"`
}

// PatchMeInput holds optional fields editable by a human actor on PATCH /v1/me.
type PatchMeInput struct {
	DisplayName          *string
	UnitPref             *string
	Timezone             *string
	AIPlanningConsent    *bool
	SetAIPlanningConsent bool
}

// CreateAgentInput holds parameters for POST /v1/admin/agents.
type CreateAgentInput struct {
	DisplayName string
	Role        string
	Bio         string
	Specialties []string
}

// APIKeySummary is the non-secret admin metadata for an agent API key (R-A4: prefix only, never key or hash).
type APIKeySummary struct {
	ID         string     `json:"id"`
	Prefix     string     `json:"prefix"`
	Label      string     `json:"label"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
	RevokedAt  *time.Time `json:"revoked_at"`
}

// AdminActorView extends ActorView with admin-only metadata for GET /v1/admin/actors.
type AdminActorView struct {
	ActorView
	APIKeys           []APIKeySummary `json:"api_keys"`
	SupervisorID      *string         `json:"supervisor_id"`
	AssistantCoachIDs []string        `json:"assistant_coach_ids"`
}

// ActorListPage is a cursor-paginated list of actors for admins.
type ActorListPage struct {
	Items      []AdminActorView `json:"items"`
	NextCursor *string          `json:"next_cursor"`
}

// ToActorView converts a db.Actor row to its API view (without custom photo signing).
func ToActorView(a db.Actor) ActorView {
	return ToActorViewWithStore(context.Background(), nil, nil, a)
}

// ToActorViewWithStore converts a db.Actor row to its API view, resolving custom photos
// to hourly-cached signed GET URLs when store is provided (R-IM4).
func ToActorViewWithStore(ctx context.Context, store storage.Store, clk clock.Clock, a db.Actor) ActorView {
	return ActorView{
		ID:                db.UUIDString(a.ID),
		Kind:              string(a.Kind),
		Role:              string(a.Role),
		DisplayName:       a.DisplayName,
		Email:             a.Email,
		PhotoURL:          images.ResolveActorPhotoURL(ctx, store, clk, a.PhotoImageID, a.PhotoCustom, a.PhotoUrl),
		UnitPref:          string(a.UnitPref),
		Timezone:          a.Timezone,
		AIPlanningConsent: db.BoolPtr(a.AiPlanningConsent),
		LastActiveAt:      db.TimePtr(a.LastActiveAt),
		CreatedAt:         a.CreatedAt.Time.UTC(),
	}
}

func (s *Service) actorView(ctx context.Context, a db.Actor) ActorView {
	return ToActorViewWithStore(ctx, s.store, s.clock, a)
}

// ToCoachProfileView converts a db.CoachProfile row to its API view.
func ToCoachProfileView(cp db.CoachProfile) CoachProfileView {
	var supID *string
	if cp.SupervisorID.Valid {
		s := db.UUIDString(cp.SupervisorID)
		supID = &s
	}
	specs := cp.Specialties
	if specs == nil {
		specs = []string{}
	}
	return CoachProfileView{
		ActorID:               db.UUIDString(cp.ActorID),
		Bio:                   cp.Bio,
		Specialties:           specs,
		AcceptingClients:      cp.AcceptingClients,
		MaxClients:            cp.MaxClients,
		SupervisorID:          supID,
		AIInstructions:        cp.AiInstructions,
		DefaultAIInstructions: ai.DefaultCoachInstructions,
	}
}

// GetMe returns the caller's actor, active client link (if any), and coach profile (if coach).
func (s *Service) GetMe(ctx context.Context, caller db.Actor) (MeView, error) {
	q := db.New(s.pool)
	res := MeView{
		Actor: s.actorView(ctx, caller),
	}

	if caller.Kind == db.ActorKindHuman {
		link, err := q.GetActiveLinkByClient(ctx, caller.ID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return MeView{}, fmt.Errorf("load active link: %w", err)
		}
		if err == nil {
			coach, err := q.GetActorByID(ctx, link.CoachID)
			if err != nil {
				return MeView{}, fmt.Errorf("load link coach: %w", err)
			}
			res.Link = &LinkView{
				ID:        db.UUIDString(link.ID),
				Coach:     s.actorView(ctx, coach),
				Client:    s.actorView(ctx, caller),
				Status:    string(link.Status),
				Source:    string(link.Source),
				StartedAt: link.StartedAt.Time.UTC(),
				EndedAt:   db.TimePtr(link.EndedAt),
			}
		}
	}

	if caller.Role == db.ActorRoleCoach {
		cp, err := q.GetCoachProfile(ctx, caller.ID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return MeView{}, fmt.Errorf("load coach profile: %w", err)
		}
		if err == nil {
			v := ToCoachProfileView(cp)
			res.CoachProfile = &v
		}
	}

	return res, nil
}

// PatchMe updates a human actor's display_name, unit_pref, or timezone.
func (s *Service) PatchMe(ctx context.Context, caller db.Actor, in PatchMeInput) (MeView, error) {
	if caller.Kind != db.ActorKindHuman {
		return MeView{}, fmt.Errorf("%w: only human actors can update /v1/me", domain.ErrForbidden)
	}

	params := db.UpdateActorMeParams{
		ID:        caller.ID,
		UpdatedAt: db.Timestamptz(s.clock.Now()),
	}

	if in.DisplayName != nil {
		name := strings.TrimSpace(*in.DisplayName)
		if name == "" || len(name) > 120 {
			return MeView{}, domain.ValidationError("display_name", "must be between 1 and 120 characters")
		}
		params.DisplayName = pgtype.Text{String: name, Valid: true}
	}

	if in.UnitPref != nil {
		switch db.UnitPref(*in.UnitPref) {
		case db.UnitPrefKg, db.UnitPrefLb:
			params.UnitPref = db.NullUnitPref{UnitPref: db.UnitPref(*in.UnitPref), Valid: true}
		default:
			return MeView{}, domain.ValidationError("unit_pref", "must be 'kg' or 'lb'")
		}
	}

	if in.Timezone != nil {
		tz := strings.TrimSpace(*in.Timezone)
		if tz == "" {
			return MeView{}, domain.ValidationError("timezone", "must be a valid IANA timezone")
		}
		if _, err := time.LoadLocation(tz); err != nil {
			return MeView{}, domain.ValidationError("timezone", "invalid IANA timezone")
		}
		params.Timezone = pgtype.Text{String: tz, Valid: true}
	}

	setConsent := in.SetAIPlanningConsent || in.AIPlanningConsent != nil
	if setConsent {
		params.SetAiPlanningConsent = true
		params.AiPlanningConsent = db.NullableBool(in.AIPlanningConsent)
	}
	consentWithdrawn := setConsent && (in.AIPlanningConsent == nil || !*in.AIPlanningConsent)

	var updated db.Actor
	var emitted []db.InsertEventRow

	err := db.InTx(ctx, s.pool, func(q *db.Queries) error {
		var txErr error
		updated, txErr = q.UpdateActorMe(ctx, params)
		if txErr != nil {
			return fmt.Errorf("update actor: %w", txErr)
		}

		// R-AI10: withdrawing consent (setting ai_planning_consent to false or null) deletes open proposals
		// (including ai_context) on the member's active link in the same transaction and emits proposal.discarded.
		if consentWithdrawn {
			link, linkErr := q.GetActiveLinkByClient(ctx, caller.ID)
			if linkErr != nil && !errors.Is(linkErr, pgx.ErrNoRows) {
				return fmt.Errorf("load active link on consent withdrawal: %w", linkErr)
			}
			if linkErr == nil {
				deletedIDs, delErr := q.DeleteOpenProposalsByLink(ctx, link.ID)
				if delErr != nil {
					return fmt.Errorf("delete open proposals on consent withdrawal: %w", delErr)
				}
				for _, propID := range deletedIDs {
					ev, evErr := events.Append(ctx, q, s.clock, events.NewEvent{
						Type:        events.TypeProposalDiscarded,
						LinkID:      link.ID,
						ActorID:     caller.ID,
						SubjectType: "session",
						SubjectID:   propID,
						Payload:     map[string]any{"reason": "consent_withdrawn"},
					})
					if evErr != nil {
						return evErr
					}
					emitted = append(emitted, ev)
				}
			}
		}
		return nil
	})
	if err != nil {
		return MeView{}, err
	}
	if s.dispatcher != nil && len(emitted) > 0 {
		s.dispatcher.Dispatch(ctx, emitted)
	}
	return s.GetMe(ctx, updated)
}

// SetMyPhoto assigns a ready actor_photo image owned by the human caller (R-IM4).
func (s *Service) SetMyPhoto(ctx context.Context, caller db.Actor, imageIDStr string) (MeView, error) {
	if caller.Kind != db.ActorKindHuman {
		return MeView{}, fmt.Errorf("%w: only human actors can update /v1/me/photo", domain.ErrForbidden)
	}
	imgID, err := db.ParseUUID(imageIDStr)
	if err != nil {
		return MeView{}, domain.ValidationError("image_id", "must be a valid UUID")
	}
	q := db.New(s.pool)
	img, err := q.GetImageByID(ctx, imgID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return MeView{}, domain.ErrNotFound
		}
		return MeView{}, fmt.Errorf("load image: %w", err)
	}
	if img.OwnerID != caller.ID {
		return MeView{}, domain.ErrNotFound
	}
	if img.Purpose != db.ImagePurposeActorPhoto {
		return MeView{}, domain.ValidationError("image_id", "image purpose must be 'actor_photo'")
	}
	if img.Status != db.ImageStatusReady {
		return MeView{}, domain.ValidationError("image_id", "image upload must be completed before assigning")
	}
	updated, err := q.SetActorCustomPhoto(ctx, db.SetActorCustomPhotoParams{
		ID:           caller.ID,
		PhotoImageID: img.ID,
		UpdatedAt:    db.Timestamptz(s.clock.Now()),
	})
	if err != nil {
		return MeView{}, fmt.Errorf("set custom photo: %w", err)
	}
	return s.GetMe(ctx, updated)
}

// DeleteMyPhoto clears a human actor's custom photo and reverts to their Firebase/Google photo (R-IM4, R-A3).
func (s *Service) DeleteMyPhoto(ctx context.Context, caller db.Actor) (MeView, error) {
	if caller.Kind != db.ActorKindHuman {
		return MeView{}, fmt.Errorf("%w: only human actors can clear /v1/me/photo", domain.ErrForbidden)
	}
	updated, err := db.New(s.pool).ClearActorCustomPhoto(ctx, db.ClearActorCustomPhotoParams{
		ID:        caller.ID,
		UpdatedAt: db.Timestamptz(s.clock.Now()),
	})
	if err != nil {
		return MeView{}, fmt.Errorf("clear custom photo: %w", err)
	}
	return s.GetMe(ctx, updated)
}

// AdminSetActorPhoto sets an AI coach's custom photo (admin only, R-IM4).
func (s *Service) AdminSetActorPhoto(ctx context.Context, caller db.Actor, actorIDStr, imageIDStr string) (ActorView, error) {
	if err := requireAdmin(caller); err != nil {
		return ActorView{}, err
	}
	actorID, err := db.ParseUUID(actorIDStr)
	if err != nil {
		return ActorView{}, domain.ValidationError("id", "invalid actor UUID")
	}
	imgID, err := db.ParseUUID(imageIDStr)
	if err != nil {
		return ActorView{}, domain.ValidationError("image_id", "must be a valid UUID")
	}
	q := db.New(s.pool)
	target, err := q.GetActorByID(ctx, actorID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ActorView{}, domain.ErrNotFound
		}
		return ActorView{}, fmt.Errorf("load actor: %w", err)
	}
	if target.Kind != db.ActorKindAgent || target.Role != db.ActorRoleCoach {
		return ActorView{}, domain.ValidationError("id", "target must be an AI coach")
	}
	img, err := q.GetImageByID(ctx, imgID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ActorView{}, domain.ErrNotFound
		}
		return ActorView{}, fmt.Errorf("load image: %w", err)
	}
	if img.OwnerID != caller.ID && img.OwnerID != target.ID {
		return ActorView{}, domain.ErrNotFound
	}
	if img.Purpose != db.ImagePurposeActorPhoto {
		return ActorView{}, domain.ValidationError("image_id", "image purpose must be 'actor_photo'")
	}
	if img.Status != db.ImageStatusReady {
		return ActorView{}, domain.ValidationError("image_id", "image upload must be completed before assigning")
	}
	updated, err := q.SetActorCustomPhoto(ctx, db.SetActorCustomPhotoParams{
		ID:           target.ID,
		PhotoImageID: img.ID,
		UpdatedAt:    db.Timestamptz(s.clock.Now()),
	})
	if err != nil {
		return ActorView{}, fmt.Errorf("set AI coach photo: %w", err)
	}
	return s.actorView(ctx, updated), nil
}

// UpsertDevice registers or updates a push token for a human actor.
func (s *Service) UpsertDevice(ctx context.Context, caller db.Actor, fcmToken, platform string) error {
	if caller.Kind != db.ActorKindHuman {
		return fmt.Errorf("%w: only human actors can register devices", domain.ErrForbidden)
	}
	fcmToken = strings.TrimSpace(fcmToken)
	if fcmToken == "" || len(fcmToken) > 512 {
		return domain.ValidationError("fcm_token", "must be non-empty and at most 512 characters")
	}
	switch platform {
	case "android", "ios", "web":
	default:
		return domain.ValidationError("platform", "must be 'android', 'ios', or 'web'")
	}

	if err := db.New(s.pool).UpsertDevice(ctx, db.UpsertDeviceParams{
		ActorID:   caller.ID,
		FcmToken:  fcmToken,
		Platform:  platform,
		CreatedAt: db.Timestamptz(s.clock.Now()),
	}); err != nil {
		return fmt.Errorf("upsert device: %w", err)
	}
	return nil
}

// DeleteDevice removes a registered push token for a human actor.
func (s *Service) DeleteDevice(ctx context.Context, caller db.Actor, fcmToken string) error {
	if caller.Kind != db.ActorKindHuman {
		return fmt.Errorf("%w: only human actors can remove devices", domain.ErrForbidden)
	}
	fcmToken = strings.TrimSpace(fcmToken)
	if fcmToken == "" {
		return domain.ValidationError("fcm_token", "is required")
	}
	if err := db.New(s.pool).DeleteDevice(ctx, db.DeleteDeviceParams{
		ActorID:  caller.ID,
		FcmToken: fcmToken,
	}); err != nil {
		return fmt.Errorf("delete device: %w", err)
	}
	return nil
}

// CreateAgent creates a new agent actor and issues its initial API key (R-R1, R-R2, R-A4).
func (s *Service) CreateAgent(ctx context.Context, caller db.Actor, in CreateAgentInput) (CreatedAgent, error) {
	if err := requireAdmin(caller); err != nil {
		return CreatedAgent{}, err
	}

	name := strings.TrimSpace(in.DisplayName)
	if name == "" || len(name) > 120 {
		return CreatedAgent{}, domain.ValidationError("display_name", "must be between 1 and 120 characters")
	}

	var role db.ActorRole
	switch in.Role {
	case "coach":
		role = db.ActorRoleCoach
	case "none":
		role = db.ActorRoleNone
	default:
		return CreatedAgent{}, domain.ValidationError("role", "must be 'coach' or 'none'")
	}

	specs := in.Specialties
	if specs == nil {
		specs = []string{}
	}

	fullKey, prefix, keyHash, err := auth.GenerateAPIKey()
	if err != nil {
		return CreatedAgent{}, err
	}

	now := db.Timestamptz(s.clock.Now())
	var createdActor db.Actor
	var createdKey db.ApiKey

	err = db.InTx(ctx, s.pool, func(q *db.Queries) error {
		var txErr error
		createdActor, txErr = q.CreateAgentActor(ctx, db.CreateAgentActorParams{
			Role:        role,
			DisplayName: name,
			CreatedAt:   now,
		})
		if txErr != nil {
			return fmt.Errorf("create agent actor: %w", txErr)
		}

		if role == db.ActorRoleCoach {
			if _, txErr = q.UpsertCoachProfile(ctx, db.UpsertCoachProfileParams{
				ActorID:          createdActor.ID,
				Bio:              strings.TrimSpace(in.Bio),
				Specialties:      specs,
				AcceptingClients: true,
				MaxClients:       30,
				SupervisorID:     pgtype.UUID{},
				CreatedAt:        now,
			}); txErr != nil {
				return fmt.Errorf("create ai coach profile: %w", txErr)
			}
		}

		createdKey, txErr = q.CreateAPIKey(ctx, db.CreateAPIKeyParams{
			ActorID:   createdActor.ID,
			Prefix:    prefix,
			KeyHash:   keyHash,
			Label:     "initial",
			CreatedAt: now,
		})
		if txErr != nil {
			return fmt.Errorf("create initial api key: %w", txErr)
		}
		return nil
	})
	if err != nil {
		return CreatedAgent{}, err
	}

	return CreatedAgent{
		Actor: ToActorView(createdActor),
		APIKey: CreatedAPIKey{
			ID:     db.UUIDString(createdKey.ID),
			Prefix: createdKey.Prefix,
			Key:    fullKey,
		},
	}, nil
}

// IssueAPIKey mints a new API key for an existing agent (R-R2, R-A4).
func (s *Service) IssueAPIKey(ctx context.Context, caller db.Actor, agentIDStr, label string) (CreatedAPIKey, error) {
	if err := requireAdmin(caller); err != nil {
		return CreatedAPIKey{}, err
	}
	agentID, err := db.ParseUUID(agentIDStr)
	if err != nil {
		return CreatedAPIKey{}, domain.ValidationError("id", "invalid actor UUID")
	}

	q := db.New(s.pool)
	target, err := q.GetActorByID(ctx, agentID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return CreatedAPIKey{}, domain.ErrNotFound
		}
		return CreatedAPIKey{}, fmt.Errorf("load agent: %w", err)
	}
	if target.Kind != db.ActorKindAgent {
		return CreatedAPIKey{}, domain.ValidationError("id", "API keys can only be issued to agent actors")
	}

	fullKey, prefix, keyHash, err := auth.GenerateAPIKey()
	if err != nil {
		return CreatedAPIKey{}, err
	}

	created, err := q.CreateAPIKey(ctx, db.CreateAPIKeyParams{
		ActorID:   agentID,
		Prefix:    prefix,
		KeyHash:   keyHash,
		Label:     strings.TrimSpace(label),
		CreatedAt: db.Timestamptz(s.clock.Now()),
	})
	if err != nil {
		return CreatedAPIKey{}, fmt.Errorf("create api key: %w", err)
	}
	return CreatedAPIKey{
		ID:     db.UUIDString(created.ID),
		Prefix: created.Prefix,
		Key:    fullKey,
	}, nil
}

// RevokeAPIKey revokes an agent API key (R-R2, R-A2).
func (s *Service) RevokeAPIKey(ctx context.Context, caller db.Actor, keyIDStr string) error {
	if err := requireAdmin(caller); err != nil {
		return err
	}
	keyID, err := db.ParseUUID(keyIDStr)
	if err != nil {
		return domain.ValidationError("key_id", "invalid key UUID")
	}
	_, err = db.New(s.pool).RevokeAPIKey(ctx, db.RevokeAPIKeyParams{
		ID:        keyID,
		RevokedAt: db.Timestamptz(s.clock.Now()),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrNotFound
		}
		return fmt.Errorf("revoke api key: %w", err)
	}
	return nil
}

// SetActorRole changes an actor's role (R-R1, R-R2, R-R4).
func (s *Service) SetActorRole(ctx context.Context, caller db.Actor, actorIDStr, newRoleStr string) (ActorView, error) {
	if err := requireAdmin(caller); err != nil {
		return ActorView{}, err
	}
	actorID, err := db.ParseUUID(actorIDStr)
	if err != nil {
		return ActorView{}, domain.ValidationError("id", "invalid actor UUID")
	}

	now := db.Timestamptz(s.clock.Now())
	var updated db.Actor

	err = db.InTx(ctx, s.pool, func(q *db.Queries) error {
		target, txErr := q.GetActorByID(ctx, actorID)
		if txErr != nil {
			if errors.Is(txErr, pgx.ErrNoRows) {
				return domain.ErrNotFound
			}
			return fmt.Errorf("load actor: %w", txErr)
		}

		var role db.ActorRole
		if target.Kind == db.ActorKindHuman {
			switch db.ActorRole(newRoleStr) {
			case db.ActorRoleClient, db.ActorRoleCoach, db.ActorRoleAdmin:
				role = db.ActorRole(newRoleStr)
			default:
				return domain.ValidationError("role", "human role must be 'client', 'coach', or 'admin'")
			}
		} else {
			// R-R1, R-R4: agents can only be given the coach role, and not if linked as an assistant.
			if db.ActorRole(newRoleStr) != db.ActorRoleCoach {
				return domain.ValidationError("role", "agent role can only be set to 'coach'")
			}
			links, txErr := q.CountAssistantLinksForActor(ctx, target.ID)
			if txErr != nil {
				return fmt.Errorf("count assistant links: %w", txErr)
			}
			if links > 0 {
				return fmt.Errorf("%w: agent is linked as an assistant and cannot also be an AI coach", domain.ErrConflict)
			}
			role = db.ActorRoleCoach
		}

		updated, txErr = q.UpdateActorRole(ctx, db.UpdateActorRoleParams{
			ID:        actorID,
			Role:      role,
			UpdatedAt: now,
		})
		if txErr != nil {
			return fmt.Errorf("update actor role: %w", txErr)
		}

		if role == db.ActorRoleCoach {
			if _, txErr = q.UpsertCoachProfile(ctx, db.UpsertCoachProfileParams{
				ActorID:          actorID,
				Bio:              "",
				Specialties:      []string{},
				AcceptingClients: true,
				MaxClients:       30,
				SupervisorID:     pgtype.UUID{},
				CreatedAt:        now,
			}); txErr != nil {
				return fmt.Errorf("ensure coach profile: %w", txErr)
			}
		}
		return nil
	})
	if err != nil {
		return ActorView{}, err
	}
	return s.actorView(ctx, updated), nil
}

// SetCoachSupervisor assigns a human coach or admin as supervisor of an AI coach (R-R2, R-R3).
func (s *Service) SetCoachSupervisor(ctx context.Context, caller db.Actor, coachIDStr, supervisorIDStr string) (CoachProfileView, error) {
	if err := requireAdmin(caller); err != nil {
		return CoachProfileView{}, err
	}
	coachID, err := db.ParseUUID(coachIDStr)
	if err != nil {
		return CoachProfileView{}, domain.ValidationError("id", "invalid coach UUID")
	}
	supID, err := db.ParseUUID(supervisorIDStr)
	if err != nil {
		return CoachProfileView{}, domain.ValidationError("supervisor_id", "invalid supervisor UUID")
	}

	var updated db.CoachProfile
	err = db.InTx(ctx, s.pool, func(q *db.Queries) error {
		coach, txErr := q.GetActorByID(ctx, coachID)
		if txErr != nil {
			if errors.Is(txErr, pgx.ErrNoRows) {
				return domain.ErrNotFound
			}
			return fmt.Errorf("load coach: %w", txErr)
		}
		if coach.Kind != db.ActorKindAgent || coach.Role != db.ActorRoleCoach {
			return domain.ValidationError("id", "target must be an AI coach")
		}

		sup, txErr := q.GetActorByID(ctx, supID)
		if txErr != nil {
			if errors.Is(txErr, pgx.ErrNoRows) {
				return domain.ValidationError("supervisor_id", "supervisor actor not found")
			}
			return fmt.Errorf("load supervisor: %w", txErr)
		}
		if sup.Kind != db.ActorKindHuman || (sup.Role != db.ActorRoleCoach && sup.Role != db.ActorRoleAdmin) {
			return domain.ValidationError("supervisor_id", "supervisor must be a human coach or admin")
		}

		nowTS := db.Timestamptz(s.clock.Now())
		updated, txErr = q.SetCoachSupervisor(ctx, db.SetCoachSupervisorParams{
			ActorID:      coachID,
			SupervisorID: supID,
			UpdatedAt:    nowTS,
		})
		if txErr != nil {
			if errors.Is(txErr, pgx.ErrNoRows) {
				return domain.ErrNotFound
			}
			return fmt.Errorf("set supervisor: %w", txErr)
		}
		// R-E5: changing an AI coach's supervisor moves open escalations to the new supervisor.
		if txErr = q.ReassignOpenEscalationsForAICoach(ctx, db.ReassignOpenEscalationsForAICoachParams{
			CoachID:    coachID,
			AssigneeID: supID,
			UpdatedAt:  nowTS,
		}); txErr != nil {
			return fmt.Errorf("reassign open escalations for AI coach: %w", txErr)
		}
		return nil
	})
	if err != nil {
		return CoachProfileView{}, err
	}
	return ToCoachProfileView(updated), nil
}

// LinkAssistant links an assistant agent to a human coach (R-R2, R-R4).
func (s *Service) LinkAssistant(ctx context.Context, caller db.Actor, assistantIDStr, coachIDStr string) error {
	if err := requireAdmin(caller); err != nil {
		return err
	}
	assistantID, err := db.ParseUUID(assistantIDStr)
	if err != nil {
		return domain.ValidationError("assistant_id", "invalid assistant UUID")
	}
	coachID, err := db.ParseUUID(coachIDStr)
	if err != nil {
		return domain.ValidationError("coach_id", "invalid coach UUID")
	}

	return db.InTx(ctx, s.pool, func(q *db.Queries) error {
		asst, txErr := q.GetActorByID(ctx, assistantID)
		if txErr != nil {
			if errors.Is(txErr, pgx.ErrNoRows) {
				return domain.ErrNotFound
			}
			return fmt.Errorf("load assistant: %w", txErr)
		}
		if asst.Kind != db.ActorKindAgent {
			return domain.ValidationError("assistant_id", "assistant must be an agent actor")
		}
		// Rule R-R4: an agent can be an AI coach or an assistant, not both.
		if asst.Role == db.ActorRoleCoach {
			return fmt.Errorf("%w: AI coach cannot also be linked as an assistant", domain.ErrConflict)
		}

		coach, txErr := q.GetActorByID(ctx, coachID)
		if txErr != nil {
			if errors.Is(txErr, pgx.ErrNoRows) {
				return domain.ErrNotFound
			}
			return fmt.Errorf("load coach: %w", txErr)
		}
		if coach.Kind != db.ActorKindHuman || coach.Role != db.ActorRoleCoach {
			return domain.ValidationError("coach_id", "coach must be a human coach")
		}

		if txErr = q.LinkAssistant(ctx, db.LinkAssistantParams{
			AssistantID: assistantID,
			CoachID:     coachID,
			CreatedAt:   db.Timestamptz(s.clock.Now()),
		}); txErr != nil {
			return fmt.Errorf("link assistant: %w", txErr)
		}
		return nil
	})
}

// UnlinkAssistant removes an assistant-to-coach link (R-R2).
func (s *Service) UnlinkAssistant(ctx context.Context, caller db.Actor, assistantIDStr, coachIDStr string) error {
	if err := requireAdmin(caller); err != nil {
		return err
	}
	assistantID, err := db.ParseUUID(assistantIDStr)
	if err != nil {
		return domain.ValidationError("assistant_id", "invalid assistant UUID")
	}
	coachID, err := db.ParseUUID(coachIDStr)
	if err != nil {
		return domain.ValidationError("coach_id", "invalid coach UUID")
	}
	n, err := db.New(s.pool).UnlinkAssistant(ctx, db.UnlinkAssistantParams{
		AssistantID: assistantID,
		CoachID:     coachID,
	})
	if err != nil {
		return fmt.Errorf("unlink assistant: %w", err)
	}
	if n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// ListActors lists actors for admins with optional role/kind filters and cursor pagination.
func (s *Service) ListActors(ctx context.Context, caller db.Actor, roleFilter, kindFilter, cursor string, limit int) (ActorListPage, error) {
	if err := requireAdmin(caller); err != nil {
		return ActorListPage{}, err
	}

	pageSize, err := domain.NormalizeLimit(limit, 50, 200)
	if err != nil {
		return ActorListPage{}, err
	}

	params := db.ListActorsParams{
		Limit: int32(pageSize + 1),
	}

	if roleFilter != "" {
		switch db.ActorRole(roleFilter) {
		case db.ActorRoleClient, db.ActorRoleCoach, db.ActorRoleAdmin, db.ActorRoleNone:
			params.Role = db.NullActorRole{ActorRole: db.ActorRole(roleFilter), Valid: true}
		default:
			return ActorListPage{}, domain.ValidationError("role", "invalid actor role filter")
		}
	}

	if kindFilter != "" {
		switch db.ActorKind(kindFilter) {
		case db.ActorKindHuman, db.ActorKindAgent:
			params.Kind = db.NullActorKind{ActorKind: db.ActorKind(kindFilter), Valid: true}
		default:
			return ActorListPage{}, domain.ValidationError("kind", "invalid actor kind filter")
		}
	}

	if cursor != "" {
		var c domain.TimeIDCursor
		if err := domain.DecodeCursor(cursor, &c); err != nil {
			return ActorListPage{}, err
		}
		id, err := db.ParseUUID(c.ID)
		if err != nil {
			return ActorListPage{}, domain.ValidationError("cursor", "invalid cursor id")
		}
		params.CursorCreatedAt = db.Timestamptz(c.Time)
		params.CursorID = id
	}

	q := db.New(s.pool)
	rows, err := q.ListActors(ctx, params)
	if err != nil {
		return ActorListPage{}, fmt.Errorf("list actors: %w", err)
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
			return ActorListPage{}, err
		}
		nextCursor = &enc
	}

	actorIDs := make([]pgtype.UUID, 0, len(rows))
	for _, r := range rows {
		actorIDs = append(actorIDs, r.ID)
	}

	keysByActor := make(map[string][]APIKeySummary, len(rows))
	supByCoach := make(map[string]*string, len(rows))
	coachesByAssistant := make(map[string][]string, len(rows))

	if len(actorIDs) > 0 {
		keys, err := q.ListAPIKeysByActorIDs(ctx, actorIDs)
		if err != nil {
			return ActorListPage{}, fmt.Errorf("list api keys for actors: %w", err)
		}
		for _, k := range keys {
			aid := db.UUIDString(k.ActorID)
			keysByActor[aid] = append(keysByActor[aid], APIKeySummary{
				ID:         db.UUIDString(k.ID),
				Prefix:     k.Prefix,
				Label:      k.Label,
				CreatedAt:  k.CreatedAt.Time.UTC(),
				LastUsedAt: db.TimePtr(k.LastUsedAt),
				RevokedAt:  db.TimePtr(k.RevokedAt),
			})
		}

		profiles, err := q.ListCoachProfilesByActorIDs(ctx, actorIDs)
		if err != nil {
			return ActorListPage{}, fmt.Errorf("list coach profiles for actors: %w", err)
		}
		for _, cp := range profiles {
			if cp.SupervisorID.Valid {
				sup := db.UUIDString(cp.SupervisorID)
				supByCoach[db.UUIDString(cp.ActorID)] = &sup
			}
		}

		links, err := q.ListAssistantLinksByAssistantIDs(ctx, actorIDs)
		if err != nil {
			return ActorListPage{}, fmt.Errorf("list assistant links for actors: %w", err)
		}
		for _, l := range links {
			aid := db.UUIDString(l.AssistantID)
			coachesByAssistant[aid] = append(coachesByAssistant[aid], db.UUIDString(l.CoachID))
		}
	}

	items := make([]AdminActorView, 0, len(rows))
	for _, r := range rows {
		id := db.UUIDString(r.ID)
		apiKeys := keysByActor[id]
		if apiKeys == nil {
			apiKeys = []APIKeySummary{}
		}
		assistantCoaches := coachesByAssistant[id]
		if assistantCoaches == nil {
			assistantCoaches = []string{}
		}
		items = append(items, AdminActorView{
			ActorView:         s.actorView(ctx, r),
			APIKeys:           apiKeys,
			SupervisorID:      supByCoach[id],
			AssistantCoachIDs: assistantCoaches,
		})
	}
	return ActorListPage{Items: items, NextCursor: nextCursor}, nil
}

// AdvanceClock advances the database-backed controllable clock (admin only; 404 when disabled).
func (s *Service) AdvanceClock(ctx context.Context, caller db.Actor, seconds int64) (time.Time, error) {
	if err := requireAdmin(caller); err != nil {
		return time.Time{}, err
	}
	if s.controllable == nil {
		return time.Time{}, fmt.Errorf("%w: controllable clock is disabled", domain.ErrNotFound)
	}
	if seconds <= 0 {
		return time.Time{}, domain.ValidationError("seconds", "must be greater than 0")
	}
	return s.controllable.AdvanceSeconds(ctx, seconds)
}

func requireAdmin(actor db.Actor) error {
	if actor.Role != db.ActorRoleAdmin {
		return fmt.Errorf("%w: admin role required", domain.ErrForbidden)
	}
	return nil
}
