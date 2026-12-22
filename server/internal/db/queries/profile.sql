-- name: LockActor :one
SELECT * FROM actors WHERE id = $1 FOR UPDATE;

-- name: GetLatestClientProfileVersion :one
SELECT *
FROM client_profile_versions
WHERE client_id = $1
ORDER BY version DESC
LIMIT 1;

-- name: CreateClientProfileVersion :one
INSERT INTO client_profile_versions (
  client_id,
  version,
  goals,
  injuries,
  equipment,
  schedule,
  preferences,
  summary,
  author_id,
  author_kind,
  draft_id,
  approved_by,
  edited_before_approval,
  created_at
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
RETURNING *;

-- name: ListClientProfileVersions :many
SELECT *
FROM client_profile_versions
WHERE client_id = $1
  AND (sqlc.narg('cursor_version')::integer IS NULL OR version < sqlc.narg('cursor_version')::integer)
ORDER BY version DESC
LIMIT $2;
