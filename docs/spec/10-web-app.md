# 10. Web app (members and coaches)

One React web app in `web/` with two views: a **member view** designed for a phone browser and a **coach view** designed for a laptop. Everyone signs in at the same address and sees the view for their role. It exists so the whole product can be used and tested end to end without an Android device, and so beta members on any phone (including iPhones) can join through a link.

The milestones that build it are in `11-web-milestones.md`. Rule ids in this file start with **W-** and are referenced from tests the same way as server rule ids.

## 10.1 Principles
- **W-1 Thin client.** The web app shows what the API returns and sends what the user does. It never re-implements a server rule: no queue math, no reveal times, no provenance labels, no capability checks, no progress math. When it needs something the API does not give, add it to the server (with a spec change) instead of computing it in the browser. Purely presentational logic is fine (formatting, unit conversion for display, sorting a list the user is looking at).
- **W-2 The API contract is the source of truth.** TypeScript types are generated from `api/openapi.yaml`. A server change that breaks the web app fails `npm run typecheck`.
- **W-3 One app, two views.** Sign-in, the API client, video playback, chat and provenance badges are shared components. Only the screens differ.
- **W-4 Phone first for members.** Member screens are built for a 360 to 430 px wide viewport, one column, large touch targets (at least 44 px), bottom tab bar. They must also work on a desktop browser. The workflows settled here are the ones the Android app will copy, so keep each screen simple and explicit.
- **W-5 Laptop first for coaches.** Coach screens target 1280 px and wider with a sidebar, and stay usable at 768 px (tablet). Not optimized for phones.
- **W-6 Transparency.** Every message, video comment, session and profile version shows the server's `provenance.label`, and an "AI" badge when `provenance.ai_involved` is true. Never build the label in the browser.

## 10.2 Out of scope for the web app
- **Offline logging** (an outbox that works without signal across app restarts), **background video upload**, and **push notifications**. These stay for the Android app. The web app polls the event feed instead (§10.8).
- In-app video recording beyond what the browser's file picker offers. Members pick or record a clip with the phone's own camera through `<input type="file" accept="video/*">`.
- A service worker or offline caching. A web app manifest for "Add to Home Screen" is allowed (W6).
- Payments, client-side AI logic, or LLM SDKs in `web/` (see `AGENTS.md` §1; server-side AI session proposals are coach-reviewed via `/v1` APIs only, `12-ai-proposals.md`).
- Admin screens, except the optional milestone W7.

## 10.3 Tech stack (fixed; do not substitute)
| Concern | Choice |
|---|---|
| Language | TypeScript, `strict: true` |
| UI | React (latest stable, 19 or newer) |
| Build and dev server | Vite. The dev server proxies `/v1`, `/health` and `/dev-storage` to the Go server on `localhost:8080`, so no CORS is needed locally |
| Routing | React Router (latest stable), data routers not required |
| Server state | TanStack Query. All API reads go through it; no global store for server data |
| API types | `openapi-typescript` generates `web/src/api/schema.d.ts` from `api/openapi.yaml` (`npm run gen:api`, committed) |
| API client | `openapi-fetch`, wrapped once in `web/src/api/client.ts` (adds the token, maps errors) |
| Sign-in | Firebase Authentication web SDK (Google and email/password) in `dev`/`prod`; dev tokens in `local`/`test` (§10.5) |
| Styling | Plain CSS modules with design tokens as CSS variables in `web/src/styles/tokens.css`. No UI component library |
| Charts | Recharts (progress charts only) |
| Dates | `Intl.DateTimeFormat` and `Intl.RelativeTimeFormat`; no date library |
| Unit and component tests | Vitest + Testing Library + MSW (fixtures typed with the generated types) |
| End-to-end tests | Playwright against a real local server (§10.11) |
| Lint and format | oxlint and Prettier |
| Hosting | Firebase Hosting, with rewrites of `/v1/**` and `/health` to the Cloud Run service `spotter-api` (§10.12) |

Add another dependency only when the browser or the libraries above cannot reasonably do the job, and name it in the pull request description.

