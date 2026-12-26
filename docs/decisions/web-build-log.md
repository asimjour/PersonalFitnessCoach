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

