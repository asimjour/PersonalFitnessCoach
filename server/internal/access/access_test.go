package access_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/access"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/db"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/testkit"
)

// TestCapabilityMatrix_R_X3_AllCells verifies every single cell (14 actions × 6 role columns = 84 cells)
// of the capability matrix in docs/spec/04-domain-rules.md §4.3.
func TestCapabilityMatrix_R_X3_AllCells(t *testing.T) {
	t.Parallel()

	want := map[access.Action]map[access.RoleCell]access.Decision{
		access.ActionReadLink: {
			access.CellClient:     access.Allow,
			access.CellHumanCoach: access.Allow,
			access.CellAICoach:    access.Allow,
			access.CellAssistant:  access.Allow,
			access.CellSupervisor: access.Allow,
			access.CellAdmin:      access.Allow,
		},
		access.ActionLogWorkout: {
			access.CellClient:     access.Allow,
			access.CellHumanCoach: access.Deny,
			access.CellAICoach:    access.Deny,
			access.CellAssistant:  access.Deny,
			access.CellSupervisor: access.Deny,
			access.CellAdmin:      access.Deny,
		},
		access.ActionUploadVideo: {
			access.CellClient:     access.Allow,
			access.CellHumanCoach: access.Deny,
			access.CellAICoach:    access.Deny,
			access.CellAssistant:  access.Deny,
			access.CellSupervisor: access.Deny,
			access.CellAdmin:      access.Deny,
		},
		access.ActionPostVideoComment: {
			access.CellClient:     access.Allow,
			access.CellHumanCoach: access.Allow,
			access.CellAICoach:    access.Allow,
			access.CellAssistant:  access.Draft,
			access.CellSupervisor: access.Allow,
			access.CellAdmin:      access.Deny,
		},
		access.ActionPostMessage: {
			access.CellClient:     access.Allow,
			access.CellHumanCoach: access.Allow,
			access.CellAICoach:    access.Allow,
			access.CellAssistant:  access.Draft,
			access.CellSupervisor: access.Allow,
			access.CellAdmin:      access.Deny,
		},
		access.ActionWriteSession: {
			access.CellClient:     access.Deny,
			access.CellHumanCoach: access.Allow,
			access.CellAICoach:    access.Allow,
			access.CellAssistant:  access.Draft,
			access.CellSupervisor: access.Allow,
			access.CellAdmin:      access.Deny,
		},
		access.ActionDeleteReorderSession: {
			access.CellClient:     access.Deny,
			access.CellHumanCoach: access.Allow,
			access.CellAICoach:    access.Allow,
			access.CellAssistant:  access.Deny,
			access.CellSupervisor: access.Allow,
			access.CellAdmin:      access.Deny,
		},
		access.ActionUpdateClientProfile: {
			access.CellClient:     access.Allow,
			access.CellHumanCoach: access.Allow,
			access.CellAICoach:    access.Allow,
			access.CellAssistant:  access.Draft,
			access.CellSupervisor: access.Allow,
			access.CellAdmin:      access.Deny,
		},
		access.ActionRequestMeeting: {
			access.CellClient:     access.Allow,
			access.CellHumanCoach: access.Deny,
			access.CellAICoach:    access.Deny,
			access.CellAssistant:  access.Deny,
			access.CellSupervisor: access.Deny,
			access.CellAdmin:      access.Deny,
		},
		access.ActionManageMeeting: {
			access.CellClient:     access.Deny,
			access.CellHumanCoach: access.Allow,
			access.CellAICoach:    access.Deny,
			access.CellAssistant:  access.Deny,
			access.CellSupervisor: access.Allow,
			access.CellAdmin:      access.Allow,
		},
		access.ActionCloseVideoThread: {
			access.CellClient:     access.Allow,
			access.CellHumanCoach: access.Allow,
			access.CellAICoach:    access.Allow,
			access.CellAssistant:  access.Deny,
			access.CellSupervisor: access.Allow,
			access.CellAdmin:      access.Deny,
		},
		access.ActionDecideDraft: {
			access.CellClient:     access.Deny,
			access.CellHumanCoach: access.Allow,
			access.CellAICoach:    access.Deny,
			access.CellAssistant:  access.Deny,
			access.CellSupervisor: access.Deny,
			access.CellAdmin:      access.Deny,
		},
		access.ActionOpenEscalation: {
			access.CellClient:     access.Deny,
			access.CellHumanCoach: access.Allow,
			access.CellAICoach:    access.Allow,
			access.CellAssistant:  access.Allow,
			access.CellSupervisor: access.Allow,
			access.CellAdmin:      access.Deny,
		},
		access.ActionResolveEscalation: {
			access.CellClient:     access.Deny,
			access.CellHumanCoach: access.Allow,
			access.CellAICoach:    access.Deny,
			access.CellAssistant:  access.Deny,
			access.CellSupervisor: access.Allow,
			access.CellAdmin:      access.Allow,
		},
	}

	if len(access.CapabilityMatrix) != len(access.AllActions) {
		t.Fatalf("matrix row count mismatch: got %d, want %d", len(access.CapabilityMatrix), len(access.AllActions))
	}

	cellsChecked := 0
	for _, action := range access.AllActions {
		for _, cell := range access.AllRoleCells {
			t.Run(string(action)+"/"+string(cell), func(t *testing.T) {
				got := access.EvaluateMatrix(action, cell)
				exp := want[action][cell]
				if got != exp {
					t.Fatalf("matrix[%s][%s] = %q, want %q", action, cell, got, exp)
				}
			})
			cellsChecked++
		}
	}
	if cellsChecked != 84 {
		t.Fatalf("expected 84 matrix cells checked, got %d", cellsChecked)
	}
}

