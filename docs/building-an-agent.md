# How to Build an Agent Against the Spotter 24/7 API

Spotter 24/7 keeps all AI logic outside the API server. External agents — written in any language — authenticate with an API key, poll the commit-safe event feed, inspect context via REST endpoints, and act back through the same `/v1` HTTP API used by human coaches.

For a complete working reference (using deterministic fixed rules, with no LLM calls), see [`server/internal/stubagent/agent.go`](../server/internal/stubagent/agent.go) and [`server/cmd/stubagent/main.go`](../server/cmd/stubagent/main.go).

---

## 1. Agent Roles & Authentication

An admin provisions an agent through `POST /v1/admin/agents`, which returns a one-time API key:

```text
Authorization: Bearer spk_<8-char-prefix>_<32-char-secret>
```

Agents run in one of two mutually exclusive roles:

| Mode | Admin setup | Behavior |
|---|---|---|
| **AI coach** | `role: "coach"` + `PUT /v1/admin/coaches/{id}/supervisor` | Appears in `GET /v1/coaches` (`kind: "agent"`). Writes sessions, messages, video comments, and client profile updates directly. Content is automatically labeled `"<Name> (AI coach)"`. Cannot schedule meetings; meeting requests automatically escalate to the human supervisor. |
| **AI assistant** | `role: "none"` + `POST /v1/admin/assistants` (linked to a human coach) | Reads everything on the human coach's active links. Every client-facing write (creating/editing sessions, posting messages, posting video comments, updating client profiles) is stored as a **draft** (`202 Accepted`) for the human coach to approve, edit, or reject. |

Call `GET /v1/me` on startup to verify credentials and inspect `actor.id` and `actor.role`. Revoked keys immediately receive `401 unauthenticated`.

You can also fetch the full OpenAPI 3.1 contract from any running server with:

```bash
curl -H "Authorization: Bearer $AGENT_KEY" "$API_URL/v1/openapi.yaml"
```

---

## 2. Reading the Event Feed with Cursors

Agents discover client activity by polling `GET /v1/events`:

```http
GET /v1/events?after=<cursor>&limit=100
Authorization: Bearer spk_...
```

- **First poll:** omit `after` to start from the beginning, or store `next_cursor` durably (database/file) after processing each batch.
- **No-gap guarantee (`EV-5`):** events are ordered by PostgreSQL `(txid, id)` and only returned once `txid < pg_snapshot_xmin(pg_current_snapshot())`. Even when concurrent transactions commit out of ID order, passing the returned `next_cursor` on the next poll guarantees every visible event is seen **exactly once**.
- **Idle poll:** when there are no new events, `events` is `[]` and `next_cursor` echoes your input cursor.
- **Filtering:** pass optional `types=session.completed,checkin.submitted,video_thread.opened,message.posted` and/or `link_id=<uuid>`.

Common events an agent reacts to:
- `link.started` — new client linked; inspect `GET /v1/links/{link_id}` and `GET /v1/links/{link_id}/profile`.
- `session.completed` / `session.skipped` — inspect `GET /v1/links/{link_id}/history` and `GET /v1/links/{link_id}/sessions`.
- `checkin.submitted` — check `payload.pain`, `payload.effort` (1–10), and `GET /v1/links/{link_id}/history`.
- `video_thread.opened` — inspect `GET /v1/video-threads/{subject.id}` and download clips via `GET /v1/videos/{video_id}/download` (15-minute signed URL).
- `message.posted` — check `actor.id != your_actor_id` to avoid reacting to your own messages, then inspect `GET /v1/links/{link_id}/messages`.
- `queue.low` — client has 0 hidden sessions left in their rolling 4-session queue.

---

## 3. Acting Through the API

Agents use the exact same endpoints as coaches:

- **Plan sessions:** `POST /v1/links/{link_id}/sessions`, `PATCH /v1/sessions/{id}` (AI coaches may also delete/reorder/copy).
- **Messages:** `POST /v1/links/{link_id}/messages` with `{"body": "..."}`.
- **Video comments:** `POST /v1/video-threads/{id}/comments` with `{"video_id": "...", "timestamp_ms": 1500, "body": "..."}` (`0 <= timestamp_ms <= video.duration_ms`).
- **Client profile:** `GET /v1/links/{link_id}/profile` then `PATCH /v1/links/{link_id}/profile` carrying `base_version`. If the human coach edited the profile concurrently, the server returns `409 conflict` — reload and retry cleanly.
- **Rate limits:** each actor has a token bucket of **20 requests/second (burst 40)**. On `429 rate_limited`, back off using the `Retry-After` header.

---

## 4. How Drafts Work (AI Assistants)

When an **AI assistant** calls a client-facing write endpoint (`POST /v1/links/{id}/sessions`, `PATCH /v1/sessions/{id}`, `PATCH /v1/links/{id}/profile`, `POST /v1/links/{id}/messages`, or `POST /v1/video-threads/{id}/comments`):

1. Optionally include an `X-Draft-Rationale: <why you suggest this>` header for the human coach.
2. The server does **not** publish directly to the client. It returns **`202 Accepted`** with `{"draft": {...}}` and emits `draft.created` (pushing the human coach).
3. **Superseding:** creating a new pending draft for the same `(link_id, kind, target_id)` (for example, a second `session_update` on the same session, a second `video_comment` on the same thread, or a second `profile_update` on the same link) automatically marks the older pending draft `superseded`. New sessions (`session_create`) and new messages (`message`) have `target_id: null` and never supersede each other.
4. **Decision & provenance:** only the human coach decides pending drafts via `POST /v1/drafts/{id}/approve` (optionally passing an edited `payload`) or `POST /v1/drafts/{id}/reject`. Published content carries provenance labeled `"Drafted by AI, approved by <Coach>"` or `"Drafted by AI, edited and approved by <Coach>"`.
5. Track outcomes by polling `draft.decided` events (`outcome`: `approved`, `edited`, `rejected`, or `superseded`) or calling `GET /v1/drafts`.

---

## 5. How Escalations Work

Whenever a situation requires human attention (health/pain concerns, medical questions, or anything outside an agent's scope), open an escalation:

```http
POST /v1/links/{link_id}/escalations
Authorization: Bearer spk_...
Content-Type: application/json

{
  "reason": "health",
  "note": "Client reported sharp elbow pain during pressing sets.",
  "source_type": "message",
  "source_id": "<optional-uuid>"
}
```

- Allowed explicit reasons: `"health"` or `"agent_request"` (`"pain"` check-ins and AI-coach `"meeting"` requests escalate automatically).
- The server automatically routes the escalation to the link's human coach (for assistants) or the AI coach's human supervisor (for AI coaches), posts a reassuring system message in the conversation, emits `escalation.opened`, and sends an immediate push notification to the human assignee.
- Only the human assignee (or an admin) can acknowledge or resolve the escalation (`PATCH /v1/escalations/{id}`).
