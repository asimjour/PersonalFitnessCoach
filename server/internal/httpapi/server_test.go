package httpapi_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/clock"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/httpapi"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/testkit"
)

type failingPinger struct{}

func (failingPinger) Ping(context.Context) error {
	return errors.New("connection refused")
}

func TestHealthzAndTime(t *testing.T) {
	t.Parallel()

	api := testkit.NewAPI(t)

	t.Run("GET /healthz ok", func(t *testing.T) {
		resp := api.Do(http.MethodGet, "/healthz", nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d (%s)", resp.StatusCode, string(resp.Body))
		}
		var body struct {
			Status  string `json:"status"`
			Version string `json:"version"`
		}
		resp.DecodeJSON(t, &body)
		if body.Status != "ok" || body.Version != "test" {
			t.Fatalf("unexpected healthz response: %+v", body)
		}
		if resp.Header.Get("X-Request-Id") == "" {
			t.Fatalf("expected X-Request-Id header")
		}
	})

	t.Run("GET /health alias ok", func(t *testing.T) {
		resp := api.Do(http.MethodGet, "/health", nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d (%s)", resp.StatusCode, string(resp.Body))
		}
		var body struct {
			Status  string `json:"status"`
			Version string `json:"version"`
		}
		resp.DecodeJSON(t, &body)
		if body.Status != "ok" || body.Version != "test" {
			t.Fatalf("unexpected health response: %+v", body)
		}
	})

	t.Run("GET /v1/time requires auth and follows fake clock", func(t *testing.T) {
		unauth := api.Do(http.MethodGet, "/v1/time", nil)
		if unauth.StatusCode != http.StatusUnauthorized {
			t.Fatalf("expected 401 without token, got %d", unauth.StatusCode)
		}

		client := api.ClientActor("timeuser")
		resp := api.DoAs(client, http.MethodGet, "/v1/time", nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200, got %d (%s)", resp.StatusCode, string(resp.Body))
		}
		var body struct {
			Now string `json:"now"`
		}
		resp.DecodeJSON(t, &body)
		if body.Now != "2026-01-15T10:00:00Z" {
			t.Fatalf("expected 2026-01-15T10:00:00Z, got %q", body.Now)
		}

		api.Clock.Advance(24 * time.Hour)
		resp = api.DoAs(client, http.MethodGet, "/v1/time", nil)
		resp.DecodeJSON(t, &body)
		if body.Now != "2026-01-16T10:00:00Z" {
			t.Fatalf("expected 2026-01-16T10:00:00Z after advance, got %q", body.Now)
		}
	})

	t.Run("unknown route returns JSON 404", func(t *testing.T) {
		resp := api.DoRaw(http.MethodGet, "/does-not-exist", nil)
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("expected 404, got %d", resp.StatusCode)
		}
		var body httpapi.ErrorResponse
		resp.DecodeJSON(t, &body)
		if body.Error.Code != httpapi.CodeNotFound {
			t.Fatalf("expected code %q, got %q", httpapi.CodeNotFound, body.Error.Code)
		}
	})
}

func TestHealthzUnreachableDB(t *testing.T) {
	t.Parallel()

	clk := clock.NewFake(time.Date(2026, 1, 15, 10, 0, 0, 0, time.UTC))
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	handler := httpapi.NewRouter(httpapi.Dependencies{
		Pinger:  failingPinger{},
		Clock:   clk,
		Logger:  logger,
		Version: "test",
	})
	api := testkit.NewAPIWithHandler(t, nil, clk, handler)

	resp := api.Do(http.MethodGet, "/healthz", nil)
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d (%s)", resp.StatusCode, string(resp.Body))
	}
	var body httpapi.ErrorResponse
	resp.DecodeJSON(t, &body)
	if body.Error.Code != httpapi.CodeInternal {
		t.Fatalf("expected code %q, got %q", httpapi.CodeInternal, body.Error.Code)
	}
}

func TestDecodeJSONStrictness(t *testing.T) {
	t.Parallel()

	type sample struct {
		Name string `json:"name"`
	}

	tests := []struct {
		name       string
		body       []byte
		wantStatus int
		wantCode   string
	}{
		{
			name:       "valid payload",
			body:       []byte(`{"name":"spotter"}`),
			wantStatus: http.StatusOK,
		},
		{
			name:       "unknown field rejected with 400",
			body:       []byte(`{"name":"spotter","extra":1}`),
			wantStatus: http.StatusBadRequest,
			wantCode:   httpapi.CodeBadRequest,
		},
		{
			name:       "trailing json rejected with 400",
			body:       []byte(`{"name":"a"}{"name":"b"}`),
			wantStatus: http.StatusBadRequest,
			wantCode:   httpapi.CodeBadRequest,
		},
		{
			name:       "body over 1 MiB rejected with 413",
			body:       []byte(`{"name":"` + strings.Repeat("a", int(httpapi.MaxBodyBytes)+10) + `"}`),
			wantStatus: http.StatusRequestEntityTooLarge,
			wantCode:   httpapi.CodeTooLarge,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			req := httptest.NewRequest(http.MethodPost, "/test", bytes.NewReader(tc.body))
			rec := httptest.NewRecorder()
			var dst sample
			err := httpapi.DecodeJSON(rec, req, &dst)
			if tc.wantStatus == http.StatusOK {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected error, got nil")
			}
			if rec.Code != tc.wantStatus {
				t.Fatalf("expected status %d, got %d (%s)", tc.wantStatus, rec.Code, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), tc.wantCode) {
				t.Fatalf("expected code %q in body %s", tc.wantCode, rec.Body.String())
			}
		})
	}
}
