-- +goose Up
CREATE TYPE image_purpose AS ENUM ('actor_photo', 'exercise_image');
CREATE TYPE image_status  AS ENUM ('pending', 'ready', 'failed');

CREATE TABLE images (
  id            uuid PRIMARY KEY,
  owner_id      uuid NOT NULL REFERENCES actors(id),
  purpose       image_purpose NOT NULL,
  status        image_status NOT NULL DEFAULT 'pending',
  content_type  text NOT NULL CHECK (content_type IN ('image/jpeg', 'image/png', 'image/webp')),
  size_bytes    bigint NOT NULL CHECK (size_bytes > 0 AND size_bytes <= 10485760),
  incoming_path text NOT NULL,
  storage_path  text NOT NULL DEFAULT '',
  width         integer NOT NULL DEFAULT 0,
  height        integer NOT NULL DEFAULT 0,
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX images_owner_created_idx ON images (owner_id, created_at DESC);

ALTER TABLE actors
  ADD COLUMN photo_image_id uuid REFERENCES images(id),
  ADD COLUMN photo_custom   boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE actors
  DROP COLUMN IF EXISTS photo_custom,
  DROP COLUMN IF EXISTS photo_image_id;

DROP TABLE IF EXISTS images;
DROP TYPE IF EXISTS image_status;
DROP TYPE IF EXISTS image_purpose;
