---
trigger: glob
globs: "web/**"
description: Rules for the React web app (members and coaches)
---

# Web app

- The spec is `docs/spec/10-web-app.md`; the build order is `docs/spec/11-web-milestones.md`. Read the sections a milestone names before starting it.
- Thin client (W-1): never re-implement a server rule in the browser (queue, reveal times, provenance labels, permissions, progress math). If the API lacks something, add it to the server with a spec change.
- Use only the stack in §10.3. Name any new dependency in the pull request description.
- All API calls go through `src/api/client.ts` with the generated types in `src/api/schema.d.ts`. Never hand-write request or response types; run `npm run gen:api` after `api/openapi.yaml` changes and commit the result.
- All server data goes through TanStack Query, with keys defined next to the query in `src/api/queries/`. Invalidate on writes (W-E4) and through the event map (W-E2).
- Every create that accepts a client id sends a UUID generated before the first attempt; retries reuse it (W-M2).
- Weights are kg in the API; convert only for display and input with `src/lib/units.ts` (W-M3).
- Show `provenance.label` exactly as the server sends it, with the AI badge when `ai_involved` (W-6).
- Member screens: design at 390 px wide first, touch targets at least 44 px. Coach screens: 1280 px first, usable at 768 px.
- Accessibility: every input has a label, every action works with the keyboard, color is never the only signal.
- No `localStorage` for tokens in Firebase mode (the SDK manages them). `localStorage` holds only the in-progress workout (W-M1) and "last seen" times (W-E3).
- Tests: component tests for loading, empty, data and error states of each screen; Playwright journeys named with their `J-n` id; no sleeps (WT-2).
- Run `make web-check` before saying a task is done; also `make web-e2e` for any milestone with journeys.
