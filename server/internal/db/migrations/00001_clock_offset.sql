-- +goose Up
CREATE TABLE clock_offset (
  id             boolean PRIMARY KEY DEFAULT true CHECK (id),
  offset_seconds bigint NOT NULL DEFAULT 0,
  created_at     timestamptz NOT NULL DEFAULT now(),
  updated_at     timestamptz NOT NULL DEFAULT now()
);

INSERT INTO clock_offset (id, offset_seconds) VALUES (true, 0);

-- +goose Down
DROP TABLE IF EXISTS clock_offset;
