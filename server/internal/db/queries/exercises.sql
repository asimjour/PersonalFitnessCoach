-- name: ListExercises :many
SELECT *
FROM exercises
WHERE (owner_coach_id IS NULL OR owner_coach_id = sqlc.narg('owner_coach_id'))
  AND (
    sqlc.narg('q')::text IS NULL
    OR name ILIKE '%' || sqlc.narg('q') || '%'
    OR muscle_group ILIKE '%' || sqlc.narg('q') || '%'
    OR equipment ILIKE '%' || sqlc.narg('q') || '%'
  )
  AND (
    sqlc.narg('cursor_name')::text IS NULL
    OR (lower(name), id) > (lower(sqlc.narg('cursor_name')::text), sqlc.narg('cursor_id')::uuid)
  )
ORDER BY lower(name) ASC, id ASC
LIMIT $1;

-- name: CreateExercise :one
INSERT INTO exercises (name, description, muscle_group, equipment, owner_coach_id, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $6)
RETURNING *;

-- name: GetExerciseByID :one
SELECT * FROM exercises WHERE id = $1;

-- name: SetExerciseCustomImage :one
UPDATE exercises
SET image_image_id    = $2,
    image_path        = '',
    image_author      = '',
    image_license     = '',
    image_license_url = '',
    image_source_url  = '',
    updated_at        = $3
WHERE id = $1
RETURNING *;
