package scenarios_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/testkit"
)

func TestS0_FoundationSmoke(t *testing.T) {
	t.Parallel()

	api := testkit.NewAPI(t)

	health := api.Do(http.MethodGet, "/healthz", nil)
	if health.StatusCode != http.StatusOK {
		t.Fatalf("GET /healthz: expected 200, got %d (%s)", health.StatusCode, string(health.Body))
	}

	t1 := api.Do(http.MethodGet, "/v1/time", nil)
	if t1.StatusCode != http.StatusOK {
		t.Fatalf("GET /v1/time: expected 200, got %d", t1.StatusCode)
	}

	api.Clock.Advance(2 * time.Hour)

	t2 := api.Do(http.MethodGet, "/v1/time", nil)
	if t2.StatusCode != http.StatusOK {
		t.Fatalf("GET /v1/time after advance: expected 200, got %d", t2.StatusCode)
	}
}
