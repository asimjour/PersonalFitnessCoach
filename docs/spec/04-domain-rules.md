# 04. Domain rules

These rules are binding. Each has an id (for example **R-Q3**) so tests and code comments can reference it. Write at least one test per rule id.

## 4.1 Authentication
- **R-A1** Every `/v1` request needs `Authorization: Bearer <token>`. Missing or invalid → 401 `unauthenticated`.
- **R-A2** A token starting with `spk_` is an **agent API key**. Format: `spk_<prefix>_<secret>`, where `prefix` is 8 and `secret` 32 URL-safe random characters. Look up by prefix, compare the SHA-256 of the whole key in constant time, reject if revoked. Update `last_used_at` at most once per minute.
- **R-A3** Any other token is a **Firebase ID token** (or a dev token when dev auth is on). On the first valid sign-in, create a `human` actor with role `client` from the token's uid, email, name and picture. On later sign-ins, update email; update `photo_url` only while `photo_custom` is `false`; keep a display name the user has changed.
- **R-A4** The full key is returned once, at creation. Only the prefix is shown afterwards.

## 4.2 Roles
- **R-R1** `client`: human only. `coach`: human or agent. `admin`: human only.
- **R-R2** Admins promote humans to coach or admin, create agents, issue and revoke keys, set supervisors and link assistants. Only admins can do these.
- **R-R3** An agent becomes an **AI coach** when given the coach role. It must have a supervisor (a human coach or admin) before it can be listed or take clients.
- **R-R4** An agent becomes an **AI assistant** when linked to a human coach with `assistant_links`. An agent can be an AI coach or an assistant, not both.
- **R-R5** Human emails listed in `SPOTTER_ADMIN_EMAILS` (comma-separated, case-insensitive) are granted the `admin` role on sign-in (both on first sign-in and for existing human accounts) **only when the email is verified** (`email_verified: true` in Firebase ID tokens; dev tokens count as verified). Removing an email from the list does not demote an existing admin.

## 4.3 Access (implemented once in `internal/access`)
For an actor and a coaching link, the **relation** is the first that matches:
1. `admin` — the actor is an admin.
2. `client` — the actor is the link's client.
3. `coach` — the actor is the link's coach.
4. `assistant` — the actor is an agent linked to the link's coach.
5. `supervisor` — the link's coach is an AI coach and the actor is its supervisor.
6. `none`.

- **R-X1** `none` gets 404 `not_found` for anything in that link (never reveal existence).
- **R-X2** Ended links stay readable by their client and coach (history), but accept no new writes except by admins.
- **R-X3** Capability matrix:

| Action | client | coach (human) | coach (AI) | assistant | supervisor | admin |
|---|---|---|---|---|---|---|
| Read everything in the link | ✓ (except hidden sessions and drafts) | ✓ | ✓ | ✓ | ✓ | ✓ |
| Log sessions, check-ins, skip | ✓ | | | | | |
| Upload videos, open video threads | ✓ | | | | | |
| Post video comments | ✓ (general replies only, no timestamp) | ✓ | ✓ | draft | ✓ | |
| Post messages | ✓ | ✓ | ✓ | draft | ✓ | |
| Create or update sessions | | ✓ | ✓ | draft | ✓ | |
| Delete or reorder sessions | | ✓ | ✓ | | ✓ | |
| Update client profile | ✓ (goals, injuries, equipment, schedule, preferences; not summary) | ✓ | ✓ | draft | ✓ | |
| Request a meeting | ✓ | | | | | |
| Schedule or decline a meeting | | ✓ | | | ✓ | ✓ |
| Close a video thread | ✓ | ✓ | ✓ | | ✓ | |
| Decide drafts | | ✓ | | | | |
| Open escalations | | ✓ | ✓ | ✓ | ✓ | |
| Acknowledge or resolve escalations | | assignee only | | | assignee only | ✓ |

