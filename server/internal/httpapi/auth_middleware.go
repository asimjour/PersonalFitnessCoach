package httpapi

import (
	"net/http"
	"strings"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/auth"
)

// requireAuth enforces R-A1 to R-A3 on all /v1 routes.
func requireAuth(authenticator *auth.Authenticator) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if authenticator == nil {
				WriteError(w, http.StatusUnauthorized, CodeUnauthenticated, "authentication required")
				return
			}
			header := r.Header.Get("Authorization")
			if header == "" {
				WriteError(w, http.StatusUnauthorized, CodeUnauthenticated, "missing Authorization header")
				return
			}
			parts := strings.SplitN(header, " ", 2)
			if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || strings.TrimSpace(parts[1]) == "" {
				WriteError(w, http.StatusUnauthorized, CodeUnauthenticated, "Authorization header must use Bearer token")
				return
			}

			actor, err := authenticator.Authenticate(r.Context(), parts[1])
			if err != nil {
				WriteError(w, http.StatusUnauthorized, CodeUnauthenticated, "invalid or revoked credentials")
				return
			}

			next.ServeHTTP(w, r.WithContext(auth.WithActor(r.Context(), actor)))
		})
	}
}
