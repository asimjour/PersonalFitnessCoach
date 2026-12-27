package profile

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/access"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/clock"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/db"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/drafts"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/events"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/provenance"
)

// Service implements versioned, append-only client profiles (R-CP1 to R-CP7).
type Service struct {
	pool       *pgxpool.Pool
	clock      clock.Clock
	dispatcher *events.Dispatcher
}

// NewService constructs a client profile domain service.
func NewService(pool *pgxpool.Pool, clk clock.Clock, dispatcher *events.Dispatcher) *Service {
	return &Service{
		pool:       pool,
		clock:      clk,
		dispatcher: dispatcher,
	}
}

// OptionalInt32 distinguishes an omitted JSON field from an explicit null or integer value.
type OptionalInt32 struct {
	Set   bool
	Value *int32
}

// UnmarshalJSON tracks whether the key was present in the JSON payload.
func (o *OptionalInt32) UnmarshalJSON(data []byte) error {
	o.Set = true
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		o.Value = nil
		return nil
	}
	var v int32
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	o.Value = &v
	return nil
}

// MarshalJSON encodes the optional value when present.
func (o OptionalInt32) MarshalJSON() ([]byte, error) {
	if !o.Set || o.Value == nil {
		return []byte("null"), nil
	}
	return json.Marshal(*o.Value)
}

// ProfileVersionView is the API representation of one client profile version.
type ProfileVersionView struct {
	Version         int32                 `json:"version"`
	About           string                `json:"about"`
	ExperienceLevel string                `json:"experience_level"`
	TrainingFocus   []string              `json:"training_focus"`
	InjuryAreas     []string              `json:"injury_areas"`
	DaysPerWeek     *int32                `json:"days_per_week"`
	SessionMinutes  *int32                `json:"session_minutes"`
	CurrentRoutine  string                `json:"current_routine"`
	Goals           string                `json:"goals"`
	Injuries        string                `json:"injuries"`
	Equipment       string                `json:"equipment"`
	Schedule        string                `json:"schedule"`
	Preferences     string                `json:"preferences"`
	Summary         string                `json:"summary"`
	MissingFields   []string              `json:"missing_fields"`
	Provenance      provenance.Provenance `json:"provenance"`
	CreatedAt       time.Time             `json:"created_at"`
}

// ProfileVersionPage is a cursor-paginated list of profile versions.
type ProfileVersionPage struct {
	Items      []ProfileVersionView `json:"items"`
	NextCursor *string              `json:"next_cursor"`
}

// PatchInput holds a partial profile update carrying base_version (R-CP2, R-CP4, R-CP6).
type PatchInput struct {
	BaseVersion     int32
	About           *string
	ExperienceLevel *string
	TrainingFocus   *[]string
	InjuryAreas     *[]string
	DaysPerWeek     OptionalInt32
	SessionMinutes  OptionalInt32
	CurrentRoutine  *string
	Goals           *string
	Injuries        *string
	Equipment       *string
	Schedule        *string
	Preferences     *string
	Summary         *string
	DraftRationale  string
}

type profileUpdateDraftPayload struct {
	BaseVersion     *int32         `json:"base_version"`
	About           *string        `json:"about,omitempty"`
	ExperienceLevel *string        `json:"experience_level,omitempty"`
	TrainingFocus   *[]string      `json:"training_focus,omitempty"`
	InjuryAreas     *[]string      `json:"injury_areas,omitempty"`
	DaysPerWeek     *OptionalInt32 `json:"days_per_week,omitempty"`
	SessionMinutes  *OptionalInt32 `json:"session_minutes,omitempty"`
	CurrentRoutine  *string        `json:"current_routine,omitempty"`
	Goals           *string        `json:"goals,omitempty"`
	Injuries        *string        `json:"injuries,omitempty"`
	Equipment       *string        `json:"equipment,omitempty"`
	Schedule        *string        `json:"schedule,omitempty"`
	Preferences     *string        `json:"preferences,omitempty"`
	Summary         *string        `json:"summary,omitempty"`
}

type versionCursor struct {
	Version int32 `json:"v"`
}

