# 08. Milestones (server only)

Build in this order. Each milestone is one pull request (or a few), ends with `make check` green in CI, and its acceptance criteria met. Do not start a milestone before the previous one is done. **No app code and no AI logic in these milestones** (see `AGENTS.md` §1). The web app has its own milestones in `11-web-milestones.md`, each listing the server milestones it needs.

---

## S0. Foundations
**Build**
- Repository layout from `AGENTS.md` §4, Go module `server/`, `docker-compose.yml` with Postgres 16, `Makefile` targets from `07-testing.md` §7.6.
- `cmd/api`: config (`02-architecture.md` §2.5), slog JSON logging, chi router with middleware (§2.2), graceful shutdown, `GET /healthz`, `GET /v1/time`.
- `internal/db`: pgxpool, goose migrations embedded and applied at startup, sqlc configured, `InTx` helper.
- `internal/clock`: `Clock`, `Real`, `Fake`, `Controllable` (offset in `clock_offset`; admin endpoint comes in S1).
- `internal/testkit`: `NewDB(t)`.
- `api/openapi.yaml` skeleton with the error schema and `/healthz`; kin-openapi response validation wired into the API test helper.
- CI (`.github/workflows/ci.yml`): Postgres service, `make check`, coverage report.
- `infra/setup.sh` and deploy workflow (`09-infra.md`).

**Done when**
- `make run` starts the server locally; `/healthz` returns ok with the version.
- `make check` passes locally and in CI.
- A test proves migrations apply on an empty database and roll back.

---

## S1. Actors, access and matching
**Tables:** `actors`, `api_keys`, `coach_profiles`, `assistant_links`, `coach_clients`, `invitations`, `devices`, `clock_offset`, `exercises` (+ seed).
**Build**
- Authentication R-A1 to R-A4 (Firebase verifier, dev verifier, API keys).
- Roles R-R1 to R-R4 and all admin endpoints; `POST /v1/admin/clock/advance`.
- `internal/access` with the relation (§4.3) and the capability matrix as data, R-X1 to R-X4.
- Matching R-M1 to R-M5, invitations, `GET/PATCH /v1/me`, devices, coach profile, `GET /v1/clients`, `GET /v1/links/{id}`, exercises.
- `cmd/spotter` with login profiles, `me`, `coaches`, `pick-coach`, admin commands.

**Done when**
- Unit tests cover every cell of the capability matrix (relation × action).
- API tests cover each rule id above.
- An agent with an API key can call `GET /v1/me`; a revoked key gets 401.

---

## S2. Event log
**Tables:** `events`.
**Build**
- `events.Append` helper; retrofit S1 operations to emit `link.started` and `link.ended`.
- `GET /v1/events` with EV-4 to EV-7 and the `(txid, id)` cursor.
- Notification mapping (§6.5) with `notify.Recorder` in tests and FCM in production.
- `spotter events --follow`.

**Done when**
- Scenario **S-8** passes (no gaps under concurrent commits).
- A test proves a client never receives events from another link.

---

## S3. Plans, logging, check-ins, client profile
**Tables:** `plan_sessions`, `plan_exercises`, `session_logs`, `set_logs`, `check_ins`, `client_profile_versions`.
**Build**
- Session endpoints and the queue rules R-Q1 to R-Q11, as a pure function tested exhaustively (property-style tests with random operation sequences checking the invariant R-Q1 after each step).
- Logging and check-ins R-L1 to R-L6 (escalation creation for pain lands in S4; for now emit the event only), idempotency R-I1.
- Client profile R-CP1 to R-CP5. History and progress endpoints R-PR1.
- Provenance columns and the `provenance` response object R-P1 to R-P3 (human authors only for now).
  Create the provenance columns now; `drafts` does not exist yet, so add the `draft_id` foreign key in the S4 migration.
- CLI commands for sessions, logging, check-ins, profile.

**Done when**
- Scenario **S-1** passes (escalation step deferred to S4).
- Scenario **S-5** passes for logs and check-ins.

---

## S4. AI infrastructure: drafts, escalations, stub agent
**Tables:** `drafts`, `escalations`.
**Build**
- Draft mode for assistants R-D1 to R-D5 on every "draft" action in R-X3 that exists so far (sessions, profile); messages and comments join in S5.
- Escalations R-E1 to R-E5, including automatic pain escalations (R-L5).
- Provenance for agents and approved drafts (all R-P3 labels).
- `cmd/stubagent` (§7.2) for the events that exist so far.
- CLI: `drafts`, `approve`, `reject`, `escalations`.

**Done when**
- Scenarios **S-2** and **S-3** (without the meeting step) and **S-4** (with session drafts) pass.
- Scenario **S-7** passes.

---

## S5. Videos, conversation, meetings
**Tables:** `videos`, `video_threads`, `video_thread_videos`, `video_comments`, `messages`, `meetings`.
**Build**
- `storage.Store` with GCS and local implementations; R-V1 to R-V7.
- Conversation R-C1, R-C2; system messages for escalations (R-E3) and video threads (R-V3).
- Meetings R-MT1, R-MT2 including the AI coach escalation.
- Drafts for messages and video comments; extend the stub agent.
- CLI: `upload`, `thread`, `comment`, `messages`, `say`, `meeting`.

**Done when**
- Scenarios **S-3** (full), **S-4** (full) and **S-6** pass; **S-5** covers messages and threads.

---

## S6. Timers, alerts, briefing
**Build**
- `POST /internal/tick` with R-T1 and R-T2; queue low R-Q8 wired to notifications; inactivity; video retention.
- Briefing R-B1, R-B2.
- CLI: `briefing`, `clock advance`.

**Done when**
- Scenario **S-9** passes. Running the tick twice produces no duplicate events.

---

## S7. Hardening and dev deployment
**Build**
- `spotter seed-demo` (§7.5).
- Rate limiting per actor (simple token bucket, 20 requests/second burst 40) returning 429 `rate_limited`.
- Request ids in logs and error responses; audit log lines for admin actions.
- Review `api/openapi.yaml` for completeness; publish it as `GET /v1/openapi.yaml`.
- Deploy to the dev project; run the scenarios against the deployed dev server with dev auth disabled (Firebase test users) where practical.

**Done when**
- All scenarios S-1 to S-9 pass in CI.
- The dev deployment is healthy, seeded, and usable with the CLI.
- `docs/` includes a short "How to build an agent against this API" guide: authentication with keys, reading the event feed with cursors, acting through the API, how drafts and escalations work. (Documentation only; no agent code beyond the stub.)
