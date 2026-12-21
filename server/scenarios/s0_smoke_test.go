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

	amir := api.ClientActor("smoke")
	t1 := api.DoAs(amir, http.MethodGet, "/v1/time", nil)
	if t1.StatusCode != http.StatusOK {
		t.Fatalf("GET /v1/time: expected 200, got %d (%s)", t1.StatusCode, string(t1.Body))
	}

	api.Clock.Advance(2 * time.Hour)

	t2 := api.DoAs(amir, http.MethodGet, "/v1/time", nil)
	if t2.StatusCode != http.StatusOK {
		t.Fatalf("GET /v1/time after advance: expected 200, got %d", t2.StatusCode)
	}
}