// GetLatest returns the client's latest profile version, or version 0 with empty fields if none exists.
func (s *Service) GetLatest(ctx context.Context, caller db.Actor, linkIDStr string) (ProfileVersionView, error) {
	linkID, err := db.ParseUUID(linkIDStr)
	if err != nil {
		return ProfileVersionView{}, domain.ErrNotFound
	}
	q := db.New(s.pool)
	res, err := access.Check(ctx, q, caller, linkID, access.ActionReadLink)
	if err != nil {
		return ProfileVersionView{}, err
	}

	row, err := q.GetLatestClientProfileVersion(ctx, res.Link.ClientID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ProfileVersionView{
				Version:       0,
				TrainingFocus: []string{},
				InjuryAreas:   []string{},
				MissingFields: AllIntakeFields(),
				Provenance:    provenance.System(),
				CreatedAt:     res.Link.StartedAt.Time.UTC(),
			}, nil
		}
		return ProfileVersionView{}, fmt.Errorf("load latest profile version: %w", err)
	}
	return hydrateVersion(ctx, q, nil, row)
}

func validatePatchInput(in PatchInput) error {
	if in.BaseVersion < 0 {
		return domain.ValidationError("base_version", "must be >= 0")
	}
	if in.ExperienceLevel != nil {
		if _, err := validateExperienceLevel(*in.ExperienceLevel); err != nil {
			return err
		}
	}
	if in.TrainingFocus != nil {
		if _, err := validateOptionSlice("training_focus", *in.TrainingFocus, validTrainingFocuses); err != nil {
			return err
		}
	}
	if in.InjuryAreas != nil {
		if _, err := validateOptionSlice("injury_areas", *in.InjuryAreas, validInjuryAreas); err != nil {
			return err
		}
	}
	if in.DaysPerWeek.Set {
		if _, err := validateDaysPerWeek(in.DaysPerWeek.Value); err != nil {
			return err
		}
	}
	if in.SessionMinutes.Set {
		if _, err := validateSessionMinutes(in.SessionMinutes.Value); err != nil {
			return err
		}
	}
	return nil
}

// PatchProfile creates a new immutable profile version (R-CP1 to R-CP7).
// When called by an assistant, stores a pending profile_update draft instead and returns it (R-D1, R-D2).
func (s *Service) PatchProfile(ctx context.Context, caller db.Actor, linkIDStr string, in PatchInput) (ProfileVersionView, *drafts.DraftView, error) {
	linkID, err := db.ParseUUID(linkIDStr)
	if err != nil {
		return ProfileVersionView{}, nil, domain.ErrNotFound
	}
	if err := validatePatchInput(in); err != nil {
		return ProfileVersionView{}, nil, err
	}

	var out ProfileVersionView
	var draftView *drafts.DraftView
	var emitted []db.InsertEventRow

	err = db.InTx(ctx, s.pool, func(q *db.Queries) error {
		res, txErr := access.Check(ctx, q, caller, linkID, access.ActionUpdateClientProfile)
		if txErr != nil {
			return txErr
		}
		if res.Decision == access.Draft {
			// Verify base_version is not already stale when creating the draft.
			latestVer := int32(0)
			if latest, loadErr := q.GetLatestClientProfileVersion(ctx, res.Link.ClientID); loadErr == nil {
				latestVer = latest.Version
			} else if !errors.Is(loadErr, pgx.ErrNoRows) {
				return fmt.Errorf("load latest profile version: %w", loadErr)
			}
			if in.BaseVersion != latestVer {
				return fmt.Errorf("%w: stale base_version %d (latest is %d)", domain.ErrConflict, in.BaseVersion, latestVer)
			}
			bv := in.BaseVersion
			payload := profileUpdateDraftPayload{
				BaseVersion:     &bv,
				About:           in.About,
				ExperienceLevel: in.ExperienceLevel,
				TrainingFocus:   in.TrainingFocus,
				InjuryAreas:     in.InjuryAreas,
				CurrentRoutine:  in.CurrentRoutine,
				Goals:           in.Goals,
				Injuries:        in.Injuries,
				Equipment:       in.Equipment,
				Schedule:        in.Schedule,
				Preferences:     in.Preferences,
				Summary:         in.Summary,
			}
			if in.DaysPerWeek.Set {
				dpw := in.DaysPerWeek
				payload.DaysPerWeek = &dpw
			}
			if in.SessionMinutes.Set {
				sm := in.SessionMinutes
				payload.SessionMinutes = &sm
			}
			dv, evs, txErr := drafts.CreateTx(ctx, q, s.clock, drafts.CreateTxParams{
				LinkID:    linkID,
				CreatedBy: caller.ID,
				Kind:      db.DraftKindProfileUpdate,
				TargetID:  res.Link.ClientID,
				Payload:   payload,
				Rationale: in.DraftRationale,
			})
			if txErr != nil {
				return txErr
			}
			draftView = &dv
			emitted = append(emitted, evs...)
			return nil
		}
		// R-CP3: clients cannot write summary (403 if present).
		if res.Relation == access.RelationClient && in.Summary != nil {
			return fmt.Errorf("%w: clients cannot update profile summary", domain.ErrForbidden)
		}

		view, evs, _, txErr := s.patchProfileTx(ctx, q, res.Link, caller.ID, in, provenance.Direct(caller))
		if txErr != nil {
			return txErr
		}
		out = view
		emitted = append(emitted, evs...)
		return nil
	})
	if err != nil {
		return ProfileVersionView{}, nil, err
	}
	s.dispatcher.Dispatch(ctx, emitted)
	return out, draftView, nil
}

