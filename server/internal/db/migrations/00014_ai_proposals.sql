-- +goose Up
ALTER TABLE actors
  ADD COLUMN ai_planning_consent boolean;

ALTER TABLE coach_profiles
  ADD COLUMN ai_instructions text NOT NULL DEFAULT '' CHECK (char_length(ai_instructions) <= 4000);

ALTER TABLE coach_clients
  ADD COLUMN ai_instructions text NOT NULL DEFAULT '' CHECK (char_length(ai_instructions) <= 4000),
  ADD COLUMN ai_instructions_updated_at timestamptz,
  ADD COLUMN ai_instructions_updated_by uuid REFERENCES actors(id);

ALTER TABLE plan_sessions
  ADD COLUMN ai_rationale text NOT NULL DEFAULT '',
  ADD COLUMN ai_model text NOT NULL DEFAULT '',
  ADD COLUMN ai_context jsonb,
  ADD COLUMN ai_requested_by uuid REFERENCES actors(id);

CREATE TABLE ai_proposal_usage (
  id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  coach_id        uuid NOT NULL REFERENCES actors(id),
  coach_client_id uuid NOT NULL REFERENCES coach_clients(id) ON DELETE CASCADE,
  created_at      timestamptz NOT NULL
);
CREATE INDEX ai_proposal_usage_coach_day ON ai_proposal_usage (coach_id, created_at);

-- Platform agent actor "Spotter AI" used as author_id on AI session proposals (R-AI7).
INSERT INTO actors (id, kind, role, display_name, email, photo_url, unit_pref, timezone, created_at, updated_at)
VALUES (
  '00000000-0000-4000-8000-00000000a101',
  'agent',
  'none',
  'Spotter AI',
  '',
  '',
  'kg',
  'UTC',
  now(),
  now()
)
ON CONFLICT (id) DO NOTHING;

-- +goose Down
DELETE FROM plan_sessions WHERE status = 'proposed';
DELETE FROM actors WHERE id = '00000000-0000-4000-8000-00000000a101';
DROP TABLE IF EXISTS ai_proposal_usage;

ALTER TABLE plan_sessions
  DROP COLUMN IF EXISTS ai_requested_by,
  DROP COLUMN IF EXISTS ai_context,
  DROP COLUMN IF EXISTS ai_model,
  DROP COLUMN IF EXISTS ai_rationale;

ALTER TABLE coach_clients
  DROP COLUMN IF EXISTS ai_instructions_updated_by,
  DROP COLUMN IF EXISTS ai_instructions_updated_at,
  DROP COLUMN IF EXISTS ai_instructions;

ALTER TABLE coach_profiles
  DROP COLUMN IF EXISTS ai_instructions;

ALTER TABLE actors
  DROP COLUMN IF EXISTS ai_planning_consent;
