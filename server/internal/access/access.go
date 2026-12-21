package access

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/db"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain"
)

// Relation is an actor's relationship to a coaching link (docs/spec/04-domain-rules.md §4.3).
type Relation string

const (
	RelationAdmin      Relation = "admin"
	RelationClient     Relation = "client"
	RelationCoach      Relation = "coach"
	RelationAssistant  Relation = "assistant"
	RelationSupervisor Relation = "supervisor"
	RelationNone       Relation = "none"
)

// RoleCell identifies a column in the R-X3 capability matrix.
type RoleCell string

const (
	CellClient     RoleCell = "client"
	CellHumanCoach RoleCell = "coach_human"
	CellAICoach    RoleCell = "coach_ai"
	CellAssistant  RoleCell = "assistant"
	CellSupervisor RoleCell = "supervisor"
	CellAdmin      RoleCell = "admin"
)

// AllRoleCells lists every column in the R-X3 capability matrix.
var AllRoleCells = []RoleCell{
	CellClient,
	CellHumanCoach,
	CellAICoach,
	CellAssistant,
	CellSupervisor,
	CellAdmin,
}

// Action identifies a row in the R-X3 capability matrix.
type Action string

const (
	ActionReadLink             Action = "read_link"
	ActionLogWorkout           Action = "log_workout"
	ActionUploadVideo          Action = "upload_video"
	ActionPostVideoComment     Action = "post_video_comment"
	ActionPostMessage          Action = "post_message"
	ActionWriteSession         Action = "write_session"
	ActionDeleteReorderSession Action = "delete_reorder_session"
	ActionUpdateClientProfile  Action = "update_client_profile"
	ActionRequestMeeting       Action = "request_meeting"
	ActionManageMeeting        Action = "manage_meeting"
	ActionCloseVideoThread     Action = "close_video_thread"
	ActionDecideDraft          Action = "decide_draft"
	ActionOpenEscalation       Action = "open_escalation"
	ActionResolveEscalation    Action = "resolve_escalation"
)

// AllActions lists every row in the R-X3 capability matrix.
var AllActions = []Action{
	ActionReadLink,
	ActionLogWorkout,
	ActionUploadVideo,
	ActionPostVideoComment,
	ActionPostMessage,
	ActionWriteSession,
	ActionDeleteReorderSession,
	ActionUpdateClientProfile,
	ActionRequestMeeting,
	ActionManageMeeting,
	ActionCloseVideoThread,
	ActionDecideDraft,
	ActionOpenEscalation,
	ActionResolveEscalation,
}

// Decision is the outcome of evaluating an action against the capability matrix.
type Decision string

const (
	Allow Decision = "allow"
	Draft Decision = "draft"
	Deny  Decision = "deny"
)

// CapabilityMatrix encodes docs/spec/04-domain-rules.md §4.3 (R-X3) as pure data.
// Note: ActionResolveEscalation for CellHumanCoach and CellSupervisor further requires
// the caller to be the escalation's assignee (enforced in the escalations domain).
var CapabilityMatrix = map[Action]map[RoleCell]Decision{
	ActionReadLink: {
		CellClient:     Allow,
		CellHumanCoach: Allow,
		CellAICoach:    Allow,
		CellAssistant:  Allow,
		CellSupervisor: Allow,
		CellAdmin:      Allow,
	},
	ActionLogWorkout: {
		CellClient:     Allow,
		CellHumanCoach: Deny,
		CellAICoach:    Deny,
		CellAssistant:  Deny,
		CellSupervisor: Deny,
		CellAdmin:      Deny,
	},
	ActionUploadVideo: {
		CellClient:     Allow,
		CellHumanCoach: Deny,
		CellAICoach:    Deny,
		CellAssistant:  Deny,
		CellSupervisor: Deny,
		CellAdmin:      Deny,
	},
	ActionPostVideoComment: {
		CellClient:     Allow,
		CellHumanCoach: Allow,
		CellAICoach:    Allow,
		CellAssistant:  Draft,
		CellSupervisor: Allow,
		CellAdmin:      Deny,
	},
	ActionPostMessage: {
		CellClient:     Allow,
		CellHumanCoach: Allow,
		CellAICoach:    Allow,
		CellAssistant:  Draft,
		CellSupervisor: Allow,
		CellAdmin:      Deny,
	},
	ActionWriteSession: {
		CellClient:     Deny,
		CellHumanCoach: Allow,
		CellAICoach:    Allow,
		CellAssistant:  Draft,
		CellSupervisor: Allow,
		CellAdmin:      Deny,
	},
	ActionDeleteReorderSession: {
		CellClient:     Deny,
		CellHumanCoach: Allow,
		CellAICoach:    Allow,
		CellAssistant:  Deny,
		CellSupervisor: Allow,
		CellAdmin:      Deny,
	},
	ActionUpdateClientProfile: {
		CellClient:     Allow,
		CellHumanCoach: Allow,
		CellAICoach:    Allow,
		CellAssistant:  Draft,
		CellSupervisor: Allow,
		CellAdmin:      Deny,
	},
	ActionRequestMeeting: {
		CellClient:     Allow,
		CellHumanCoach: Deny,
		CellAICoach:    Deny,
		CellAssistant:  Deny,
		CellSupervisor: Deny,
		CellAdmin:      Deny,
	},
	ActionManageMeeting: {
		CellClient:     Deny,
		CellHumanCoach: Allow,
		CellAICoach:    Deny,
		CellAssistant:  Deny,
		CellSupervisor: Allow,
		CellAdmin:      Allow,
	},
	ActionCloseVideoThread: {
		CellClient:     Allow,
		CellHumanCoach: Allow,
		CellAICoach:    Allow,
		CellAssistant:  Deny,
		CellSupervisor: Allow,
		CellAdmin:      Deny,
	},
	ActionDecideDraft: {
		CellClient:     Deny,
		CellHumanCoach: Allow,
		CellAICoach:    Deny,
		CellAssistant:  Deny,
		CellSupervisor: Deny,
		CellAdmin:      Deny,
	},
	ActionOpenEscalation: {
		CellClient:     Deny,
		CellHumanCoach: Allow,
		CellAICoach:    Allow,
		CellAssistant:  Allow,
		CellSupervisor: Allow,
		CellAdmin:      Deny,
	},
	ActionResolveEscalation: {
		CellClient:     Deny,
		CellHumanCoach: Allow,
		CellAICoach:    Deny,
		CellAssistant:  Deny,
		CellSupervisor: Allow,
		CellAdmin:      Allow,
	},
}

