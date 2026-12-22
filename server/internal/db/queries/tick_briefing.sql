-- name: ListScheduledSessionsReadyToReveal :many
SELECT *
FROM plan_sessions
WHERE status = 'queued'
  AND visible_from IS NOT NULL
  AND visible_from <= $1
  AND visible_from > created_at
  AND revealed_notified_at IS NULL
ORDER BY visible_from ASC, id ASC
LIMIT $2;

-- name: MarkSessionRevealedNotified :execrows
UPDATE plan_sessions
SET revealed_notified_at = $2
WHERE id = $1
  AND revealed_notified_at IS NULL;

-- name: ListInactiveActiveLinks :many
SELECT
  cc.id AS link_id,
  cc.coach_id,
  cc.client_id,
  cc.started_at,
  cc.inactive_alerted_at,
  c.last_active_at
FROM coach_clients cc
JOIN actors c ON c.id = cc.client_id
WHERE cc.status = 'active'
  AND COALESCE(c.last_active_at, cc.started_at) <= $1
  AND (
    cc.inactive_alerted_at IS NULL
    OR cc.inactive_alerted_at < COALESCE(c.last_active_at, cc.started_at)
  )
ORDER BY cc.started_at ASC, cc.id ASC
LIMIT $2;

-- name: MarkLinkInactiveAlerted :execrows
UPDATE coach_clients
SET inactive_alerted_at = $2,
    updated_at          = $2
WHERE id = $1
  AND status = 'active'
  AND (inactive_alerted_at IS NULL OR inactive_alerted_at < $3);

-- name: ListHumanCoachesAndSupervisors :many
SELECT DISTINCT a.*
FROM actors a
LEFT JOIN coach_profiles cp ON cp.supervisor_id = a.id
WHERE a.kind = 'human'
  AND (a.role = 'coach' OR cp.supervisor_id IS NOT NULL)
ORDER BY a.id ASC;

-- name: MarkActorBriefingDate :execrows
UPDATE actors
SET last_briefing_date = $2
WHERE id = $1
  AND (last_briefing_date IS NULL OR last_briefing_date < $2);

-- name: ListBriefingLinksForActor :many
SELECT
  cc.id AS link_id,
  cc.coach_id,
  cc.client_id,
  cc.started_at,
  cc.low_queue_alerted,
  c.display_name AS client_name,
  c.last_active_at AS client_last_active_at
FROM coach_clients cc
JOIN actors c ON c.id = cc.client_id
LEFT JOIN coach_profiles cp ON cp.actor_id = cc.coach_id
WHERE cc.status = 'active'
  AND (
    cc.coach_id = sqlc.arg('actor_id')::uuid
    OR cp.supervisor_id = sqlc.arg('actor_id')::uuid
  )
ORDER BY cc.started_at DESC, cc.id DESC;

-- name: ListOpenEscalationsAssignedTo :many
SELECT *
FROM escalations
WHERE assignee_id = $1
  AND status IN ('open', 'acknowledged')
ORDER BY created_at DESC, id DESC;

-- name: ListAlertCheckInsForLinks :many
SELECT
  ci.id,
  ci.session_log_id,
  ci.effort,
  ci.feeling,
  ci.pain,
  ci.pain_areas,
  ci.note,
  ci.created_at,
  ps.coach_client_id AS link_id
FROM check_ins ci
JOIN session_logs sl ON sl.id = ci.session_log_id
JOIN plan_sessions ps ON ps.id = sl.session_id
WHERE ps.coach_client_id = ANY(sqlc.arg('link_ids')::uuid[])
  AND ci.created_at >= sqlc.arg('since')::timestamptz
  AND (ci.pain = true OR ci.effort >= 9 OR ci.feeling <= 2)
ORDER BY ci.pain DESC, ci.created_at DESC, ci.id DESC;

-- name: ListWaitingVideoThreadsForLinks :many
SELECT *
FROM video_threads
WHERE coach_client_id = ANY(sqlc.arg('link_ids')::uuid[])
  AND status = 'open'
ORDER BY created_at ASC, id ASC;

-- name: ListWaitingClientMessagesForLinks :many
SELECT DISTINCT ON (m.coach_client_id)
  m.id,
  m.coach_client_id AS link_id,
  m.body,
  m.created_at,
  m.author_id,
  cc.client_id
FROM messages m
JOIN coach_clients cc ON cc.id = m.coach_client_id
WHERE m.coach_client_id = ANY(sqlc.arg('link_ids')::uuid[])
  AND m.kind = 'text'
ORDER BY m.coach_client_id, m.created_at DESC, m.id DESC;

-- name: ListPendingDraftsForCoachLinks :many
SELECT d.*
FROM drafts d
JOIN coach_clients cc ON cc.id = d.coach_client_id
WHERE cc.coach_id = $1
  AND cc.status = 'active'
  AND d.status = 'pending'
ORDER BY d.created_at ASC, d.id ASC;

-- name: CountEventsByTypeForLinksSince :many
SELECT
  e.type,
  count(*)::bigint AS total
FROM events e
WHERE e.coach_client_id = ANY(sqlc.arg('link_ids')::uuid[])
  AND e.occurred_at >= sqlc.arg('since')::timestamptz
GROUP BY e.type
ORDER BY e.type ASC;

-- name: IsSupervisorOfAnyAICoach :one
SELECT EXISTS (
  SELECT 1 FROM coach_profiles WHERE supervisor_id = $1
);
