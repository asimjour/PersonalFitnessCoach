package auth_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	fbauth "firebase.google.com/go/v4/auth"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/auth"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/clock"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/db"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/testkit"
)

func TestAPIKey_R_A2_R_A4(t *testing.T) {
	t.Parallel()

	fullKey, prefix, hash, err := auth.GenerateAPIKey()
	if err != nil {
		t.Fatalf("GenerateAPIKey: %v", err)
	}
	if !strings.HasPrefix(fullKey, "spk_"+prefix+"_") {
		t.Fatalf("unexpected key format: %q (prefix %q)", fullKey, prefix)
	}
	if len(prefix) != 8 {
		t.Fatalf("expected 8-char prefix, got %d", len(prefix))
	}
	parsedPrefix, ok := auth.ParseAPIKey(fullKey)
	if !ok || parsedPrefix != prefix {
		t.Fatalf("ParseAPIKey(%q) = (%q, %v), want (%q, true)", fullKey, parsedPrefix, ok, prefix)
	}
	if !auth.CompareAPIKeyHash(auth.HashAPIKey(fullKey), hash) {
		t.Fatalf("expected hash match")
	}
	if auth.CompareAPIKeyHash(auth.HashAPIKey(fullKey+"x"), hash) {
		t.Fatalf("expected hash mismatch for modified key")
	}

	for _, bad := range []string{"", "spk_", "spk_short_secret", "other_12345678_" + strings.Repeat("a", 32)} {
		if _, ok := auth.ParseAPIKey(bad); ok {
			t.Fatalf("expected ParseAPIKey(%q) to fail", bad)
		}
	}
}

func TestDevVerifier_R_A3(t *testing.T) {
	t.Parallel()

	v := auth.DevVerifier{}
	id, err := v.VerifyIDToken(context.Background(), "dev:u1:amir@example.com")
	if err != nil {
		t.Fatalf("VerifyIDToken: %v", err)
	}
	if id.UID != "u1" || id.Email != "amir@example.com" || id.Name != "amir" || !id.EmailVerified {
		t.Fatalf("unexpected identity: %+v", id)
	}

	id2, err := v.VerifyIDToken(context.Background(), "dev:u1:amir@example.com:Amir S")
	if err != nil || id2.Name != "Amir S" {
		t.Fatalf("expected custom name, got %+v err=%v", id2, err)
	}

	for _, bad := range []string{"", "firebase-tok", "dev:onlyuid", "dev::a@b.com", "dev:u1:not-an-email"} {
		if _, err := v.VerifyIDToken(context.Background(), bad); !errors.Is(err, domain.ErrUnauthenticated) {
			t.Fatalf("expected ErrUnauthenticated for %q, got %v", bad, err)
		}
	}
}

