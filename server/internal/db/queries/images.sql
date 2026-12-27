-- name: CreateImage :one
INSERT INTO images (id, owner_id, purpose, status, content_type, size_bytes, incoming_path, created_at, updated_at)
VALUES ($1, $2, $3, 'pending', $4, $5, $6, $7, $7)
RETURNING *;

-- name: GetImageByID :one
SELECT * FROM images WHERE id = $1;

-- name: MarkImageReady :one
UPDATE images
SET status       = 'ready',
    storage_path = $2,
    width        = $3,
    height       = $4,
    size_bytes   = $5,
    updated_at   = $6
WHERE id = $1
RETURNING *;

-- name: MarkImageFailed :one
UPDATE images
SET status     = 'failed',
    updated_at = $2
WHERE id = $1
RETURNING *;