"draft" means the write is stored as a draft (§4.8) and returns 202 with the draft.
- **R-X4** Clients never see hidden sessions (`visible_from` NULL or in the future), drafts, or the internals of escalations. They do see that an escalation exists as a system message ("Your coach's supervisor has been notified").

## 4.4 Idempotent client writes
- **R-I1** Endpoints that accept a client-supplied `id` (session logs, set logs, check-ins, videos, video threads, messages, video comments) are idempotent: same id and same content → 200 with the existing record. Same id with different content → 409 `conflict`.

## 4.5 Coach matching
- **R-M1** `GET /v1/coaches` lists coaches (human and AI) that accept clients, have room (`active clients < max_clients`), and, for AI coaches, have a supervisor. Each entry has `kind` so apps can label AI coaches.
- **R-M2** A client picks a coach: requires the coach to have room. A client asks for auto-assignment: pick the eligible coach with the fewest active clients, ties broken by oldest coach. Serialize assignment (advisory lock) so capacity holds under concurrency.
- **R-M3** Invitations: a coach creates single-use tokens valid 14 days. Accepting one links the client even if the coach is not accepting new clients. Accepting your own used invitation again is a no-op; anyone else gets 409; expired gets 410.
- **R-M4** Linking ends the client's previous active link (`status = ended`, `ended_at`). Re-linking to the current coach is a no-op.
- **R-M5** Linking emits `link.started`; ending emits `link.ended`.
- **R-M6** `GET /v1/coaches/{id}` returns `CoachProfileDetail` (`CoachCard` fields plus `supervisor_name` for AI coaches) for any signed-in actor, only when the coach is listed (R-M1), is the caller's own current active coach, is the caller themselves, or the caller is an admin. Otherwise returns 404.

## 4.6 Session queue
Definitions for one active link at time *now*:
- *queued*: sessions with `status = queued`, ordered by `position`.
- *visible*: queued with `visible_from <= now`.
- *scheduled*: queued with `visible_from > now` (will appear later).
- *hidden*: queued with `visible_from IS NULL`.

Rules:
- **R-Q1 Invariant.** After every change to a link's queue, `count(visible) + count(scheduled) = min(4, count(queued))`. Restore it by setting `visible_from` on the lowest-position hidden sessions, using the time in R-Q2 or R-Q3.
- **R-Q2** When the client completes or skips a session at time *T*, the session leaves the queue, and the hidden session revealed to restore the invariant gets `visible_from = T + 24h`.
- **R-Q3** In every other case (coach creates, deletes or reorders sessions), sessions revealed to restore the invariant get `visible_from = now`.
- **R-Q4** Reordering changes `position` only. It never hides a visible or scheduled session.
- **R-Q5** The client can complete visible sessions in any order. Completing a hidden or scheduled session → 404 for the client.
- **R-Q6** The coach can edit, reorder and delete any queued session, including visible ones. Completed and skipped sessions cannot be edited or deleted (409).
- **R-Q7** A coach editing a visible session emits `session.updated` with `"visible_to_client": true` so the client can be told "updated by your coach".
- **R-Q8 Low queue.** When `count(hidden) = 0` for an active link, emit `queue.low` once and set `low_queue_alerted`. Reset the flag when a hidden session exists again.
- **R-Q9** `GET /v1/me/sessions` returns visible sessions in position order, plus `next_reveal_at` (the earliest scheduled `visible_from`, or null).
- **R-Q10** New sessions go to the end of the queue unless a `position` is given. Positions are renumbered 1..n after inserts, deletes and reorders.
- **R-Q11** `POST /v1/sessions/{id}/copy` copies a session (title, notes, exercises) to the end of the same or another link the caller coaches.

