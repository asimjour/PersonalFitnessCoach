# Web App Build Decisions Log

Decisions recorded during autonomous implementation of web milestones W1–W6 (per spec principles in `AGENTS.md` §2 and `docs/spec/10-web-app.md`).

---

## W1 — Accounts and coach matching

### D-W1-1: `ClientSummary` server computation (`low_queue`, `inactive`, `last_check_in`, `coach`)
- **Question:** How should `GET /v1/clients` compute `visible_count`, `hidden_count`, `low_queue`, `inactive`, `last_check_in`, and `coach` (F-3)?
- **Decision:** Computed entirely on the server in `matching.Service.ListClients` using the injected `clock.Clock`:
  - `visible_count`: queued sessions on the link with `visible_from IS NOT NULL AND visible_from <= now`.
  - `hidden_count`: queued sessions on the link with `visible_from IS NULL`.
  - `low_queue`: `hidden_count == 0` (matching R-Q8).
  - `inactive`: `COALESCE(client.last_active_at, link.started_at) <= now - 7 days` (matching R-T1 `ListInactiveActiveLinks`).
  - `last_check_in`: latest `check_ins` row for the link (typed as `CheckIn | null` in OpenAPI via `ListLatestCheckInsForLinks`), avoiding N+1 queries.
  - `coach`: `{id, display_name, kind}` from `actors`.
- **Why:** Thin-client principle (W-1) and F-3 requirement; mirrors the server's exact queue and inactivity rules without duplicating logic in the browser.
- **Files touched:** `server/internal/db/queries/matching.sql`, `server/internal/db/matching.sql.go`, `server/internal/domain/matching/service.go`, `api/openapi.yaml`, `server/internal/httpapi/openapi_embed.yaml`, `server/internal/httpapi/w1_api_test.go`.

