-- name: UpsertCoachProfile :one
INSERT INTO coach_profiles (actor_id, bio, specialties, accepting_clients, max_clients, supervisor_id, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $7)
ON CONFLICT (actor_id) DO UPDATE SET
  bio         = CASE WHEN $2 <> '' THEN $2 ELSE coach_profiles.bio END,
  specialties = CASE WHEN cardinality($3::text[]) > 0 THEN $3 ELSE coach_profiles.specialties END,
  updated_at  = EXCLUDED.updated_at
RETURNING *;

-- name: GetCoachProfile :one
SELECT * FROM coach_profiles WHERE actor_id = $1;

-- name: UpdateCoachProfile :one
UPDATE coach_profiles
SET bio               = COALESCE(sqlc.narg('bio'), bio),
    specialties       = COALESCE(sqlc.narg('specialties'), specialties),
    accepting_clients = COALESCE(sqlc.narg('accepting_clients'), accepting_clients),
    max_clients       = COALESCE(sqlc.narg('max_clients'), max_clients),
    ai_instructions   = COALESCE(sqlc.narg('ai_instructions'), ai_instructions),
    updated_at        = $2
WHERE actor_id = $1
RETURNING *;

-- name: SetCoachSupervisor :one
UPDATE coach_profiles
SET supervisor_id = $2,
    updated_at    = $3
WHERE actor_id = $1
RETURNING *;

-- name: LinkAssistant :exec
INSERT INTO assistant_links (assistant_id, coach_id, created_at)
VALUES ($1, $2, $3)
ON CONFLICT (assistant_id, coach_id) DO NOTHING;

-- name: UnlinkAssistant :execrows
DELETE FROM assistant_links
WHERE assistant_id = $1 AND coach_id = $2;

-- name: IsAssistantOfCoach :one
SELECT EXISTS (
  SELECT 1 FROM assistant_links WHERE assistant_id = $1 AND coach_id = $2
);

-- name: CountAssistantLinksForActor :one
SELECT count(*) FROM assistant_links WHERE assistant_id = $1;

-- name: ListEligibleCoaches :many
SELECT
  a.id,
  a.kind,
  a.display_name,
  a.photo_url,
  a.photo_image_id,
  a.photo_custom,
  a.created_at,
  cp.bio,
  cp.specialties,
  cp.max_clients,
  COALESCE(ac.active_clients, 0)::integer AS active_clients
FROM actors a
JOIN coach_profiles cp ON cp.actor_id = a.id
LEFT JOIN (
  SELECT coach_id, count(*)::integer AS active_clients
  FROM coach_clients
  WHERE status = 'active'
  GROUP BY coach_id
) ac ON ac.coach_id = a.id
WHERE a.role = 'coach'
  AND cp.accepting_clients = true
  AND (a.kind = 'human' OR cp.supervisor_id IS NOT NULL)
  AND COALESCE(ac.active_clients, 0) < cp.max_clients
  AND (
    sqlc.narg('cursor_created_at')::timestamptz IS NULL
    OR (a.created_at, a.id) > (sqlc.narg('cursor_created_at')::timestamptz, sqlc.narg('cursor_id')::uuid)
  )
ORDER BY a.created_at ASC, a.id ASC
LIMIT $1;

-- name: PickAutoAssignCoach :one
SELECT
  a.id,
  a.kind,
  a.display_name,
  a.photo_url,
  cp.bio,
  cp.specialties,
  cp.max_clients,
  COALESCE(ac.active_clients, 0)::integer AS active_clients
FROM actors a
JOIN coach_profiles cp ON cp.actor_id = a.id
LEFT JOIN (
  SELECT coach_id, count(*)::integer AS active_clients
  FROM coach_clients
  WHERE status = 'active'
  GROUP BY coach_id
) ac ON ac.coach_id = a.id
WHERE a.role = 'coach'
  AND cp.accepting_clients = true
  AND (a.kind = 'human' OR cp.supervisor_id IS NOT NULL)
  AND COALESCE(ac.active_clients, 0) < cp.max_clients
ORDER BY COALESCE(ac.active_clients, 0) ASC, a.created_at ASC, a.id ASC
LIMIT 1;

-- name: GetCoachCardByID :one
SELECT
  a.id,
  a.kind,
  a.role,
  a.display_name,
  a.photo_url,
  a.photo_image_id,
  a.photo_custom,
  cp.bio,
  cp.specialties,
  cp.accepting_clients,
  cp.max_clients,
  cp.supervisor_id,
  COALESCE(sup.display_name, '')::text AS supervisor_display_name,
  COALESCE(ac.active_clients, 0)::integer AS active_clients
FROM actors a
JOIN coach_profiles cp ON cp.actor_id = a.id
LEFT JOIN actors sup ON sup.id = cp.supervisor_id
LEFT JOIN (
  SELECT coach_id, count(*)::integer AS active_clients
  FROM coach_clients
  WHERE status = 'active'
  GROUP BY coach_id
) ac ON ac.coach_id = a.id
WHERE a.id = $1;