## 10.4 Folder layout
```
web/
  index.html
  package.json, vite.config.ts, tsconfig.json, playwright.config.ts
  firebase.json, .firebaserc        hosting config (§10.12)
  public/                            icons, manifest.webmanifest
  src/
    main.tsx, App.tsx                router and providers
    config.ts                        reads VITE_* variables
    api/
      schema.d.ts                    generated, do not edit
      client.ts                      openapi-fetch wrapper, auth header, error mapping
      queries/                       one file per area: me.ts, coaches.ts, sessions.ts, videos.ts, chat.ts, ...
      events.ts                      event poller and query invalidation (§10.8)
    auth/                            Firebase and dev sign-in, AuthProvider, RequireRole
    components/                      shared: ProvenanceBadge, VideoPlayer, ChatThread, WeightInput, Empty, ErrorView, ...
    member/                          member screens (phone layout, bottom tabs)
    coach/                           coach screens (sidebar layout)
    admin/                           only in W7
    lib/                             units.ts, ids.ts (uuid v4), format.ts, storage.ts (localStorage helpers)
    styles/                          tokens.css, global.css
  e2e/                               Playwright journeys and helpers
```

## 10.5 Sign-in and routing
- **W-A1** `VITE_AUTH_MODE=firebase` uses the Firebase web SDK. The ID token from `getIdToken()` is sent as `Authorization: Bearer <token>`; the SDK refreshes it. On a 401 the client refreshes the token once and retries, then signs the user out.
- **W-A2** `VITE_AUTH_MODE=dev` (only in `local`/`test` builds) shows a dev sign-in form: uid and email, plus quick buttons for the demo actors from `spotter seed-demo`. It sends `dev:<uid>:<email>` tokens and keeps them in `sessionStorage`, so two browser windows can be two different people. A production build must refuse to start with dev mode (build-time check).
- **W-A3** After sign-in the app calls `GET /v1/me` and routes by role:
  - `client` → member view at `/app`. With no active link → the "choose a coach" flow.
  - `coach` → coach view at `/coach`. Human coaches who supervise AI coaches see the supervised clients in the same view.
  - `admin` → a page that says which CLI commands to use (or the admin view, if W7 is built).
- **W-A4** Routes a role cannot use redirect to that role's home. This is navigation only; the server still enforces every permission.
- **W-A5** `/invite/:token` works signed out: it asks the user to sign in, then shows the invitation (`GET /v1/invitations/{token}`) and an Accept button. Expired (410) and used (409) invitations show a clear message.
- **W-A6** Sign-out clears the session token, TanStack Query cache, and this app's `localStorage` keys (`spotter:last-seen:*` and `spotter:workout-draft:*`), leaving unrelated keys untouched.
- **W-P1** Web routes are code-split per route with `React.lazy` so the main entry bundle stays under 500 kB minified.

## 10.6 Member view (phone)
Bottom tabs: **Today**, **History**, **Videos**, **Chat**, **Me**.