func TestAuthenticator_R_A1_R_A2_R_A3(t *testing.T) {
	t.Parallel()

	pool := testkit.NewDB(t)
	clk := clock.NewFake(time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC))
	authenticator := auth.NewAuthenticator(pool, clk, auth.DevVerifier{}, nil)
	ctx := context.Background()

	// R-A1: empty token fails.
	if _, err := authenticator.Authenticate(ctx, ""); !errors.Is(err, domain.ErrUnauthenticated) {
		t.Fatalf("expected ErrUnauthenticated for empty token, got %v", err)
	}

	// R-A3: first sign-in creates human client; email updates on next sign-in; custom display_name preserved.
	actor, err := authenticator.Authenticate(ctx, "dev:uid-1:first@example.com:Initial Name")
	if err != nil {
		t.Fatalf("first sign-in: %v", err)
	}
	if actor.Kind != db.ActorKindHuman || actor.Role != db.ActorRoleClient || actor.DisplayName != "Initial Name" {
		t.Fatalf("unexpected first actor: %+v", actor)
	}

	// User edits display name.
	q := db.New(pool)
	customName := "Custom Name"
	if _, err := q.UpdateActorMe(ctx, db.UpdateActorMeParams{
		ID:        actor.ID,
		UpdatedAt: db.Timestamptz(clk.Now()),
	}); err != nil {
		t.Fatalf("noop update: %v", err)
	}
	if _, err := pool.Exec(ctx, "UPDATE actors SET display_name = $1, display_name_custom = true WHERE id = $2", customName, actor.ID); err != nil {
		t.Fatalf("set custom name: %v", err)
	}

	// Subsequent sign-in with updated email & token name preserves Custom Name.
	actor2, err := authenticator.Authenticate(ctx, "dev:uid-1:second@example.com:Token Name")
	if err != nil {
		t.Fatalf("second sign-in: %v", err)
	}
	if actor2.ID != actor.ID || actor2.Email != "second@example.com" || actor2.DisplayName != "Custom Name" {
		t.Fatalf("R-A3 violated: got %+v", actor2)
	}

	// R-A2: API key auth updates last_used_at at most once per minute, rejects when revoked.
	agent, err := q.CreateAgentActor(ctx, db.CreateAgentActorParams{
		Role: db.ActorRoleCoach, DisplayName: "Agent1", CreatedAt: db.Timestamptz(clk.Now()),
	})
	if err != nil {
		t.Fatalf("create agent: %v", err)
	}
	fullKey, prefix, hash, err := auth.GenerateAPIKey()
	if err != nil {
		t.Fatalf("GenerateAPIKey: %v", err)
	}
	keyRow, err := q.CreateAPIKey(ctx, db.CreateAPIKeyParams{
		ActorID: agent.ID, Prefix: prefix, KeyHash: hash, Label: "test", CreatedAt: db.Timestamptz(clk.Now()),
	})
	if err != nil {
		t.Fatalf("CreateAPIKey: %v", err)
	}

	gotAgent, err := authenticator.Authenticate(ctx, fullKey)
	if err != nil || gotAgent.ID != agent.ID {
		t.Fatalf("authenticate api key: got %+v err=%v", gotAgent, err)
	}
	k1, _ := q.GetAPIKeyByPrefix(ctx, prefix)
	if !k1.LastUsedAt.Valid || !k1.LastUsedAt.Time.UTC().Equal(clk.Now()) {
		t.Fatalf("expected last_used_at=%v, got %+v", clk.Now(), k1.LastUsedAt)
	}

	// Advance 30s -> should NOT update last_used_at.
	clk.Advance(30 * time.Second)
	if _, err := authenticator.Authenticate(ctx, fullKey); err != nil {
		t.Fatalf("authenticate api key at +30s: %v", err)
	}
	k2, _ := q.GetAPIKeyByPrefix(ctx, prefix)
	if !k2.LastUsedAt.Time.UTC().Equal(k1.LastUsedAt.Time.UTC()) {
		t.Fatalf("R-A2 last_used_at updated within 1 minute: %v -> %v", k1.LastUsedAt.Time, k2.LastUsedAt.Time)
	}

	// Advance another 31s (total 61s) -> MUST update last_used_at.
	clk.Advance(31 * time.Second)
	if _, err := authenticator.Authenticate(ctx, fullKey); err != nil {
		t.Fatalf("authenticate api key at +61s: %v", err)
	}
	k3, _ := q.GetAPIKeyByPrefix(ctx, prefix)
	if !k3.LastUsedAt.Time.UTC().Equal(clk.Now()) {
		t.Fatalf("expected last_used_at updated to %v, got %v", clk.Now(), k3.LastUsedAt.Time)
	}

	// Revoke key -> must fail with ErrUnauthenticated.
	if _, err := q.RevokeAPIKey(ctx, db.RevokeAPIKeyParams{ID: keyRow.ID, RevokedAt: db.Timestamptz(clk.Now())}); err != nil {
		t.Fatalf("revoke key: %v", err)
	}
	if _, err := authenticator.Authenticate(ctx, fullKey); !errors.Is(err, domain.ErrUnauthenticated) {
		t.Fatalf("R-A2 expected ErrUnauthenticated for revoked key, got %v", err)
	}
}

type stubVerifier struct {
	identities map[string]auth.Identity
}

func (s stubVerifier) VerifyIDToken(_ context.Context, token string) (auth.Identity, error) {
	id, ok := s.identities[token]
	if !ok {
		return auth.Identity{}, domain.ErrUnauthenticated
	}
	return id, nil
}

