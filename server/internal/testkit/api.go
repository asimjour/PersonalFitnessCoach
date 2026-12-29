package testkit

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/gorillamux"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/asimjour/PersonalFitnessCoach/server/internal/ai"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/auth"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/clock"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/domain/events"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/httpapi"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/notify"
	"github.com/asimjour/PersonalFitnessCoach/server/internal/storage"
)

// TestActor represents a provisioned actor and its Bearer token in API tests.
type TestActor struct {
	ID          string
	Token       string
	KeyID       string
	DisplayName string
	Email       string
}

// API wraps a live httptest server backed by a fresh Postgres database, fake clock,
// dev authentication, and an OpenAPI response validator.
type API struct {
	T          *testing.T
	Pool       *pgxpool.Pool
	Clock      *clock.Fake
	Notifier   *notify.Recorder
	Storage    *storage.Local
	TickSecret string
	Server     *httptest.Server
	Client     *http.Client
	Router     routers.Router

	admin *TestActor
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

// APIOptions configures optional overrides for NewAPIWithOptions.
type APIOptions struct {
	ControllableClock           bool
	Proposer                    ai.Proposer
	AIMaxOpenProposals          int
	AIMaxDailyProposalsPerCoach int
	TimeoutFunc                 httpapi.TimeoutFunc
}

// NewAPI constructs an isolated API test harness with a migrated Postgres DB,
// fake clock, dev auth verifier, and OpenAPI validator wired against api/openapi.yaml.
func NewAPI(t *testing.T) *API {
	t.Helper()
	return NewAPIWithOptions(t, APIOptions{})
}

// NewAPIWithControllableClock constructs an API test harness with the DB-backed controllable clock enabled.
func NewAPIWithControllableClock(t *testing.T) *API {
	t.Helper()
	return NewAPIWithOptions(t, APIOptions{ControllableClock: true})
}

// NewAPIWithOptions constructs an isolated API test harness with custom test options.
func NewAPIWithOptions(t *testing.T, opts APIOptions) *API {
	t.Helper()
	pool := NewDB(t)
	fakeClk := clock.NewFake(time.Date(2026, 1, 15, 10, 0, 0, 0, time.UTC))
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))

	var clk clock.Clock = fakeClk
	var ctrl *clock.Controllable
	if opts.ControllableClock {
		ctrl = clock.NewControllable(fakeClk, pool, logger)
		clk = ctrl
	}

	recorder := notify.NewRecorder()
	localStore, err := storage.NewLocal(t.TempDir(), "", clk)
	if err != nil {
		t.Fatalf("create local storage for test api: %v", err)
	}
	const testTickSecret = "test-tick-secret"
	authenticator := auth.NewAuthenticator(pool, clk, auth.DevVerifier{}, []string{"admin@example.com"})
	handler := httpapi.NewRouter(httpapi.Dependencies{
		Pool:                        pool,
		Clock:                       clk,
		ControllableClock:           ctrl,
		Authenticator:               authenticator,
		Notifier:                    recorder,
		Store:                       localStore,
		LocalStorage:                localStore,
		Logger:                      logger,
		Version:                     "test",
		PublicURL:                   "https://spotter.test",
		TickSecret:                  testTickSecret,
		RateLimitBurst:              10000,
		Proposer:                    opts.Proposer,
		AIMaxOpenProposals:          opts.AIMaxOpenProposals,
		AIMaxDailyProposalsPerCoach: opts.AIMaxDailyProposalsPerCoach,
		TimeoutFunc:                 opts.TimeoutFunc,
	})
	api := NewAPIWithHandler(t, pool, fakeClk, handler)
	localStore.SetBaseURL(api.Server.URL)
	api.Notifier = recorder
	api.Storage = localStore
	api.TickSecret = testTickSecret
	return api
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

