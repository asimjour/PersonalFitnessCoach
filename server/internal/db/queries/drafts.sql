-- name: InsertDraft :one
INSERT INTO drafts (
  coach_client_id,
  created_by,
  kind,
  target_id,
  payload,
  status,
  rationale,
  created_at
)
VALUES ($1, $2, $3, $4, $5, 'pending', $6, $7)
RETURNING *;

-- name: SupersedePendingDraftsForTarget :many
UPDATE drafts
SET status     = 'superseded',
    decided_at = $4
WHERE coach_client_id = $1
  AND kind            = $2
  AND target_id       = $3
  AND status          = 'pending'
RETURNING *;

-- name: GetDraftByID :one
SELECT *
FROM drafts
WHERE id = $1;

-- name: GetDraftByIDForUpdate :one
SELECT *
FROM drafts
WHERE id = $1
FOR UPDATE;

-- name: DecideDraft :one
UPDATE drafts
SET status       = $2,
    decided_by   = $3,
    decided_at   = $4,
    published_id = $5
WHERE id = $1 AND status = 'pending'
RETURNING *;

-- name: ListDraftsForCoach :many
SELECT d.*
FROM drafts d
JOIN coach_clients cc ON cc.id = d.coach_client_id
WHERE cc.coach_id = sqlc.arg('viewer_id')::uuid
  AND (sqlc.narg('status')::draft_status IS NULL OR d.status = sqlc.narg('status')::draft_status)
  AND (sqlc.narg('link_id')::uuid IS NULL OR d.coach_client_id = sqlc.narg('link_id')::uuid)
  AND (
    sqlc.narg('cursor_created_at')::timestamptz IS NULL
    OR (d.created_at, d.id) < (sqlc.narg('cursor_created_at')::timestamptz, sqlc.narg('cursor_id')::uuid)
  )
ORDER BY d.created_at DESC, d.id DESC
LIMIT $1;

-- name: ListDraftsForAssistant :many
SELECT d.*
FROM drafts d
WHERE d.created_by = sqlc.arg('viewer_id')::uuid
  AND (sqlc.narg('status')::draft_status IS NULL OR d.status = sqlc.narg('status')::draft_status)
  AND (sqlc.narg('link_id')::uuid IS NULL OR d.coach_client_id = sqlc.narg('link_id')::uuid)
  AND (
    sqlc.narg('cursor_created_at')::timestamptz IS NULL
    OR (d.created_at, d.id) < (sqlc.narg('cursor_created_at')::timestamptz, sqlc.narg('cursor_id')::uuid)
  )
ORDER BY d.created_at DESC, d.id DESC
LIMIT $1;

-- name: ListDraftsForAdmin :many
SELECT d.*
FROM drafts d
WHERE (sqlc.narg('status')::draft_status IS NULL OR d.status = sqlc.narg('status')::draft_status)
  AND (sqlc.narg('link_id')::uuid IS NULL OR d.coach_client_id = sqlc.narg('link_id')::uuid)
  AND (
    sqlc.narg('cursor_created_at')::timestamptz IS NULL
    OR (d.created_at, d.id) < (sqlc.narg('cursor_created_at')::timestamptz, sqlc.narg('cursor_id')::uuid)
  )
ORDER BY d.created_at DESC, d.id DESC
LIMIT $1;