## 4.7 Logging and check-ins
- **R-L1** Completing a session: the client sends a session log with its set logs in one request. This sets the session `completed`, `completed_at = log.completed_at` (must not be in the future; may be in the past for offline sync), applies R-Q2 using `completed_at`, updates the client's `last_active_at`, and emits `session.completed`.
- **R-L2** Skipping: sets `skipped`, applies R-Q2 using the skip time, emits `session.skipped`.
- **R-L3** A check-in is allowed once per session log, by the client, within 7 days of the log. Emits `checkin.submitted`.
- **R-L4** Pain areas must come from: `neck, shoulder_left, shoulder_right, upper_back, lower_back, chest, elbow_left, elbow_right, wrist_left, wrist_right, hip_left, hip_right, knee_left, knee_right, ankle_left, ankle_right, other`. `pain = true` requires at least one area.
- **R-L5** A check-in with `pain = true` opens an escalation (reason `pain`, §4.9) in the same transaction.
- **R-L6** Logs and check-ins are append-only. No edit or delete endpoints in this phase.

## 4.8 Drafts (AI assistant writes)
- **R-D1** When the caller's relation is `assistant` and the action is one marked "draft" in R-X3, do not perform the write. Store a draft with `kind`, `target_id` and `payload` (the original request body), return 202 with the draft, and emit `draft.created`.
- **R-D2** A new pending draft with the same `coach_client_id`, `kind` and `target_id` supersedes the older pending one (`status = superseded`, emits `draft.decided`). Drafts with no target (new messages, new sessions, new comments without a thread target) never supersede each other.
- **R-D3** Only the human coach of the link decides drafts:
  - **approve**: perform the write as the coach would, with provenance `author_id = assistant`, `author_kind = agent`, `draft_id`, `approved_by = coach`, `edited_before_approval = false`.
  - **approve with edits**: same, using the edited payload provided by the coach, with `edited_before_approval = true`.
  - **reject**: optional reason; nothing is published.
  Deciding a non-pending draft → 409. Emits `draft.decided` with the outcome, plus the normal event of the published content.
- **R-D4** If the draft's target no longer accepts the write (for example the session was completed), approval returns 409 and the draft stays pending so the coach can reject it.
- **R-D5** Clients can never read drafts.

## 4.9 Escalations
- **R-E1** Assignee: if the link's coach is human, the coach; if the coach is an AI coach, its supervisor.
- **R-E2** Opened automatically: a check-in with pain (reason `pain`); a meeting request on a link with an AI coach (reason `meeting`). Opened explicitly by a coach, AI coach, assistant or supervisor with `POST /v1/escalations` (reason `health` or `agent_request`, plus a note).
- **R-E3** Opening one posts a `system` message to the conversation: "Your coach has asked a human to take a look" (AI coach) or "Flagged for your coach" (human coach), and emits `escalation.opened`. The assignee gets a push notification immediately.
- **R-E4** Only the assignee or an admin can acknowledge or resolve. Resolving needs a resolution note. Emits `escalation.updated`.
- **R-E5** If a link changes coach, open escalations move to the new assignee.

## 4.10 Provenance
- **R-P1** Every message, video comment, session and client profile version stores provenance (§3.2 of the data model) at write time.
- **R-P2** API responses include:
```json
"provenance": {
  "author": {"id": "…", "display_name": "Max", "kind": "agent"},
  "ai_involved": true,
  "approved_by": {"id": "…", "display_name": "Sara"},   // or null
  "edited_before_approval": false,
  "label": "Drafted by AI, approved by Sara"
}
```
- **R-P3** `label` values: human author → `"<name>"`; AI coach → `"<name> (AI coach)"`; approved draft → `"Drafted by AI, approved by <coach>"`; edited draft → `"Drafted by AI, edited and approved by <coach>"`; system → `"Spotter"`.

