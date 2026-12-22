-- +goose Up
CREATE TYPE session_status AS ENUM ('queued', 'completed', 'skipped');

CREATE TABLE plan_sessions (
  id                     uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  coach_client_id        uuid NOT NULL REFERENCES coach_clients(id),
  position               integer NOT NULL,
  title                  text NOT NULL,
  notes                  text NOT NULL DEFAULT '',
  status                 session_status NOT NULL DEFAULT 'queued',
  visible_from           timestamptz,
  completed_at           timestamptz,
  author_id              uuid NOT NULL REFERENCES actors(id),
  author_kind            actor_kind NOT NULL,
  draft_id               uuid, -- FK to drafts(id) added in S4 migration
  approved_by            uuid REFERENCES actors(id),
  edited_before_approval boolean NOT NULL DEFAULT false,
  created_at             timestamptz NOT NULL DEFAULT now(),
  updated_at             timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX plan_sessions_link_status_pos_idx ON plan_sessions (coach_client_id, status, position, id);
CREATE INDEX plan_sessions_visible_from_idx ON plan_sessions (visible_from) WHERE status = 'queued' AND visible_from IS NOT NULL;

CREATE TABLE plan_exercises (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  session_id       uuid NOT NULL REFERENCES plan_sessions(id) ON DELETE CASCADE,
  exercise_id      uuid NOT NULL REFERENCES exercises(id),
  position         integer NOT NULL,
  target_sets      integer NOT NULL CHECK (target_sets BETWEEN 1 AND 20),
  target_reps      text NOT NULL,
  target_weight_kg numeric(6,2) CHECK (target_weight_kg >= 0),
  rest_seconds     integer CHECK (rest_seconds >= 0),
  notes            text NOT NULL DEFAULT '',
  created_at       timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX plan_exercises_session_pos_idx ON plan_exercises (session_id, position, id);
CREATE INDEX plan_exercises_exercise_idx ON plan_exercises (exercise_id);

CREATE TABLE session_logs (
  id           uuid PRIMARY KEY,
  session_id   uuid NOT NULL UNIQUE REFERENCES plan_sessions(id),
  client_id    uuid NOT NULL REFERENCES actors(id),
  started_at   timestamptz,
  completed_at timestamptz NOT NULL,
  notes        text NOT NULL DEFAULT '',
  created_at   timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX session_logs_client_completed_idx ON session_logs (client_id, completed_at DESC, id DESC);

CREATE TABLE set_logs (
  id               uuid PRIMARY KEY,
  session_log_id   uuid NOT NULL REFERENCES session_logs(id) ON DELETE CASCADE,
  exercise_id      uuid NOT NULL REFERENCES exercises(id),
  set_number       integer NOT NULL CHECK (set_number >= 1),
  reps             integer CHECK (reps >= 0),
  weight_kg        numeric(6,2) CHECK (weight_kg >= 0),
  duration_seconds integer CHECK (duration_seconds >= 0),
  rpe              numeric(3,1) CHECK (rpe BETWEEN 1 AND 10),
  created_at       timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX set_logs_log_idx ON set_logs (session_log_id, exercise_id, set_number, id);
CREATE INDEX set_logs_exercise_idx ON set_logs (exercise_id);

CREATE TABLE check_ins (
  id             uuid PRIMARY KEY,
  session_log_id uuid NOT NULL UNIQUE REFERENCES session_logs(id),
  effort         integer NOT NULL CHECK (effort BETWEEN 1 AND 10),
  feeling        integer NOT NULL CHECK (feeling BETWEEN 1 AND 5),
  pain           boolean NOT NULL,
  pain_areas     text[] NOT NULL DEFAULT '{}',
  note           text NOT NULL DEFAULT '',
  created_at     timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE client_profile_versions (
  id                     uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  client_id              uuid NOT NULL REFERENCES actors(id),
  version                integer NOT NULL,
  goals                  text NOT NULL DEFAULT '',
  injuries               text NOT NULL DEFAULT '',
  equipment              text NOT NULL DEFAULT '',
  schedule               text NOT NULL DEFAULT '',
  preferences            text NOT NULL DEFAULT '',
  summary                text NOT NULL DEFAULT '',
  author_id              uuid NOT NULL REFERENCES actors(id),
  author_kind            actor_kind NOT NULL,
  draft_id               uuid, -- FK to drafts(id) added in S4 migration
  approved_by            uuid REFERENCES actors(id),
  edited_before_approval boolean NOT NULL DEFAULT false,
  created_at             timestamptz NOT NULL DEFAULT now(),
  UNIQUE (client_id, version)
);

CREATE INDEX client_profile_versions_client_ver_idx ON client_profile_versions (client_id, version DESC);

-- +goose Down
DROP TABLE IF EXISTS client_profile_versions;
DROP TABLE IF EXISTS check_ins;
DROP TABLE IF EXISTS set_logs;
DROP TABLE IF EXISTS session_logs;
DROP TABLE IF EXISTS plan_exercises;
DROP TABLE IF EXISTS plan_sessions;
DROP TYPE IF EXISTS session_status;