// RoleCellFor maps a resolved Relation + actor/coach kind to its matrix column.
func RoleCellFor(rel Relation, actorKind db.ActorKind) (RoleCell, bool) {
	switch rel {
	case RelationAdmin:
		return CellAdmin, true
	case RelationClient:
		return CellClient, true
	case RelationCoach:
		if actorKind == db.ActorKindAgent {
			return CellAICoach, true
		}
		return CellHumanCoach, true
	case RelationAssistant:
		return CellAssistant, true
	case RelationSupervisor:
		return CellSupervisor, true
	default:
		return "", false
	}
}

// EvaluateMatrix looks up the decision for an action and role cell (pure function).
func EvaluateMatrix(action Action, cell RoleCell) Decision {
	row, ok := CapabilityMatrix[action]
	if !ok {
		return Deny
	}
	dec, ok := row[cell]
	if !ok {
		return Deny
	}
	return dec
}

// Result is returned by Check when access is allowed or routed to draft mode.
type Result struct {
	Link     db.CoachClient
	Relation Relation
	Decision Decision
}

// ResolveRelation computes an actor's relation to a link in the exact priority order of §4.3.
func ResolveRelation(ctx context.Context, q *db.Queries, actor db.Actor, link db.CoachClient) (Relation, error) {
	// 1. admin
	if actor.Role == db.ActorRoleAdmin {
		return RelationAdmin, nil
	}
	// 2. client
	if actor.ID == link.ClientID {
		return RelationClient, nil
	}
	// 3. coach
	if actor.ID == link.CoachID {
		return RelationCoach, nil
	}
	// 4. assistant (agent linked to the link's coach)
	if actor.Kind == db.ActorKindAgent {
		isAsst, err := q.IsAssistantOfCoach(ctx, db.IsAssistantOfCoachParams{
			AssistantID: actor.ID,
			CoachID:     link.CoachID,
		})
		if err != nil {
			return RelationNone, fmt.Errorf("check assistant link: %w", err)
		}
		if isAsst {
			return RelationAssistant, nil
		}
	}
	// 5. supervisor (the link's coach is an AI coach and the actor is its supervisor)
	coach, err := q.GetActorByID(ctx, link.CoachID)
	if err != nil {
		return RelationNone, fmt.Errorf("load link coach: %w", err)
	}
	if coach.Kind == db.ActorKindAgent {
		cp, err := q.GetCoachProfile(ctx, link.CoachID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return RelationNone, fmt.Errorf("load coach profile: %w", err)
		}
		if err == nil && cp.SupervisorID.Valid && cp.SupervisorID == actor.ID {
			return RelationSupervisor, nil
		}
	}
	// 6. none
	return RelationNone, nil
}

// Check is the single access-control gate for link-scoped reads and writes (R-X1, R-X2, R-X3).
func Check(ctx context.Context, q *db.Queries, actor db.Actor, linkID pgtype.UUID, action Action) (Result, error) {
	link, err := q.GetLinkByID(ctx, linkID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Result{}, domain.ErrNotFound
		}
		return Result{}, fmt.Errorf("load link: %w", err)
	}

	rel, err := ResolveRelation(ctx, q, actor, link)
	if err != nil {
		return Result{}, err
	}
	// R-X1: relation none always gets 404 not_found (never reveal existence).
	if rel == RelationNone {
		return Result{}, domain.ErrNotFound
	}

	// R-X2: ended links stay readable by client, coach, and admin, and accept no writes except by admins.
	if link.Status == db.LinkStatusEnded {
		if action == ActionReadLink {
			if rel != RelationClient && rel != RelationCoach && rel != RelationAdmin {
				return Result{}, domain.ErrForbidden
			}
			return Result{Link: link, Relation: rel, Decision: Allow}, nil
		}
		if rel != RelationAdmin {
			return Result{}, fmt.Errorf("%w: coaching link has ended", domain.ErrForbidden)
		}
	}

	cell, ok := RoleCellFor(rel, actor.Kind)
	if !ok {
		return Result{}, domain.ErrNotFound
	}

	dec := EvaluateMatrix(action, cell)
	if dec == Deny {
		return Result{}, domain.ErrForbidden
	}
	return Result{
		Link:     link,
		Relation: rel,
		Decision: dec,
	}, nil
}

// CanSeeHiddenContent returns true if relation may view hidden sessions, drafts, or escalation internals (R-X4).
func CanSeeHiddenContent(rel Relation) bool {
	return rel != RelationClient && rel != RelationNone
}
