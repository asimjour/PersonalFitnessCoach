-- +goose Up
-- +goose StatementBegin

ALTER TABLE plan_sessions
  ADD COLUMN revealed_notified_at timestamptz;

ALTER TABLE actors
  ADD COLUMN last_briefing_date date;

CREATE INDEX plan_sessions_reveal_tick_idx
  ON plan_sessions (visible_from)
  WHERE status = 'queued' AND visible_from IS NOT NULL AND revealed_notified_at IS NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP INDEX IF EXISTS plan_sessions_reveal_tick_idx;

ALTER TABLE actors
  DROP COLUMN IF EXISTS last_briefing_date;

ALTER TABLE plan_sessions
  DROP COLUMN IF EXISTS revealed_notified_at;

-- +goose StatementEnd