## 4.11 Client profile
- **R-CP1** Each write creates a new version (`version = previous + 1`) with provenance; versions are never changed.
- **R-CP2** Writes are partial: omitted fields keep the previous version's value.
- **R-CP3** Clients cannot write `summary` (403 if present).
- **R-CP4** Writes carry `base_version`. If it is not the latest, return 409 so the writer can reload (prevents an agent overwriting a coach's edit).
- **R-CP5** Emits `profile.updated` with the new version number.
- **R-CP6** Structured intake fields on `client_profile_versions` (`about`, `experience_level`, `training_focus`, `injury_areas`, `days_per_week`, `session_minutes`, `current_routine`) are optional and carried forward by R-CP2. Server validates every value: `experience_level` in `"", "beginner", "intermediate", "advanced"`; every entry in `training_focus` in `"strength", "muscle_gain", "fat_loss", "endurance", "mobility", "sport_performance", "general_health", "injury_recovery"` (deduplicated); every entry in `injury_areas` in the R-L4 body-area list (deduplicated); `days_per_week` in `0..7` (or `null`); `session_minutes` in `10..240` (or `null`). Invalid values return `400 bad_request`. Members can write every intake field except `summary` (R-CP3).
- **R-CP7** `GET /v1/profile/options` returns the server-defined option lists with display labels (`experience_levels`, `training_focuses`, `injury_areas`). `GET /v1/links/{link_id}/profile` (and `PATCH` responses) include `missing_fields`, listing which of the 8 intake steps (`about`, `experience_level`, `training_focus`, `goals`, `injuries`, `current_routine`, `equipment`, `schedule`) are still empty. `GET /v1/clients` includes `profile_incomplete: boolean` (`len(missing_fields) > 0`).

## 4.12 Videos
- **R-V1** `POST /v1/videos` (client) with a device id, `content_type` in `video/mp4` or `video/quicktime`, `duration_ms` ≤ 180000, `size_bytes` ≤ 500 MB: creates a `pending` video (stored as `.mp4` or `.mov` with matching `Content-Type`) and returns a signed resumable upload URL valid 1 hour.
- **R-V2** `POST /v1/videos/{id}/complete`: the server checks the object exists and its size matches, then sets `ready` and emits `video.ready`.
- **R-V3** A video thread has 1 to 5 videos owned by the client on that link. It can be created while videos are still pending. Creating one posts a `video_thread` message (with `ref_id`) in the conversation and emits `video_thread.opened`.
- **R-V4** Download URLs are signed, valid 15 minutes, and available to every relation except `none`, including agents.
- **R-V5** Timestamped comments need `video_id` from the thread and `0 ≤ timestamp_ms ≤ duration_ms`.
- **R-V6** The first coach-side comment on an open thread sets it to `answered`. Emits `video_comment.posted`.
- **R-V7** Videos older than 180 days are deleted from storage by the tick (status `deleted`); threads and comments stay.

## 4.13 Chat and meetings
- **R-C1** One conversation per link; its id is the link id. Messages are listed newest first with cursor pagination.
- **R-C2** Posting updates the client's `last_active_at` if the client posted. Emits `message.posted`.
- **R-MT1** The client requests a meeting (note, preferred times). Posts a `meeting` message, emits `meeting.requested`. If the coach is an AI coach, also opens an escalation (R-E2).
- **R-MT2** The human coach, the supervisor (AI coach links) or an admin schedules it (`scheduled_at` in the future, `meet_url` starting with `https://meet.google.com/`) or declines it with a note. Emits `meeting.updated` and posts a `meeting` message.

## 4.14 Inactivity and timers
- **R-T1** `POST /internal/tick` (secret header) runs idempotent jobs: emit `session.revealed` for scheduled sessions whose `visible_from` has passed since the last tick; emit `client.inactive` when a client on an active link has `last_active_at` (or link start) older than 7 days and no alert was sent since their last activity; delete expired videos; emit `briefing.ready` for coaches whose local time just passed 07:00.
- **R-T2** Running the tick twice in a row produces no duplicate events.

## 4.15 Daily briefing
- **R-B1** `GET /v1/coach/briefing` for a coach (human or AI) or a supervisor returns, across their links (for supervisors: across their AI coaches' links): open escalations assigned to them; pending drafts (human coaches); check-ins in the last 48 h with pain or effort ≥ 9 or feeling ≤ 2; links with `queue.low`; inactive clients; client messages and video threads waiting for a coach reply; and counts of events since `?since=` (default: 24 h ago).
- **R-B2** Items are ordered: escalations, pain check-ins, waiting video threads, waiting messages, pending drafts, low queues, inactive clients.

## 4.16 Progress
- **R-PR1** `GET /v1/links/{link_id}/progress?exercise_id=` returns per day: best set weight, best estimated 1RM (Epley: `w × (1 + reps/30)` for reps ≤ 12), total volume (Σ reps × weight), plus all-time personal records (heaviest weight, best estimated 1RM, most reps at a given weight).

## 4.17 Images and profile photos (W9)
- **R-IM1** `POST /v1/images` accepts `{id, purpose: "actor_photo"|"exercise_image", content_type: "image/jpeg"|"image/png"|"image/webp", size_bytes}` with `1 <= size_bytes <= 10 MB` (idempotent per R-I1). No SVG is ever accepted. Returns a signed single-`PUT` upload URL to `images/incoming/<id>`.
- **R-IM2** `POST /v1/images/{id}/complete` (owner or admin) checks the incoming object exists and matches `size_bytes`, decodes it as JPEG, PNG or WebP (rejecting fake/non-image files or dimensions > 6000×6000 with 400), resizes preserving aspect ratio to longest side ≤ 1024 px (`actor_photo`) or ≤ 800 px (`exercise_image`), re-encodes as baseline JPEG quality 85 (stripping all EXIF/GPS metadata), writes `images/<id>.jpg`, deletes `images/incoming/<id>`, and marks the image `ready`.
- **R-IM3** Signed GET URLs for `images/<id>.jpg` expire at the next full hour plus one hour (`Truncate(Hour) + 2h`, with GCS `StartTime = Truncate(Hour)`), producing a stable cacheable URL within each hour. The 180-day video retention job (R-V7) and bucket lifecycle rule (`matchesPrefix: ["videos/"]`) never delete `images/`.
- **R-IM4** `PUT /v1/me/photo {image_id}` sets a human actor's custom photo (`photo_image_id`, `photo_custom = true`) from their own `ready` `actor_photo` image; `DELETE /v1/me/photo` clears `photo_image_id` and sets `photo_custom = false` to restore the Firebase/Google photo. `PUT /v1/admin/actors/{id}/photo {image_id}` (admin only) sets an AI coach's photo. Every `photo_url` returned by the API resolves to the signed GET URL when a custom photo is set.

## 4.11 Exercise images (W10)
- **R-EX1** Shared library exercise images come only from wger (`https://wger.de/api/v2/`) under CC0, CC BY, or CC BY-SA licences (any version), resized to at most 800 px on the longest side as JPEG and committed under `web/public/exercise-images/<slug>.jpg`. Every shared exercise with a non-empty `image_path` must have all five credit fields populated (`image_path`, `image_author`, `image_license`, `image_license_url`, `image_source_url`).
- **R-EX2** `PATCH /v1/exercises/{id} {image_id}` attaches a `ready` image with `purpose = "exercise_image"` to an exercise:
  - For a coach-owned exercise (`owner_coach_id IS NOT NULL`), only the owning coach (or an admin) may set its image; any other actor receives `403`.
  - For a shared exercise (`owner_coach_id IS NULL`), only an admin may change its image; coaches and clients receive `403`.
  - The referenced image must be `ready`, have `purpose = "exercise_image"`, and be owned by the caller (or any owner when called by an admin); otherwise `400`/`404`.
  - Setting `image_id` via `PATCH` clears `image_path` and credit fields for that exercise so the signed URL for `image_image_id` is served instead.
- **R-EX3** Everywhere an exercise is returned (`Exercise` and `PlanExercise.exercise`), the server returns `muscle_group`, resolved `image_url` (hourly-cached signed GET URL when `image_image_id` is set, otherwise `image_path`), and `image_author`, `image_license`, `image_license_url`, `image_source_url`. When `image_url` is empty, the browser renders a built-in original SVG pictogram keyed by `muscle_group`.