// PublishProfileUpdateDraftTx executes a profile_update draft inside the draft approval transaction (R-D3, R-D4).
func (s *Service) PublishProfileUpdateDraftTx(ctx context.Context, q *db.Queries, link db.CoachClient, _ db.Draft, payload json.RawMessage, prov provenance.Fields) (drafts.PublishResult, error) {
	var p profileUpdateDraftPayload
	dec := json.NewDecoder(bytes.NewReader(payload))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return drafts.PublishResult{}, domain.ValidationErrorf("payload", "invalid payload: %v", err)
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return drafts.PublishResult{}, domain.ValidationError("payload", "unexpected trailing JSON data")
	}
	if p.BaseVersion == nil || *p.BaseVersion < 0 {
		return drafts.PublishResult{}, domain.ValidationError("base_version", "is required and must be >= 0")
	}
	in := PatchInput{
		BaseVersion:     *p.BaseVersion,
		About:           p.About,
		ExperienceLevel: p.ExperienceLevel,
		TrainingFocus:   p.TrainingFocus,
		InjuryAreas:     p.InjuryAreas,
		CurrentRoutine:  p.CurrentRoutine,
		Goals:           p.Goals,
		Injuries:        p.Injuries,
		Equipment:       p.Equipment,
		Schedule:        p.Schedule,
		Preferences:     p.Preferences,
		Summary:         p.Summary,
	}
	if p.DaysPerWeek != nil {
		in.DaysPerWeek = *p.DaysPerWeek
	}
	if p.SessionMinutes != nil {
		in.SessionMinutes = *p.SessionMinutes
	}
	if err := validatePatchInput(in); err != nil {
		return drafts.PublishResult{}, err
	}
	view, evs, versionID, err := s.patchProfileTx(ctx, q, link, prov.ApprovedBy, in, prov)
	if err != nil {
		return drafts.PublishResult{}, err
	}
	return drafts.PublishResult{
		PublishedID: versionID,
		Published:   view,
		Events:      evs,
	}, nil
}

