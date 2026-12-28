# Spotter 24/7: instructions for the coding agent

You are building the **server** and the **web app** of Spotter 24/7, a fitness coaching platform. Clients follow training plans from a coach, log workouts, share videos and chat. A coach can be a **human** or an **AI agent**. Video feedback (timestamped comments on a user's training video) is the core feature.

Read this file fully before every task. The detailed specification lives in `docs/spec/`. Read the spec files named for a task before writing code for it.

## 1. Scope

### Build
- A Go HTTP API server, its Postgres schema, background timers, tests, a command-line client, demo seed data, and Google Cloud deployment.
- The **web app** in `web/`: one React app with a member view (phone browser) and a coach view (laptop), as specified in `docs/spec/10-web-app.md` and built in the order of `docs/spec/11-web-milestones.md`. Start a web milestone only when the server milestones it depends on are done.

### Do NOT build (out of scope until the owner says otherwise)
- **No other client apps.** No Android or iOS app, and no UI outside `web/` (no server-rendered HTML or templates in the Go server).
- In the web app: no offline outbox, no service worker, no background upload, no browser push notifications (see `docs/spec/10-web-app.md` §10.2).
- **AI in the server is limited to session proposals (`docs/spec/12-ai-proposals.md`).** Only `server/internal/ai` may import an LLM SDK, and only the Google Gen AI SDK for Go (`google.golang.org/genai`) calling Gemini on Vertex AI with the service account's credentials. No API keys, no other providers, no embeddings, no chat or agents inside the server. AI output is never shown to a member until a human coach has reviewed it and added it to the queue. External agents (API keys, event feed, drafts) stay as they are.
- No payments, subscriptions or billing.
- No automatic splitting of whole-session videos into clips (planned for later).
- No WebSockets or real-time push to apps. Apps poll the event feed; push notifications go through Firebase Cloud Messaging.

If a task seems to need anything on this list, stop and ask the owner instead of building it.

## 2. Product principles (they shape every design choice)
1. **Server first, thin clients.** All business rules live on the server. The web app and future apps only display what the API returns and send what the user does. Never push a rule onto a client.
2. **Testable on its own.** Every feature must be usable and tested through the API, with no app. The web app is tested end to end against the real server.
3. **Humans and AI agents are both actors.** They use the same API and the same permission checks. Never add an endpoint only one kind can use, except admin endpoints.
4. **Transparency.** Every piece of user-visible content records who wrote it and whether AI was involved (see provenance in `docs/spec/04-domain-rules.md`).
5. **Offline-friendly.** Records created by a client device carry device-generated UUIDs, and creating them must be idempotent.

## 3. Tech stack (fixed; do not substitute)
| Concern | Choice |
|---|---|
| Language | Go (latest stable, 1.25 or newer) |
| HTTP router | `github.com/go-chi/chi/v5` |
| Database | PostgreSQL 16 |
| DB driver | `github.com/jackc/pgx/v5` (pgxpool) |
| Queries | `sqlc` generating Go from SQL in `server/internal/db/queries/*.sql` |
| Migrations | `github.com/pressly/goose/v3`, SQL files embedded in the binary, applied at startup |
| API contract | OpenAPI 3.1 in `api/openapi.yaml`, hand-written and kept in sync |
| Contract checks | `github.com/getkin/kin-openapi` validates every API test response against `api/openapi.yaml` |
| Human sign-in | Firebase Authentication ID tokens, verified with `firebase.google.com/go/v4` |
| Agent sign-in | API keys (see `docs/spec/04-domain-rules.md`) |
| Video storage | Google Cloud Storage with signed URLs, behind an interface with a local-disk implementation for development and tests |
| Push | Firebase Cloud Messaging behind an interface, with a recording fake for tests |
| Logging | `log/slog`, JSON output |
| Config | Environment variables only |
| Hosting | Google Cloud Run + Cloud SQL + Cloud Scheduler + Secret Manager, region `us-central1` |
| CI | GitHub Actions |
| Web app | TypeScript + React + Vite, hosted on Firebase Hosting; full list in `docs/spec/10-web-app.md` §10.3 |

Add another dependency only when the standard library cannot reasonably do the job, and name it in the pull request description.

## 4. Repository layout
```
AGENTS.md                  this file
.agents/rules/             extra rules for specific files
docs/spec/                 the specification (source of truth)
api/openapi.yaml           API contract
server/
  cmd/api/                 HTTP server entry point
  cmd/spotter/             command-line client (talks to the API over HTTP)
  cmd/stubagent/           scripted test agent (no AI)
  internal/config/         env config
  internal/clock/          Clock interface, real + fake + controllable
  internal/db/             pool, migrations (migrations/*.sql), sqlc queries and generated code
  internal/auth/           Firebase + API key + dev token verification
  internal/access/         the single access-control check
  internal/domain/...      business rules, one package per area (actors, plans, logging, drafts, escalations, videos, chat, meetings, briefing, events)
  internal/httpapi/        handlers, middleware, error mapping
  internal/storage/        video storage interface + GCS + local
  internal/notify/         push interface + FCM + fake
  internal/testkit/        test database, fake clock, API test client, scenario helpers
infra/                     Google Cloud setup script and docs
web/                       the web app (layout in docs/spec/10-web-app.md §10.4)
docker-compose.yml         local Postgres
Makefile                   common commands
```

## 5. How to work
1. Work **one milestone at a time**, in the order in `docs/spec/08-milestones.md` (server) and `docs/spec/11-web-milestones.md` (web). Do not start the next milestone until the current one meets its acceptance criteria.
2. For each task: read the relevant spec files, write or update the migration, then queries, then domain logic, then handlers, then `api/openapi.yaml`, then tests.
3. **Business rules go in `internal/domain`**, never in handlers. Handlers parse input, call the domain, and write output.
4. **Every state change writes its events in the same database transaction** (see `docs/spec/06-events.md`). A change without its event is a bug.
5. **Every read and write goes through `internal/access`.** Never query another actor's data without the access check.
6. **Never call `time.Now()` in domain code.** Use the injected `clock.Clock`.
7. Keep `api/openapi.yaml` in sync in the same change as the handler. API tests validate responses against it, so drift fails the build.
8. Run `make check` (format, vet, lint, tests) before you say a task is done, plus `make web-check` and `make web-e2e` when `web/` or `api/openapi.yaml` changed. Show their output.
   For web work, step 2 becomes: read the spec sections the milestone names, add any missing server support first (with its spec change and tests), regenerate API types, then build screens, then component tests, then the Playwright journeys.
9. If the spec is ambiguous or contradicts itself, **ask the owner**. Do not guess on business rules. State any assumption you make in the pull request description.
10. Use small, focused commits with clear messages. One pull request per milestone (or per part of a large milestone).

## 6. Definition of done (every task)
- `make check` passes: `gofmt`, `go vet`, `staticcheck`, all tests including database tests.
- For web work: `make web-check` and `make web-e2e` pass, and the milestone's journeys (`J-n`) pass at the viewports in `docs/spec/10-web-app.md` WT-1.
- New behavior has tests: unit tests for rules, API tests for endpoints, and scenario tests where the milestone lists them.
- `api/openapi.yaml` describes every new or changed endpoint.
- Migrations apply cleanly on an empty database and have a working `Down`.
- No `TODO` left without an explanation.
- The milestone's acceptance criteria in `docs/spec/08-milestones.md` are met.

## 7. Spec index (read before working on the area)
| File | Read before working on |
|---|---|
| `docs/spec/01-product.md` | Anything, the first time |
| `docs/spec/02-architecture.md` | Project setup, packages, infrastructure |
| `docs/spec/03-data-model.md` | Migrations, queries |
| `docs/spec/04-domain-rules.md` | Any business rule: access, queue, drafts, escalations, provenance |
| `docs/spec/05-api.md` | Handlers and `api/openapi.yaml` |
| `docs/spec/06-events.md` | Anything that changes state; the event feed |
| `docs/spec/07-testing.md` | Tests, the stub agent, the CLI, seed data |
| `docs/spec/08-milestones.md` | Planning; what to build next and when it is done |
| `docs/spec/09-infra.md` | Deployment, Google Cloud, CI |
| `docs/spec/10-web-app.md` | Anything in `web/` |
| `docs/spec/11-web-milestones.md` | Planning web work; what to build next and when it is done |
| `docs/spec/12-ai-proposals.md` | AI session proposals (`server/internal/ai`, consent, instructions, lifecycle, limits) |
