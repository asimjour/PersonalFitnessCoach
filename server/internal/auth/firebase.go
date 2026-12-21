package auth

import (
	"context"
	"fmt"
	"strings"

	firebase "firebase.google.com/go/v4"
	fbauth "firebase.google.com/go/v4/auth"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain"
)

// FirebaseVerifier verifies Firebase Authentication ID tokens (docs/spec/02-architecture.md §2.4).
type FirebaseVerifier struct {
	client *fbauth.Client
}

// NewFirebaseVerifier initializes a Firebase Auth client scoped to projectID.
func NewFirebaseVerifier(ctx context.Context, projectID string) (*FirebaseVerifier, error) {
	app, err := firebase.NewApp(ctx, &firebase.Config{ProjectID: projectID})
	if err != nil {
		return nil, fmt.Errorf("init firebase app: %w", err)
	}
	client, err := app.Auth(ctx)
	if err != nil {
		return nil, fmt.Errorf("init firebase auth client: %w", err)
	}
	return &FirebaseVerifier{client: client}, nil
}

// VerifyIDToken validates a Firebase ID token and extracts its identity claims.
func (v *FirebaseVerifier) VerifyIDToken(ctx context.Context, token string) (Identity, error) {
	parsed, err := v.client.VerifyIDToken(ctx, token)
	if err != nil {
		return Identity{}, fmt.Errorf("%w: verify firebase token: %v", domain.ErrUnauthenticated, err)
	}
	email, _ := parsed.Claims["email"].(string)
	name, _ := parsed.Claims["name"].(string)
	photo, _ := parsed.Claims["picture"].(string)
	if strings.TrimSpace(name) == "" {
		if email != "" {
			name = strings.SplitN(email, "@", 2)[0]
		} else {
			name = parsed.UID
		}
	}
	return Identity{
		UID:      parsed.UID,
		Email:    strings.TrimSpace(email),
		Name:     strings.TrimSpace(name),
		PhotoURL: strings.TrimSpace(photo),
	}, nil
}
