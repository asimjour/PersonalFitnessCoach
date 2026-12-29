-- name: GetActorByID :one
SELECT * FROM actors WHERE id = $1;

-- name: GetActorByFirebaseUID :one
SELECT * FROM actors WHERE firebase_uid = $1;

-- name: GetActorByEmail :one
SELECT * FROM actors WHERE lower(email) = lower($1) ORDER BY created_at ASC LIMIT 1;

-- name: UpsertHumanActor :one
INSERT INTO actors (kind, role, display_name, display_name_custom, email, photo_url, firebase_uid, created_at, updated_at)
VALUES ('human', $1, $2, false, $3, $4, $5, $6, $6)
ON CONFLICT (firebase_uid) DO UPDATE SET
  role         = CASE WHEN EXCLUDED.role = 'admin' THEN 'admin'::actor_role ELSE actors.role END,
  email        = EXCLUDED.email,
  photo_url    = CASE
    WHEN actors.photo_custom THEN actors.photo_url
    WHEN EXCLUDED.photo_url <> '' THEN EXCLUDED.photo_url
    ELSE actors.photo_url
  END,
  display_name = CASE
    WHEN actors.display_name_custom THEN actors.display_name
    WHEN EXCLUDED.display_name <> '' THEN EXCLUDED.display_name
    ELSE actors.display_name
  END,
  updated_at   = EXCLUDED.updated_at
RETURNING *;

-- name: CreateAgentActor :one
INSERT INTO actors (kind, role, display_name, display_name_custom, email, photo_url, firebase_uid, created_at, updated_at)
VALUES ('agent', $1, $2, true, '', '', NULL, $3, $3)
RETURNING *;

-- name: UpdateActorMe :one
UPDATE actors
SET display_name        = COALESCE(sqlc.narg('display_name'), display_name),
    display_name_custom = CASE WHEN sqlc.narg('display_name') IS NOT NULL THEN true ELSE display_name_custom END,
    unit_pref           = COALESCE(sqlc.narg('unit_pref'), unit_pref),
    timezone            = COALESCE(sqlc.narg('timezone'), timezone),
    ai_planning_consent = CASE
      WHEN sqlc.arg('set_ai_planning_consent')::boolean THEN sqlc.narg('ai_planning_consent')
      ELSE ai_planning_consent
    END,
    updated_at          = $2
WHERE id = $1
RETURNING *;

-- name: UpdateActorRole :one
UPDATE actors
SET role       = $2,
    updated_at = $3
WHERE id = $1
RETURNING *;

-- name: SetActorCustomPhoto :one
UPDATE actors
SET photo_image_id = $2,
    photo_custom   = true,
    updated_at     = $3
WHERE id = $1
RETURNING *;

-- name: ClearActorCustomPhoto :one
UPDATE actors
SET photo_image_id = NULL,
    photo_custom   = false,
    updated_at     = $2
WHERE id = $1
RETURNING *;

-- name: ListActors :many
SELECT *
FROM actors
WHERE (sqlc.narg('role')::actor_role IS NULL OR role = sqlc.narg('role'))
  AND (sqlc.narg('kind')::actor_kind IS NULL OR kind = sqlc.narg('kind'))
  AND (
    sqlc.narg('cursor_created_at')::timestamptz IS NULL
    OR (created_at, id) > (sqlc.narg('cursor_created_at')::timestamptz, sqlc.narg('cursor_id')::uuid)
  )
ORDER BY created_at ASC, id ASC
LIMIT $1;

-- name: CreateAPIKey :one
INSERT INTO api_keys (actor_id, prefix, key_hash, label, created_at)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: GetAPIKeyByPrefix :one
SELECT * FROM api_keys WHERE prefix = $1;

-- name: TouchAPIKeyLastUsed :exec
UPDATE api_keys
SET last_used_at = $2
WHERE id = $1;

-- name: RevokeAPIKey :one
UPDATE api_keys
SET revoked_at = COALESCE(revoked_at, $2)
WHERE id = $1
RETURNING *;

-- name: UpsertDevice :exec
INSERT INTO devices (actor_id, fcm_token, platform, created_at, updated_at)
VALUES ($1, $2, $3, $4, $4)
ON CONFLICT (fcm_token) DO UPDATE SET
  actor_id   = EXCLUDED.actor_id,
  platform   = EXCLUDED.platform,
  updated_at = EXCLUDED.updated_at;

-- name: DeleteDevice :exec
DELETE FROM devices
WHERE actor_id = $1 AND fcm_token = $2;

-- name: ListDevicesByActor :many
SELECT * FROM devices WHERE actor_id = $1 ORDER BY updated_at DESC;

-- name: ListAPIKeysByActorIDs :many
SELECT * FROM api_keys
WHERE actor_id = ANY($1::uuid[])
ORDER BY created_at DESC, id DESC;

-- name: ListCoachProfilesByActorIDs :many
SELECT * FROM coach_profiles
WHERE actor_id = ANY($1::uuid[]);

-- name: ListAssistantLinksByAssistantIDs :many
SELECT * FROM assistant_links
WHERE assistant_id = ANY($1::uuid[])
ORDER BY created_at ASC;
