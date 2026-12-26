-- name: CreateVideo :one
INSERT INTO videos (
  id,
  owner_id,
  coach_client_id,
  storage_path,
  content_type,
  duration_ms,
  size_bytes,
  status,
  session_log_id,
  exercise_id,
  created_at,
  updated_at
)
VALUES ($1, $2, $3, $4, $5, $6, $7, 'pending', $8, $9, $10, $10)
RETURNING *;

-- name: GetVideoByID :one
SELECT *
FROM videos
WHERE id = $1;

-- name: UpdateVideoStatus :one
UPDATE videos
SET status     = $2,
    updated_at = $3
WHERE id = $1
RETURNING *;

-- name: ListExpiredVideos :many
SELECT *
FROM videos
WHERE status IN ('pending', 'ready')
  AND created_at < $1
ORDER BY created_at ASC, id ASC
LIMIT $2;

-- name: CreateVideoThread :one
INSERT INTO video_threads (
  id,
  coach_client_id,
  question,
  status,
  created_at,
  updated_at
)
VALUES ($1, $2, $3, 'open', $4, $4)
RETURNING *;

-- name: AddVideoToThread :exec
INSERT INTO video_thread_videos (thread_id, video_id, position)
VALUES ($1, $2, $3);

-- name: GetVideoThreadByID :one
SELECT *
FROM video_threads
WHERE id = $1;

-- name: GetVideoThreadByIDForUpdate :one
SELECT *
FROM video_threads
WHERE id = $1
FOR UPDATE;

-- name: UpdateVideoThreadStatus :one
UPDATE video_threads
SET status     = $2,
    updated_at = $3
WHERE id = $1
RETURNING *;

-- name: ListVideoThreadsByLink :many
SELECT *
FROM video_threads
WHERE coach_client_id = $1
  AND (sqlc.narg('status')::thread_status IS NULL OR status = sqlc.narg('status')::thread_status)
  AND (
    sqlc.narg('cursor_created_at')::timestamptz IS NULL
    OR (created_at, id) < (sqlc.narg('cursor_created_at')::timestamptz, sqlc.narg('cursor_id')::uuid)
  )
ORDER BY created_at DESC, id DESC
LIMIT $2;

-- name: ListVideoThreadsForAdmin :many
SELECT vt.*
FROM video_threads vt
WHERE (sqlc.narg('status')::thread_status IS NULL OR vt.status = sqlc.narg('status')::thread_status)
  AND (
    sqlc.narg('cursor_rank')::int4 IS NULL
    OR (CASE vt.status WHEN 'open' THEN 0 WHEN 'answered' THEN 1 ELSE 2 END) > sqlc.narg('cursor_rank')::int4
    OR (
      (CASE vt.status WHEN 'open' THEN 0 WHEN 'answered' THEN 1 ELSE 2 END) = sqlc.narg('cursor_rank')::int4
      AND (vt.created_at, vt.id) < (sqlc.narg('cursor_created_at')::timestamptz, sqlc.narg('cursor_id')::uuid)
    )
  )
ORDER BY (CASE vt.status WHEN 'open' THEN 0 WHEN 'answered' THEN 1 ELSE 2 END) ASC, vt.created_at DESC, vt.id DESC
LIMIT $1;

-- name: ListVideoThreadsForCoachSide :many
SELECT vt.*
FROM video_threads vt
JOIN coach_clients cc ON cc.id = vt.coach_client_id
LEFT JOIN coach_profiles cp ON cp.actor_id = cc.coach_id
WHERE (
    cc.coach_id = sqlc.arg('viewer_id')::uuid
    OR (
      cc.status = 'active'
      AND EXISTS (
        SELECT 1 FROM assistant_links al
        WHERE al.assistant_id = sqlc.arg('viewer_id')::uuid
          AND al.coach_id = cc.coach_id
      )
    )
    OR (
      cc.status = 'active'
      AND cp.supervisor_id = sqlc.arg('viewer_id')::uuid
    )
  )
  AND (sqlc.narg('status')::thread_status IS NULL OR vt.status = sqlc.narg('status')::thread_status)
  AND (
    sqlc.narg('cursor_rank')::int4 IS NULL
    OR (CASE vt.status WHEN 'open' THEN 0 WHEN 'answered' THEN 1 ELSE 2 END) > sqlc.narg('cursor_rank')::int4
    OR (
      (CASE vt.status WHEN 'open' THEN 0 WHEN 'answered' THEN 1 ELSE 2 END) = sqlc.narg('cursor_rank')::int4
      AND (vt.created_at, vt.id) < (sqlc.narg('cursor_created_at')::timestamptz, sqlc.narg('cursor_id')::uuid)
    )
  )
ORDER BY (CASE vt.status WHEN 'open' THEN 0 WHEN 'answered' THEN 1 ELSE 2 END) ASC, vt.created_at DESC, vt.id DESC
LIMIT $1;

-- name: ListVideosByThreadID :many
SELECT v.*
FROM video_thread_videos vtv
JOIN videos v ON v.id = vtv.video_id
WHERE vtv.thread_id = $1
ORDER BY vtv.position ASC;

-- name: ListVideosByThreadIDs :many
SELECT vtv.thread_id, vtv.position, v.*
FROM video_thread_videos vtv
JOIN videos v ON v.id = vtv.video_id
WHERE vtv.thread_id = ANY($1::uuid[])
ORDER BY vtv.thread_id ASC, vtv.position ASC;

-- name: CreateVideoComment :one
INSERT INTO video_comments (
  id,
  thread_id,
  video_id,
  timestamp_ms,
  body,
  author_id,
  author_kind,
  draft_id,
  approved_by,
  edited_before_approval,
  created_at
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
RETURNING *;

-- name: GetVideoCommentByID :one
SELECT *
FROM video_comments
WHERE id = $1;

-- name: ListVideoCommentsByThreadID :many
SELECT *
FROM video_comments
WHERE thread_id = $1
ORDER BY created_at ASC, id ASC;

-- name: ListVideoCommentsByThreadIDs :many
SELECT *
FROM video_comments
WHERE thread_id = ANY($1::uuid[])
ORDER BY thread_id ASC, created_at ASC, id ASC;
