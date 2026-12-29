-- name: InsertEvent :one
INSERT INTO events (
  occurred_at,
  type,
  coach_client_id,
  actor_id,
  subject_type,
  subject_id,
  payload,
  created_at
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $1)
RETURNING
  id,
  txid::text AS txid,
  occurred_at,
  type,
  coach_client_id,
  actor_id,
  subject_type,
  subject_id,
  payload,
  created_at;

-- name: ListEventsForAdmin :many
SELECT
  e.id,
  e.txid::text AS txid,
  e.occurred_at,
  e.type,
  e.coach_client_id,
  e.actor_id,
  a.kind AS actor_kind,
  e.subject_type,
  e.subject_id,
  e.payload
FROM events e
LEFT JOIN actors a ON a.id = e.actor_id
WHERE e.txid < pg_snapshot_xmin(pg_current_snapshot())
  AND (
    sqlc.narg('cursor_txid')::text IS NULL
    OR (e.txid, e.id) > (sqlc.narg('cursor_txid')::text::xid8, sqlc.narg('cursor_id')::bigint)
  )
  AND (
    sqlc.narg('link_id')::uuid IS NULL
    OR e.coach_client_id = sqlc.narg('link_id')::uuid
  )
  AND (
    sqlc.narg('types')::text[] IS NULL
    OR e.type = ANY(sqlc.narg('types')::text[])
  )
ORDER BY e.txid ASC, e.id ASC
LIMIT $1;

-- name: ListEventsForActor :many
SELECT
  e.id,
  e.txid::text AS txid,
  e.occurred_at,
  e.type,
  e.coach_client_id,
  e.actor_id,
  a.kind AS actor_kind,
  e.subject_type,
  e.subject_id,
  e.payload
FROM events e
LEFT JOIN actors a ON a.id = e.actor_id
LEFT JOIN coach_clients cc ON cc.id = e.coach_client_id
LEFT JOIN coach_profiles cp ON cp.actor_id = cc.coach_id
WHERE e.txid < pg_snapshot_xmin(pg_current_snapshot())
  AND (
    sqlc.narg('cursor_txid')::text IS NULL
    OR (e.txid, e.id) > (sqlc.narg('cursor_txid')::text::xid8, sqlc.narg('cursor_id')::bigint)
  )
  AND (
    sqlc.narg('link_id')::uuid IS NULL
    OR e.coach_client_id = sqlc.narg('link_id')::uuid
  )
  AND (
    sqlc.narg('types')::text[] IS NULL
    OR e.type = ANY(sqlc.narg('types')::text[])
  )
  AND (
    -- Actor-level events targeted directly at this actor.
    (e.coach_client_id IS NULL AND e.subject_type = 'actor' AND e.subject_id = sqlc.arg('viewer_id')::uuid)
    OR
    -- Coach-side visibility (coach, active assistant, or active supervisor of an AI coach).
    (
      e.coach_client_id IS NOT NULL
      AND (
        cc.coach_id = sqlc.arg('viewer_id')::uuid
        OR (
          cc.status = 'active'
          AND EXISTS (
            SELECT 1 FROM assistant_links al
            WHERE al.assistant_id = sqlc.arg('viewer_id')::uuid
              AND al.coach_id = cc.coach_id
          )
        )
        OR (
          cc.status = 'active'
          AND cp.supervisor_id = sqlc.arg('viewer_id')::uuid
        )
      )
    )
    OR
    -- Client visibility (R-X4, EV-4): never see drafts, escalation internals, coach alerts, or hidden sessions.
    (
      e.coach_client_id IS NOT NULL
      AND cc.client_id = sqlc.arg('viewer_id')::uuid
      AND e.type NOT LIKE 'draft.%'
      AND e.type NOT LIKE 'proposal.%'
      AND e.type NOT LIKE 'escalation.%'
      AND e.type NOT IN ('queue.low', 'client.inactive')
      AND NOT (e.type = 'session.created' AND COALESCE((e.payload->>'visible')::boolean, false) = false)
      AND NOT (e.type = 'session.updated' AND COALESCE((e.payload->>'visible_to_client')::boolean, false) = false)
    )
  )
ORDER BY e.txid ASC, e.id ASC
LIMIT $1;

-- name: GetLatestEventCursorForAdmin :one
SELECT
  e.id,
  e.txid::text AS txid
FROM events e
WHERE e.txid < pg_snapshot_xmin(pg_current_snapshot())
ORDER BY e.txid DESC, e.id DESC
LIMIT 1;

-- name: GetLatestEventCursorForActor :one
SELECT
  e.id,
  e.txid::text AS txid
FROM events e
LEFT JOIN coach_clients cc ON cc.id = e.coach_client_id
LEFT JOIN coach_profiles cp ON cp.actor_id = cc.coach_id
WHERE e.txid < pg_snapshot_xmin(pg_current_snapshot())
  AND (
    -- Actor-level events targeted directly at this actor.
    (e.coach_client_id IS NULL AND e.subject_type = 'actor' AND e.subject_id = sqlc.arg('viewer_id')::uuid)
    OR
    -- Coach-side visibility (coach, active assistant, or active supervisor of an AI coach).
    (
      e.coach_client_id IS NOT NULL
      AND (
        cc.coach_id = sqlc.arg('viewer_id')::uuid
        OR (
          cc.status = 'active'
          AND EXISTS (
            SELECT 1 FROM assistant_links al
            WHERE al.assistant_id = sqlc.arg('viewer_id')::uuid
              AND al.coach_id = cc.coach_id
          )
        )
        OR (
          cc.status = 'active'
          AND cp.supervisor_id = sqlc.arg('viewer_id')::uuid
        )
      )
    )
    OR
    -- Client visibility (R-X4, EV-4): never see drafts, escalation internals, coach alerts, or hidden sessions.
    (
      e.coach_client_id IS NOT NULL
      AND cc.client_id = sqlc.arg('viewer_id')::uuid
      AND e.type NOT LIKE 'draft.%'
      AND e.type NOT LIKE 'proposal.%'
      AND e.type NOT LIKE 'escalation.%'
      AND e.type NOT IN ('queue.low', 'client.inactive')
      AND NOT (e.type = 'session.created' AND COALESCE((e.payload->>'visible')::boolean, false) = false)
      AND NOT (e.type = 'session.updated' AND COALESCE((e.payload->>'visible_to_client')::boolean, false) = false)
    )
  )
ORDER BY e.txid DESC, e.id DESC
LIMIT 1;
