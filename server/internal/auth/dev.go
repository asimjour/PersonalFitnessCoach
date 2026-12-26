package auth

import (
	"context"
	"fmt"
	"strings"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain"
)

// DevVerifier accepts tokens of the form "dev:<firebase_uid>:<email>" (and optional ":<name>").
// Enabled only when SPOTTER_DEV_AUTH=1 in local or test environments (docs/spec/02-architecture.md §2.4).
type DevVerifier struct{}

// VerifyIDToken parses a dev token into a verified Identity.
func (DevVerifier) VerifyIDToken(_ context.Context, token string) (Identity, error) {
	if !strings.HasPrefix(token, "dev:") {
		return Identity{}, fmt.Errorf("%w: invalid dev token prefix", domain.ErrUnauthenticated)
	}
	parts := strings.SplitN(token, ":", 4)
	if len(parts) < 3 {
		return Identity{}, fmt.Errorf("%w: malformed dev token", domain.ErrUnauthenticated)
	}
	uid := strings.TrimSpace(parts[1])
	email := strings.TrimSpace(parts[2])
	if uid == "" || email == "" || !strings.Contains(email, "@") {
		return Identity{}, fmt.Errorf("%w: dev token requires non-empty uid and valid email", domain.ErrUnauthenticated)
	}

	name := ""
	if len(parts) == 4 {
		name = strings.TrimSpace(parts[3])
	}
	if name == "" {
		name = strings.SplitN(email, "@", 2)[0]
	}

	return Identity{
		UID:           uid,
		Email:         email,
		EmailVerified: true,
		Name:          name,
	}, nil
}