| Screen | Content | API |
|---|---|---|
| Choose a coach | Coach cards (photo, name, bio, specialties, "AI coach" label when `kind = agent`, capacity), "Pick" per card and "Assign me a coach". Confirm before switching away from a current coach (R-M4) | `GET /v1/coaches`, `POST /v1/me/coach` |
| Today | Up to 4 session cards in server order; "Next session appears <relative time>" from `next_reveal_at`; "Updated by your coach" tag on sessions with a `session.updated` event where `visible_to_client` is true since the member last opened them | `GET /v1/me/sessions`, events |
| Session | Exercises with target sets, reps, weight (in the member's unit), rest, notes, provenance badge; buttons Start and Skip (with optional reason) | `GET /v1/sessions/{id}`, `POST /v1/sessions/{id}/skip` |
| Workout logger | One card per exercise, set rows prefilled from targets, editable reps and weight, optional RPE, tick to mark a set done, optional rest timer (browser only), Finish | `POST /v1/sessions/{id}/log` |
| Check-in | Shown right after Finish: effort 1 to 10, feeling 1 to 5, pain yes/no, body area chips from R-L4 (at least one when pain is yes), note. "Later" allowed; the History entry offers it again for 7 days (R-L3) | `POST /v1/session-logs/{id}/check-in` |
| History | Completed and skipped sessions, newest first, with sets and check-in | `GET /v1/links/{id}/history` |
| Progress | Exercise picker, chart of best weight and estimated 1RM per day, personal records list. Values come from the API; the browser only converts units | `GET /v1/links/{id}/progress` |
| Videos | Threads with status (open, answered, closed); "New video" | `GET /v1/links/{id}/video-threads` |
| New video | Pick or record up to 5 clips, optional question, per-clip upload progress, Send | §10.9 |
| Video thread | Player, comment list with timestamps (tap to seek), reply box (no timestamp for members, R-X3), Close | `GET /v1/video-threads/{id}`, comments, close |
| Chat | One conversation; text, video-thread pointers (open the thread), meeting cards, system messages; "Request a meeting" | messages, meetings |
| Me | Name, unit (kg/lb), timezone (defaults to the browser's), my coach, change coach, profile (goals, injuries, equipment, schedule, preferences; not summary), sign out | `PATCH /v1/me`, profile |

- **W-M1 Workout in progress survives a reload.** While logging, the in-progress log (with its client-generated `id` and set ids) is saved in `localStorage` after every change and restored on return. It is removed after the server confirms the log. This is crash safety, not offline mode: if the network is down at Finish, show "Not sent yet" with a Retry button that resends the same ids (R-I1).
- **W-M2 Every create that accepts a client id sends one.** Session logs, set logs, check-ins, videos, video threads, messages and comments get a UUID v4 generated before the first attempt, and retries reuse it. A 409 on retry means the content differs; show an error and reload.
- **W-M3 Units.** The API is always kg. The member's `unit_pref` controls display and input: 1 kg = 2.20462 lb, shown with one decimal, trailing ".0" dropped. Coaches see weights in their own `unit_pref`.
- **W-M4 Hidden things stay hidden.** The member view never asks for hidden sessions or drafts. If a link it holds returns 404 (for example a session that is no longer visible), it shows "This is no longer available" and goes back.
- **W-M5 Guided "About me" intake (W8).** `/app/about-me` presents one question per screen across 8 steps (About you, Experience level, Focus, Goals, Injuries, Current routine, Equipment, Schedule & preferences), using option lists from `GET /v1/profile/options`, with a progress bar, Back, Skip, and Next. Before step 1, a one-line notice explains that the member's coach will see these answers. Each step saves immediately via partial `PATCH /v1/links/{link_id}/profile` (`base_version`) so leaving and returning resumes at the first missing step. Starts after a member first gets a coach (with "Later" allowed); Today shows `"Finish your profile (n of 8)"` while `missing_fields` is non-empty; Me offers `"Edit my profile"` to reopen on any step.

## 10.7 Coach view (laptop)
Sidebar: **Today** (briefing), **Clients**, **Videos**, **Drafts** (human coaches with an assistant), **Escalations**, **Exercises**, **Profile**, **Invitations**.

| Screen | Content | API |
|---|---|---|
| Today | The briefing in server order (R-B2), each item linking to where it is handled | `GET /v1/coach/briefing` |
| Clients | Table: name, coach (when supervising an AI coach: "Max (AI coach)"), last active, visible / hidden counts, last check-in, flags (low queue, inactive) | `GET /v1/clients` |
| Client | Tabs: **Queue**, **History**, **Progress**, **Profile**, **Videos**, **Chat**, **Meetings** | per link |
| Queue | Sessions in order with a visibility badge (`visible`, `scheduled` with time, `hidden`); create, edit, delete, reorder (drag and drop plus up/down buttons), copy to another client. Editing a visible session warns "Your client can see this session" | sessions endpoints |
| Session editor | Title, notes, exercises from the library (search, add own), target sets, reps, weight, rest, notes; reorder exercises | `GET/POST /v1/exercises`, create/patch |
| Profile | Latest version with provenance, edit form with `base_version`; on 409 show the newer version and let the coach reapply their edits; version history | profile endpoints |
| Videos | Threads across all clients, filter by status, waiting first | per link lists |
| Video review | Player with comment markers on the timeline; "Comment at 0:12.4" button that pauses and captures `currentTime`; per-clip tabs; close thread | §10.9 |
| Chat | Same component as the member view | messages |
| Meetings | Requests with note and preferred times; Schedule (date, time in the coach's timezone, Meet link that must start with `https://meet.google.com/`), Decline with note, Cancel | `PATCH /v1/meetings/{id}` |
| Drafts | Pending drafts grouped by client; preview rendered like the published content; **Approve**, **Edit and approve** (opens the same form as the target kind, prefilled with the payload), **Reject** with optional reason. A 409 on approve shows "This can no longer be applied; reject it" (R-D4) | drafts endpoints |
| Escalations | Open and acknowledged items assigned to the coach; Acknowledge; Resolve with a required note | escalations endpoints |
| Exercises | Shared and own exercises; add own | exercises |
| Profile | Bio, specialties, accepting clients, max clients, display name, unit, timezone | `PATCH /v1/coach/profile`, `PATCH /v1/me` |
| Invitations | Create (shows the link with a Copy button), list with expiry and used state | invitations |

- **W-C1** Buttons for actions the coach's relation cannot do are not shown (for example Decide drafts for an AI coach's supervisor). This mirrors R-X3 for convenience only; the server decides.
- **W-C2** When the coach is looking at an AI coach's client as supervisor, the client header says "Coached by Max (AI coach), you supervise".
- **W-C3 Client brief (W8).** Each client's Profile tab opens with a readable "Client brief" card above the editor and version history. The Session editor includes a collapsible "Client brief" side panel with injury areas always visible at the top. The Clients table marks clients with `profile_incomplete`.
- **W-PH1 Avatars everywhere (W9).** A shared `Avatar` component renders an actor's `photo_url` (or initials on a deterministic high-contrast color derived from `id`) everywhere a person appears: coach cards, coach profile page, invitation page, clients list, client detail header, chat (both sides), video comments, briefing, and admin page.
- **W-PH2 Coach profile & photo upload (W9).** Members can open `/app/coaches/:coachId` from Choose a coach or Me → My coach to view a coach's full profile (large photo, AI coach label, supervisor name, bio, specialties, Pick button). Coaches on `/coach/profile` and members on `/app/me` can crop a square photo in the browser, preview, upload through `/v1/images`, and revert with "Use my Google photo".
- **W-PH3 Admin AI coach photo (W9).** Each AI coach row on `/admin` allows uploading and assigning a custom photo via `PUT /v1/admin/actors/{id}/photo`.
- **W-EX1 Exercise thumbnails & pictogram fallback (W10).** A shared `ExerciseImage` component displays an exercise's `image_url` or an original per-`muscle_group` SVG pictogram when no photo is set. Thumbnails appear in the exercise library, the session editor picker, session cards, the workout logger (larger), and history.
- **W-EX2 Image lightbox & attribution (W10).** Tapping an exercise image opens a large modal view showing the credit line `"Photo: <author>, <licence> (link), via wger (link)"` whenever credit metadata is present.
- **W-EX3 Credits page & coach custom exercise images (W10).** A Credits page (`/app/credits` linked from Me, `/coach/credits` linked from the coach sidebar) lists every shared exercise image with its attribution links. In the coach Exercises library, each coach-owned exercise has an "Add image" uploader (`purpose: "exercise_image"`) calling `PATCH /v1/exercises/{id}`; shared exercises do not show the upload action for non-admin coaches.
- **W-AI1 Coach Proposals section (W12).** On a client's Queue tab, above the session queue (shown only when the caller is the link's human coach on an active link, mirroring R-AI8/W-C1), a "Proposals" section lets the coach click "Propose a session" (opening an optional note input and showing a generating state up to ~40 seconds). When the client's `ai_planning_consent` is not `true`, the section displays `"This client hasn't allowed AI-assisted planning"` and disables proposing. Each open proposal card renders the title, an `"AI"` badge, rationale, 5–8 exercises with `<ExerciseImage>` thumbnails, a `"View what was sent"` disclosure formatting `ai_context` (shown only on open `status = "proposed"` sessions, never on accepted/queued sessions since `AcceptProposedSession` clears `ai_context = NULL`), and actions: **Edit** (existing `SessionEditor` with the W8 `ClientBriefSidePanel`), **Regenerate** (with optional note), **Add to queue** (with one-line help text noting queue rules decide when the client sees it), and **Discard**.
- **W-AI2 Client-specific AI instructions (W12).** On the coach's client page (Queue tab, human coach of active link only), an `"AI instructions for this client"` editor loads and saves `GET/PUT /v1/links/{link_id}/ai-instructions` and displays who last updated it and when.
- **W-AI3 Coach standing AI instructions (W12).** On `/coach/profile`, an `"AI instructions"` editor prefills with `default_ai_instructions` when `ai_instructions` is empty, saves via `PATCH /v1/coach/profile`, and lets the coach reset to the default template.
- **W-AI4 Member AI-planning consent (W12).** At the end of `/app/about-me` (when `ai_planning_consent` is still `null`), the flow asks `"Let your coach use AI (Google Gemini) to help draft your sessions from these answers?"` with **Yes** and **No** buttons calling `PATCH /v1/me {ai_planning_consent}`. Members who already finished "About you" (`missing_fields` empty) and have `ai_planning_consent === null` see the same question as a card on Today. `/app/me` includes a toggle to change `ai_planning_consent` at any time. Accepted AI proposals display the existing provenance label (`R-P3`).

## 10.7a Admin view (W7)
- **W-AD1** `/admin` is available to the `admin` role and uses only the existing admin endpoints (`05-api.md`):
  - Lists actors with role and kind filters (`GET /v1/admin/actors`).
  - Promotes/changes human roles (`client`, `coach`, `admin`) via `POST /v1/admin/actors/{id}/role`.
  - Creates AI coach (`role: "coach"`) or assistant (`role: "none"`) agents via `POST /v1/admin/agents`, displaying the full API key **once** with a Copy button and warning; reloading shows only key prefixes (`api_keys`, R-A4).
  - Issues additional keys (`POST /v1/admin/agents/{id}/keys`) and revokes keys (`DELETE /v1/admin/keys/{key_id}`).
  - Assigns an AI coach's human supervisor (`PUT /v1/admin/coaches/{id}/supervisor`).
  - Links and unlinks assistant agents to human coaches (`POST /v1/admin/assistants`, `DELETE /v1/admin/assistants/{assistant_id}/{coach_id}`).

## 10.8 Live updates (polling the event feed)
- **W-E1** One poller per signed-in tab calls `GET /v1/events?after=<cursor>` every 10 seconds while the tab is visible, and every 60 seconds while hidden. It starts from `GET /v1/events/cursor` (the current head, added in W0) so it never replays history.
- **W-E2** Each event invalidates the TanStack Query keys for its area (for example `message.posted` → that link's messages; `session.revealed` → `me/sessions`; `video_comment.posted` → that thread; any `draft.*` → drafts; `escalation.*` → escalations and briefing). The mapping lives in one table in `api/events.ts` with a unit test per event type in `06-events.md` §6.4.
- **W-E3** "New" dots (unread chat, answered video threads) compare item times with a per-link "last seen" time kept in `localStorage`. This is display state only; there is no read receipt on the server.
- **W-E4** After any write the app also invalidates the affected queries directly, so the user never waits for the poller to see their own change.

## 10.9 Videos in the browser
- **W-V1 Picking clips.** `<input type="file" accept="video/*" multiple>` (phones offer the camera and the library). For each file, read `duration` from a hidden `<video>` element's metadata. Refuse clips over 3 minutes and more than 5 clips with a friendly message before uploading; the server enforces the same limits (R-V1).
- **W-V2 Uploading.** `POST /v1/videos` with a client id, the file's content type, `duration_ms` and `size_bytes`; then follow the returned `upload` instructions exactly (`method`, `url`, `headers`). Support both a single `PUT` (local storage) and the Google Cloud Storage resumable protocol (`POST` with `x-goog-resumable: start`, then `PUT` to the returned session URI in 8 MiB chunks, resuming after a failed chunk). Show per-clip progress. Then `POST /v1/videos/{id}/complete`.
- **W-V3** The thread may be created while clips are still uploading (R-V3). The New video screen creates the thread after the clips are created and keeps uploading; leaving the page stops the upload (no background upload), and the thread shows "Upload not finished, tap to resume" for the member's own pending clips while the file is still selected in that tab, otherwise "Upload failed, add the clip again".
- **W-V1a Formats.** The server accepts `video/mp4` and `video/quicktime` (.mov) after the W0 change to R-V1. Send the file's own `type`; if the browser gives an empty type, use `video/quicktime` for `.mov` and `video/mp4` for `.mp4`, and refuse anything else.
- **W-V4 Playback.** `GET /v1/videos/{id}/download` gives a URL valid 15 minutes. Fetch it when the player opens and again when it is older than 12 minutes or playback errors. If the browser cannot decode the clip (the `<video>` element fires `error` with `MEDIA_ERR_SRC_NOT_SUPPORTED`, typically an iPhone HEVC clip in a browser without HEVC hardware decoding), show "This browser can't play this clip. Try Safari or Edge, or download it" with a Download link to the same signed URL. Comments still work against the clip's duration. Server-side conversion to H.264 is a later decision, not part of these milestones. Videos with status `deleted` show "Video removed after 180 days" and keep their comments.
- **W-V5 Timestamps.** Comments show `m:ss.d`. Clicking one selects its clip and seeks to `timestamp_ms`. The coach's "Comment at" button sends `timestamp_ms = round(currentTime × 1000)` for the clip being played.

## 10.10 Errors, loading and empty states
- **W-ER1** `client.ts` turns the error body (`05-api.md` §5.1) into a typed error. `400` shows the message next to the form; `401` follows W-A1; `403` and `404` show "Not available"; `409` shows the server message with a Reload action; `410` (invitations) shows "This link has expired"; `5xx` and network errors show a retry banner with the request id when the server returns one.
- **W-ER2** Every list has an empty state that tells the user what to do next (for example the member's Today with no sessions: "Your coach is preparing your sessions").
- **W-ER3** No spinner longer than needed: show cached data while refetching.

## 10.11 Testing
| Level | Tool | What |
|---|---|---|
| Unit | Vitest | `lib/` (units, formatting, ids), the event-to-query map (W-E2), the error mapping (W-ER1), the upload state machine (W-V2) |
| Component | Vitest + Testing Library + MSW | each screen renders loading, empty, data and error states; forms send the right body; fixtures are typed with the generated schema types |
| End to end | Playwright | the journeys in `11-web-milestones.md`, against a real server started with `make run` settings (dev auth, controllable clock, local storage), a fresh database per run, data set up through the API |

- **WT-1** End-to-end tests run the member side at a phone viewport (Playwright's `Pixel 7` and `iPhone 14` devices) and the coach side at 1280×800, in separate browser contexts signed in as different dev users.
- **WT-2** Time moves only through `POST /v1/admin/clock/advance`. No test sleeps; wait on visible UI state with Playwright's auto-waiting assertions, and trigger the event poller with a test hook (`window.__spotterPollNow()` exposed only in `test` builds) instead of waiting 10 seconds.
- **WT-3** Each journey's test name includes its id (for example `J-2 member logs a session`).
- **WT-4** Accessibility: every journey runs `@axe-core/playwright` on each screen it visits and fails on serious or critical issues.
- **WT-5** `make web-check` runs typecheck, lint, format check, unit and component tests, and the build. `make web-e2e` starts Postgres and the server, then runs Playwright. CI runs both.

## 10.12 Hosting and deployment
- **W-H1** Firebase Hosting serves the built app from `web/dist` in the same Google Cloud project as the server. `firebase.json` rewrites `/v1/**` and `/health` to the Cloud Run service `spotter-api` in `us-central1`, and everything else to `/index.html`. The app and the API share one origin, so no CORS is needed for API calls.
- **W-H2** The server sends `Cache-Control: no-store` on every `/v1` response so the hosting layer never caches API data.
- **W-H3** `PUBLIC_URL` (server config) is the web app's address, for example `https://<project>.web.app`. Invitation URLs are `PUBLIC_URL + "/invite/" + token`.
- **W-H4** The video bucket has a CORS policy allowing `PUT`, `POST` and `GET` from the web app's origins (the `*.web.app` and `*.firebaseapp.com` addresses, plus `http://localhost:5173` in dev), with the headers the resumable protocol needs (`Content-Type`, `Content-Range`, `x-goog-resumable`) and `Location` exposed.
- **W-H5** `.github/workflows/deploy-web.yml` on push to `main` (when `web/**` or `api/openapi.yaml` changed) and manual dispatch: authenticate through Workload Identity Federation as `github-deployer`, `npm ci`, `npm run build` with the Firebase web config from repository variables, deploy with `firebase-tools` to the live channel. Pull requests deploy to a preview channel that expires after 7 days. No service account key anywhere.
- **W-H6** The Firebase web config (`apiKey`, `authDomain`, `projectId`, `appId`) is not secret and is set as GitHub repository variables `FIREBASE_WEB_*`, read at build time as `VITE_FIREBASE_*`.
