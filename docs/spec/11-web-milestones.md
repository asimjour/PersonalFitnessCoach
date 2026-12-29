# 11. Milestones (web app for members and coaches)

Build in this order, after the server milestones each one depends on (table below). Each milestone is one pull request (or a few), ends with `make check` and `make web-check` green in CI, its journeys passing in `make web-e2e`, and its "Done when" items met. Do not start a milestone before the previous one is done. Read `10-web-app.md` fully before W0, and the sections named in each milestone before starting it.

| Web milestone | Needs server milestones | Read first |
|---|---|---|
| W0 Foundations and server support | S2 | `10-web-app.md` all; `05-api.md` §5.1; `06-events.md` §6.3; `09-infra.md` |
| W1 Accounts and coach matching | S2 | §10.5 to §10.7; `04-domain-rules.md` §4.5 |
| W2 Plans, logging, check-ins, profile, progress | S3 | §10.6, §10.7; `04-domain-rules.md` §4.6, §4.7, §4.10, §4.11, §4.16 |
| W3 Video feedback | S5 | §10.9; `04-domain-rules.md` §4.12 |
| W4 Chat and meetings | S5 | §10.6, §10.7; `04-domain-rules.md` §4.13 |
| W5 Coach desk: briefing, drafts, escalations, supervision | S4, S6 | §10.7; `04-domain-rules.md` §4.8, §4.9, §4.15 |
| W6 Polish, accessibility and dev deployment | S7 | §10.10 to §10.12 |
| W7 (optional) Admin page | S7 | §10.5 |

**Journeys** (ids `J-n`) are Playwright tests through the real UI against a real local server (§10.11). Set up data through the API in the test's setup (admin dev token, `POST /v1/admin/...`), then do everything the journey describes through the UI.

---

## W0. Foundations and server support
**Server changes** (Go, in the same pull request or a small one before it; follow `AGENTS.md` and update the spec files named):
- `GET /v1/events/cursor` → `{"cursor": "<opaque>"}`: the current head, so a new consumer starts from now (W-E1). Same visibility rules as EV-4. Add it to `05-api.md` and `06-events.md` and test it.
- Invitation URLs are `PUBLIC_URL + "/invite/" + token` (W-H3). Update `05-api.md`.
- `Cache-Control: no-store` on every `/v1` response (W-H2).
- R-V1 accepts `content_type` `video/mp4` or `video/quicktime`. Update `04-domain-rules.md` R-V1, the data model check if there is one, and tests.
- `infra/setup.sh`: enable the Firebase Hosting API; grant `github-deployer` `roles/firebasehosting.admin` and the permission to read the Cloud Run service for rewrites (`roles/run.viewer`); set the video bucket's CORS policy (W-H4) from a `WEB_ORIGINS` argument with sensible defaults. Keep the script idempotent. Update `09-infra.md`.

**Web build**
- `web/` scaffold per §10.3 and §10.4: Vite, TypeScript strict, React Router, TanStack Query, generated API types (`npm run gen:api`) and `client.ts` with error mapping (W-ER1).
- Auth: Firebase and dev modes (W-A1, W-A2), `AuthProvider`, `/v1/me` bootstrap and role routing (W-A3, W-A4). Placeholder home screens for the member, coach and admin roles.
- Layout shells: member phone shell with the five bottom tabs, coach sidebar shell. Design tokens (colors, spacing, type scale, a focus ring that meets contrast rules). Shared `ProvenanceBadge`, `ErrorView`, `Empty`, `WeightInput` (W-M3).
- Event poller and the event-to-query map (W-E1, W-E2), with the test hook from WT-2.
- Make targets: `make web-dev` (Vite with proxy; expects `make run` in another terminal), `make web-check`, `make web-e2e` (§10.11 WT-5). Add both to CI as a `web` job; `web-e2e` needs the Postgres service, builds and starts the Go server with dev auth and the controllable clock, and installs Playwright's Chromium and WebKit.
- `firebase.json` with the rewrites (W-H1) and `deploy-web.yml` (W-H5). The deploy job is skipped when `GCP_PROJECT_NUMBER` or `FIREBASE_WEB_API_KEY` is not set.
- `web/README.md`: how to run locally with two browser windows as two dev users.

