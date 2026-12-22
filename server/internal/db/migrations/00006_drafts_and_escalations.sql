-- +goose Up
-- +goose StatementBegin

CREATE TYPE draft_kind AS ENUM (
  'message',
  'video_comment',
  'session_create',
  'session_update',
  'profile_update'
);

CREATE TYPE draft_status AS ENUM (
  'pending',
  'approved',
  'rejected',
  'superseded'
);

CREATE TYPE escalation_reason AS ENUM (
  'pain',
  'health',
  'meeting',
  'agent_request'
);

CREATE TYPE escalation_status AS ENUM (
  'open',
  'acknowledged',
  'resolved'
);

CREATE TABLE drafts (
  id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  coach_client_id uuid NOT NULL REFERENCES coach_clients(id),
  created_by      uuid NOT NULL REFERENCES actors(id),
  kind            draft_kind NOT NULL,
  target_id       uuid,
  payload         jsonb NOT NULL,
  status          draft_status NOT NULL DEFAULT 'pending',
  rationale       text NOT NULL DEFAULT '',
  decided_by      uuid REFERENCES actors(id),
  decided_at      timestamptz,
  published_id    uuid,
  created_at      timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX drafts_link_status_idx
  ON drafts (coach_client_id, status, created_at DESC, id DESC);
CREATE INDEX drafts_creator_status_idx
  ON drafts (created_by, status, created_at DESC, id DESC);
CREATE INDEX drafts_pending_target_idx
  ON drafts (coach_client_id, kind, target_id)
  WHERE status = 'pending' AND target_id IS NOT NULL;

CREATE TABLE escalations (
  id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  coach_client_id uuid NOT NULL REFERENCES coach_clients(id),
  reason          escalation_reason NOT NULL,
  assignee_id     uuid NOT NULL REFERENCES actors(id),
  source_type     text NOT NULL,
  source_id       uuid,
  note            text NOT NULL DEFAULT '',
  status          escalation_status NOT NULL DEFAULT 'open',
  resolved_by     uuid REFERENCES actors(id),
  resolution_note text NOT NULL DEFAULT '',
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX escalations_link_status_idx
  ON escalations (coach_client_id, status, created_at DESC, id DESC);
CREATE INDEX escalations_assignee_status_idx
  ON escalations (assignee_id, status, created_at DESC, id DESC);

-- Wire deferred provenance draft_id foreign keys created in S3 (docs/spec/08-milestones.md).
ALTER TABLE plan_sessions
  ADD CONSTRAINT plan_sessions_draft_id_fkey
  FOREIGN KEY (draft_id) REFERENCES drafts(id);

ALTER TABLE client_profile_versions
  ADD CONSTRAINT client_profile_versions_draft_id_fkey
  FOREIGN KEY (draft_id) REFERENCES drafts(id);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE client_profile_versions
  DROP CONSTRAINT IF EXISTS client_profile_versions_draft_id_fkey;

ALTER TABLE plan_sessions
  DROP CONSTRAINT IF EXISTS plan_sessions_draft_id_fkey;

DROP TABLE IF EXISTS escalations;
DROP TABLE IF EXISTS drafts;

DROP TYPE IF EXISTS escalation_status;
DROP TYPE IF EXISTS escalation_reason;
DROP TYPE IF EXISTS draft_status;
DROP TYPE IF EXISTS draft_kind;

-- +goose StatementEnd