func (s *Service) patchProfileTx(
	ctx context.Context,
	q *db.Queries,
	link db.CoachClient,
	eventActorID pgtype.UUID,
	in PatchInput,
	prov provenance.Fields,
) (ProfileVersionView, []db.InsertEventRow, pgtype.UUID, error) {
	nowTS := db.Timestamptz(s.clock.Now())

	// Serialize concurrent profile writes per client.
	if _, err := q.LockActor(ctx, link.ClientID); err != nil {
		return ProfileVersionView{}, nil, pgtype.UUID{}, fmt.Errorf("lock client actor: %w", err)
	}

	var prev db.ClientProfileVersion
	latestVer := int32(0)
	latest, loadErr := q.GetLatestClientProfileVersion(ctx, link.ClientID)
	if loadErr == nil {
		prev = latest
		latestVer = latest.Version
	} else if !errors.Is(loadErr, pgx.ErrNoRows) {
		return ProfileVersionView{}, nil, pgtype.UUID{}, fmt.Errorf("load latest profile version: %w", loadErr)
	}

	// R-CP4 / R-D4: optimistic concurrency check against base_version.
	if in.BaseVersion != latestVer {
		return ProfileVersionView{}, nil, pgtype.UUID{}, fmt.Errorf("%w: stale base_version %d (latest is %d)", domain.ErrConflict, in.BaseVersion, latestVer)
	}

	// R-CP2 / R-CP6: partial merge keeping previous version's omitted fields.
	about := pickStr(in.About, prev.About)
	experienceLevel := prev.ExperienceLevel
	if in.ExperienceLevel != nil {
		v, err := validateExperienceLevel(*in.ExperienceLevel)
		if err != nil {
			return ProfileVersionView{}, nil, pgtype.UUID{}, err
		}
		experienceLevel = v
	}

	trainingFocus := prev.TrainingFocus
	if trainingFocus == nil {
		trainingFocus = []string{}
	}
	if in.TrainingFocus != nil {
		v, err := validateOptionSlice("training_focus", *in.TrainingFocus, validTrainingFocuses)
		if err != nil {
			return ProfileVersionView{}, nil, pgtype.UUID{}, err
		}
		trainingFocus = v
	}

	injuryAreas := prev.InjuryAreas
	if injuryAreas == nil {
		injuryAreas = []string{}
	}
	if in.InjuryAreas != nil {
		v, err := validateOptionSlice("injury_areas", *in.InjuryAreas, validInjuryAreas)
		if err != nil {
			return ProfileVersionView{}, nil, pgtype.UUID{}, err
		}
		injuryAreas = v
	}

	daysPerWeek := prev.DaysPerWeek
	if in.DaysPerWeek.Set {
		v, err := validateDaysPerWeek(in.DaysPerWeek.Value)
		if err != nil {
			return ProfileVersionView{}, nil, pgtype.UUID{}, err
		}
		daysPerWeek = v
	}

	sessionMinutes := prev.SessionMinutes
	if in.SessionMinutes.Set {
		v, err := validateSessionMinutes(in.SessionMinutes.Value)
		if err != nil {
			return ProfileVersionView{}, nil, pgtype.UUID{}, err
		}
		sessionMinutes = v
	}

	currentRoutine := pickStr(in.CurrentRoutine, prev.CurrentRoutine)
	goals := pickStr(in.Goals, prev.Goals)
	injuries := pickStr(in.Injuries, prev.Injuries)
	equipment := pickStr(in.Equipment, prev.Equipment)
	schedule := pickStr(in.Schedule, prev.Schedule)
	preferences := pickStr(in.Preferences, prev.Preferences)
	summary := pickStr(in.Summary, prev.Summary)

	created, err := q.CreateClientProfileVersion(ctx, db.CreateClientProfileVersionParams{
		ClientID:             link.ClientID,
		Version:              latestVer + 1,
		About:                about,
		ExperienceLevel:      experienceLevel,
		TrainingFocus:        trainingFocus,
		InjuryAreas:          injuryAreas,
		DaysPerWeek:          daysPerWeek,
		SessionMinutes:       sessionMinutes,
		CurrentRoutine:       currentRoutine,
		Goals:                goals,
		Injuries:             injuries,
		Equipment:            equipment,
		Schedule:             schedule,
		Preferences:          preferences,
		Summary:              summary,
		AuthorID:             prov.AuthorID,
		AuthorKind:           prov.AuthorKind,
		DraftID:              prov.DraftID,
		ApprovedBy:           prov.ApprovedBy,
		EditedBeforeApproval: prov.EditedBeforeApproval,
		CreatedAt:            nowTS,
	})
	if err != nil {
		return ProfileVersionView{}, nil, pgtype.UUID{}, fmt.Errorf("create client profile version: %w", err)
	}

	// R-CP5: emit profile.updated with the new version number.
	ev, err := events.Append(ctx, q, s.clock, events.NewEvent{
		Type:        events.TypeProfileUpdated,
		LinkID:      link.ID,
		ActorID:     eventActorID,
		SubjectType: "profile_version",
		SubjectID:   created.ID,
		Payload:     map[string]any{"version": created.Version},
	})
	if err != nil {
		return ProfileVersionView{}, nil, pgtype.UUID{}, err
	}

	view, err := hydrateVersion(ctx, q, nil, created)
	if err != nil {
		return ProfileVersionView{}, nil, pgtype.UUID{}, err
	}
	return view, []db.InsertEventRow{ev}, created.ID, nil
}

