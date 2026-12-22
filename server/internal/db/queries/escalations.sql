-- name: InsertEscalation :one
INSERT INTO escalations (
  coach_client_id,
  reason,
  assignee_id,
  source_type,
  source_id,
  note,
  status,
  created_at,
  updated_at
)
VALUES ($1, $2, $3, $4, $5, $6, 'open', $7, $7)
RETURNING *;

-- name: GetEscalationByID :one
SELECT *
FROM escalations
WHERE id = $1;

-- name: GetEscalationByIDForUpdate :one
SELECT *
FROM escalations
WHERE id = $1
FOR UPDATE;

-- name: UpdateEscalationStatus :one
UPDATE escalations
SET status          = $2,
    resolved_by     = COALESCE($3, resolved_by),
    resolution_note = CASE WHEN sqlc.arg('resolution_note')::text <> '' THEN sqlc.arg('resolution_note')::text ELSE resolution_note END,
    updated_at      = $4
WHERE id = $1
RETURNING *;

-- name: ListEscalationsForAdmin :many
SELECT e.*
FROM escalations e
WHERE (sqlc.narg('status')::escalation_status IS NULL OR e.status = sqlc.narg('status')::escalation_status)
  AND (sqlc.narg('link_id')::uuid IS NULL OR e.coach_client_id = sqlc.narg('link_id')::uuid)
  AND (
    sqlc.narg('cursor_created_at')::timestamptz IS NULL
    OR (e.created_at, e.id) < (sqlc.narg('cursor_created_at')::timestamptz, sqlc.narg('cursor_id')::uuid)
  )
ORDER BY e.created_at DESC, e.id DESC
LIMIT $1;

-- name: ListEscalationsForCoachSide :many
SELECT e.*
FROM escalations e
JOIN coach_clients cc ON cc.id = e.coach_client_id
LEFT JOIN coach_profiles cp ON cp.actor_id = cc.coach_id
WHERE (
    e.assignee_id = sqlc.arg('viewer_id')::uuid
    OR cc.coach_id = sqlc.arg('viewer_id')::uuid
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
  AND (sqlc.narg('status')::escalation_status IS NULL OR e.status = sqlc.narg('status')::escalation_status)
  AND (sqlc.narg('link_id')::uuid IS NULL OR e.coach_client_id = sqlc.narg('link_id')::uuid)
  AND (
    sqlc.narg('cursor_created_at')::timestamptz IS NULL
    OR (e.created_at, e.id) < (sqlc.narg('cursor_created_at')::timestamptz, sqlc.narg('cursor_id')::uuid)
  )
ORDER BY e.created_at DESC, e.id DESC
LIMIT $1;

-- name: ReassignOpenEscalationsForLink :exec
UPDATE escalations
SET coach_client_id = $2,
    assignee_id     = $3,
    updated_at      = $4
WHERE coach_client_id = $1
  AND status IN ('open', 'acknowledged');

-- name: ReassignOpenEscalationsForAICoach :exec
UPDATE escalations e
SET assignee_id = $2,
    updated_at  = $3
FROM coach_clients cc
WHERE e.coach_client_id = cc.id
  AND cc.coach_id = $1
  AND cc.status = 'active'
  AND e.status IN ('open', 'acknowledged');
