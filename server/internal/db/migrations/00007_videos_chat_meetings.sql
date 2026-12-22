-- +goose Up
-- +goose StatementBegin

CREATE TYPE video_status AS ENUM ('pending', 'ready', 'failed', 'deleted');
CREATE TYPE thread_status AS ENUM ('open', 'answered', 'closed');
CREATE TYPE message_kind AS ENUM ('text', 'video_thread', 'meeting', 'system');
CREATE TYPE meeting_status AS ENUM ('requested', 'scheduled', 'declined', 'cancelled', 'done');

CREATE TABLE videos (
  id              uuid PRIMARY KEY,
  owner_id        uuid NOT NULL REFERENCES actors(id),
  coach_client_id uuid NOT NULL REFERENCES coach_clients(id),
  storage_path    text NOT NULL,
  content_type    text NOT NULL,
  duration_ms     integer NOT NULL CHECK (duration_ms BETWEEN 1 AND 180000),
  size_bytes      bigint NOT NULL CHECK (size_bytes BETWEEN 1 AND 524288000),
  status          video_status NOT NULL DEFAULT 'pending',
  session_log_id  uuid REFERENCES session_logs(id),
  exercise_id     uuid REFERENCES exercises(id),
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX videos_link_idx ON videos (coach_client_id, created_at DESC, id DESC);
CREATE INDEX videos_retention_idx ON videos (status, created_at) WHERE status IN ('pending', 'ready');

CREATE TABLE video_threads (
  id              uuid PRIMARY KEY,
  coach_client_id uuid NOT NULL REFERENCES coach_clients(id),
  question        text NOT NULL DEFAULT '',
  status          thread_status NOT NULL DEFAULT 'open',
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX video_threads_link_status_idx ON video_threads (coach_client_id, status, created_at DESC, id DESC);

CREATE TABLE video_thread_videos (
  thread_id uuid NOT NULL REFERENCES video_threads(id) ON DELETE CASCADE,
  video_id  uuid NOT NULL REFERENCES videos(id),
  position  integer NOT NULL,
  PRIMARY KEY (thread_id, video_id)
);

CREATE TABLE video_comments (
  id                     uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  thread_id              uuid NOT NULL REFERENCES video_threads(id) ON DELETE CASCADE,
  video_id               uuid REFERENCES videos(id),
  timestamp_ms           integer CHECK (timestamp_ms >= 0),
  body                   text NOT NULL CHECK (length(body) BETWEEN 1 AND 4000),
  author_id              uuid NOT NULL REFERENCES actors(id),
  author_kind            actor_kind NOT NULL,
  draft_id               uuid REFERENCES drafts(id),
  approved_by            uuid REFERENCES actors(id),
  edited_before_approval boolean NOT NULL DEFAULT false,
  created_at             timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX video_comments_thread_idx ON video_comments (thread_id, created_at ASC, id ASC);

CREATE TABLE messages (
  id                     uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  coach_client_id        uuid NOT NULL REFERENCES coach_clients(id),
  kind                   message_kind NOT NULL,
  body                   text NOT NULL DEFAULT '',
  ref_id                 uuid,
  author_id              uuid REFERENCES actors(id),
  author_kind            actor_kind,
  draft_id               uuid REFERENCES drafts(id),
  approved_by            uuid REFERENCES actors(id),
  edited_before_approval boolean NOT NULL DEFAULT false,
  created_at             timestamptz NOT NULL DEFAULT now(),
  CHECK ((kind = 'system') = (author_id IS NULL)),
  CHECK ((author_id IS NULL) = (author_kind IS NULL))
);

CREATE INDEX messages_link_created_idx ON messages (coach_client_id, created_at DESC, id DESC);

CREATE TABLE meetings (
  id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  coach_client_id uuid NOT NULL REFERENCES coach_clients(id),
  requested_by    uuid NOT NULL REFERENCES actors(id),
  note            text NOT NULL DEFAULT '',
  preferred_times text NOT NULL DEFAULT '',
  status          meeting_status NOT NULL DEFAULT 'requested',
  scheduled_at    timestamptz,
  meet_url        text,
  handled_by      uuid REFERENCES actors(id),
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX meetings_link_created_idx ON meetings (coach_client_id, created_at DESC, id DESC);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP TABLE IF EXISTS meetings;
DROP TABLE IF EXISTS messages;
DROP TABLE IF EXISTS video_comments;
DROP TABLE IF EXISTS video_thread_videos;
DROP TABLE IF EXISTS video_threads;
DROP TABLE IF EXISTS videos;

DROP TYPE IF EXISTS meeting_status;
DROP TYPE IF EXISTS message_kind;
DROP TYPE IF EXISTS thread_status;
DROP TYPE IF EXISTS video_status;

-- +goose StatementEnd
