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
