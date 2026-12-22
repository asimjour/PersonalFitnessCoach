-- name: CreateMessage :one
INSERT INTO messages (
  id,
  coach_client_id,
  kind,
  body,
  ref_id,
  author_id,
  author_kind,
  draft_id,
  approved_by,
  edited_before_approval,
  created_at
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
RETURNING *;

-- name: GetMessageByID :one
SELECT *
FROM messages
WHERE id = $1;

-- name: ListMessagesByLink :many
SELECT *
FROM messages
WHERE coach_client_id = $1
  AND (
    sqlc.narg('cursor_created_at')::timestamptz IS NULL
    OR (created_at, id) < (sqlc.narg('cursor_created_at')::timestamptz, sqlc.narg('cursor_id')::uuid)
  )
ORDER BY created_at DESC, id DESC
LIMIT $2;