func TestIdentityFromFirebaseToken_EmailVerified_R_R5(t *testing.T) {
	t.Parallel()

	verified := auth.IdentityFromFirebaseToken(&fbauth.Token{
		UID: "fb-1",
		Claims: map[string]any{
			"email":          "owner@example.com",
			"email_verified": true,
			"name":           "Owner",
		},
	})
	if !verified.EmailVerified || verified.Email != "owner@example.com" {
		t.Fatalf("expected EmailVerified=true, got %+v", verified)
	}

	unverified := auth.IdentityFromFirebaseToken(&fbauth.Token{
		UID: "fb-2",
		Claims: map[string]any{
			"email":          "owner@example.com",
			"email_verified": false,
		},
	})
	if unverified.EmailVerified {
		t.Fatalf("expected EmailVerified=false, got %+v", unverified)
	}

	missing := auth.IdentityFromFirebaseToken(&fbauth.Token{
		UID: "fb-3",
		Claims: map[string]any{
			"email": "owner@example.com",
		},
	})
	if missing.EmailVerified {
		t.Fatalf("expected missing email_verified claim to default false, got %+v", missing)
	}
}

func TestAuthenticator_R_R5_AdminEmailRequiresVerifiedEmail(t *testing.T) {
	t.Parallel()

	pool := testkit.NewDB(t)
	clk := clock.NewFake(time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC))
	ctx := context.Background()

	verifier := stubVerifier{
		identities: map[string]auth.Identity{
			"new-unverified-listed": {
				UID:           "uid-new-unverified",
				Email:         "owner@example.com",
				EmailVerified: false,
				Name:          "Impostor",
			},
			"existing-unverified-listed": {
				UID:           "uid-existing",
				Email:         "owner@example.com",
				EmailVerified: false,
				Name:          "Existing Unverified",
			},
			"existing-verified-listed": {
				UID:           "uid-existing",
				Email:         "OWNER@example.com",
				EmailVerified: true,
				Name:          "Existing Verified",
			},
			"new-verified-listed": {
				UID:           "uid-new-verified",
				Email:         "owner@example.com",
				EmailVerified: true,
				Name:          "Verified Owner",
			},
			"verified-unlisted": {
				UID:           "uid-unlisted",
				Email:         "regular@example.com",
				EmailVerified: true,
				Name:          "Regular User",
			},
		},
	}

	// Seed an existing client account before admin email check runs.
	baseAuth := auth.NewAuthenticator(pool, clk, verifier, nil)
	seeded, err := baseAuth.Authenticate(ctx, "existing-unverified-listed")
	if err != nil || seeded.Role != db.ActorRoleClient {
		t.Fatalf("seed existing account: got (%+v, %v)", seeded, err)
	}

	adminAuth := auth.NewAuthenticator(pool, clk, verifier, []string{"owner@example.com"})

	// 1. Listed but unverified email on a NEW account stays client.
	a1, err := adminAuth.Authenticate(ctx, "new-unverified-listed")
	if err != nil || a1.Role != db.ActorRoleClient {
		t.Fatalf("R-R5 listed unverified new account must stay client, got (%+v, %v)", a1, err)
	}

	// 2. Listed but unverified email on an EXISTING account stays client.
	a2, err := adminAuth.Authenticate(ctx, "existing-unverified-listed")
	if err != nil || a2.ID != seeded.ID || a2.Role != db.ActorRoleClient {
		t.Fatalf("R-R5 listed unverified existing account must stay client, got (%+v, %v)", a2, err)
	}

	// 3. Listed and verified email on an EXISTING account is promoted to admin.
	a3, err := adminAuth.Authenticate(ctx, "existing-verified-listed")
	if err != nil || a3.ID != seeded.ID || a3.Role != db.ActorRoleAdmin {
		t.Fatalf("R-R5 listed verified existing account must become admin, got (%+v, %v)", a3, err)
	}

	// 4. Listed and verified email on a NEW account becomes admin.
	a4, err := adminAuth.Authenticate(ctx, "new-verified-listed")
	if err != nil || a4.Role != db.ActorRoleAdmin {
		t.Fatalf("R-R5 listed verified new account must become admin, got (%+v, %v)", a4, err)
	}

	// 5. Unlisted verified email stays client.
	a5, err := adminAuth.Authenticate(ctx, "verified-unlisted")
	if err != nil || a5.Role != db.ActorRoleClient {
		t.Fatalf("R-R5 unlisted verified account must stay client, got (%+v, %v)", a5, err)
	}

	// 6. Removing email from SPOTTER_ADMIN_EMAILS does not demote an existing admin.
	stillAdmin, err := baseAuth.Authenticate(ctx, "existing-verified-listed")
	if err != nil || stillAdmin.Role != db.ActorRoleAdmin {
		t.Fatalf("R-R5 removing email must not demote admin, got (%+v, %v)", stillAdmin, err)
	}
}
