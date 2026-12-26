package provenance_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/db"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/provenance"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/testkit"
)

func TestProvenanceLabels_R_P1_R_P2_R_P3(t *testing.T) {
	t.Parallel()

	saraID, _ := db.ParseUUID("00000000-0000-0000-0000-000000000001")
	maxID, _ := db.ParseUUID("00000000-0000-0000-0000-000000000002")

	sara := db.Actor{ID: saraID, Kind: db.ActorKindHuman, DisplayName: "Sara"}
	max := db.Actor{ID: maxID, Kind: db.ActorKindAgent, DisplayName: "Max"}

	tests := []struct {
		name       string
		got        provenance.Provenance
		wantAI     bool
		wantEdited bool
		wantLabel  string
	}{
		{
			name:      "human author",
			got:       provenance.Build(sara, db.ActorKindHuman, nil, false),
			wantAI:    false,
			wantLabel: "Sara",
		},
		{
			name:      "AI coach",
			got:       provenance.Build(max, db.ActorKindAgent, nil, false),
			wantAI:    true,
			wantLabel: "Max (AI coach)",
		},
		{
			name:      "approved draft",
			got:       provenance.Build(max, db.ActorKindAgent, &sara, false),
			wantAI:    true,
			wantLabel: "Drafted by AI, approved by Sara",
		},
		{
			name:       "edited and approved draft",
			got:        provenance.Build(max, db.ActorKindAgent, &sara, true),
			wantAI:     true,
			wantEdited: true,
			wantLabel:  "Drafted by AI, edited and approved by Sara",
		},
		{
			name:      "system",
			got:       provenance.System(),
			wantAI:    false,
			wantLabel: "Spotter",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if tc.got.AIInvolved != tc.wantAI || tc.got.EditedBeforeApproval != tc.wantEdited || tc.got.Label != tc.wantLabel {
				t.Fatalf("got %+v, want ai=%v edited=%v label=%q", tc.got, tc.wantAI, tc.wantEdited, tc.wantLabel)
			}
		})
	}
}

func TestProvenance_DirectAndHydrateWithCache(t *testing.T) {
	t.Parallel()
	pool := testkit.NewDB(t)
	q := db.New(pool)
	ctx := context.Background()
	now := db.Timestamptz(time.Date(2026, 7, 1, 9, 0, 0, 0, time.UTC))

	sara, err := q.UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role: db.ActorRoleCoach, DisplayName: "Sara", Email: "sara@prov.test",
		FirebaseUid: pgtype.Text{String: "p-sara", Valid: true}, CreatedAt: now,
	})
	if err != nil {
		t.Fatalf("seed sara: %v", err)
	}
	bot, err := q.CreateAgentActor(ctx, db.CreateAgentActorParams{
		Role: db.ActorRoleCoach, DisplayName: "Helper", CreatedAt: now,
	})
	if err != nil {
		t.Fatalf("seed bot: %v", err)
	}

	direct := provenance.Direct(sara)
	if direct.AuthorID != sara.ID || direct.AuthorKind != db.ActorKindHuman {
		t.Fatalf("Direct = %+v", direct)
	}

	cache := make(map[string]db.Actor)
	p1, err := provenance.Hydrate(ctx, q, cache, direct)
	if err != nil || p1.Label != "Sara" || p1.AIInvolved {
		t.Fatalf("Hydrate direct = %+v err=%v", p1, err)
	}
	// Second call hits cache.
	p2, err := provenance.Hydrate(ctx, q, cache, provenance.Fields{
		AuthorID:             bot.ID,
		AuthorKind:           db.ActorKindAgent,
		ApprovedBy:           sara.ID,
		EditedBeforeApproval: true,
	})
	if err != nil || p2.Label != "Drafted by AI, edited and approved by Sara" || !p2.AIInvolved {
		t.Fatalf("Hydrate approved draft = %+v err=%v", p2, err)
	}
	// Missing actor returns error.
	badID, _ := db.ParseUUID("00000000-0000-4000-8000-000000000999")
	if _, err := provenance.Hydrate(ctx, q, nil, provenance.Fields{AuthorID: badID, AuthorKind: db.ActorKindHuman}); err == nil {
		t.Fatalf("expected error for missing actor")
	}
}
