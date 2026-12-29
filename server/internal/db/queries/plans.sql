-- name: LockCoachClient :one
SELECT * FROM coach_clients WHERE id = $1 FOR UPDATE;

-- name: SetLinkLowQueueAlerted :exec
UPDATE coach_clients
SET low_queue_alerted = $2,
    updated_at        = $3
WHERE id = $1;

-- name: CreatePlanSession :one
INSERT INTO plan_sessions (
  coach_client_id,
  position,
  title,
  notes,
  status,
  visible_from,
  author_id,
  author_kind,
  draft_id,
  approved_by,
  edited_before_approval,
  created_at,
  updated_at
)
VALUES ($1, $2, $3, $4, 'queued', $5, $6, $7, $8, $9, $10, $11, $11)
RETURNING *;

-- name: GetPlanSessionByID :one
SELECT * FROM plan_sessions WHERE id = $1;

-- name: ListQueuedSessionsByLink :many
SELECT *
FROM plan_sessions
WHERE coach_client_id = $1 AND status = 'queued'
ORDER BY position ASC, created_at ASC, id ASC;

-- name: ListSessionsByLink :many
SELECT *
FROM plan_sessions
WHERE coach_client_id = $1
  AND (
    (sqlc.narg('status')::session_status IS NULL AND status <> 'proposed')
    OR status = sqlc.narg('status')::session_status
  )
ORDER BY
  CASE WHEN status = 'queued' THEN 0 ELSE 1 END ASC,
  position ASC,
  completed_at DESC NULLS LAST,
  created_at DESC,
  id ASC;

-- name: UpdatePlanSessionQueueState :exec
UPDATE plan_sessions
SET position     = $2,
    visible_from = $3,
    updated_at   = $4
WHERE id = $1;

-- name: UpdatePlanSessionDetails :one
UPDATE plan_sessions
SET title                  = $2,
    notes                  = $3,
    author_id              = $4,
    author_kind            = $5,
    draft_id               = $6,
    approved_by            = $7,
    edited_before_approval = $8,
    updated_at             = $9
WHERE id = $1
RETURNING *;

-- name: MarkPlanSessionStatus :one
UPDATE plan_sessions
SET status       = $2,
    completed_at = $3,
    updated_at   = $4
WHERE id = $1
RETURNING *;

-- name: DeletePlanSession :exec
DELETE FROM plan_sessions WHERE id = $1;

-- name: InsertPlanExercise :one
INSERT INTO plan_exercises (
  session_id,
  exercise_id,
  position,
  target_sets,
  target_reps,
  target_weight_kg,
  rest_seconds,
  notes,
  created_at
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING *;

-- name: DeletePlanExercisesBySession :exec
DELETE FROM plan_exercises WHERE session_id = $1;

-- name: ListPlanExercisesBySession :many
SELECT
  pe.id,
  pe.session_id,
  pe.exercise_id,
  e.name AS exercise_name,
  e.muscle_group AS exercise_muscle_group,
  e.image_path AS exercise_image_path,
  e.image_image_id AS exercise_image_image_id,
  e.image_author AS exercise_image_author,
  e.image_license AS exercise_image_license,
  e.image_license_url AS exercise_image_license_url,
  e.image_source_url AS exercise_image_source_url,
  pe.position,
  pe.target_sets,
  pe.target_reps,
  pe.target_weight_kg,
  pe.rest_seconds,
  pe.notes
FROM plan_exercises pe
JOIN exercises e ON e.id = pe.exercise_id
WHERE pe.session_id = $1
ORDER BY pe.position ASC, pe.id ASC;

-- name: ListPlanExercisesBySessionIDs :many
SELECT
  pe.id,
  pe.session_id,
  pe.exercise_id,
  e.name AS exercise_name,
  e.muscle_group AS exercise_muscle_group,
  e.image_path AS exercise_image_path,
  e.image_image_id AS exercise_image_image_id,
  e.image_author AS exercise_image_author,
  e.image_license AS exercise_image_license,
  e.image_license_url AS exercise_image_license_url,
  e.image_source_url AS exercise_image_source_url,
  pe.position,
  pe.target_sets,
  pe.target_reps,
  pe.target_weight_kg,
  pe.rest_seconds,
  pe.notes
FROM plan_exercises pe
JOIN exercises e ON e.id = pe.exercise_id
WHERE pe.session_id = ANY($1::uuid[])
ORDER BY pe.session_id ASC, pe.position ASC, pe.id ASC;

-- name: CreateProposedSession :one
INSERT INTO plan_sessions (
  coach_client_id,
  position,
  title,
  notes,
  status,
  visible_from,
  author_id,
  author_kind,
  draft_id,
  approved_by,
  edited_before_approval,
  ai_rationale,
  ai_model,
  ai_context,
  ai_requested_by,
  created_at,
  updated_at
)
VALUES ($1, 0, $2, $3, 'proposed', NULL, $4, 'agent', NULL, NULL, false, $5, $6, $7, $8, $9, $9)
RETURNING *;

-- name: ReplaceProposedSessionInPlace :one
UPDATE plan_sessions
SET title                  = $2,
    notes                  = $3,
    author_id              = $4,
    author_kind            = 'agent',
    approved_by            = NULL,
    edited_before_approval = false,
    ai_rationale           = $5,
    ai_model               = $6,
    ai_context             = $7,
    ai_requested_by        = $8,
    updated_at             = $9
WHERE id = $1 AND status = 'proposed'
RETURNING *;

-- name: AcceptProposedSession :one
UPDATE plan_sessions
SET status      = 'queued',
    position    = $2,
    approved_by = $3,
    ai_context  = NULL,
    updated_at  = $4
WHERE id = $1 AND status = 'proposed'
RETURNING *;

-- name: DeleteOpenProposalsByLink :many
DELETE FROM plan_sessions
WHERE coach_client_id = $1 AND status = 'proposed'
RETURNING id;

-- name: CountOpenProposalsByLink :one
SELECT COUNT(*)::int4
FROM plan_sessions
WHERE coach_client_id = $1 AND status = 'proposed';

-- name: InsertAIProposalUsage :exec
INSERT INTO ai_proposal_usage (coach_id, coach_client_id, created_at)
VALUES ($1, $2, $3);

-- name: CountCoachDailyProposalUsage :one
SELECT COUNT(*)::int4
FROM ai_proposal_usage
WHERE coach_id = $1
  AND created_at >= $2
  AND created_at < $3;

-- name: ListRecentCompletedOrSkippedForAI :many
SELECT *
FROM plan_sessions
WHERE coach_client_id = $1
  AND status IN ('completed', 'skipped')
  AND completed_at IS NOT NULL
  AND completed_at >= $2
ORDER BY completed_at DESC, id DESC
LIMIT 8;
