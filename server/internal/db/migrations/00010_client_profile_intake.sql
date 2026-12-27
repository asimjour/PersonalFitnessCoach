-- +goose Up
ALTER TABLE client_profile_versions
  ADD COLUMN about            text NOT NULL DEFAULT '',
  ADD COLUMN experience_level text NOT NULL DEFAULT '' CHECK (experience_level IN ('', 'beginner', 'intermediate', 'advanced')),
  ADD COLUMN training_focus   text[] NOT NULL DEFAULT '{}',
  ADD COLUMN injury_areas     text[] NOT NULL DEFAULT '{}',
  ADD COLUMN days_per_week    integer CHECK (days_per_week IS NULL OR (days_per_week >= 0 AND days_per_week <= 7)),
  ADD COLUMN session_minutes  integer CHECK (session_minutes IS NULL OR (session_minutes >= 10 AND session_minutes <= 240)),
  ADD COLUMN current_routine  text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE client_profile_versions
  DROP COLUMN IF EXISTS current_routine,
  DROP COLUMN IF EXISTS session_minutes,
  DROP COLUMN IF EXISTS days_per_week,
  DROP COLUMN IF EXISTS injury_areas,
  DROP COLUMN IF EXISTS training_focus,
  DROP COLUMN IF EXISTS experience_level,
  DROP COLUMN IF EXISTS about;