### D-W1-2: First sign-in profile confirmation flow for members
- **Question:** The API has no separate `onboarded_at` boolean on `Actor`; when should the member's first-sign-in screen (confirm display name, `kg`/`lb` unit, and browser-prefilled timezone) be shown?
- **Decision:** When a signed-in member has no active coaching link (`!me.link`), `/app` renders the onboarding setup card (pre-filled with `me.actor.display_name`, `me.actor.unit_pref`, and the browser's IANA timezone via `Intl.DateTimeFormat().resolvedOptions().timeZone` when `me.actor.timezone === "UTC"`) directly above the Choose a Coach list, with an inline Save button calling `PATCH /v1/me` (and also auto-saving preferences when picking/auto-assigning a coach if the user edited them without clicking Save first). Members can also edit these anytime on the Me tab (`/app/me`).
- **Why:** Keeps onboarding frictionless with zero extra server schema changes while ensuring display name, unit preference, and browser timezone are confirmed before/during coach selection (matching W1 and J-1).
- **Files touched:** `web/src/member/ChooseCoachPage.tsx`, `web/src/member/MePage.tsx`, `web/src/member/MemberTodayPage.tsx`.

---

## W2 — Plans, logging, check-ins, profile, progress

### D-W2-1: Using `GET /v1/time` for `next_reveal_at` relative time and workout `completed_at`
- **Question:** In local/test/dev environments the server runs with a controllable clock (`POST /v1/admin/clock/advance`), while the browser's `Date.now()` stays at wall-clock time. Computing relative time or `completed_at` from browser `new Date()` would diverge from the server clock (or fail R-L1 "must not be in the future").
- **Decision:** Fetch `GET /v1/time` via `useServerTimeQuery()` (and refresh right before submitting a workout log) so `"Next session appears in 1 day"` (formatted with `Intl.RelativeTimeFormat(..., { numeric: "always" })`) and `POST /v1/sessions/{id}/log`'s `completed_at` always use the server's clock.
- **Why:** Thin-client principle (W-1) and deterministic controllable-clock tests (WT-2, J-2).
- **Files touched:** `web/src/api/queries/time.ts`, `web/src/lib/format.ts`, `web/src/member/MemberTodayPage.tsx`, `web/src/member/WorkoutLoggerPage.tsx`.

### D-W2-2: Tracking "Updated by your coach" tag client-side from `session.updated` events
- **Question:** `GET /v1/me/sessions` does not carry a per-member "unread update" flag; `10-web-app.md` §10.6 specifies showing `"Updated by your coach"` on sessions with a `session.updated` event (`visible_to_client: true`) since the member last opened them.
- **Decision:** In `web/src/api/events.ts`, whenever the poller receives `session.updated` with `payload.visible_to_client === true`, record `session-updated:<session_id>` in `localStorage` via `storage.ts` (W-E3 "last seen" display state). Opening `/app/sessions/:sessionId` records `session-opened:<session_id>`, clearing the tag.
- **Why:** Matches §10.6 and W-E3 without inventing server-side read receipts.
- **Files touched:** `web/src/api/events.ts`, `web/src/lib/storage.ts`, `web/src/member/MemberTodayPage.tsx`, `web/src/member/MemberSessionPage.tsx`.

---

## W3 — Video feedback

### D-W3-1: Cross-client `GET /v1/video-threads?status=` ordering and client names
- **Question:** How should `GET /v1/video-threads?status=` order threads ("waiting first" per `10-web-app.md` §10.7) and should `VideoThread` stay unchanged in schema?
- **Decision:** Keep `VideoThread` schema identical to `05-api.md` (`{id, link_id, question, status, videos, comments, created_at}`), order `ListVideoThreadsForCoachSide` / `ListVideoThreadsForAdmin` by status rank (`open` first, then `answered`, then `closed`) followed by `created_at DESC, id DESC` with a composite cursor `(rank, created_at, id)`, and display client names on `/coach/videos` via the cached `GET /v1/clients` query.
- **Why:** Matches `05-api.md` cleanly with zero breaking schema additions while giving coaches deterministic waiting-first pagination across both direct and supervised links.
- **Files touched:** `server/internal/db/queries/videos.sql`, `server/internal/db/videos.sql.go`, `server/internal/domain/videos/service.go`, `server/internal/httpapi/handlers_s5.go`, `server/internal/httpapi/server.go`, `api/openapi.yaml`, `server/internal/httpapi/openapi_embed.yaml`, `web/src/coach/CoachVideosPage.tsx`.

### D-W3-2: Local dev storage HTTP Range support (`http.ServeContent`) and duration scrubber for W-V4 fallback
- **Question:** Local dev storage (`/dev-storage/`) previously streamed files with `io.Copy` without `Accept-Ranges` / `206 Partial Content` / `HEAD`, which stalls `<video>` seeking in WebKit/Chromium; additionally, Chromium does not decode HTTP `video/quicktime` (`.mov`) responses natively (triggering W-V4 fallback).
- **Decision:** Updated `server/internal/storage/local.go` to serve `GET`/`HEAD` downloads with `http.ServeContent` (preserving the signed `Content-Type` header), and added an accessible `"Clip position"` range scrubber in `VideoPlayer.tsx` synced with `<video>` so timestamped comments and seek work against `clip.duration_ms` even when a browser enters W-V4 fallback.
- **Why:** Matches GCS's HTTP range behavior in local/E2E testing and satisfies W-V4 ("Comments still work against the clip's duration").
- **Files touched:** `server/internal/storage/local.go`, `web/src/components/VideoPlayer.tsx`.

---

## W4 — Chat and meetings

### D-W4-1: Chat "New" dot baseline and coach-timezone meeting scheduling without an external date library
- **Question:** How should the "New" dot in chat (W-E3) behave on initial view vs live updates, and how should date+time inputs in the coach's IANA timezone convert to UTC ISO-8601 without adding a date library?
- **Decision:** Store per-link `chat:<link_id>` last-seen timestamps in `localStorage` (W-E3 display state only). On opening Chat, set the baseline from `localStorage` (or the newest already-present message if never seen); incoming messages from another actor newer than that baseline show a `"New"` dot until the viewer sends a message or leaves the view. For meeting scheduling, convert `YYYY-MM-DD` + `HH:MM` in the coach's IANA timezone using a two-pass `Intl.DateTimeFormat` fixed-point offset conversion (`zonedDateTimeToISO`) and default the date input to tomorrow relative to `GET /v1/time` so controllable-clock tests stay deterministic.
- **Why:** Follows W-E3 (no server read receipts), §10.3 (no external date library), and W-1/WT-2 (server clock).
- **Files touched:** `web/src/components/ChatThread.tsx`, `web/src/coach/CoachMeetingsTab.tsx`, `web/src/lib/format.ts`.

---

## W5 — Coach desk (briefing, drafts, escalations, supervision)

### D-W5-1: Running the Go `stubagent --once` binary from Playwright journeys J-6 and J-7
- **Question:** `11-web-milestones.md` W5 specifies running the stub agent with one poll-and-react step per test step in J-6 and J-7. How should Playwright invoke it cleanly without sleeps or a long-lived background agent?
- **Decision:** Build `server/bin/stubagent` alongside `spotter-api` and `e2edb` in `web/e2e/run-e2e.sh`, and invoke `stubagent --api <E2E_API_URL> --key <agent_key> --once` synchronously via `execFileSync` at the exact points in J-6 (assistant) and J-7 (AI coach).
- **Why:** Deterministic, zero sleeps (WT-2), exercises the real Go stub agent binary over HTTP against the live E2E server.
- **Files touched:** `web/e2e/run-e2e.sh`, `web/e2e/j5-j8-coach-desk.spec.ts`.

---

## W6 — Polish, accessibility, manifest, and F-4 (in-repo)

### D-W6-1: Forwarding optional `SPOTTER_ADMIN_EMAILS` in `deploy-dev.yml` and keeping live Firebase/GCP setup for the owner
- **Question:** How should F-4 (`SPOTTER_ADMIN_EMAILS` on Cloud Run dev) be addressed without modifying live Google Cloud or Firebase resources?
- **Decision:** Update `.github/workflows/deploy-dev.yml` to pass optional `vars.SPOTTER_ADMIN_EMAILS` into Cloud Run via `--update-env-vars="^|^PUBLIC_URL=...[|SPOTTER_ADMIN_EMAILS=...]"` (using `|` as the gcloud delimiter so comma-separated admin email addresses with `@` are preserved verbatim). Keep `.github/workflows/deploy-web.yml` gated on `vars.GCP_PROJECT_NUMBER != '' && vars.FIREBASE_WEB_API_KEY != ''` so PR checks skip cleanly until the owner registers the Firebase web app and sets the repository variables.
- **Why:** Completes every in-repo piece of F-4 and W6 safely without touching live cloud resources; remaining Firebase/dev-smoke steps are documented under "Waiting on the owner" in PR #7.
- **Files touched:** `.github/workflows/deploy-dev.yml`, `web/public/manifest.webmanifest`, `web/public/icon.svg`, `web/public/icon-192.png`, `web/public/icon-512.png`, `web/index.html`, `web/README.md`, `web/e2e/w6-polish-and-a11y.spec.ts`.

---

## W7 — Admin page and cleanups

### D-W7-1: Returning `api_keys` metadata (prefix only), `supervisor_id`, and `assistant_coach_ids` on `GET /v1/admin/actors`
- **Question:** W7 requires `/admin` to be built only on the existing admin endpoints while also showing key prefixes after reload (J-9), revoking keys, showing/setting an AI coach's supervisor, and listing/unlinking assistants. Previously `GET /v1/admin/actors` returned bare `Actor` rows without keys, supervisor, or assistant links.
- **Decision:** Keep the existing `GET /v1/admin/actors` endpoint and extend each returned item (`AdminActor`) with three admin-only fields batch-loaded per page: `api_keys` (`[{id, prefix, label, created_at, last_used_at, revoked_at}]` — never `key` or `key_hash`, per R-A4), `supervisor_id` (`uuid | null`), and `assistant_coach_ids` (`uuid[]`).
- **Why:** Avoids adding new admin endpoints while giving `/admin` complete reload-safe server state (thin client W-1) and zero N+1 queries.
- **Files touched:** `docs/spec/05-api.md`, `api/openapi.yaml`, `server/internal/httpapi/openapi_embed.yaml`, `server/internal/db/queries/actors.sql`, `server/internal/db/actors.sql.go`, `server/internal/domain/actors/service.go`, `server/internal/httpapi/w7_api_test.go`.

---

## W8 — Guided "About me" for members

### D-W8-1: Nullable `days_per_week` / `session_minutes`, 8-step `missing_fields` contract, and `ClientSummary.profile_incomplete`
- **Question:** How should the server distinguish "0 days/week" from "unanswered", which fields count toward `missing_fields` for `"Finish your profile (n of 8)"`, and how should the Coach Clients list know a client has missing fields without N+1 browser fetches?
- **Decision:**
  1. Store `days_per_week` (`0..7`) and `session_minutes` (`10..240`) as nullable SQL integers (`INTEGER NULL`) so `0` is a valid answer distinct from `null` (unanswered).
  2. Define the 8 `missing_fields` keys on the server in `profile.ComputeMissingFields`: `about`, `experience_level`, `training_focus`, `goals`, `injuries` (empty when both `injury_areas` and `injuries` text are empty; step 5 offers a "No current injuries" quick action setting `injuries: "None"`), `current_routine` (empty when `days_per_week`, `session_minutes`, and `current_routine` are all empty), `equipment`, and `schedule` (empty when both `schedule` and `preferences` are empty).
  3. Add server-computed `profile_incomplete: boolean` to `ClientSummary` on `GET /v1/clients`, batch-loaded via `ListLatestClientProfileVersionsByClientIDs`.
- **Why:** Keeps all completeness rules and validation strictly on the server (W-1), gives an exact `n of 8` count, and avoids N+1 queries on `/coach/clients`.
- **Files touched:** `server/internal/db/migrations/00010_client_profile_intake.sql`, `server/internal/db/queries/profile.sql`, `server/internal/domain/profile/service.go`, `server/internal/domain/matching/service.go`, `api/openapi.yaml`, `server/internal/httpapi/openapi_embed.yaml`.

---

## W9 — Photos and coach profiles

### D-W9-1: Hourly-cached signed GET URLs (`StartTime` + `Expires`) and preserving Firebase `photo_url` for reset
- **Question:** How should signed GET URLs for `images/<id>.jpg` stay identical within each hour on GCS V4 (which embeds `X-Goog-Date`), and how should `DELETE /v1/me/photo` restore the user's Google photo when `photo_custom` was true?
- **Decision:**
  1. Compute image URL expiry as `hourStart := now.UTC().Truncate(time.Hour)` and `expiresAt := hourStart.Add(2 * time.Hour)` (next full hour plus 1 hour). Local storage HMACs `(op, path, ct, exp)` deterministically; on GCS (whose `SignedURLOptions` has no `StartTime` override), cache signed URLs in memory by `(path, ct, expUnix)` so callers within the same hour receive the exact same V4 signed URL and avoid redundant IAM `signBlob` RPCs.
  2. Keep the user's Firebase/Google photo URL in `actors.photo_url` (updated on sign-in only while `photo_custom = false`, per R-A3) and store custom uploads in `actors.photo_image_id` + `actors.photo_custom = true`. Every API response resolves `photo_url` to the signed GET URL for `images/<photo_image_id>.jpg` when `photo_custom` is true; `DELETE /v1/me/photo` clears `photo_image_id` and sets `photo_custom = false`, immediately restoring the saved Google photo.
- **Why:** Guarantees true browser caching across requests within each hour on both local storage and GCS, satisfies R-A3 without overwriting custom photos on re-login, and makes reverting to the Google photo instantaneous.
- **Files touched:** `server/internal/storage/store.go`, `server/internal/storage/local.go`, `server/internal/storage/gcs.go`, `server/internal/db/migrations/00011_images_and_actor_photos.sql`, `server/internal/db/queries/actors.sql`, `server/internal/domain/images/service.go`, `server/internal/domain/actors/service.go`, `server/internal/domain/matching/service.go`.

---

## W10 — Exercise images

### D-W10-1: wger matching curation, animated-WebP fallback, `ExerciseRef` enrichment, and `PATCH /v1/exercises/{id}` semantics
- **Question:** How should low-confidence wger matches and animated `.webp` images from wger be handled, how should exercise images/credits reach session cards, the workout logger, and history without extra browser requests, and what happens to existing credit fields if an admin attaches a custom uploaded image to a shared exercise?
- **Decision:**
  1. **Strict CC0 / CC BY / CC BY-SA filter + eye review:** `server/cmd/exerciseimages` filters wger v2 strictly to CC0, CC BY, and CC BY-SA raster images (excluding ODbL and SVG). Out of 60 shared exercises, 6 low-confidence or equipment-mismatched candidates (`Pause Back Squat`, `Hack Squat`, `Trap Bar Deadlift`, `Face Pull`, `Side Plank`, `Assault Bike Intervals`) were explicitly rejected by eye; 8 had no suitable wger match; and 2 (`Sumo Deadlift`, `Overhead Tricep Extension`) pointed to animated WebP files not supported by `golang.org/x/image/webp` and were left on the original SVG pictogram fallback rather than pulling in a C/libwebp dependency or switching sources. The remaining **44** shared exercises were downloaded, composited onto white, resized to ≤ 800 px JPEG (q85), committed under `web/public/exercise-images/<slug>.jpg`, and recorded with all 5 credit fields in `docs/exercise-images/mapping.csv` and `00012_exercise_images.sql`.
  2. **Original per-`muscle_group` SVG pictograms:** Committed 14 original SVGs under `web/public/exercise-pictograms/` covering all 13 seed `muscle_group` values plus `default.svg`.
  3. **`Exercise` and `ExerciseRef` enrichment:** Added `image_url`, `image_author`, `image_license`, `image_license_url`, `image_source_url` to `Exercise`, and those same fields plus `muscle_group` to `PlanExercise.exercise` (`ExerciseRef`), so session cards, the workout logger, and history receive resolved URLs and credits directly from the server (W-1, R-EX3).
  4. **`PATCH /v1/exercises/{id} {image_id}`:** Allowed for the owning coach on coach-owned exercises and for admins on shared or coach-owned exercises (non-owners / coaches on shared exercises receive `403`, R-EX2). Attaching a custom `exercise_image` clears `image_path` and wger credit fields so the hourly-cached signed GET URL for `image_image_id` is served with no stale third-party attribution.
- **Why:** Keeps licence compliance 100% clean, avoids wrong exercise images in favour of original pictograms, avoids adding C/FFI dependencies, and satisfies thin-client W-1 across every workout screen.
- **Files touched:** `server/cmd/exerciseimages/main.go`, `docs/exercise-images/mapping.csv`, `web/public/exercise-images/*.jpg`, `web/public/exercise-pictograms/*.svg`, `server/internal/db/migrations/00012_exercise_images.sql`, `server/internal/db/queries/exercises.sql`, `server/internal/db/queries/plans.sql`, `server/internal/domain/exercises/service.go`, `server/internal/domain/plans/service.go`, `server/internal/domain/logging/service.go`, `server/internal/httpapi/handlers_w10.go`, `api/openapi.yaml`, `web/src/components/ExerciseImage.tsx`, `web/src/components/CreditsPage.tsx`.

---

## W11 — AI session proposals: server

### D-W11-1: Verified Google Vertex AI & Go Gen AI SDK documentation, model/location/IAM choices
- **Question:** Which Google Gen AI Go SDK configuration, structured output field, stable Vertex AI Flash model ID, location, and IAM role should `server/internal/ai` and `infra/setup.sh` use?
- **Docs verified (live HTTP 200 checks + `go doc google.golang.org/genai` v1.85.0):**
  - Go SDK reference: `https://pkg.go.dev/google.golang.org/genai` (`ClientConfig{Backend: genai.BackendVertexAI, Project, Location}` with ADC when `Credentials == nil`; `GenerateContentConfig{SystemInstruction, Temperature, ResponseMIMEType: "application/json", ResponseJsonSchema}`; `UsageMetadata{PromptTokenCount, CandidatesTokenCount, ThoughtsTokenCount, TotalTokenCount}`).
  - Gemini 2.5 Flash on Vertex AI: `https://cloud.google.com/vertex-ai/generative-ai/docs/models/gemini/2-5-flash` (redirects to `https://docs.cloud.google.com/gemini/platform/models/gemini/2-5-flash`) — confirms `gemini-2.5-flash` is GA and supported on the `global` endpoint as well as regional endpoints (`us-central1`, etc.).
  - Vertex AI locations / global endpoint: `https://cloud.google.com/vertex-ai/generative-ai/docs/learn/locations` (redirects to `https://docs.cloud.google.com/gemini/platform/resources/locations`).
  - Controlled JSON output: `https://cloud.google.com/vertex-ai/generative-ai/docs/multimodal/control-generated-output` (redirects to `https://docs.cloud.google.com/gemini/platform/models/capabilities/control-generated-output`).
  - Vertex AI IAM access control: `https://cloud.google.com/vertex-ai/docs/general/access-control` (redirects to `https://docs.cloud.google.com/gemini/platform/machine-learning/general/access-control`) — `roles/aiplatform.user` (Vertex AI User) + `aiplatform.googleapis.com`.
- **Decision:** Default `GEMINI_MODEL=gemini-2.5-flash`, `GEMINI_LOCATION=global`, `Temperature=0.3`, `ResponseMIMEType="application/json"`, `ResponseJsonSchema` (JSON Schema map with `minItems: 5`, `maxItems: 8`, numeric bounds, nullable `target_weight_kg`), 40-second per-attempt timeout inside a 55-second route timeout, and `roles/aiplatform.user` + `aiplatform.googleapis.com` in `infra/setup.sh`.
- **Why:** Matches official GA Vertex AI Flash support, avoids single-region capacity 429s via `global`, uses zero API keys (service-account ADC only), and keeps the whole request safely below Firebase Hosting's 60-second rewrite timeout.
- **Files touched:** `AGENTS.md`, `docs/spec/01-product.md`, `docs/spec/02-architecture.md`, `docs/spec/09-infra.md`, `docs/spec/10-web-app.md`, `docs/spec/12-ai-proposals.md`, `infra/setup.sh`, `.github/workflows/deploy-dev.yml`, `server/internal/ai/*`.

### D-W11-2: Proposal storage (`position = 0`), platform `"Spotter AI"` actor UUID, daily usage counter table, and `GET /v1/links/{link_id}/ai-instructions`
- **Question:** How should `proposed` sessions coexist with `plan_sessions.position NOT NULL`, how is `"Spotter AI"` identified reliably, how is the daily 50-call per-coach limit tracked accurately (including regenerations and discarded proposals), and how does the coach UI read client AI instructions?
- **Decision:**
  1. Keep `plan_sessions.position` `NOT NULL` and store `position = 0` for `status = 'proposed'` rows (queued sessions always have `position >= 1`), filtering every queue query (`ListQueuedSessionsByLink`, tick, briefing) on `status = 'queued'` so proposals are completely invisible to R-Q1..R-Q10.
  2. Seed the platform agent actor `"Spotter AI"` (`kind = 'agent'`, `role = 'none'`, fixed deterministic UUID `00000000-0000-4000-8000-00000000a101`) in migration `00013_ai_proposals.sql`. `DELETE /v1/sessions/{id}` on a `proposed` session deletes the row (cascade-deleting `plan_exercises` and clearing `ai_context`) and emits `proposal.discarded` (no `session.deleted`).
  3. Record every propose/regenerate attempt in a lightweight `ai_proposal_usage (id, coach_id, coach_client_id, created_at)` table (using `clock.Clock`) so discarding or regenerating a proposal cannot bypass the daily per-coach cap (`AI_MAX_DAILY_PROPOSALS_PER_COACH`, default 50), and rate-limit resets cleanly with the controllable/fake clock in tests.
  4. Expose `GET /v1/links/{link_id}/ai-instructions` alongside `PUT /v1/links/{link_id}/ai-instructions` (returning `{text, updated_at, updated_by}`) for the human coach of the link (and admin), returning `403`/`404` to members, AI coaches, assistants, and supervisors; also include `client_ai_planning_consent` on `ClientSummary` and `Link` (for coach-side views only? No — keep `ai_planning_consent` on `Actor` returned in `/v1/me` and coach-visible `Link.client` / `ClientSummary` so the coach UI knows consent status without guessing, while NEVER exposing any `ai_instructions` to members!).
- **Why:** Preserves schema simplicity with zero risk to queue invariants, makes daily rate limiting tamper-proof and clock-testable, and keeps W12 strictly thin-client (`W-1`).
- **Files touched:** `server/internal/db/migrations/00013_session_status_proposed.sql`, `server/internal/db/migrations/00014_ai_proposals.sql`, `server/internal/db/queries/*.sql`, `server/internal/domain/plans/*`, `server/internal/domain/actors/*`, `server/internal/domain/matching/*`, `server/internal/domain/events/*`, `server/internal/httpapi/*`, `api/openapi.yaml`.

### D-W11-3: PR #12 review fixes — Gemini 3.8 Flash (`us`), consent/link-end cleanup, `ai_context` retention, and exact-path timeout testing
- **Question:** How should we migrate off the retired `gemini-2.5-flash` (shut down 2026-10-20), keep member data processing in the US, handle open proposals when consent is withdrawn or a link ends, limit `ai_context` retention on accepted sessions, and test the 55 s vs 30 s route timeouts without sleeping?
- **Docs verified (live HTTP 200 checks on 2026-12-28):**
  - Gemini 3.8 Flash model page: `https://docs.cloud.google.com/gemini/platform/models/gemini/3-8-flash` — `gemini-3.8-flash` is GA (released 2026-09-02, retirement 2027-09-02 or later). Supported regions: Global (`global`), Multi-region (`us`, `eu`), Americas (`northamerica-northeast1`), Asia Pacific (`asia-northeast1`); Standard/Priority PayGo: `global`, `us`, `eu`. **`us-central1` is NOT supported.**
  - Gemini 3.8 Flash developer & migration guide: `https://docs.cloud.google.com/gemini/platform/models/guides/gemini-3-8-flash` — `temperature`, `top_p`, `top_k` are deprecated and ignored by the backend (remove from client config); `frequency_penalty`, `presence_penalty`, `candidate_count` throw `400`; `thinking_level` (`LOW`, `MEDIUM` default, `HIGH`; `MINIMAL` throws validation error) replaces `thinking_budget` and `temperature`.
  - Vertex AI locations & multi-region endpoints: `https://docs.cloud.google.com/gemini/platform/resources/locations` — multi-region `us` routes via `https://aiplatform.us.rep.googleapis.com` (verified in `google.golang.org/genai@v1.85.0` `client_test.go:1012` that `Location: "us"` sets this base URL automatically).
  - Structured output: `https://docs.cloud.google.com/gemini/platform/models/capabilities/control-generated-output` — `minItems` and `maxItems` are actively enforced by the constrained decoding engine; `minLength`/`maxLength` are stripped and validated on our server in `ValidateProposal`.
- **Decision:**
  1. **Model & request config:** Switch defaults to `gemini-3.8-flash` and `FakeProposer` to `fake-gemini-3.8-flash`. Remove `Temperature` / `DefaultTemperature` from `GenerateContentConfig`; set `ThinkingConfig: &genai.ThinkingConfig{ThinkingLevel: genai.ThinkingLevelLow}` alongside `ResponseMIMEType: "application/json"` and `ResponseJsonSchema`.
  2. **Location (`us`):** Because `gemini-3.8-flash` is not served in `us-central1`, default `GEMINI_LOCATION` / `ai.DefaultLocation` to `us` (US multi-region) so ML processing of member data remains in the United States.
  3. **Consent withdrawal & link ending:** Add `DeleteOpenProposalsByLink` (`DELETE FROM plan_sessions WHERE coach_client_id = $1 AND status = 'proposed' RETURNING id`). In `actors.Service.PatchMe` (when `ai_planning_consent` is explicitly set to `false` or `null`) and in `matching.Service` (`PickOrAutoAssign` and `AcceptInvitation` whenever `EndActiveLinkForClient` runs), delete all open proposals (including `ai_context`) in the same DB transaction and emit `proposal.discarded` for each.
  4. **Context retention:** Update `AcceptProposedSession` to set `ai_context = NULL` while preserving `ai_model`, `ai_rationale`, and `ai_requested_by`. Only open (`status = 'proposed'`) sessions retain `ai_context`; web UI renders `"View what was sent"` only on open proposals.
  5. **Exact-path timeout & zero-sleep test:** Match only exact 4-segment paths `POST /v1/links/{id}/session-proposals` and `POST /v1/sessions/{id}/regenerate` in `routeAwareTimeout` (never arbitrary `.../regenerate` suffixes). Inject an optional `TimeoutFunc` in `httpapi.Dependencies` (default `context.WithTimeout`) so tests drive the real 30 s vs 55 s deadlines deterministically with a virtual clock (zero wall-clock sleep).
- **Why:** Eliminates runtime failure against retired `gemini-2.5-flash`, keeps ML processing in the US, guarantees prompt/context data is purged on consent withdrawal, link termination, and acceptance, and eliminates suffix-matching bugs or flaky sleeps in timeout tests.
- **Files touched:** `docs/spec/02-architecture.md`, `docs/spec/11-web-milestones.md`, `docs/spec/12-ai-proposals.md`, `api/openapi.yaml`, `server/internal/ai/*`, `server/internal/config/config.go`, `server/internal/db/queries/actors.sql`, `server/internal/db/queries/plans.sql`, `server/internal/domain/actors/service.go`, `server/internal/domain/matching/service.go`, `server/internal/httpapi/*`, `server/internal/testkit/api.go`.

---

## W12 — AI session proposals: web

### D-W12-1: Placement of client AI instructions, About-you consent step behavior, and proposal event invalidation
- **Question:** Where on the client page should "AI instructions for this client" live, how should the consent question interact with the 8-step "About you" flow and existing "Finish your profile (n of 8)" card, and what queries should `proposal.*` events invalidate?
- **Decision:**
  1. Place `"AI instructions for this client"` directly on the coach client page's Queue tab inside `CoachProposalsSection` (right alongside Proposals, visible only to the human coach of an active link per `R-AI8`/`W-C1`), so coaches can review/update client-specific instructions right where they trigger proposals and inspect `"View what was sent"`.
  2. Keep the 8 profile intake steps (`missing_fields` computed by the server) unchanged so `"Finish your profile (n of 8)"` stays accurate; after step 8 (`Schedule & preferences`) completes when `me.actor.ai_planning_consent == null`, show the consent question screen (`"Let your coach use AI (Google Gemini) to help draft your sessions from these answers?"` with **Yes** and **No**). If the member leaves via `"Later"` or already finished the 8 steps earlier with `ai_planning_consent == null`, Today shows the same consent card; `/app/me` always provides the toggle.
  3. Add all four `proposal.*` events (`proposal.created`, `proposal.regenerated`, `proposal.discarded`, `proposal.accepted`) to `EVENT_INVALIDATION_MAP` in `web/src/api/events.ts` so multiple coach tabs stay in sync via polling (`W-E2`).
- **Why:** Minimizes clicks for coaches, preserves server-computed `missing_fields` (W-1), ensures members are asked once without nagging once answered, and keeps event invalidation 100% exhaustive across `06-events.md` §6.4.
- **Files touched:** `docs/spec/10-web-app.md`, `web/src/api/events.ts`, `web/src/api/events.test.ts`, `web/src/api/queries/sessions.ts`, `web/src/api/queries/links.ts`, `web/src/coach/CoachProposalsSection.tsx`, `web/src/coach/CoachQueueTab.tsx`, `web/src/coach/CoachClientDetailPage.tsx`, `web/src/coach/CoachProfilePage.tsx`, `web/src/member/MemberAboutMePage.tsx`, `web/src/member/MemberTodayPage.tsx`, `web/src/member/MePage.tsx`, `web/src/coach/W12AIProposals.test.tsx`, `web/e2e/j13-ai-proposals.spec.ts`.




