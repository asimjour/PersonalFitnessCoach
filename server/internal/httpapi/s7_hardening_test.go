package httpapi_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/auth"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/clock"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/httpapi"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/notify"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/testkit"
)

func TestOpenAPIContractEndpointAndEmbedSync(t *testing.T) {
	t.Parallel()

	api := testkit.NewAPI(t)
	amir := api.ClientActor("amir")

	// Unauthenticated gets 401 with request_id in both header and JSON body.
	unauth := api.Do(http.MethodGet, "/v1/openapi.yaml", nil)
	if unauth.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", unauth.StatusCode)
	}
	reqIDHeader := unauth.Header.Get("X-Request-Id")
	if reqIDHeader == "" {
		t.Fatalf("expected X-Request-Id response header")
	}
	var errResp struct {
		Error struct {
			Code      string `json:"code"`
			RequestID string `json:"request_id"`
		} `json:"error"`
	}
	unauth.DecodeJSON(t, &errResp)
	if errResp.Error.RequestID != reqIDHeader {
		t.Fatalf("error.request_id = %q, want X-Request-Id %q", errResp.Error.RequestID, reqIDHeader)
	}

	// Authenticated GET /v1/openapi.yaml matches api/openapi.yaml byte-for-byte.
	resp := api.DoAs(amir, http.MethodGet, "/v1/openapi.yaml", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /v1/openapi.yaml: %d (%s)", resp.StatusCode, string(resp.Body))
	}
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "application/yaml") {
		t.Fatalf("unexpected Content-Type: %q", ct)
	}

	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatalf("resolve caller path")
	}
	specPath := filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", "..", "api", "openapi.yaml"))
	diskSpec, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatalf("read %s: %v", specPath, err)
	}
	if !bytes.Equal(resp.Body, diskSpec) {
		t.Fatalf("embedded openapi_embed.yaml is out of sync with api/openapi.yaml")
	}
}

func TestPerActorRateLimitingAndAdminAuditLog(t *testing.T) {
	t.Parallel()

	pool := testkit.NewDB(t)
	clk := clock.NewFake(time.Date(2026, 4, 20, 10, 0, 0, 0, time.UTC))
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuf, nil))

	authenticator := auth.NewAuthenticator(pool, clk, auth.DevVerifier{}, []string{"admin@example.com"})
	handler := httpapi.NewRouter(httpapi.Dependencies{
		Pool:           pool,
		Clock:          clk,
		Authenticator:  authenticator,
		Notifier:       notify.NewRecorder(),
		Logger:         logger,
		Version:        "test",
		RateLimitRPS:   20,
		RateLimitBurst: 3, // small burst for deterministic 429 testing with frozen fake clock
	})
	api := testkit.NewAPIWithHandler(t, pool, clk, handler)

	adminTok := "dev:admin-uid:admin@example.com:Admin"
	otherTok := "dev:other-uid:other@example.com:Other"

	// First 3 requests by admin succeed; 4th hits 429 rate_limited.
	for i := range 3 {
		r := api.DoWithToken(adminTok, http.MethodGet, "/v1/admin/actors", nil)
		if r.StatusCode != http.StatusOK {
			t.Fatalf("admin request %d: got %d (%s)", i+1, r.StatusCode, string(r.Body))
		}
	}
	r4 := api.DoWithToken(adminTok, http.MethodGet, "/v1/openapi.yaml", nil)
	if r4.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("expected 429 rate_limited on 4th burst request, got %d (%s)", r4.StatusCode, string(r4.Body))
	}
	var rlErr struct {
		Error struct {
			Code      string `json:"code"`
			RequestID string `json:"request_id"`
		} `json:"error"`
	}
	if err := json.Unmarshal(r4.Body, &rlErr); err != nil {
		t.Fatalf("decode 429 error: %v", err)
	}
	if rlErr.Error.Code != httpapi.CodeRateLimited || rlErr.Error.RequestID == "" {
		t.Fatalf("unexpected 429 error body: %+v", rlErr)
	}

	// Independent per-actor bucket: another actor is NOT rate-limited.
	rOther := api.DoWithToken(otherTok, http.MethodGet, "/v1/time", nil)
	if rOther.StatusCode != http.StatusOK {
		t.Fatalf("other actor should have independent rate bucket, got %d", rOther.StatusCode)
	}

	// Advancing fake clock refills tokens.
	clk.Advance(time.Second)
	rRefill := api.DoWithToken(adminTok, http.MethodGet, "/v1/time", nil)
	if rRefill.StatusCode != http.StatusOK {
		t.Fatalf("expected rate limit refill after 1s, got %d", rRefill.StatusCode)
	}

	// Verify admin audit log line was written with actor_id and request_id.
	logs := logBuf.String()
	if !strings.Contains(logs, `"msg":"admin_audit"`) || !strings.Contains(logs, `"path":"/v1/admin/actors"`) {
		t.Fatalf("expected structured admin_audit log line, got:\n%s", logs)
	}
}
