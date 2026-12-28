# 05. API

REST over HTTPS, JSON, base path `/v1`. Document every endpoint in `api/openapi.yaml`. Rule ids refer to `04-domain-rules.md`.

## 5.1 Conventions
- Auth: `Authorization: Bearer <Firebase ID token | dev token | spk_ API key>` (R-A1 to R-A3).
- JSON uses `snake_case`; timestamps RFC 3339 UTC; ids are UUIDs; weights in kg.
- Unknown fields → 400. Bodies over 1 MiB → 413.
- Lists: `?limit=` (default 50, max 200), `?cursor=` (opaque string). Response: `{"items": [...], "next_cursor": "…" | null}`.
- Content objects (sessions, messages, comments, profile versions) include `provenance` (R-P2).
- Writes by an assistant that become drafts return **202** with `{"draft": Draft}` (R-D1).
- Every `/v1` response sends `Cache-Control: no-store` (W-H2).

### Error body and codes
```json
{"error": {"code": "not_found", "message": "session not found"}}
```
| HTTP | code | When |
|---|---|---|
| 400 | `bad_request` | malformed JSON, unknown field, validation failure (message names the field) |
| 401 | `unauthenticated` | missing, invalid, expired or revoked credentials |
| 403 | `forbidden` | the caller's relation or role cannot do this (R-X3) |
| 404 | `not_found` | does not exist or relation `none` (R-X1) |
| 409 | `conflict` | state conflict: duplicate, stale `base_version`, draft already decided, idempotency mismatch, capacity |
| 410 | `expired` | expired invitation |
| 413 | `too_large` | body over 1 MiB |
| 429 | `rate_limited` | per-actor or daily AI proposal rate limit exceeded (R-AI9) |
| 500 | `internal` | unexpected error (log it with the request id) |
| 502 | `ai_failed` | AI session proposal failed or failed validation after retry (R-AI6) |

## 5.2 Endpoints

### Health and time
| Method and path | Who | Notes |
|---|---|---|
| `GET /health` | anyone | `{"status":"ok","version":"…"}`; 503 if the database is unreachable (local alias `/healthz`) |
| `GET /v1/time` | any actor | `{"now": "…"}` from the server clock (useful with the controllable clock) |
| `POST /v1/admin/clock/advance` | admin, controllable clock only | `{"seconds": 86400}` → `{"now": "…"}`; 404 when disabled |
| `POST /internal/tick` | Cloud Scheduler | header `X-Tick-Secret`; runs R-T1; returns counts per job |

### Me and devices
| Method and path | Who | Body → response |
|---|---|---|
| `GET /v1/me` | any | → `{actor, link?, coach_profile?}`. `link` is the client's active link with its coach; `coach_profile` for coaches |
| `PATCH /v1/me` | humans | `{display_name?, unit_pref?, timezone?, ai_planning_consent?}` → same as GET (`ai_planning_consent`: boolean, R-AI10) |
| `PUT /v1/me/photo` | humans | `{image_id}` → `MeResponse` (sets custom photo, R-IM4) |
| `DELETE /v1/me/photo` | humans | → `MeResponse` (clears custom photo back to Google photo, R-IM4) |
| `POST /v1/devices` | humans | `{fcm_token, platform}` → 204 (upsert by token) |
| `DELETE /v1/devices/{fcm_token}` | humans | → 204 |