func TestAccessCheck_R_X1_R_X2_R_X4_DB(t *testing.T) {
	t.Parallel()

	pool := testkit.NewDB(t)
	q := db.New(pool)
	ctx := context.Background()
	now := db.Timestamptz(time.Date(2026, 2, 1, 9, 0, 0, 0, time.UTC))

	admin, err := q.UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role: db.ActorRoleAdmin, DisplayName: "Admin", Email: "admin@t.test", FirebaseUid: pgtype.Text{String: "u-admin", Valid: true}, CreatedAt: now,
	})
	if err != nil {
		t.Fatalf("create admin: %v", err)
	}
	sara, err := q.UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role: db.ActorRoleCoach, DisplayName: "Sara", Email: "sara@t.test", FirebaseUid: pgtype.Text{String: "u-sara", Valid: true}, CreatedAt: now,
	})
	if err != nil {
		t.Fatalf("create sara: %v", err)
	}
	if _, err := q.UpsertCoachProfile(ctx, db.UpsertCoachProfileParams{
		ActorID: sara.ID, Specialties: []string{}, AcceptingClients: true, MaxClients: 10, CreatedAt: now,
	}); err != nil {
		t.Fatalf("sara profile: %v", err)
	}
	amir, err := q.UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role: db.ActorRoleClient, DisplayName: "Amir", Email: "amir@t.test", FirebaseUid: pgtype.Text{String: "u-amir", Valid: true}, CreatedAt: now,
	})
	if err != nil {
		t.Fatalf("create amir: %v", err)
	}
	stranger, err := q.UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role: db.ActorRoleClient, DisplayName: "Stranger", Email: "stranger@t.test", FirebaseUid: pgtype.Text{String: "u-stranger", Valid: true}, CreatedAt: now,
	})
	if err != nil {
		t.Fatalf("create stranger: %v", err)
	}
	helper, err := q.CreateAgentActor(ctx, db.CreateAgentActorParams{Role: db.ActorRoleNone, DisplayName: "Helper", CreatedAt: now})
	if err != nil {
		t.Fatalf("create helper: %v", err)
	}
	if err := q.LinkAssistant(ctx, db.LinkAssistantParams{AssistantID: helper.ID, CoachID: sara.ID, CreatedAt: now}); err != nil {
		t.Fatalf("link assistant: %v", err)
	}
	aiCoach, err := q.CreateAgentActor(ctx, db.CreateAgentActorParams{Role: db.ActorRoleCoach, DisplayName: "Max", CreatedAt: now})
	if err != nil {
		t.Fatalf("create ai coach: %v", err)
	}
	if _, err := q.UpsertCoachProfile(ctx, db.UpsertCoachProfileParams{
		ActorID: aiCoach.ID, Specialties: []string{}, AcceptingClients: true, MaxClients: 10, SupervisorID: sara.ID, CreatedAt: now,
	}); err != nil {
		t.Fatalf("ai coach profile: %v", err)
	}

	humanLink, err := q.CreateCoachClientLink(ctx, db.CreateCoachClientLinkParams{
		CoachID: sara.ID, ClientID: amir.ID, Source: db.LinkSourcePicked, StartedAt: now,
	})
	if err != nil {
		t.Fatalf("create human link: %v", err)
	}

	// R-X1: stranger gets ErrNotFound (404), never ErrForbidden.
	if _, err := access.Check(ctx, q, stranger, humanLink.ID, access.ActionReadLink); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("R-X1 expected ErrNotFound for stranger, got %v", err)
	}

	// R-X3: assistant gets Draft on WriteSession and ErrForbidden on DeleteReorderSession.
	res, err := access.Check(ctx, q, helper, humanLink.ID, access.ActionWriteSession)
	if err != nil || res.Decision != access.Draft || res.Relation != access.RelationAssistant {
		t.Fatalf("R-X3 expected assistant Draft on WriteSession, got res=%+v err=%v", res, err)
	}
	if _, err := access.Check(ctx, q, helper, humanLink.ID, access.ActionDeleteReorderSession); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("R-X3 expected ErrForbidden for assistant DeleteReorderSession, got %v", err)
	}

	// R-X4: hidden content visibility helper.
	if access.CanSeeHiddenContent(access.RelationClient) || access.CanSeeHiddenContent(access.RelationNone) {
		t.Fatalf("R-X4 client and none must not see hidden content")
	}
	if !access.CanSeeHiddenContent(access.RelationCoach) || !access.CanSeeHiddenContent(access.RelationAssistant) || !access.CanSeeHiddenContent(access.RelationSupervisor) {
		t.Fatalf("R-X4 coach-side relations must see hidden content")
	}

	// R-X2: end link, verify client & coach can still read, non-admin writes fail, admin can still manage.
	if _, err := q.EndActiveLinkForClient(ctx, db.EndActiveLinkForClientParams{ClientID: amir.ID, EndedAt: now}); err != nil {
		t.Fatalf("end link: %v", err)
	}
	if _, err := access.Check(ctx, q, amir, humanLink.ID, access.ActionReadLink); err != nil {
		t.Fatalf("R-X2 ended link should remain readable by client: %v", err)
	}
	if _, err := access.Check(ctx, q, sara, humanLink.ID, access.ActionReadLink); err != nil {
		t.Fatalf("R-X2 ended link should remain readable by coach: %v", err)
	}
	if _, err := access.Check(ctx, q, amir, humanLink.ID, access.ActionPostMessage); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("R-X2 ended link should reject client write with ErrForbidden, got %v", err)
	}
	if _, err := access.Check(ctx, q, sara, humanLink.ID, access.ActionWriteSession); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("R-X2 ended link should reject coach write with ErrForbidden, got %v", err)
	}
	if _, err := access.Check(ctx, q, admin, humanLink.ID, access.ActionManageMeeting); err != nil {
		t.Fatalf("R-X2 ended link should still allow admin action: %v", err)
	}

	// Supervisor relation on AI coach link.
	aiLink, err := q.CreateCoachClientLink(ctx, db.CreateCoachClientLinkParams{
		CoachID: aiCoach.ID, ClientID: amir.ID, Source: db.LinkSourcePicked, StartedAt: now,
	})
	if err != nil {
		t.Fatalf("create ai link: %v", err)
	}
	supRes, err := access.Check(ctx, q, sara, aiLink.ID, access.ActionManageMeeting)
	if err != nil || supRes.Relation != access.RelationSupervisor || supRes.Decision != access.Allow {
		t.Fatalf("expected supervisor Allow on ManageMeeting, got res=%+v err=%v", supRes, err)
	}
	if _, err := access.Check(ctx, q, aiCoach, aiLink.ID, access.ActionManageMeeting); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected AI coach Deny on ManageMeeting, got %v", err)
	}
}