**Done when**
- **J-0** In two browser contexts, a dev user signs in as a client and sees the member shell; an admin-promoted coach signs in and sees the coach shell; a signed-out visit to `/app` goes to sign-in.
- `npm run typecheck` fails if a field the app uses is removed from `api/openapi.yaml` (show it once in the pull request by trying it).
- `GET /v1/events/cursor` is in `api/openapi.yaml` with tests; invitation URLs use `/invite/`.
- `make check`, `make web-check` and `make web-e2e` pass locally and in CI.

---

## W1. Accounts and coach matching
**Member**
- First sign-in: confirm display name, unit (kg or lb), timezone (prefilled from the browser).
- Choose a coach screen: list, AI coach label, pick, "Assign me a coach" (R-M1, R-M2). Confirm before switching coach (R-M4).
- `/invite/:token` landing (W-A5): sign in, see the coach card, accept; expired and used states.
- Me tab: name, unit, timezone, my coach, change coach, sign out.

**Coach**
- Profile screen (bio, specialties, accepting clients, max clients, name, unit, timezone).
- Invitations: create, copy link, list with expiry and used state.
- Clients list (§10.7 columns available so far).
- Exercises: browse and search the library, add own.

**Done when**
- **J-1 Join by picking.** Coach Sara fills in her profile. Member Amir signs in, sets lb, sees Sara's card, picks her, and sees "Your coach is preparing your sessions". Sara sees Amir in her clients list.
- **J-1b Join by invitation.** Sara creates an invitation and copies the link. A new member opens it signed out, signs in, accepts, and lands on Today with Sara as coach. Opening the same link as a third member shows "already used".
- **J-1c Auto-assign and AI label.** With an AI coach set up through the API (agent with coach role and supervisor), a member sees it labeled "AI coach" and can ask to be assigned.
- Component tests cover loading, empty, data and error states for each new screen.

---

## W2. Plans, logging, check-ins, profile, progress
**Coach**
- Client page with tabs; Queue tab with visibility badges, create, edit (visible-session warning), delete, reorder with drag and drop and up/down buttons, copy to another client (R-Q6, R-Q10, R-Q11).
- Session editor with exercise search and own exercises.
- History and Progress tabs. Profile tab with edit, version history and the 409 reload flow (R-CP4).

**Member**
- Today (R-Q9 output, `next_reveal_at` as relative time), Session, Workout logger (W-M1, W-M2), Skip with reason, Check-in after finishing with the body area chips (R-L4) and "Later".
- "Updated by your coach" tag (R-Q7 via `session.updated` with `visible_to_client`).
- History, Progress (Recharts), profile editing in Me (no summary, R-CP3).

**Done when**
- **J-2 Plan and log.** Sara creates 5 sessions for Amir; Amir sees 4 at phone size. Amir logs session 1 in lb (weights reach the API in kg), submits a check-in without pain, sees 3 sessions and "Next session appears in 1 day". Advance the clock 24 h: Amir sees 4. Sara edits a visible session; Amir sees "Updated by your coach".
- **J-2b Reload safety.** Amir enters two sets, reloads the page, and the sets are still there. With the network blocked (Playwright `route.abort`), Finish shows "Not sent yet"; after unblocking, Retry succeeds and the history shows one log, not two.
- **J-2c Pain check-in form.** Choosing pain without an area keeps Submit disabled; with `knee_left` it submits. (The escalation is checked in J-5.)
- **J-2d Profile conflict.** Sara and Amir open the profile; Amir saves first; Sara's save shows the newer version and lets her reapply.
- Sara's queue shows the correct badge for visible, scheduled and hidden sessions at every step of J-2.

---

## W3. Video feedback
**Member**
- Videos tab, New video (W-V1, W-V1a, W-V2, W-V3), thread view with comments, replies and Close.

**Coach**
- Videos list across clients (waiting first); Video review with timeline markers, "Comment at" (W-V5), per-clip tabs, Close.
- Playback with URL refresh and the "can't play this clip" fallback (W-V4).

