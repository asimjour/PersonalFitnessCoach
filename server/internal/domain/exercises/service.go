package exercises

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/clock"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/db"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain"
)

// Service manages the shared and coach-owned exercise library.
type Service struct {
	pool  *pgxpool.Pool
	clock clock.Clock
}

// NewService creates an exercises domain service.
func NewService(pool *pgxpool.Pool, clk clock.Clock) *Service {
	return &Service{pool: pool, clock: clk}
}

// ExerciseView is the API representation of an exercise.
type ExerciseView struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Description  string    `json:"description"`
	MuscleGroup  string    `json:"muscle_group"`
	Equipment    string    `json:"equipment"`
	OwnerCoachID *string   `json:"owner_coach_id"`
	CreatedAt    time.Time `json:"created_at"`
}

// ExercisePage is a cursor-paginated list of exercises.
type ExercisePage struct {
	Items      []ExerciseView `json:"items"`
	NextCursor *string        `json:"next_cursor"`
}

// CreateInput holds parameters for POST /v1/exercises.
type CreateInput struct {
	Name        string
	Description string
	MuscleGroup string
	Equipment   string
}

// List returns shared exercises plus the calling coach's custom exercises.
func (s *Service) List(ctx context.Context, caller db.Actor, query, cursor string, limit int) (ExercisePage, error) {
	pageSize, err := domain.NormalizeLimit(limit, 50, 200)
	if err != nil {
		return ExercisePage{}, err
	}

	params := db.ListExercisesParams{
		Limit: int32(pageSize + 1),
	}
	if caller.Role == db.ActorRoleCoach {
		params.OwnerCoachID = caller.ID
	}
	if trimmed := strings.TrimSpace(query); trimmed != "" {
		params.Q = pgtype.Text{String: trimmed, Valid: true}
	}
	if cursor != "" {
		var c domain.NameIDCursor
		if err := domain.DecodeCursor(cursor, &c); err != nil {
			return ExercisePage{}, err
		}
		id, err := db.ParseUUID(c.ID)
		if err != nil {
			return ExercisePage{}, domain.ValidationError("cursor", "invalid cursor id")
		}
		params.CursorName = pgtype.Text{String: c.Name, Valid: true}
		params.CursorID = id
	}

	rows, err := db.New(s.pool).ListExercises(ctx, params)
	if err != nil {
		return ExercisePage{}, fmt.Errorf("list exercises: %w", err)
	}

	var nextCursor *string
	if len(rows) > pageSize {
		rows = rows[:pageSize]
		last := rows[len(rows)-1]
		enc, err := domain.EncodeCursor(domain.NameIDCursor{
			Name: last.Name,
			ID:   db.UUIDString(last.ID),
		})
		if err != nil {
			return ExercisePage{}, err
		}
		nextCursor = &enc
	}

	items := make([]ExerciseView, 0, len(rows))
	for _, r := range rows {
		items = append(items, toExerciseView(r))
	}
	return ExercisePage{Items: items, NextCursor: nextCursor}, nil
}

// Create adds a custom exercise owned by the calling coach.
func (s *Service) Create(ctx context.Context, caller db.Actor, in CreateInput) (ExerciseView, error) {
	if caller.Role != db.ActorRoleCoach {
		return ExerciseView{}, fmt.Errorf("%w: coach role required", domain.ErrForbidden)
	}

	name := strings.TrimSpace(in.Name)
	if name == "" || len(name) > 120 {
		return ExerciseView{}, domain.ValidationError("name", "must be between 1 and 120 characters")
	}

	row, err := db.New(s.pool).CreateExercise(ctx, db.CreateExerciseParams{
		Name:         name,
		Description:  strings.TrimSpace(in.Description),
		MuscleGroup:  strings.TrimSpace(in.MuscleGroup),
		Equipment:    strings.TrimSpace(in.Equipment),
		OwnerCoachID: caller.ID,
		CreatedAt:    db.Timestamptz(s.clock.Now()),
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return ExerciseView{}, fmt.Errorf("%w: exercise with name %q already exists", domain.ErrConflict, name)
		}
		return ExerciseView{}, fmt.Errorf("create exercise: %w", err)
	}
	return toExerciseView(row), nil
}

func toExerciseView(e db.Exercise) ExerciseView {
	var owner *string
	if e.OwnerCoachID.Valid {
		s := db.UUIDString(e.OwnerCoachID)
		owner = &s
	}
	return ExerciseView{
		ID:           db.UUIDString(e.ID),
		Name:         e.Name,
		Description:  e.Description,
		MuscleGroup:  e.MuscleGroup,
		Equipment:    e.Equipment,
		OwnerCoachID: owner,
		CreatedAt:    e.CreatedAt.Time.UTC(),
	}
}
