package provenance

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/db"
)

// AuthorRef identifies the author of a user-visible content item (R-P2).
type AuthorRef struct {
	ID          string `json:"id"`
	DisplayName string `json:"display_name"`
	Kind        string `json:"kind"`
}

// ApproverRef identifies the human coach who approved an AI assistant draft (R-P2).
type ApproverRef struct {
	ID          string `json:"id"`
	DisplayName string `json:"display_name"`
}

// Provenance records who authored content and whether AI was involved (R-P1 to R-P3).
type Provenance struct {
	Author               *AuthorRef   `json:"author"`
	AIInvolved           bool         `json:"ai_involved"`
	ApprovedBy           *ApproverRef `json:"approved_by"`
	EditedBeforeApproval bool         `json:"edited_before_approval"`
	Label                string       `json:"label"`
}

// Fields holds the database provenance columns stored at write time (§3.2).
type Fields struct {
	AuthorID             pgtype.UUID
	AuthorKind           db.ActorKind
	DraftID              pgtype.UUID
	ApprovedBy           pgtype.UUID
	EditedBeforeApproval bool
}

// Direct returns provenance fields for a direct write by actor (no draft).
func Direct(actor db.Actor) Fields {
	return Fields{
		AuthorID:   actor.ID,
		AuthorKind: actor.Kind,
	}
}

// System returns the provenance object for system-generated content (R-P3).
func System() Provenance {
	return Provenance{
		Author:               nil,
		AIInvolved:           false,
		ApprovedBy:           nil,
		EditedBeforeApproval: false,
		Label:                "Spotter",
	}
}

// Build constructs the API provenance object and its human-readable label (R-P2, R-P3).
func Build(author db.Actor, authorKind db.ActorKind, approvedBy *db.Actor, editedBeforeApproval bool) Provenance {
	p := Provenance{
		Author: &AuthorRef{
			ID:          db.UUIDString(author.ID),
			DisplayName: author.DisplayName,
			Kind:        string(authorKind),
		},
		AIInvolved:           authorKind == db.ActorKindAgent,
		EditedBeforeApproval: editedBeforeApproval,
	}
	if approvedBy != nil {
		p.ApprovedBy = &ApproverRef{
			ID:          db.UUIDString(approvedBy.ID),
			DisplayName: approvedBy.DisplayName,
		}
		if editedBeforeApproval {
			p.Label = fmt.Sprintf("Drafted by AI, edited and approved by %s", approvedBy.DisplayName)
		} else {
			p.Label = fmt.Sprintf("Drafted by AI, approved by %s", approvedBy.DisplayName)
		}
		return p
	}
	if authorKind == db.ActorKindAgent {
		p.Label = fmt.Sprintf("%s (AI coach)", author.DisplayName)
		return p
	}
	p.Label = author.DisplayName
	return p
}

// Hydrate loads actor records for stored provenance columns and builds the API Provenance view.
func Hydrate(ctx context.Context, q *db.Queries, cache map[string]db.Actor, f Fields) (Provenance, error) {
	author, err := loadActor(ctx, q, cache, f.AuthorID)
	if err != nil {
		return Provenance{}, fmt.Errorf("load provenance author: %w", err)
	}
	var approver *db.Actor
	if f.ApprovedBy.Valid {
		a, err := loadActor(ctx, q, cache, f.ApprovedBy)
		if err != nil {
			return Provenance{}, fmt.Errorf("load provenance approver: %w", err)
		}
		approver = &a
	}
	return Build(author, f.AuthorKind, approver, f.EditedBeforeApproval), nil
}

func loadActor(ctx context.Context, q *db.Queries, cache map[string]db.Actor, id pgtype.UUID) (db.Actor, error) {
	key := db.UUIDString(id)
	if cache != nil {
		if a, ok := cache[key]; ok {
			return a, nil
		}
	}
	a, err := q.GetActorByID(ctx, id)
	if err != nil {
		return db.Actor{}, err
	}
	if cache != nil {
		cache[key] = a
	}
	return a, nil
}