**Done when**
- **J-3 Video feedback.** Amir picks two short test clips (one `.mp4`, one `.mov`, committed under `web/e2e/fixtures/`, H.264, a few seconds each), adds a question, and sends. Sara opens the thread, plays clip 2, comments at 0:01.5 and 0:02.0; the thread shows as answered for Amir, who taps a comment and the player seeks to it. Amir replies (no timestamp). A 4-minute clip and a sixth clip are refused before upload.
- **J-3b Retention display.** After advancing the clock 181 days and running the tick, the thread shows "Video removed after 180 days" and its comments.
- Unit tests cover the upload state machine for both the single-PUT and resumable paths, including resuming after a failed chunk (MSW).

---

## W4. Chat and meetings
**Both views**
- Conversation component (§10.6, §10.7): text, video-thread pointers, meeting cards, system messages, provenance badges, "New" dots (W-E3), send with a client id and retry (W-M2).

**Member**
- Request a meeting (note, preferred times); meeting card with the Meet link and "Join" when scheduled.

**Coach**
- Meetings tab: schedule (date and time in the coach's timezone, Meet link validated as `https://meet.google.com/...` before sending), decline with note, cancel.

**Done when**
- **J-4 Chat.** Amir writes to Sara; within one poll Sara sees it with a New dot; Sara replies; Amir sees it. A video thread from J-3 appears in chat as a pointer that opens the thread.
- **J-4b Meeting.** Amir requests a meeting; Sara schedules it for tomorrow 18:00 her time with a Meet link; Amir's chat shows the meeting card with the link. A link that does not start with `https://meet.google.com/` is refused with a message.

---

## W5. Coach desk: briefing, drafts, escalations, supervision
**Coach**
- Today: the briefing in server order (R-B2), each item linking to where it is handled.
- Drafts: list, rendered previews per draft kind, Approve, Edit and approve (reusing the session, profile, message and comment forms), Reject with reason, the R-D4 conflict message.
- Escalations: list, Acknowledge, Resolve with a required note.
- Supervision: supervised AI coaches' clients in Clients with W-C2; meeting requests on those links handled from Meetings; buttons hidden per W-C1.
- Provenance pass: every content view shows `ProvenanceBadge` (W-6). Add a component test that renders each R-P3 label.

**Done when**
- **J-5 Pain escalation.** Amir checks in with pain in `knee_left`. Sara's Today lists the escalation first; Amir's chat shows "Flagged for your coach"; Sara acknowledges and resolves it with a note.
- **J-6 Assistant drafts** (run the stub agent as an assistant for Sara with one poll-and-react step per test step). Amir opens a video thread; Sara's Drafts lists the assistant's comment; Amir does not see it. Sara edits and approves; Amir sees it labeled "Drafted by AI, edited and approved by Sara". A rejected draft publishes nothing.
- **J-7 AI coach with supervisor.** A member picks AI coach Max; the stub agent (as Max) creates sessions and a welcome message; the member sees "Max (AI coach)" on both. The member requests a meeting; Sara (supervisor) sees the escalation and the request, and schedules it.
- **J-8 Inactivity in the briefing.** Advance 8 days and run the tick: Sara's Today lists Amir as inactive and the low queue in R-B2 order.

---

## W6. Polish, accessibility and dev deployment
- Loading, empty and error states reviewed on every screen (W-ER1 to W-ER3).
- Accessibility: keyboard use of every coach screen, labels on every input, axe checks in all journeys (WT-4), reorder usable without drag and drop.
- Phone checks: all member journeys pass on the Playwright `iPhone 14` (WebKit) and `Pixel 7` (Chromium) profiles. Safe-area padding on iOS, no horizontal scroll at 360 px.
- `manifest.webmanifest` and icons so members can "Add to Home Screen". No service worker.
- Deploy to the dev project with `deploy-web.yml`; `PUBLIC_URL` on the server set to the web address.
- Real sign-in smoke test on the deployed app with two Firebase test users (Google or email): sign in, see the right view, sign out.

**Done when**
- All journeys J-0 to J-8 pass in CI on both phone profiles (member side) and at 1280×800 (coach side).
- The dev web app is live on `https://<project>.web.app`, signs in with Firebase, talks to the dev API through the hosting rewrite, and uploads a clip to the real bucket from a phone.
- `web/README.md` has a short "Try it yourself" section: open the app on a phone and a laptop, sign in as a member and a coach, and walk through a session, a video and a chat.

---

## W7. Admin page and cleanups
- **Admin page (`/admin`, W-AD1):** Built only on the existing admin endpoints: list actors with role and kind filters, promote a human to coach or admin (or back to client), create an agent (shows the API key once with a Copy button and warning; reload shows only the prefix), issue and revoke keys, set an AI coach's supervisor, link and unlink assistants.
- **Server / spec cleanups:**
  - Extend `GET /v1/admin/actors` items with `api_keys` (prefix/metadata only, R-A4), `supervisor_id`, and `assistant_coach_ids` so `/admin` can display key prefixes after reload, revoke keys, show current supervisors, and unlink assistants without adding new endpoints.
  - Sync `05-api.md` `ClientSummary` definitions (`low_queue`, `inactive`, `visible_count`, `hidden_count`, `last_check_in`) with the server implementation (`D-W1-1`).
- **Web cleanups:**
  - Split routes with `React.lazy` so the main JS bundle stays under 500 kB minified (W-P1).
  - Clear `spotter:last-seen:*` and `spotter:workout-draft:*` keys from `localStorage` on sign-out (W-A6).

**Done when**
- **J-9** The admin promotes a newly signed-in user to coach from `/admin`; that user's next page load shows the coach view. Creating an agent shows its key once with a Copy button and warning; reloading shows only the prefix. Admin can issue/revoke keys, set an AI coach's supervisor, and link/unlink an assistant.
- Component tests for `AdminPage` and unit tests for sign-out `localStorage` cleanup pass in `make web-check`.
- Production build (`npm run build`) main entry chunk is under 500 kB minified.

---

## W8. Guided "About me" for members
**Server first**
- Migration adding `about`, `experience_level`, `training_focus`, `injury_areas`, `days_per_week`, `session_minutes`, `current_routine` to `client_profile_versions` (R-CP6).
- `GET /v1/profile/options` returning labeled lists for `experience_levels`, `training_focuses`, and `injury_areas` (R-CP7).
- `missing_fields` computed on the server on `ProfileVersion`, and `profile_incomplete` on `ClientSummary` (R-CP7).
- Validation on all new fields; clients still forbidden from writing `summary` (R-CP3, R-CP6).

**Member view (W-M5)**
- 8-step guided `/app/about-me` flow (one question per screen, progress bar, Back/Skip/Next, one-line coach visibility notice before step 1, immediate partial save with `base_version` per step, resume at first missing step).
- Starts right after first getting a coach (with "Later"), linked from Today (`"Finish your profile (n of 8)"`) while `missing_fields` is non-empty, and reopenable on any step from Me (`"Edit my profile"`).

**Coach view (W-C3)**
- Readable "Client brief" card at the top of the client's Profile tab above the editor and version history.
- Collapsible "Client brief" side panel in the Session editor with injury areas pinned at the top.
- Clients list marks clients whose profile still has missing fields (`profile_incomplete`).

**Done when**
- **J-10** Member completes the guided flow, leaves at step 4 and resumes from Today's `"Finish your profile"` card, completes the remaining steps, then reopens and edits a step later from Me.
- **J-10b** Coach sees the client brief on the Profile tab and inside the collapsible Session editor side panel (with injury areas at the top), and writes a session from it.
- **J-10c** Member cannot write `summary` (403); invalid option values or out-of-range numbers return 400.
- Component tests cover every step of the guided flow and the coach brief/panel.

---

## W9. Photos and coach profiles
**Server first**
- Image upload pipeline (`POST /v1/images`, `POST /v1/images/{id}/complete`, R-IM1 to R-IM3): single-PUT to `images/incoming/<id>`, decode JPEG/PNG/WebP (reject fake, SVG, >10 MB, >6000×6000), resize (1024 px photo / 800 px exercise) and re-encode JPEG quality 85 stripping EXIF/GPS, write `images/<id>.jpg`, delete incoming, hourly-cached signed GET URLs.
- Bucket lifecycle in `infra/setup.sh` scoped to `matchesPrefix: ["videos/"]` (owner re-run required); test verifying 180-day video retention (R-V7) never touches `images/`.
- `actors.photo_image_id` and `actors.photo_custom`: fix sign-in upsert (R-A3) so Firebase only updates `photo_url` while `photo_custom` is false; `PUT/DELETE /v1/me/photo`; `PUT /v1/admin/actors/{id}/photo`; resolve custom photo URLs everywhere `photo_url` is returned (R-IM4).
- `GET /v1/coaches/{id}` returning `CoachProfileDetail` (R-M6, 404 for unlisted non-current coaches).

**Web (W-PH1 to W-PH3)**
- Shared `Avatar` component used everywhere a person appears.
- Coach profile page (`/app/coaches/:coachId`) linked from Choose a coach and Me → My coach; coach photo shown on invitation page.
- Browser square-crop photo uploader + preview + "Use my Google photo" on Coach Profile and Member Me; AI coach photo uploader on Admin page.

**Done when**
- **J-11** Coach uploads a photo; member sees it on coach card, coach profile page, and chat; coach signing in again does not replace it with the Google photo.
- **J-11b** Member opens their coach's profile from Me; an unlisted coach that isn't theirs returns 404.
- **J-11c** Fake image, `.svg`, and 20 MB file are refused (400), and a phone JPEG with EXIF metadata comes back stripped of EXIF.
- API tests for every new rule (`R-IM1` to `R-IM4`, `R-A3`, `R-M6`, `R-V7`).

---

## W10. Exercise images
**Import & assets (one-off tool, committed)**
- `server/cmd/exerciseimages` (standalone CLI, not part of `cmd/api`): queries wger (`https://wger.de/api/v2/`), filters strictly to CC0, CC BY, or CC BY-SA licences, matches the 60 shared exercises from `00003_seed_exercises.sql`, writes `docs/exercise-images/mapping.csv` (name, wger id, image URL, licence, author, source, confidence, status), reviews low-confidence matches, downloads accepted images, resizes to 800 px longest side as JPEG, and commits them to `web/public/exercise-images/<slug>.jpg`.
- Original per-`muscle_group` SVG pictograms committed to `web/public/exercise-pictograms/<muscle_group>.svg` for any exercise without an image.

**Server first**
- Migration adding `image_path`, `image_image_id`, `image_author`, `image_license`, `image_license_url`, `image_source_url` to `exercises` and populating the matched shared exercises (R-EX1).
- `PATCH /v1/exercises/{id} {image_id}` allowing the owning coach (own exercises) or admin (shared or own exercises) to attach a ready `exercise_image` (R-EX2).
- `Exercise` and `PlanExercise.exercise` return `muscle_group`, resolved `image_url`, and all four credit fields (R-EX3).

**Web (W-EX1 to W-EX3)**
- Shared `ExerciseImage` thumbnail + lightbox modal with credit line `"Photo: <author>, <licence> (link), via wger (link)"`.
- Thumbnails in Exercise library, Session editor picker, Session cards, Workout logger (larger), and History.
- Credits page (`/app/credits`, `/coach/credits`) linked from Me and the coach sidebar.
- "Add image" uploader (`purpose: "exercise_image"`) on coach's own exercises.

**Done when**
- **J-12** Member sees exercise images in a session and the workout logger and opens the credit lightbox.
- **J-12b** Coach adds an image to their own exercise and sees it; attempting to change a shared exercise returns 403.
- Server test verifies every shared exercise with an image has all five credit fields (`image_path`, `image_author`, `image_license`, `image_license_url`, `image_source_url`) populated.

---

## W11. AI session proposals: server
**Spec & scope**
- Scope update in `AGENTS.md` §1, `01-product.md`, `02-architecture.md`, `09-infra.md`, `10-web-app.md`, and new `12-ai-proposals.md` (`R-AI1`–`R-AI12`).

**Server**
- Migrations: `proposed` value on `session_status`, `plan_sessions` AI columns (`ai_rationale`, `ai_model`, `ai_context`, `ai_requested_by`), platform `"Spotter AI"` agent actor, `coach_profiles.ai_instructions`, `coach_clients.ai_instructions` + metadata, `actors.ai_planning_consent`, and `ai_proposal_usage` daily counter table.
- `server/internal/ai`: `Proposer` interface, `VertexProposer` (`google.golang.org/genai`, `BackendVertexAI`, ADC, `ResponseMIMEType: "application/json"`, `ResponseJsonSchema`, 40 s timeout), deterministic `FakeProposer` (`GEMINI_ENABLED=0`), fixed system prompt & default coach instructions template, strict validator + single retry, golden prompt-building tests, and `make ai-smoke` manual ADC smoke test.
- Endpoints: `POST /v1/links/{link_id}/session-proposals`, `POST /v1/sessions/{id}/accept`, `POST /v1/sessions/{id}/regenerate`, `GET /v1/links/{link_id}/sessions?status=proposed`, `PATCH /v1/coach/profile {ai_instructions}`, `GET/PUT /v1/links/{link_id}/ai-instructions`, `PATCH /v1/me {ai_planning_consent}`, and `proposal.*` events excluded from client feed & cursor queries.
- `infra/setup.sh`: enable `aiplatform.googleapis.com` and grant `roles/aiplatform.user` to `spotter-api` (not run locally).
- `.github/workflows/deploy-dev.yml`: pass `GEMINI_ENABLED`, `GEMINI_MODEL`, `GEMINI_LOCATION` from repository variables when set.

**Done when**
- API & domain tests for every `R-AI1`–`R-AI12` rule, including: members get 404 on proposals and never see `proposal.*` events or any `ai_instructions`; queue invariants and tick are untouched by proposals; consent enforced (`409`); open-proposal (`409`) and daily rate (`429`) limits enforced; invalid model output retried once then `502 ai_failed`; `ai_context` contains no names/emails/IDs of people; cursor/feed parity test extended for `proposal.%`.
- Default model is `gemini-3.8-flash` on `us` multi-region without deprecated `Temperature` (using `ThinkingLevel: LOW` + `ResponseJsonSchema`).
- Withdrawing consent (`false` or `null`) or ending a coaching link deletes all open proposals (including `ai_context`) in the same transaction and emits `proposal.discarded` for each.
- `AcceptProposedSession` sets `ai_context = NULL` while preserving `ai_model`, `ai_rationale`, and `ai_requested_by` (only open proposals retain `ai_context`).
- Exact-path `routeAwareTimeout` gives 55 s only to `POST /v1/links/{id}/session-proposals` and `POST /v1/sessions/{id}/regenerate`, verified with a zero-sleep virtual-timer test showing a 35 s proposal call succeeds while an ordinary route (and non-matching `/regenerate` paths) time out at 30 s.

---

## W12. AI session proposals: web
**Coach view**
- Queue tab: "Proposals" section above the queue with "Propose a session" (optional note box + progress state), proposal cards (title, 5–8 exercises with images, "AI" badge, rationale, "View what was sent" disclosure showing `ai_context`), and actions: Edit (existing `SessionEditor` with Client brief panel), Regenerate (with note), Add to queue (with one-line queue-visibility help text), and Discard.
- Client page: "AI instructions for this client" editor showing last updated by and when.
- Profile screen: "AI instructions" editor prefilled with the server's default template when empty.

**Member view**
- Consent question at the end of "About you", Today card for members who finished "About you" without answering (`ai_planning_consent === null`), and toggle in Me. Accepted sessions show the existing provenance label.

**Done when**
- **J-13** Coach writes instructions, proposes, edits one exercise, and adds the proposal to the queue; member sees it only after that, labeled `"Drafted by AI, edited and approved by …"`.
- **J-13b** Member without consent: coach sees `"This client hasn't allowed AI-assisted planning"`; member turns consent on in Me and coach can propose.
- **J-13c** Regenerate and Discard; a fourth open proposal is refused (`409`).
- Component tests for each new screen state (all running with the fake proposer).
