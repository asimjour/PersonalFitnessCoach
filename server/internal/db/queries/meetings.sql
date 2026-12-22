-- name: CreateMeeting :one
INSERT INTO meetings (
  coach_client_id,
  requested_by,
  note,
  preferred_times,
  status,
  created_at,
  updated_at
)
VALUES ($1, $2, $3, $4, 'requested', $5, $5)
RETURNING *;

-- name: GetMeetingByID :one
SELECT *
FROM meetings
WHERE id = $1;

-- name: GetMeetingByIDForUpdate :one
SELECT *
FROM meetings
WHERE id = $1
FOR UPDATE;

-- name: UpdateMeeting :one
UPDATE meetings
SET status       = $2,
    scheduled_at = $3,
    meet_url     = $4,
    note         = CASE WHEN sqlc.arg('note')::text <> '' THEN sqlc.arg('note')::text ELSE note END,
    handled_by   = $5,
    updated_at   = $6
WHERE id = $1
RETURNING *;

-- name: ListMeetingsByLink :many
SELECT *
FROM meetings
WHERE coach_client_id = $1
  AND (
    sqlc.narg('cursor_created_at')::timestamptz IS NULL
    OR (created_at, id) < (sqlc.narg('cursor_created_at')::timestamptz, sqlc.narg('cursor_id')::uuid)
  )
ORDER BY created_at DESC, id DESC
LIMIT $2;
