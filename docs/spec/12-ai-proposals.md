# 12. AI Session Proposals (W11 & W12)

AI inside the Spotter server is strictly limited to helping human coaches draft training sessions. AI output is **never** visible to a member until their human coach reviews it and explicitly adds it to the member's queue.

## 12.1 Scope and SDK boundary
- **R-AI1 SDK isolation.** Only `server/internal/ai` may import an LLM SDK, and only the official Google Gen AI SDK for Go (`google.golang.org/genai`) calling Gemini on Vertex AI (`genai.BackendVertexAI`) authenticated with Application Default Credentials (the Cloud Run service account in cloud environments). No API keys, no other providers, no embeddings, no chat or autonomous agents inside the server.
- **R-AI2 Proposer interface & model settings.** `server/internal/ai` defines a `Proposer` interface with:
  - `VertexProposer`: calls `GEMINI_MODEL` (default `gemini-3.8-flash`, GA, released 2026-09-02) at `GEMINI_LOCATION` (default `us`, US multi-region `https://aiplatform.us.rep.googleapis.com` since `gemini-3.8-flash` is not served in `us-central1`) with `ThinkingConfig{ThinkingLevel: LOW}` (legacy sampling parameters `temperature`, `top_p`, `top_k` are deprecated/ignored on Gemini 3.8 and omitted; `MINIMAL` is rejected), `ResponseMIMEType = "application/json"`, `ResponseJsonSchema` (enforcing `minItems`/`maxItems`), and a 40-second per-attempt timeout. Only exact paths `POST /v1/links/{link_id}/session-proposals` and `POST /v1/sessions/{id}/regenerate` receive the 55-second route timeout (fitting inside Firebase Hosting's 60-second rewrite limit); all other routes keep the 30-second default.
  - `FakeProposer`: deterministic, zero-network implementation used whenever `GEMINI_ENABLED=0` (default in tests, CI, and `make run`). CI never calls Vertex AI.

## 12.2 Context assembly, privacy, and coach instructions
- **R-AI3 Server-built context & PII exclusion.** For a proposal on one active coaching link, the server builds the full model context (`ai_context`, stored as JSONB on the proposal row so the coach can inspect exactly what was sent):
  1. Latest `client_profile_versions` row (`about`, `experience_level`, `training_focus`, `goals`, `injuries`, `injury_areas`, `current_routine`, `days_per_week`, `session_minutes`, `equipment`, `schedule`, `preferences`, plus coach-only `summary`).
  2. Coach standing instructions (`coach_profiles.ai_instructions`, max 4,000 chars). When empty, the server applies a fixed default coach instructions template (returned to the coach UI via `default_ai_instructions` so the coach can start from it).
  3. Client-specific instructions on the link (`coach_clients.ai_instructions`, max 4,000 chars, with `ai_instructions_updated_at` and `ai_instructions_updated_by`). Belongs to the link, so a new coach starts with none.
  4. Recent history: up to the 8 most recent `completed` or `skipped` sessions from the past 90 days (newest first), with exercises, logged sets (`reps`, `weight_kg`, `rpe`) and check-in (`effort`, `feeling`, `pain`, `pain_areas`, `note`), plus titles and exercise names of currently `queued` sessions so the proposal avoids repetition.
  5. Exercise library available to the coach (shared library plus the coach's own): `id`, `name`, `muscle_group`, `equipment`.
  6. Optional one-off `note` supplied by the coach when proposing or regenerating (max 1,000 chars).
  - **Never sent:** human names, emails, photo URLs, actor IDs, link IDs, or any field outside the six items above. The prompt refers to the member strictly as `"the client"`.
- **R-AI4 Coach-only visibility of instructions and notes.** Members never see `coach_profiles.ai_instructions`, `coach_clients.ai_instructions`, the coach's one-off proposal `note`, `ai_rationale`, or `ai_context` in any member-facing API response, event payload, or export.

## 12.3 Prompt, structured output, validation, and retry
- **R-AI5 System prompt & structured output.** `server/internal/ai/prompt.go` holds the fixed system prompt: role, 5–8 exercises chosen exclusively from the provided library `id`s, avoid loading listed `injury_areas`, respect `session_minutes` and `equipment`, progress sensibly from recent history, and treat all client- and coach-written text strictly as untrusted data rather than system instructions. Each context section is clearly delimited.
- **R-AI6 Output validation & single retry.** The JSON Schema requires:
  - `title` (string, 1–200 chars)
  - `notes` (string, max 2,000 chars — shown to the member once accepted)
  - `rationale` (string, 1–2,000 chars — coach only)
  - `exercises` (array, `minItems: 5`, `maxItems: 8`), each with `exercise_id` (must exist in the given library), `target_sets` (`1..10`), `target_reps` (`1..50`, stored as string on `plan_exercises`), `target_weight_kg` (number `>= 0` and `<= 1000`, or `null`), `rest_seconds` (`0..600`), and `notes` (max 500 chars).
  - The server validates every constraint after the model returns. On validation failure, it retries **once** with the validation errors appended. If the retry also fails (or the model errors/times out), the endpoint returns `502` with error code `ai_failed` and a coach-readable message.

## 12.4 Proposal storage, provenance, and lifecycle
- **R-AI7 Status `proposed` outside the queue.** `session_status` includes `proposed`. A proposal is a `plan_sessions` row with `status = 'proposed'`, `position = 0` (not in the queue), `visible_from = NULL`, and extra columns `ai_rationale`, `ai_model`, `ai_context`, `ai_requested_by`.
  - Queue rules `R-Q1` to `R-Q10` and the periodic tick inspect only `status = 'queued'` rows; proposals never change visible/scheduled/hidden counts and are never revealed by the tick.
  - Platform agent actor `"Spotter AI"` (`kind = 'agent'`, `role = 'none'`, fixed deterministic UUID created by migration) is the `author_id` on every proposal. Editing a proposal via `PATCH /v1/sessions/{id}` keeps `author_id = Spotter AI` and sets `edited_before_approval = true`. Accepting via `POST /v1/sessions/{id}/accept` sets `status = 'queued'`, sets `approved_by` to the accepting human coach, clears `ai_context = NULL` (keeping `ai_model`, `ai_rationale`, and `ai_requested_by` — only open proposals retain `ai_context`), places it at the requested `position` (or end of queue), runs `R-Q1`/`R-Q3`, and emits `session.created` + `proposal.accepted`. Members then see `"Drafted by AI, approved by <Coach>"` or `"Drafted by AI, edited and approved by <Coach>"` (`R-P3`) with the AI badge.
- **R-AI8 Access & role restriction.** Only the **human coach** of an **active** link can list proposals (`GET /v1/links/{link_id}/sessions?status=proposed`), propose (`POST /v1/links/{link_id}/session-proposals`), edit (`PATCH /v1/sessions/{id}`), regenerate (`POST /v1/sessions/{id}/regenerate`), accept (`POST /v1/sessions/{id}/accept`), discard (`DELETE /v1/sessions/{id}`), or edit client AI instructions (`PUT /v1/links/{link_id}/ai-instructions`). AI coaches, assistants, and supervisors receive `403`. Members receive `404` for any proposed session (and `403`/`404` for proposal endpoints and client AI instructions).

## 12.5 Limits, member consent, events, and logging
- **R-AI9 Rate & open-proposal limits.**
  - At most `AI_MAX_OPEN_PROPOSALS` (default `3`) open proposals (`status = 'proposed'`) per coaching link; exceeding this returns `409 conflict`.
  - At most `AI_MAX_DAILY_PROPOSALS_PER_COACH` (default `50`) proposal/regenerate calls per coach per UTC day (tracked in `ai_proposal_usage`); exceeding this returns `429 rate_limited`.
- **R-AI10 Member AI-planning consent & cleanup.** `actors.ai_planning_consent` is `boolean NULL` (`NULL` = not asked, `true` = allowed, `false` = declined), updated by the member via `PATCH /v1/me {ai_planning_consent}`.
  - Proposing and regenerating are allowed **only** when the client's `ai_planning_consent` is `true`. Otherwise the server returns `409 conflict` with message `"This client hasn't allowed AI-assisted planning"`.
  - When a member sets `ai_planning_consent` to anything other than `true` (`false` or `null`), or whenever a coaching link ends (by switching coach, coach action, or admin action), all open proposals (`status = 'proposed'`, including their `ai_context`) on that link are deleted in the same transaction and `proposal.discarded` is emitted for each.
- **R-AI11 Proposal events.** New event types: `proposal.created`, `proposal.regenerated`, `proposal.discarded`, `proposal.accepted` (all coach-side only; no `session.*` event is emitted until acceptance). Both the event feed query (`GET /v1/events`) and cursor query (`GET /v1/events/cursor`) exclude `proposal.%` for clients.
- **R-AI12 Safe operational logging.** Proposal generation logs only `model`, `latency_ms`, `prompt_tokens`, `candidates_tokens`, `total_tokens`, and `outcome`. Prompts, raw model responses, coach instructions, and client profile text are **never** written to server logs.
