-- name: GetClockOffset :one
SELECT offset_seconds
FROM clock_offset
WHERE id = true;

-- name: AdvanceClockOffset :one
UPDATE clock_offset
SET offset_seconds = offset_seconds + $1,
    updated_at = now()
WHERE id = true
RETURNING offset_seconds;

-- name: SetClockOffset :one
UPDATE clock_offset
SET offset_seconds = $1,
    updated_at = now()
WHERE id = true
RETURNING offset_seconds;