// Admin signs in and returns the test harness's admin actor.
func (a *API) Admin() TestActor {
	a.T.Helper()
	if a.admin != nil {
		return *a.admin
	}
	tok := "dev:admin-uid:admin@example.com:Admin"
	resp := a.DoWithToken(tok, http.MethodGet, "/v1/me", nil)
	if resp.StatusCode != http.StatusOK {
		a.T.Fatalf("bootstrap admin: status %d (%s)", resp.StatusCode, string(resp.Body))
	}
	var me struct {
		Actor struct {
			ID          string `json:"id"`
			DisplayName string `json:"display_name"`
			Email       string `json:"email"`
		} `json:"actor"`
	}
	resp.DecodeJSON(a.T, &me)
	act := TestActor{
		ID:          me.Actor.ID,
		Token:       tok,
		DisplayName: me.Actor.DisplayName,
		Email:       me.Actor.Email,
	}
	a.admin = &act
	return act
}

// Client signs in a new human client with a dev token.
func (a *API) ClientActor(handle string) TestActor {
	a.T.Helper()
	email := fmt.Sprintf("%s@example.com", handle)
	tok := fmt.Sprintf("dev:%s-uid:%s:%s", handle, email, handle)
	resp := a.DoWithToken(tok, http.MethodGet, "/v1/me", nil)
	if resp.StatusCode != http.StatusOK {
		a.T.Fatalf("create client %s: status %d (%s)", handle, resp.StatusCode, string(resp.Body))
	}
	var me struct {
		Actor struct {
			ID          string `json:"id"`
			DisplayName string `json:"display_name"`
			Email       string `json:"email"`
		} `json:"actor"`
	}
	resp.DecodeJSON(a.T, &me)
	return TestActor{
		ID:          me.Actor.ID,
		Token:       tok,
		DisplayName: me.Actor.DisplayName,
		Email:       me.Actor.Email,
	}
}

// HumanCoach creates a human actor and promotes them to coach via the admin API.
func (a *API) HumanCoach(handle string) TestActor {
	a.T.Helper()
	c := a.ClientActor(handle)
	admin := a.Admin()
	resp := a.DoAs(admin, http.MethodPost, "/v1/admin/actors/"+c.ID+"/role", map[string]string{"role": "coach"})
	if resp.StatusCode != http.StatusOK {
		a.T.Fatalf("promote human coach %s: status %d (%s)", handle, resp.StatusCode, string(resp.Body))
	}
	return c
}

// AICoach creates an AI coach agent and assigns supervisor (if supervisor.ID != "").
func (a *API) AICoach(name string, supervisor *TestActor) TestActor {
	a.T.Helper()
	admin := a.Admin()
	resp := a.DoAs(admin, http.MethodPost, "/v1/admin/agents", map[string]any{
		"display_name": name,
		"role":         "coach",
		"bio":          "AI fitness coach",
		"specialties":  []string{"strength"},
	})
	if resp.StatusCode != http.StatusCreated {
		a.T.Fatalf("create AI coach %s: status %d (%s)", name, resp.StatusCode, string(resp.Body))
	}
	var created struct {
		Actor struct {
			ID          string `json:"id"`
			DisplayName string `json:"display_name"`
		} `json:"actor"`
		APIKey struct {
			ID  string `json:"id"`
			Key string `json:"key"`
		} `json:"api_key"`
	}
	resp.DecodeJSON(a.T, &created)

	if supervisor != nil {
		supResp := a.DoAs(admin, http.MethodPut, "/v1/admin/coaches/"+created.Actor.ID+"/supervisor", map[string]string{
			"supervisor_id": supervisor.ID,
		})
		if supResp.StatusCode != http.StatusOK {
			a.T.Fatalf("set supervisor for %s: status %d (%s)", name, supResp.StatusCode, string(supResp.Body))
		}
	}

	return TestActor{
		ID:          created.Actor.ID,
		Token:       created.APIKey.Key,
		KeyID:       created.APIKey.ID,
		DisplayName: created.Actor.DisplayName,
	}
}