-- name: AcquireCoachAssignmentLock :exec
SELECT pg_advisory_xact_lock(7001001);

-- name: GetActiveLinkByClient :one
SELECT * FROM coach_clients WHERE client_id = $1 AND status = 'active';

-- name: GetLinkByID :one
SELECT * FROM coach_clients WHERE id = $1;

-- name: GetLinkAIInstructions :one
SELECT
  cc.id,
  cc.ai_instructions,
  cc.ai_instructions_updated_at,
  cc.ai_instructions_updated_by,
  COALESCE(u.display_name, '')::text AS updated_by_name
FROM coach_clients cc
LEFT JOIN actors u ON u.id = cc.ai_instructions_updated_by
WHERE cc.id = $1;

-- name: UpdateLinkAIInstructions :one
UPDATE coach_clients
SET ai_instructions            = $2,
    ai_instructions_updated_at = $3,
    ai_instructions_updated_by = $4,
    updated_at                 = $3
WHERE id = $1
RETURNING *;

-- name: EndActiveLinkForClient :one
UPDATE coach_clients
SET status     = 'ended',
    ended_at   = $2,
    updated_at = $2
WHERE client_id = $1 AND status = 'active'
RETURNING *;

-- name: CreateCoachClientLink :one
INSERT INTO coach_clients (coach_id, client_id, status, source, started_at, created_at, updated_at)
VALUES ($1, $2, 'active', $3, $4, $4, $4)
RETURNING *;

-- name: ListActiveClientsForActor :many
SELECT
  cc.id AS link_id,
  cc.started_at,
  c.id AS client_id,
  c.kind AS client_kind,
  c.role AS client_role,
  c.display_name AS client_display_name,
  c.email AS client_email,
  c.photo_url AS client_photo_url,
  c.photo_image_id AS client_photo_image_id,
  c.photo_custom AS client_photo_custom,
  c.unit_pref AS client_unit_pref,
  c.timezone AS client_timezone,
  c.ai_planning_consent AS client_ai_planning_consent,
  c.last_active_at AS client_last_active_at,
  c.created_at AS client_created_at,
  co.id AS coach_id,
  co.display_name AS coach_display_name,
  co.kind AS coach_kind,
  (
    SELECT COUNT(*)::int4
    FROM plan_sessions ps
    WHERE ps.coach_client_id = cc.id
      AND ps.status = 'queued'
      AND ps.visible_from IS NOT NULL
      AND ps.visible_from <= sqlc.arg('now')::timestamptz
  ) AS visible_count,
  (
    SELECT COUNT(*)::int4
    FROM plan_sessions ps
    WHERE ps.coach_client_id = cc.id
      AND ps.status = 'queued'
      AND ps.visible_from IS NULL
  ) AS hidden_count
FROM coach_clients cc
JOIN actors c ON c.id = cc.client_id
JOIN actors co ON co.id = cc.coach_id
JOIN coach_profiles cp ON cp.actor_id = cc.coach_id
WHERE cc.status = 'active'
  AND (
    cc.coach_id = $1
    OR EXISTS (SELECT 1 FROM assistant_links al WHERE al.assistant_id = $1 AND al.coach_id = cc.coach_id)
    OR (cp.supervisor_id = $1)
  )
  AND (
    sqlc.narg('cursor_started_at')::timestamptz IS NULL
    OR (cc.started_at, cc.id) < (sqlc.narg('cursor_started_at')::timestamptz, sqlc.narg('cursor_id')::uuid)
  )
ORDER BY cc.started_at DESC, cc.id DESC
LIMIT $2;

-- name: ListLatestCheckInsForLinks :many
SELECT DISTINCT ON (ps.coach_client_id)
  ps.coach_client_id AS link_id,
  ci.id,
  ci.session_log_id,
  ci.effort,
  ci.feeling,
  ci.pain,
  ci.pain_areas,
  ci.note,
  ci.created_at
FROM check_ins ci
JOIN session_logs sl ON sl.id = ci.session_log_id
JOIN plan_sessions ps ON ps.id = sl.session_id
WHERE ps.coach_client_id = ANY($1::uuid[])
ORDER BY ps.coach_client_id, ci.created_at DESC, ci.id DESC;

-- name: CreateInvitation :one
INSERT INTO invitations (coach_id, token, expires_at, created_at)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: ListInvitationsByCoach :many
SELECT *
FROM invitations
WHERE coach_id = $1
  AND (
    sqlc.narg('cursor_created_at')::timestamptz IS NULL
    OR (created_at, id) < (sqlc.narg('cursor_created_at')::timestamptz, sqlc.narg('cursor_id')::uuid)
  )
ORDER BY created_at DESC, id DESC
LIMIT $2;

-- name: GetInvitationByToken :one
SELECT * FROM invitations WHERE token = $1;

-- name: MarkInvitationUsed :one
UPDATE invitations
SET used_by = $2,
    used_at = $3
WHERE id = $1
RETURNING *;
