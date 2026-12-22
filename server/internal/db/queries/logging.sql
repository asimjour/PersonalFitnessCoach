-- name: CreateSessionLog :one
INSERT INTO session_logs (id, session_id, client_id, started_at, completed_at, notes, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: GetSessionLogByID :one
SELECT * FROM session_logs WHERE id = $1;

-- name: GetSessionLogBySessionID :one
SELECT * FROM session_logs WHERE session_id = $1;

-- name: CreateSetLog :one
INSERT INTO set_logs (id, session_log_id, exercise_id, set_number, reps, weight_kg, duration_seconds, rpe, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING *;

-- name: ListSetLogsBySessionLog :many
SELECT *
FROM set_logs
WHERE session_log_id = $1
ORDER BY exercise_id ASC, set_number ASC, id ASC;

-- name: ListSetLogsBySessionLogIDs :many
SELECT *
FROM set_logs
WHERE session_log_id = ANY($1::uuid[])
ORDER BY session_log_id ASC, exercise_id ASC, set_number ASC, id ASC;

-- name: CreateCheckIn :one
INSERT INTO check_ins (id, session_log_id, effort, feeling, pain, pain_areas, note, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- name: GetCheckInByID :one
SELECT * FROM check_ins WHERE id = $1;

-- name: GetCheckInBySessionLogID :one
SELECT * FROM check_ins WHERE session_log_id = $1;

-- name: ListCheckInsBySessionLogIDs :many
SELECT *
FROM check_ins
WHERE session_log_id = ANY($1::uuid[]);

-- name: TouchActorLastActive :exec
UPDATE actors
SET last_active_at = GREATEST(COALESCE(last_active_at, $2), $2),
    updated_at     = $2
WHERE id = $1;

-- name: ListLinkHistory :many
SELECT
  sl.id AS log_id,
  sl.session_id,
  sl.client_id,
  sl.started_at,
  sl.completed_at,
  sl.notes AS log_notes,
  sl.created_at AS log_created_at
FROM session_logs sl
JOIN plan_sessions ps ON ps.id = sl.session_id
WHERE ps.coach_client_id = $1
  AND (
    sqlc.narg('cursor_completed_at')::timestamptz IS NULL
    OR (sl.completed_at, sl.id) < (sqlc.narg('cursor_completed_at')::timestamptz, sqlc.narg('cursor_id')::uuid)
  )
ORDER BY sl.completed_at DESC, sl.id DESC
LIMIT $2;

-- name: ListProgressSets :many
SELECT
  sl.completed_at,
  st.reps,
  st.weight_kg
FROM set_logs st
JOIN session_logs sl ON sl.id = st.session_log_id
JOIN plan_sessions ps ON ps.id = sl.session_id
WHERE ps.coach_client_id = $1
  AND st.exercise_id = $2
ORDER BY sl.completed_at ASC, st.set_number ASC, st.id ASC;