// ListVersions returns the version history of a client's profile (coach side only).
func (s *Service) ListVersions(ctx context.Context, caller db.Actor, linkIDStr, cursor string, limit int) (ProfileVersionPage, error) {
	linkID, err := db.ParseUUID(linkIDStr)
	if err != nil {
		return ProfileVersionPage{}, domain.ErrNotFound
	}
	pageSize, err := domain.NormalizeLimit(limit, 50, 200)
	if err != nil {
		return ProfileVersionPage{}, err
	}

	q := db.New(s.pool)
	res, err := access.Check(ctx, q, caller, linkID, access.ActionReadLink)
	if err != nil {
		return ProfileVersionPage{}, err
	}
	if res.Relation == access.RelationClient {
		return ProfileVersionPage{}, fmt.Errorf("%w: only coach side can list profile version history", domain.ErrForbidden)
	}

	params := db.ListClientProfileVersionsParams{
		ClientID: res.Link.ClientID,
		Limit:    int32(pageSize + 1),
	}
	if cursor != "" {
		var c versionCursor
		if err := domain.DecodeCursor(cursor, &c); err != nil {
			return ProfileVersionPage{}, err
		}
		params.CursorVersion = pgtype.Int4{Int32: c.Version, Valid: true}
	}

	rows, err := q.ListClientProfileVersions(ctx, params)
	if err != nil {
		return ProfileVersionPage{}, fmt.Errorf("list profile versions: %w", err)
	}

	var nextCursor *string
	if len(rows) > pageSize {
		rows = rows[:pageSize]
		last := rows[len(rows)-1]
		enc, err := domain.EncodeCursor(versionCursor{Version: last.Version})
		if err != nil {
			return ProfileVersionPage{}, err
		}
		nextCursor = &enc
	}

	cache := make(map[string]db.Actor)
	items := make([]ProfileVersionView, 0, len(rows))
	for _, r := range rows {
		v, err := hydrateVersion(ctx, q, cache, r)
		if err != nil {
			return ProfileVersionPage{}, err
		}
		items = append(items, v)
	}
	return ProfileVersionPage{Items: items, NextCursor: nextCursor}, nil
}

func hydrateVersion(ctx context.Context, q *db.Queries, cache map[string]db.Actor, r db.ClientProfileVersion) (ProfileVersionView, error) {
	prov, err := provenance.Hydrate(ctx, q, cache, provenance.Fields{
		AuthorID:             r.AuthorID,
		AuthorKind:           r.AuthorKind,
		DraftID:              r.DraftID,
		ApprovedBy:           r.ApprovedBy,
		EditedBeforeApproval: r.EditedBeforeApproval,
	})
	if err != nil {
		return ProfileVersionView{}, err
	}
	focus := r.TrainingFocus
	if focus == nil {
		focus = []string{}
	}
	areas := r.InjuryAreas
	if areas == nil {
		areas = []string{}
	}
	var daysPtr *int32
	if r.DaysPerWeek.Valid {
		v := r.DaysPerWeek.Int32
		daysPtr = &v
	}
	var minsPtr *int32
	if r.SessionMinutes.Valid {
		v := r.SessionMinutes.Int32
		minsPtr = &v
	}
	return ProfileVersionView{
		Version:         r.Version,
		About:           r.About,
		ExperienceLevel: r.ExperienceLevel,
		TrainingFocus:   focus,
		InjuryAreas:     areas,
		DaysPerWeek:     daysPtr,
		SessionMinutes:  minsPtr,
		CurrentRoutine:  r.CurrentRoutine,
		Goals:           r.Goals,
		Injuries:        r.Injuries,
		Equipment:       r.Equipment,
		Schedule:        r.Schedule,
		Preferences:     r.Preferences,
		Summary:         r.Summary,
		MissingFields:   ComputeMissingFields(r),
		Provenance:      prov,
		CreatedAt:       r.CreatedAt.Time.UTC(),
	}, nil
}

func pickStr(override *string, fallback string) string {
	if override == nil {
		return fallback
	}
	return strings.TrimSpace(*override)
}
