-- name: LockActor :one
SELECT * FROM actors WHERE id = $1 FOR UPDATE;

-- name: GetLatestClientProfileVersion :one
SELECT *
FROM client_profile_versions
WHERE client_id = $1
ORDER BY version DESC
LIMIT 1;

-- name: ListLatestClientProfileVersionsByClientIDs :many
SELECT DISTINCT ON (client_id) *
FROM client_profile_versions
WHERE client_id = ANY($1::uuid[])
ORDER BY client_id, version DESC;

-- name: CreateClientProfileVersion :one
INSERT INTO client_profile_versions (
  client_id,
  version,
  about,
  experience_level,
  training_focus,
  injury_areas,
  days_per_week,
  session_minutes,
  current_routine,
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
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21)
RETURNING *;

-- name: ListClientProfileVersions :many
SELECT *
FROM client_profile_versions
WHERE client_id = $1
  AND (sqlc.narg('cursor_version')::integer IS NULL OR version < sqlc.narg('cursor_version')::integer)
ORDER BY version DESC
LIMIT $2;
