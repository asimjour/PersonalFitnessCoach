# 02. Architecture

## 2.1 Overview
```
 future: phone app, coach web app      future: AI agents (external, any language)
                     \                        /
                      \---- HTTPS REST API ---/        CLI (cmd/spotter), tests, stub agent
                                 |
                      API server (Go, Cloud Run)
          ┌──────────────┬───────┴────────┬──────────────────┐
      Postgres       events table     Cloud Storage       timers
     (Cloud SQL)   (same database)      (videos)     (Cloud Scheduler → POST /internal/tick)
```

- **One service**, one binary (`server/cmd/api`), stateless, horizontally scalable on Cloud Run.
- **One API for every caller.** Future apps, AI agents, the CLI and tests all use the same `/v1` endpoints.
- **The events table is the backbone.** Every state change appends events in the same transaction. The event feed (`GET /v1/events`) serves app sync, agents and tests; a notification step turns events into push messages.
- **Server-side AI is strictly scoped to session proposals (`12-ai-proposals.md`).** Only `server/internal/ai` may import `google.golang.org/genai`, calling Gemini on Vertex AI using the service account's Application Default Credentials (no API keys, no other providers, no embeddings, no chat or agents inside the server). External agents remain separate processes authenticating with API keys via `/v1`.

## 2.2 Request flow
1. Middleware: request id, structured logging, panic recovery, 30 s default timeout (extended to 55 s on the AI session-proposal generate/regenerate endpoints to stay inside Firebase Hosting's 60 s rewrite ceiling), body limit.
2. Authentication middleware resolves the caller to an **actor** (see `04-domain-rules.md` §4.1). Unauthenticated requests get 401, except `/health` (and local alias `/healthz`).
3. The handler decodes and validates input, then calls a domain service.
4. The domain service checks access with `internal/access`, runs the rule inside a transaction, writes rows and events, and returns a result.
5. After the transaction commits, the notifier is invoked for events that map to push notifications (best effort; failures are logged, never fail the request).
6. The handler writes JSON.

## 2.3 Packages and dependencies
```
cmd/api        → config, db, auth, clock, storage, notify, httpapi
httpapi        → domain/*, auth, access
domain/*       → db (sqlc Queries), access, clock, storage, notify, events
access         → db
events         → db
db             → (pgx, goose, sqlc generated code)
```
Domain packages never import `httpapi` or `net/http`.

## 2.4 Interfaces with multiple implementations
| Interface | Production | Development and tests |
|---|---|---|
| `clock.Clock` (`Now() time.Time`) | real clock | `clock.Fake` (tests set and advance it); `clock.Controllable` (real time plus an offset stored in the database, adjustable by admins in local and dev only) |
| `auth.Verifier` | Firebase ID tokens | dev tokens `dev:<firebase_uid>:<email>` when `SPOTTER_DEV_AUTH=1` (refuse to start with this outside `SPOTTER_ENV=local` or `test`) |
| `storage.Store` (signed upload URL, signed download URL, object info, delete) | Google Cloud Storage, private bucket | local disk under a temp folder, with `PUT`/`GET` served by the API under `/dev-storage/` when `SPOTTER_ENV=local` |
| `notify.Notifier` (send to an actor's devices) | Firebase Cloud Messaging | `notify.Recorder` that stores messages for assertions; `notify.Log` that only logs |
| `ai.Proposer` (draft a proposed training session) | Vertex AI Gemini via `google.golang.org/genai` (`BackendVertexAI`, ADC) when `GEMINI_ENABLED=1` | `ai.FakeProposer` (deterministic, zero network calls) used in tests, CI, and `make run` when `GEMINI_ENABLED=0` |

## 2.5 Configuration (environment variables)
| Variable | Meaning | Default |
|---|---|---|
| `PORT` | HTTP port | `8080` |
| `DATABASE_URL` | Postgres connection string | required |
| `SPOTTER_ENV` | `local`, `test`, `dev` or `prod` | `local` |
| `SPOTTER_VERSION` | build version (git SHA) | `dev` |
| `FIREBASE_PROJECT_ID` | project whose ID tokens are accepted | required unless dev auth |
| `SPOTTER_DEV_AUTH` | `1` enables dev tokens | off |
| `SPOTTER_CONTROLLABLE_CLOCK` | `1` enables the admin clock endpoints | off; refuse in `prod` |
| `VIDEO_BUCKET` | GCS bucket name | required in `dev`/`prod` |
| `TICK_SECRET` | shared secret required in the `X-Tick-Secret` header of `/internal/tick` | required in `dev`/`prod` |
| `PUBLIC_URL` | base URL used in invitation links | `http://localhost:5173` |
| `SPOTTER_ADMIN_EMAILS` | comma-separated human emails granted `admin` role on sign-in (R-R5) | empty (`make run` defaults to `admin@example.com`) |
| `GEMINI_ENABLED` | `1` enables real Vertex AI calls via `google.golang.org/genai`; `0` uses deterministic `FakeProposer` | `0` |
| `GEMINI_PROJECT` | GCP project ID passed to `genai.BackendVertexAI` (falls back to `FIREBASE_PROJECT_ID` / `GOOGLE_CLOUD_PROJECT`) | `FIREBASE_PROJECT_ID` |
| `GEMINI_MODEL` | Vertex AI Gemini model ID for session proposals | `gemini-3.8-flash` |
| `GEMINI_LOCATION` | Vertex AI endpoint location (`us` multi-region so ML processing stays in the US) | `us` |
| `AI_MAX_OPEN_PROPOSALS` | max open (`status = 'proposed'`) proposals per coaching link (R-AI8) | `3` |
| `AI_MAX_DAILY_PROPOSALS_PER_COACH` | max proposal/regenerate calls per coach per UTC day (R-AI8) | `50` |

## 2.6 Time
All rules read time from `clock.Clock`. Store all timestamps as `timestamptz` in UTC. Each actor has an IANA `timezone` (default `UTC`) used only for the daily briefing time.

## 2.7 Deployment
See `09-infra.md`. Migrations run at server startup. Cloud Scheduler calls `/internal/tick` every 15 minutes.
