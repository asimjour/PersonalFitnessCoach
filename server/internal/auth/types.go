package auth

import (
	"context"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/db"
)

// Identity is the verified human identity extracted from a Firebase ID token or dev token.
type Identity struct {
	UID           string
	Email         string
	EmailVerified bool
	Name          string
	PhotoURL      string
}

// Verifier verifies human authentication tokens (Firebase ID tokens in prod/dev, dev tokens in local/test).
type Verifier interface {
	VerifyIDToken(ctx context.Context, token string) (Identity, error)
}

type actorCtxKey struct{}

// WithActor returns a context carrying the authenticated actor.
func WithActor(ctx context.Context, actor db.Actor) context.Context {
	return context.WithValue(ctx, actorCtxKey{}, actor)
}

// ActorFromContext extracts the authenticated actor from ctx.
func ActorFromContext(ctx context.Context) (db.Actor, bool) {
	a, ok := ctx.Value(actorCtxKey{}).(db.Actor)
	return a, ok
}