### Admin
| Method and path | Body → response |
|---|---|
| `POST /v1/admin/agents` | `{display_name, role: "coach"|"none", bio?, specialties?}` → `{actor, api_key: {id, prefix, key}}` (full key shown once) |
| `POST /v1/admin/agents/{id}/keys` | `{label?}` → `{id, prefix, key}` |
| `DELETE /v1/admin/keys/{key_id}` | → 204 (revoke) |
| `POST /v1/admin/actors/{id}/role` | `{role}` → actor (humans: client/coach/admin; agents: coach only) |
| `PUT /v1/admin/actors/{id}/photo` | `{image_id}` → actor (sets an AI coach's photo, R-IM4) |
| `PUT /v1/admin/coaches/{id}/supervisor` | `{supervisor_id}` → coach profile (target must be an AI coach; supervisor a human coach or admin) |
| `POST /v1/admin/assistants` | `{assistant_id, coach_id}` → 201 |
| `DELETE /v1/admin/assistants/{assistant_id}/{coach_id}` | → 204 |
| `GET /v1/admin/actors?role=&kind=` | → list of `AdminActor` (`Actor` plus `api_keys: [{id, prefix, label, created_at, last_used_at, revoked_at}]` with prefix only per R-A4, `supervisor_id?`, and `assistant_coach_ids`) |

### Coaches and matching
| Method and path | Who | Body → response |
|---|---|---|
| `GET /v1/coaches` | clients | → list of `CoachCard {id, kind, display_name, photo_url, bio, specialties, active_clients, max_clients}` (R-M1) |
| `GET /v1/coaches/{id}` | any actor | → `CoachProfileDetail` (`CoachCard` fields + `supervisor_name`); 404 unless listed (R-M1), caller's current coach, self, or admin (R-M6) |
| `POST /v1/me/coach` | clients | `{coach_id}` or `{auto: true}` → `Link` (R-M2) |
| `PATCH /v1/coach/profile` | coaches | `{bio?, specialties?, accepting_clients?, max_clients?, ai_instructions?}` → coach profile (includes `ai_instructions`, `default_ai_instructions` for coaches only, R-AI3/R-AI4) |
| `PUT /v1/links/{link_id}/ai-instructions` | human coach of active link | `{text}` (≤ 4,000 chars) → `{text, updated_at, updated_by}` (coach side only, R-AI3/R-AI4/R-AI8) |
| `GET /v1/links/{link_id}/ai-instructions` | human coach of link (or admin) | → `{text, updated_at, updated_by}` (403/404 for members, R-AI4/R-AI8) |
| `GET /v1/clients` | coaches, assistants, supervisors | → list of `ClientSummary {link_id, client, coach: {id, display_name, kind}, started_at, last_active_at, visible_count, hidden_count, last_check_in?, low_queue, inactive, profile_incomplete}`. Server-computed (D-W1-1, R-CP7): `visible_count` counts queued sessions with `visible_from <= now`; `hidden_count` counts queued sessions with `visible_from IS NULL`; `low_queue` is `hidden_count == 0` (R-Q8); `inactive` is `COALESCE(client.last_active_at, link.started_at) <= now - 7 days` (R-T1); `last_check_in` is the latest check-in on the link or `null`; `profile_incomplete` is `true` when `missing_fields` is non-empty |
| `GET /v1/links/{link_id}` | any relation | → `Link {id, coach, client, status, source, started_at, ended_at}` |
| `POST /v1/invitations` | coaches | → 201 `{id, token, url, expires_at}` (`url` is `PUBLIC_URL + "/invite/" + token`, W-H3) |
| `GET /v1/invitations` | coaches | → list |
| `GET /v1/invitations/{token}` | any | → `{coach: CoachCard, expires_at, expired, used}` |
| `POST /v1/invitations/{token}/accept` | clients | → `Link` (R-M3) |

### Exercises
`Exercise {id, name, description, muscle_group, equipment, owner_coach_id, image_url, image_author, image_license, image_license_url, image_source_url, created_at}` (R-EX1 to R-EX3).

| Method and path | Who | Body → response |
|---|---|---|
| `GET /v1/exercises?q=` | any | shared library plus the caller's own (coaches) → list |
| `POST /v1/exercises` | coaches | `{name, description?, muscle_group?, equipment?}` → 201 exercise |
| `PATCH /v1/exercises/{id}` | owner coach (own), admin (shared or own) | `{image_id}` → Exercise (R-EX2) |

### Sessions
`Session {id, link_id, position, title, notes, status, visible_from, completed_at, exercises: [PlanExercise], provenance, ai_rationale?, ai_model?, ai_context?, ai_requested_by?}` (`ai_*` fields are omitted on all member-facing responses, R-AI4);
`PlanExercise {id, exercise: {id, name, muscle_group, image_url, image_author, image_license, image_license_url, image_source_url}, position, target_sets, target_reps, target_weight_kg, rest_seconds, notes}`.

| Method and path | Who | Body → response |
|---|---|---|
| `GET /v1/me/sessions` | clients | → `{sessions: [Session], next_reveal_at}` (R-Q9; never includes `proposed` sessions) |
| `GET /v1/links/{link_id}/sessions?status=queued|completed|skipped|proposed` | coach side (human coach only for `proposed`) | → all sessions including hidden, with `visibility: visible|scheduled|hidden` (`status=proposed` returns open proposals with `ai_rationale`, `ai_model`, `ai_context`) |
| `POST /v1/links/{link_id}/sessions` | coach side (assistant → draft) | `{title, notes?, position?, exercises: [{exercise_id, target_sets, target_reps, target_weight_kg?, rest_seconds?, notes?}]}` → 201 Session |
| `POST /v1/links/{link_id}/session-proposals` | human coach of active link | `{note?}` → 201 Session (`status: "proposed"`, R-AI3–R-AI10; 409 if no consent or ≥ max open proposals; 429 if daily limit reached; 502 `ai_failed` on failure) |
| `POST /v1/sessions/{id}/accept` | human coach of active link | `{position?}` → 200 Session (`status: "queued"`, R-AI7) |
| `POST /v1/sessions/{id}/regenerate` | human coach of active link | `{note?}` → 200 Session (`status: "proposed"`, replaced in place, R-AI7) |
| `GET /v1/sessions/{id}` | any relation (clients: visible or done only; 404 on `proposed`) | → Session |
| `PATCH /v1/sessions/{id}` | coach side (assistant → draft; human coach only on `proposed`) | same fields as create, all optional; `exercises` replaces the list → Session (editing a proposal preserves `author = Spotter AI` and sets `edited_before_approval = true`) |
| `DELETE /v1/sessions/{id}` | coach side (not assistant) | → 204 |
| `PUT /v1/links/{link_id}/sessions/order` | coach side (not assistant) | `{session_ids: [...]}` (all queued ids, new order) → list |
| `POST /v1/sessions/{id}/copy` | coach side (not assistant) | `{link_id}` → 201 Session (R-Q11) |

### Logging and check-ins
| Method and path | Who | Body → response |
|---|---|---|
| `POST /v1/sessions/{id}/log` | client | `{id, started_at?, completed_at, notes?, sets: [{id, exercise_id, set_number, reps?, weight_kg?, duration_seconds?, rpe?}]}` → 201 (200 on idempotent repeat) `SessionLog` (R-L1, R-I1) |
| `POST /v1/sessions/{id}/skip` | client | `{reason?}` → Session |
| `POST /v1/session-logs/{id}/check-in` | client | `{id, effort, feeling, pain, pain_areas?, note?}` → 201 `CheckIn` (R-L3 to R-L5) |
| `GET /v1/links/{link_id}/history` | any relation | → list of `{session, log, sets, check_in?}` newest first |
| `GET /v1/links/{link_id}/progress?exercise_id=` | any relation | → R-PR1 |

### Client profile
| Method and path | Who | Body → response |
|---|---|---|
| `GET /v1/profile/options` | any actor | → `{experience_levels: [{value, label}], training_focuses: [{value, label}], injury_areas: [{value, label}]}` (R-CP7) |
| `GET /v1/links/{link_id}/profile` | any relation | → latest `ProfileVersion {version, about, experience_level, training_focus, injury_areas, days_per_week, session_minutes, current_routine, goals, injuries, equipment, schedule, preferences, summary, missing_fields, provenance, created_at}` (version 0 with empty fields if none) |
| `PATCH /v1/links/{link_id}/profile` | client (not summary), coach side (assistant → draft) | `{base_version, about?, experience_level?, training_focus?, injury_areas?, days_per_week?, session_minutes?, current_routine?, goals?, injuries?, equipment?, schedule?, preferences?, summary?}` → new ProfileVersion (R-CP1 to R-CP7) |
| `GET /v1/links/{link_id}/profile/versions` | coach side | → list |

### Images (W9)
| Method and path | Who | Body → response |
|---|---|---|
| `POST /v1/images` | any actor | `{id, purpose: "actor_photo"|"exercise_image", content_type: "image/jpeg"|"image/png"|"image/webp", size_bytes}` (≤ 10 MB) → 201 `{image, upload: {url, method: "PUT", headers, expires_at}}` (R-IM1) |
| `POST /v1/images/{id}/complete` | owner or admin | → `Image {id, purpose, status, width, height, url, created_at}` (R-IM2, R-IM3) |

### Videos and feedback
| Method and path | Who | Body → response |
|---|---|---|
| `POST /v1/videos` | client | `{id, content_type, duration_ms, size_bytes, session_log_id?, exercise_id?}` → 201 `{video, upload: {url, method, headers, expires_at}}` (R-V1) |
| `POST /v1/videos/{id}/complete` | client (owner) | → Video (R-V2) |
| `GET /v1/videos/{id}/download` | any relation | → `{url, expires_at}` (R-V4) |
| `POST /v1/links/{link_id}/video-threads` | client | `{id, video_ids: [...], question?}` → 201 VideoThread (R-V3) |
| `GET /v1/video-threads?status=` | coach side | → list of VideoThread across the caller's coached/supervised links (added in W3) |
| `GET /v1/links/{link_id}/video-threads?status=` | any relation | → list |
| `GET /v1/video-threads/{id}` | any relation | → `VideoThread {id, link_id, question, status, videos: [Video], comments: [Comment], created_at}` |
| `POST /v1/video-threads/{id}/comments` | client (no timestamp), coach side (assistant → draft) | `{id?, video_id?, timestamp_ms?, body}` → 201 Comment (R-V5, R-V6) |
| `POST /v1/video-threads/{id}/close` | client or coach side (not assistant) | → VideoThread |

### Conversation and meetings
| Method and path | Who | Body → response |
|---|---|---|
| `GET /v1/links/{link_id}/messages` | any relation | → list, newest first |
| `POST /v1/links/{link_id}/messages` | client, coach side (assistant → draft) | `{id?, body}` → 201 Message `{id, kind, body, ref_id, provenance, created_at}` |
| `POST /v1/links/{link_id}/meetings` | client | `{note?, preferred_times?}` → 201 Meeting |
| `GET /v1/links/{link_id}/meetings` | any relation | → list |
| `PATCH /v1/meetings/{id}` | human coach, supervisor, admin | `{action: "schedule", scheduled_at, meet_url}` or `{action: "decline", note}` or `{action: "cancel"}` → Meeting |

### AI infrastructure
| Method and path | Who | Body → response |
|---|---|---|
| `GET /v1/events?after=<cursor>&limit=&types=&link_id=` | any actor | → `{events: [Event], next_cursor}` (see `06-events.md`) |
| `GET /v1/events/cursor` | any actor | → `{"cursor": "<opaque>"}` (current head cursor, EV-8 / W-E1) |
| `GET /v1/drafts?status=pending&link_id=` | human coach (own links), assistant (own drafts) | → list of `Draft {id, link_id, created_by, kind, target_id, payload, rationale, status, created_at, decided_by, decided_at, published_id}` |
| `POST /v1/drafts/{id}/approve` | human coach of the link | `{payload?}` (edited version) → `{draft, published}` (R-D3) |
| `POST /v1/drafts/{id}/reject` | human coach of the link | `{reason?}` → draft |
| `POST /v1/links/{link_id}/escalations` | coach side | `{reason: "health"|"agent_request", note, source_type?, source_id?}` → 201 Escalation |
| `GET /v1/escalations?status=open` | coach side, admins | → list visible to the caller |
| `PATCH /v1/escalations/{id}` | assignee, admin | `{status: "acknowledged"|"resolved", resolution_note?}` → Escalation |
| `GET /v1/coach/briefing?since=` | coaches, supervisors | → R-B1 |

Assistants send their drafts' rationale with an optional header `X-Draft-Rationale` on any write that becomes a draft.
