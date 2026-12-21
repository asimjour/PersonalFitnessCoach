package testkit

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/gorillamux"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/clock"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/httpapi"
)

// API wraps a live httptest server backed by a fresh Postgres database, fake clock,
// and an OpenAPI response validator.
type API struct {
	T      *testing.T
	Pool   *pgxpool.Pool
	Clock  *clock.Fake
	Server *httptest.Server
	Client *http.Client
	Router routers.Router
}

// Response captures an HTTP response body for assertions and OpenAPI validation.
type Response struct {
	StatusCode int
	Header     http.Header
	Body       []byte
}

// DecodeJSON unmarshals the response body into dst, failing the test on error.
func (r *Response) DecodeJSON(t *testing.T, dst any) {
	t.Helper()
	if err := json.Unmarshal(r.Body, dst); err != nil {
		t.Fatalf("unmarshal response JSON (%s): %v", string(r.Body), err)
	}
}

// NewAPI constructs an isolated API test harness with a migrated Postgres DB,
// fake clock, and OpenAPI validator wired against api/openapi.yaml.
func NewAPI(t *testing.T) *API {
	t.Helper()
	pool := NewDB(t)
	clk := clock.NewFake(time.Date(2026, 1, 15, 10, 0, 0, 0, time.UTC))
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))

	handler := httpapi.NewRouter(httpapi.Dependencies{
		Pool:    pool,
		Clock:   clk,
		Logger:  logger,
		Version: "test",
	})
	return NewAPIWithHandler(t, pool, clk, handler)
}

// NewAPIWithHandler constructs an API harness around a custom http.Handler (for error-path tests).
func NewAPIWithHandler(t *testing.T, pool *pgxpool.Pool, clk *clock.Fake, handler http.Handler) *API {
	t.Helper()

	router := LoadOpenAPIRouter(t)
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	return &API{
		T:      t,
		Pool:   pool,
		Clock:  clk,
		Server: srv,
		Client: srv.Client(),
		Router: router,
	}
}

// LoadOpenAPIRouter loads and validates api/openapi.yaml for kin-openapi response checks.
func LoadOpenAPIRouter(t *testing.T) routers.Router {
	t.Helper()

	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatalf("resolve caller path for openapi.yaml")
	}
	specPath := filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", "..", "api", "openapi.yaml"))

	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromFile(specPath)
	if err != nil {
		t.Fatalf("load openapi spec %s: %v", specPath, err)
	}
	// Clear servers so route matching works against httptest ephemeral localhost URLs.
	doc.Servers = nil
	if err := doc.Validate(loader.Context); err != nil {
		t.Fatalf("validate openapi spec %s: %v", specPath, err)
	}
	router, err := gorillamux.NewRouter(doc)
	if err != nil {
		t.Fatalf("build openapi router: %v", err)
	}
	return router
}

// Do sends a request and validates the response against api/openapi.yaml.
func (a *API) Do(method, path string, body any) *Response {
	a.T.Helper()
	return a.do(method, path, body, true)
}

// DoRaw sends a request without OpenAPI route validation (for undocumented routes like 404 tests).
func (a *API) DoRaw(method, path string, body any) *Response {
	a.T.Helper()
	return a.do(method, path, body, false)
}

func (a *API) do(method, path string, body any, validate bool) *Response {
	a.T.Helper()

	var reqBytes []byte
	if body != nil {
		var err error
		reqBytes, err = json.Marshal(body)
		if err != nil {
			a.T.Fatalf("marshal request body: %v", err)
		}
	}

	req, err := http.NewRequestWithContext(context.Background(), method, a.Server.URL+path, bytes.NewReader(reqBytes))
	if err != nil {
		a.T.Fatalf("create request %s %s: %v", method, path, err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := a.Client.Do(req)
	if err != nil {
		a.T.Fatalf("execute request %s %s: %v", method, path, err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		a.T.Fatalf("read response body: %v", err)
	}

	if validate {
		validateReq, err := http.NewRequest(method, a.Server.URL+path, bytes.NewReader(reqBytes))
		if err != nil {
			a.T.Fatalf("build validation request: %v", err)
		}
		if body != nil {
			validateReq.Header.Set("Content-Type", "application/json")
		}

		route, pathParams, err := a.Router.FindRoute(validateReq)
		if err != nil {
			a.T.Fatalf("openapi route lookup for %s %s: %v", method, path, err)
		}

		reqInput := &openapi3filter.RequestValidationInput{
			Request:    validateReq,
			PathParams: pathParams,
			Route:      route,
		}
		respInput := &openapi3filter.ResponseValidationInput{
			RequestValidationInput: reqInput,
			Status:                 resp.StatusCode,
			Header:                 resp.Header,
			Body:                   io.NopCloser(bytes.NewReader(respBytes)),
			Options: &openapi3filter.Options{
				IncludeResponseStatus: true,
			},
		}
		if err := openapi3filter.ValidateResponse(context.Background(), respInput); err != nil {
			a.T.Fatalf("openapi response validation failed for %s %s (status %d, body %s): %v",
				method, path, resp.StatusCode, string(respBytes), err)
		}
	}

	return &Response{
		StatusCode: resp.StatusCode,
		Header:     resp.Header.Clone(),
		Body:       respBytes,
	}
}
