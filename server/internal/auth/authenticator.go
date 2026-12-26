package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/clock"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/db"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain"
)

// Authenticator resolves Bearer tokens (agent API keys or Firebase/dev ID tokens) to db.Actor.
type Authenticator struct {
	pool        *pgxpool.Pool
	clock       clock.Clock
	verifier    Verifier
	adminEmails map[string]struct{}
}

// NewAuthenticator creates an Authenticator with injected dependencies.
func NewAuthenticator(pool *pgxpool.Pool, clk clock.Clock, verifier Verifier, adminEmails []string) *Authenticator {
	admins := make(map[string]struct{}, len(adminEmails))
	for _, e := range adminEmails {
		if trimmed := strings.ToLower(strings.TrimSpace(e)); trimmed != "" {
			admins[trimmed] = struct{}{}
		}
	}
	return &Authenticator{
		pool:        pool,
		clock:       clk,
		verifier:    verifier,
		adminEmails: admins,
	}
}

// Authenticate validates a raw Bearer token and returns the corresponding actor.
// Rules R-A1, R-A2, R-A3: docs/spec/04-domain-rules.md §4.1.
func (a *Authenticator) Authenticate(ctx context.Context, token string) (db.Actor, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return db.Actor{}, domain.ErrUnauthenticated
	}

	if strings.HasPrefix(token, apiKeyHeader) {
		return a.authenticateAPIKey(ctx, token)
	}
	return a.authenticateHuman(ctx, token)
}

func (a *Authenticator) authenticateAPIKey(ctx context.Context, token string) (db.Actor, error) {
	prefix, ok := ParseAPIKey(token)
	if !ok {
		return db.Actor{}, fmt.Errorf("%w: invalid api key format", domain.ErrUnauthenticated)
	}

	q := db.New(a.pool)
	key, err := q.GetAPIKeyByPrefix(ctx, prefix)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return db.Actor{}, fmt.Errorf("%w: unknown api key", domain.ErrUnauthenticated)
		}
		return db.Actor{}, fmt.Errorf("lookup api key: %w", err)
	}
	if key.RevokedAt.Valid {
		return db.Actor{}, fmt.Errorf("%w: api key revoked", domain.ErrUnauthenticated)
	}
	if !CompareAPIKeyHash(HashAPIKey(token), key.KeyHash) {
		return db.Actor{}, fmt.Errorf("%w: invalid api key", domain.ErrUnauthenticated)
	}

	// Rule R-A2: update last_used_at at most once per minute.
	now := a.clock.Now().UTC()
	if !key.LastUsedAt.Valid || now.Sub(key.LastUsedAt.Time.UTC()) >= time.Minute {
		_ = q.TouchAPIKeyLastUsed(ctx, db.TouchAPIKeyLastUsedParams{
			ID:         key.ID,
			LastUsedAt: db.Timestamptz(now),
		})
	}

	actor, err := q.GetActorByID(ctx, key.ActorID)
	if err != nil {
		return db.Actor{}, fmt.Errorf("load api key actor: %w", err)
	}
	return actor, nil
}

func (a *Authenticator) authenticateHuman(ctx context.Context, token string) (db.Actor, error) {
	if a.verifier == nil {
		return db.Actor{}, fmt.Errorf("%w: human auth verifier not configured", domain.ErrUnauthenticated)
	}
	id, err := a.verifier.VerifyIDToken(ctx, token)
	if err != nil {
		return db.Actor{}, fmt.Errorf("%w: %v", domain.ErrUnauthenticated, err)
	}

	initialRole := db.ActorRoleClient
	if id.EmailVerified {
		if _, isAdmin := a.adminEmails[strings.ToLower(strings.TrimSpace(id.Email))]; isAdmin {
			initialRole = db.ActorRoleAdmin
		}
	}

	displayName := strings.TrimSpace(id.Name)
	if displayName == "" {
		displayName = id.UID
	}

	now := a.clock.Now().UTC()
	actor, err := db.New(a.pool).UpsertHumanActor(ctx, db.UpsertHumanActorParams{
		Role:        initialRole,
		DisplayName: displayName,
		Email:       id.Email,
		PhotoUrl:    id.PhotoURL,
		FirebaseUid: pgtype.Text{String: id.UID, Valid: true},
		CreatedAt:   db.Timestamptz(now),
	})
	if err != nil {
		return db.Actor{}, fmt.Errorf("upsert human actor: %w", err)
	}
	return actor, nil
}
