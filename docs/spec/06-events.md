# 06. Events

## 6.1 Purpose
The `events` table is an append-only log of every state change. It serves:
1. **App sync** (later): apps pull new events, then refetch what changed. This is how the offline outbox catches up.
2. **AI agents** (later, external): agents read events for their links and react through the API.
3. **Notifications**: the server maps some events to push messages.
4. **Tests**: scenario tests assert on the events a story produces.

## 6.2 Writing events
- **EV-1** Every domain operation that changes state appends its events **in the same transaction** as the change, through one helper: `events.Append(ctx, q, Event{Type, LinkID, ActorID, SubjectType, SubjectID, Payload})`. `occurred_at` comes from `clock.Clock`.
- **EV-2** Payloads are small and never contain secrets, tokens or signed URLs. They hold ids and the few fields a consumer needs to decide whether to refetch (see the table).
- **EV-3** Events are never updated or deleted.

## 6.3 Reading: `GET /v1/events`
- **EV-4 Visibility.** A caller receives events whose `coach_client_id` is in a link where their relation (R-X3) is not `none`, plus actor-level events about themselves. Clients never receive `draft.*` events, `proposal.*` events (R-AI11), events about hidden sessions, or escalation details (they get the system message instead). Admins receive everything.
- **EV-5 Ordering and the no-gap guarantee.** Event ids are assigned before commit, so ids can commit out of order. To never skip an event:
  - Return only events whose `txid < pg_snapshot_xmin(pg_current_snapshot())` (their transaction and all older ones have finished).
  - Order by `(txid, id)`. The cursor encodes the last `(txid, id)` returned (opaque base64 string).
  - Return events with `(txid, id) > cursor`.
  This guarantees a consumer that keeps calling with the returned cursor sees every visible event exactly once, in commit-safe order. Write a concurrency test that proves it (two overlapping transactions committing in reverse order).
- **EV-6** `after` omitted = from the beginning. `limit` default 100, max 500. Filters: `types` (comma-separated), `link_id`.
- **EV-7** Response: `{"events": [{"id", "type", "occurred_at", "link_id", "actor": {"id", "kind"}, "subject": {"type", "id"}, "payload"}], "next_cursor"}`. `next_cursor` equals the input cursor when there is nothing new.
- **EV-8** `GET /v1/events/cursor` returns `{"cursor": "<opaque>"}` encoding the `(txid, id)` of the latest event visible to the caller (EV-4) whose `txid < pg_snapshot_xmin(pg_current_snapshot())`, or `""` when no visible committed event exists yet. An empty cursor means the next poll omits `after`.

## 6.4 Event types
| Type | Subject | Payload | Push notification to |
|---|---|---|---|
| `link.started` | link | `{source}` | coach |
| `link.ended` | link | `{}` | — |
| `session.created` | session | `{visible}` | client, if visible |
| `session.updated` | session | `{visible_to_client}` | client, if visible |
| `session.deleted` | session | `{}` | — |
| `sessions.reordered` | link | `{}` | — |
| `session.revealed` | session | `{visible_from}` | client |
| `session.completed` | session | `{session_log_id}` | coach side |
| `session.skipped` | session | `{}` | coach side |
| `checkin.submitted` | check-in | `{session_id, pain, effort}` | coach side |
| `profile.updated` | profile version | `{version}` | — |
| `video.ready` | video | `{}` | — |
| `video_thread.opened` | thread | `{video_count, has_question}` | coach side |
| `video_comment.posted` | comment | `{thread_id, has_timestamp}` | the other side |
| `video_thread.updated` | thread | `{status}` | — |
| `message.posted` | message | `{kind}` | the other side |
| `meeting.requested` | meeting | `{}` | human coach or supervisor |
| `meeting.updated` | meeting | `{status}` | client |
| `draft.created` | draft | `{kind, target_id}` | human coach |
| `draft.decided` | draft | `{outcome: approved|edited|rejected|superseded, published_id}` | — |
| `escalation.opened` | escalation | `{reason, assignee_id}` | assignee |
| `escalation.updated` | escalation | `{status}` | — |
| `queue.low` | link | `{queued_count}` | coach side |
| `client.inactive` | link | `{last_active_at}` | coach side |
| `briefing.ready` | actor (the coach) | `{}` | that coach |
| `proposal.created` | session | `{}` | — (coach side only, R-AI11) |
| `proposal.regenerated` | session | `{}` | — (coach side only, R-AI11) |
| `proposal.discarded` | session | `{}` | — (coach side only, R-AI11) |
| `proposal.accepted` | session | `{visible}` | — (coach side only; `session.created` notifies client if visible, R-AI11) |

"Coach side" = the coach if human, the supervisor if the coach is an AI coach. Agents never get push notifications; they read the feed. "The other side" = the client if a coach-side actor wrote, otherwise the coach side.

## 6.5 Notifications
- After a transaction commits, map its events to pushes (table above) and call `notify.Notifier` for each recipient's devices. Failures are logged, never returned to the caller.
- Push payloads carry only `type`, `event_id`, `link_id` and a short title such as "New feedback on your video". Apps then fetch details through the API.