// Assistant creates an assistant agent (role=none) and links it to coach.
func (a *API) Assistant(name string, coach TestActor) TestActor {
	a.T.Helper()
	admin := a.Admin()
	resp := a.DoAs(admin, http.MethodPost, "/v1/admin/agents", map[string]any{
		"display_name": name,
		"role":         "none",
	})
	if resp.StatusCode != http.StatusCreated {
		a.T.Fatalf("create assistant %s: status %d (%s)", name, resp.StatusCode, string(resp.Body))
	}
	var created struct {
		Actor struct {
			ID          string `json:"id"`
			DisplayName string `json:"display_name"`
		} `json:"actor"`
		APIKey struct {
			ID  string `json:"id"`
			Key string `json:"key"`
		} `json:"api_key"`
	}
	resp.DecodeJSON(a.T, &created)

	linkResp := a.DoAs(admin, http.MethodPost, "/v1/admin/assistants", map[string]string{
		"assistant_id": created.Actor.ID,
		"coach_id":     coach.ID,
	})
	if linkResp.StatusCode != http.StatusCreated {
		a.T.Fatalf("link assistant %s: status %d (%s)", name, linkResp.StatusCode, string(linkResp.Body))
	}

	return TestActor{
		ID:          created.Actor.ID,
		Token:       created.APIKey.Key,
		KeyID:       created.APIKey.ID,
		DisplayName: created.Actor.DisplayName,
	}
}

// Events reads the event feed for actor starting after cursor (T-3).
func (a *API) Events(actor TestActor, after string) events.FeedPage {
	a.T.Helper()
	path := "/v1/events"
	if after != "" {
		path += "?after=" + url.QueryEscape(after)
	}
	resp := a.DoAs(actor, http.MethodGet, path, nil)
	if resp.StatusCode != http.StatusOK {
		a.T.Fatalf("GET %s: expected 200, got %d (%s)", path, resp.StatusCode, string(resp.Body))
	}
	var page events.FeedPage
	resp.DecodeJSON(a.T, &page)
	return page
}

// Do sends an unauthenticated request and validates the response against api/openapi.yaml.
func (a *API) Do(method, path string, body any) *Response {
	a.T.Helper()
	return a.do(method, path, "", nil, body, true)
}

// DoAs sends an authenticated request as actor and validates the response against api/openapi.yaml.
func (a *API) DoAs(actor TestActor, method, path string, body any) *Response {
	a.T.Helper()
	return a.do(method, path, actor.Token, nil, body, true)
}

// DoAsWithHeaders sends an authenticated request with custom headers and validates the response against api/openapi.yaml.
func (a *API) DoAsWithHeaders(actor TestActor, method, path string, headers map[string]string, body any) *Response {
	a.T.Helper()
	return a.do(method, path, actor.Token, headers, body, true)
}

// DoWithToken sends a request with an explicit Bearer token and validates the response against api/openapi.yaml.
func (a *API) DoWithToken(token, method, path string, body any) *Response {
	a.T.Helper()
	return a.do(method, path, token, nil, body, true)
}

// DoRaw sends a request without OpenAPI route validation (for undocumented routes like 404 tests).
func (a *API) DoRaw(method, path string, body any) *Response {
	a.T.Helper()
	return a.do(method, path, "", nil, body, false)
}

// Tick invokes POST /internal/tick with the test harness's X-Tick-Secret and validates against OpenAPI.
func (a *API) Tick() *Response {
	a.T.Helper()
	return a.do(http.MethodPost, "/internal/tick", "", map[string]string{"X-Tick-Secret": a.TickSecret}, nil, true)
}

func (a *API) do(method, path, bearerToken string, headers map[string]string, body any, validate bool) *Response {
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
	if bearerToken != "" {
		req.Header.Set("Authorization", "Bearer "+bearerToken)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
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
		if bearerToken != "" {
			validateReq.Header.Set("Authorization", "Bearer "+bearerToken)
		}
		for k, v := range headers {
			validateReq.Header.Set(k, v)
		}

		route, pathParams, err := a.Router.FindRoute(validateReq)
		if err != nil {
			a.T.Fatalf("openapi route lookup for %s %s: %v", method, path, err)
		}

		reqInput := &openapi3filter.RequestValidationInput{
			Request:    validateReq,
			PathParams: pathParams,
			Route:      route,
			Options: &openapi3filter.Options{
				AuthenticationFunc: openapi3filter.NoopAuthenticationFunc,
			},
		}
		respInput := &openapi3filter.ResponseValidationInput{
			RequestValidationInput: reqInput,
			Status:                 resp.StatusCode,
			Header:                 resp.Header,
			Body:                   io.NopCloser(bytes.NewReader(respBytes)),
			Options: &openapi3filter.Options{
				IncludeResponseStatus: true,
				AuthenticationFunc:    openapi3filter.NoopAuthenticationFunc,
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
