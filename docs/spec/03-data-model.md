# 03. Data model

This is the target schema. Create it in migrations milestone by milestone (`08-milestones.md` says which tables belong to which milestone). Names, types and constraints below are binding; you may add indexes and columns that do not change behavior.

Conventions: `uuid` primary keys default `gen_random_uuid()`; `created_at`/`updated_at` are `timestamptz NOT NULL DEFAULT now()`; weights in kg; times in UTC.

## 3.1 Enums
```sql
CREATE TYPE actor_kind      AS ENUM ('human', 'agent');
CREATE TYPE actor_role      AS ENUM ('client', 'coach', 'admin');
CREATE TYPE unit_pref       AS ENUM ('kg', 'lb');
CREATE TYPE link_status     AS ENUM ('active', 'ended');
CREATE TYPE link_source     AS ENUM ('picked', 'assigned', 'invited', 'admin');
CREATE TYPE session_status  AS ENUM ('queued', 'completed', 'skipped', 'proposed');
CREATE TYPE video_status    AS ENUM ('pending', 'ready', 'failed', 'deleted');
CREATE TYPE thread_status   AS ENUM ('open', 'answered', 'closed');
CREATE TYPE message_kind    AS ENUM ('text', 'video_thread', 'meeting', 'system');
CREATE TYPE meeting_status  AS ENUM ('requested', 'scheduled', 'declined', 'cancelled', 'done');
CREATE TYPE draft_kind      AS ENUM ('message', 'video_comment', 'session_create', 'session_update', 'profile_update');
CREATE TYPE draft_status    AS ENUM ('pending', 'approved', 'rejected', 'superseded');
CREATE TYPE escalation_reason AS ENUM ('pain', 'health', 'meeting', 'agent_request');
CREATE TYPE escalation_status AS ENUM ('open', 'acknowledged', 'resolved');
CREATE TYPE image_purpose     AS ENUM ('actor_photo', 'exercise_image');
CREATE TYPE image_status      AS ENUM ('pending', 'ready', 'failed');
```

## 3.2 Provenance columns
Tables holding user-visible content (`plan_sessions`, `video_comments`, `messages`, `client_profile_versions`) include:
```sql
author_id               uuid NOT NULL REFERENCES actors(id),
author_kind             actor_kind NOT NULL,           -- copied from the author at write time
draft_id                uuid REFERENCES drafts(id),    -- set when published from a draft
approved_by             uuid REFERENCES actors(id),    -- the human who approved the draft
edited_before_approval  boolean NOT NULL DEFAULT false
```
For sessions, `author_id` is the last editor; keep the full edit history in events.

## 3.3 Actors and access
```sql
CREATE TABLE actors (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  kind          actor_kind NOT NULL,
  role          actor_role NOT NULL DEFAULT 'client',
  display_name  text NOT NULL,
  email          text NOT NULL DEFAULT '',
  photo_url      text NOT NULL DEFAULT '',
  photo_image_id uuid REFERENCES images(id),
  photo_custom   boolean NOT NULL DEFAULT false,
  firebase_uid   text UNIQUE,                      -- humans only
  unit_pref     unit_pref NOT NULL DEFAULT 'kg',
  timezone      text NOT NULL DEFAULT 'UTC',
  ai_planning_consent boolean,                      -- NULL = not asked, true = allowed, false = declined (R-AI10)
  last_active_at timestamptz,                      -- updated on client activity (logs, check-ins, messages)
  created_at, updated_at,
  CHECK ((kind = 'human') = (firebase_uid IS NOT NULL)),
  CHECK (NOT (kind = 'agent' AND role = 'client')),
  CHECK (NOT (kind = 'agent' AND role = 'admin'))
);

CREATE TABLE api_keys (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  actor_id      uuid NOT NULL REFERENCES actors(id),
  prefix        text NOT NULL UNIQUE,              -- first 8 chars after "spk_", shown in lists
  key_hash      bytea NOT NULL,                    -- SHA-256 of the full key
  label         text NOT NULL DEFAULT '',
  last_used_at  timestamptz,
  revoked_at    timestamptz,
  created_at
);

CREATE TABLE coach_profiles (
  actor_id          uuid PRIMARY KEY REFERENCES actors(id),
  bio               text NOT NULL DEFAULT '',
  specialties       text[] NOT NULL DEFAULT '{}',
  accepting_clients boolean NOT NULL DEFAULT true,
  max_clients       integer NOT NULL DEFAULT 30 CHECK (max_clients >= 0),
  supervisor_id     uuid REFERENCES actors(id),   -- required when the coach is an agent (enforced in domain)
  ai_instructions   text NOT NULL DEFAULT '' CHECK (char_length(ai_instructions) <= 4000),
  created_at, updated_at
);

CREATE TABLE assistant_links (
  assistant_id  uuid NOT NULL REFERENCES actors(id),   -- an agent
  coach_id      uuid NOT NULL REFERENCES actors(id),   -- a human coach
  created_at,
  PRIMARY KEY (assistant_id, coach_id)
);

CREATE TABLE coach_clients (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),   -- also the conversation id
  coach_id    uuid NOT NULL REFERENCES actors(id),
  client_id   uuid NOT NULL REFERENCES actors(id),
  status      link_status NOT NULL DEFAULT 'active',
  source      link_source NOT NULL,
  started_at  timestamptz NOT NULL,
  ended_at    timestamptz,
  low_queue_alerted boolean NOT NULL DEFAULT false,
  inactive_alerted_at timestamptz,
  ai_instructions text NOT NULL DEFAULT '' CHECK (char_length(ai_instructions) <= 4000),
  ai_instructions_updated_at timestamptz,
  ai_instructions_updated_by uuid REFERENCES actors(id),
  CHECK (coach_id <> client_id)
);
CREATE UNIQUE INDEX coach_clients_one_active ON coach_clients(client_id) WHERE status = 'active';

CREATE TABLE invitations (
  id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  coach_id   uuid NOT NULL REFERENCES actors(id),
  token      text NOT NULL UNIQUE,                 -- 32 chars, URL-safe random
  expires_at timestamptz NOT NULL,                 -- created_at + 14 days
  used_by    uuid REFERENCES actors(id),
  used_at    timestamptz,
  created_at
);

CREATE TABLE devices (
  id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  actor_id   uuid NOT NULL REFERENCES actors(id),
  fcm_token  text NOT NULL UNIQUE,
  platform   text NOT NULL,                        -- 'android', 'ios', 'web'
  updated_at
);

CREATE TABLE clock_offset (                        -- controllable clock (local/dev only)
  id      boolean PRIMARY KEY DEFAULT true CHECK (id),
  offset_seconds bigint NOT NULL DEFAULT 0
);
```

## 3.4 Exercises and plans
```sql
CREATE TABLE exercises (
  id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  name              text NOT NULL,
  description       text NOT NULL DEFAULT '',
  muscle_group      text NOT NULL DEFAULT '',
  equipment         text NOT NULL DEFAULT '',
  owner_coach_id    uuid REFERENCES actors(id),        -- NULL = shared library
  image_path        text NOT NULL DEFAULT '',          -- static asset path for shared library (e.g. /exercise-images/<slug>.jpg)
  image_image_id    uuid REFERENCES images(id),        -- custom uploaded exercise_image (W10)
  image_author      text NOT NULL DEFAULT '',
  image_license     text NOT NULL DEFAULT '',
  image_license_url text NOT NULL DEFAULT '',
  image_source_url  text NOT NULL DEFAULT '',
  created_at, updated_at
);
CREATE UNIQUE INDEX exercises_shared_name ON exercises(lower(name)) WHERE owner_coach_id IS NULL;
CREATE UNIQUE INDEX exercises_coach_name  ON exercises(owner_coach_id, lower(name)) WHERE owner_coach_id IS NOT NULL;

CREATE TABLE plan_sessions (
  id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  coach_client_id uuid NOT NULL REFERENCES coach_clients(id),
  position        integer NOT NULL,                  -- order in the queue, ascending (0 when status = 'proposed')
  title           text NOT NULL,
  notes           text NOT NULL DEFAULT '',
  status          session_status NOT NULL DEFAULT 'queued',
  visible_from    timestamptz,                       -- NULL = hidden
  completed_at    timestamptz,                       -- set for completed or skipped
  ai_rationale    text NOT NULL DEFAULT '',          -- coach-only rationale for AI proposals (R-AI7)
  ai_model        text NOT NULL DEFAULT '',          -- Vertex AI model ID used (R-AI7)
  ai_context      jsonb,                             -- exact context payload sent to the model (coach-only, R-AI3)
  ai_requested_by uuid REFERENCES actors(id),        -- human coach who requested the proposal (R-AI7)
  -- provenance columns (§3.2)
  created_at, updated_at
);

CREATE TABLE ai_proposal_usage (
  id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  coach_id        uuid NOT NULL REFERENCES actors(id),
  coach_client_id uuid NOT NULL REFERENCES coach_clients(id),
  created_at      timestamptz NOT NULL               -- from clock.Clock (R-AI9 daily rate limit)
);
CREATE INDEX ai_proposal_usage_coach_day ON ai_proposal_usage (coach_id, created_at);

CREATE TABLE plan_exercises (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  session_id       uuid NOT NULL REFERENCES plan_sessions(id) ON DELETE CASCADE,
  exercise_id      uuid NOT NULL REFERENCES exercises(id),
  position         integer NOT NULL,
  target_sets      integer NOT NULL CHECK (target_sets BETWEEN 1 AND 20),
  target_reps      text NOT NULL,                    -- e.g. "5", "8-12", "AMRAP", "30s"
  target_weight_kg numeric(6,2),                     -- NULL = coach did not set a weight
  rest_seconds     integer,
  notes            text NOT NULL DEFAULT ''
);
```

## 3.5 Logging and check-ins (client-created; ids may come from the device)
```sql
CREATE TABLE session_logs (
  id            uuid PRIMARY KEY,                    -- device-generated
  session_id    uuid NOT NULL UNIQUE REFERENCES plan_sessions(id),
  client_id     uuid NOT NULL REFERENCES actors(id),
  started_at    timestamptz,
  completed_at  timestamptz NOT NULL,
  notes         text NOT NULL DEFAULT '',
  created_at
);

CREATE TABLE set_logs (
  id              uuid PRIMARY KEY,                  -- device-generated
  session_log_id  uuid NOT NULL REFERENCES session_logs(id),
  exercise_id     uuid NOT NULL REFERENCES exercises(id),
  set_number      integer NOT NULL CHECK (set_number >= 1),
  reps            integer CHECK (reps >= 0),
  weight_kg       numeric(6,2) CHECK (weight_kg >= 0),
  duration_seconds integer,
  rpe             numeric(3,1) CHECK (rpe BETWEEN 1 AND 10),
  created_at
);

CREATE TABLE check_ins (
  id              uuid PRIMARY KEY,                  -- device-generated
  session_log_id  uuid NOT NULL UNIQUE REFERENCES session_logs(id),
  effort          integer NOT NULL CHECK (effort BETWEEN 1 AND 10),
  feeling         integer NOT NULL CHECK (feeling BETWEEN 1 AND 5),   -- 1 awful … 5 great
  pain            boolean NOT NULL,
  pain_areas      text[] NOT NULL DEFAULT '{}',      -- from a fixed list, see 04 §4.6
  note            text NOT NULL DEFAULT '',
  created_at
);
```

## 3.6 Client profile (versioned, append-only)
```sql
CREATE TABLE client_profile_versions (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  client_id        uuid NOT NULL REFERENCES actors(id),
  version          integer NOT NULL,                     -- 1, 2, 3 … per client
  about            text NOT NULL DEFAULT '',
  experience_level text NOT NULL DEFAULT '' CHECK (experience_level IN ('', 'beginner', 'intermediate', 'advanced')),
  training_focus   text[] NOT NULL DEFAULT '{}',
  injury_areas     text[] NOT NULL DEFAULT '{}',         -- R-L4 body-area list
  days_per_week    integer CHECK (days_per_week IS NULL OR (days_per_week BETWEEN 0 AND 7)),
  session_minutes  integer CHECK (session_minutes IS NULL OR (session_minutes BETWEEN 10 AND 240)),
  current_routine  text NOT NULL DEFAULT '',
  goals            text NOT NULL DEFAULT '',
  injuries         text NOT NULL DEFAULT '',
  equipment        text NOT NULL DEFAULT '',
  schedule         text NOT NULL DEFAULT '',
  preferences      text NOT NULL DEFAULT '',
  summary          text NOT NULL DEFAULT '',
  -- provenance columns (§3.2)
  created_at,
  UNIQUE (client_id, version)
);
```

## 3.7 Videos, feedback and chat
```sql
CREATE TABLE videos (
  id            uuid PRIMARY KEY,                    -- device-generated
  owner_id      uuid NOT NULL REFERENCES actors(id),
  coach_client_id uuid NOT NULL REFERENCES coach_clients(id),
  storage_path  text NOT NULL,
  content_type  text NOT NULL CHECK (content_type IN ('video/mp4', 'video/quicktime')),
  duration_ms   integer NOT NULL CHECK (duration_ms BETWEEN 1 AND 180000),
  size_bytes    bigint NOT NULL CHECK (size_bytes BETWEEN 1 AND 524288000),
  status        video_status NOT NULL DEFAULT 'pending',
  session_log_id uuid REFERENCES session_logs(id),
  exercise_id   uuid REFERENCES exercises(id),
  created_at, updated_at
);

CREATE TABLE video_threads (
  id              uuid PRIMARY KEY,                  -- device-generated
  coach_client_id uuid NOT NULL REFERENCES coach_clients(id),
  question        text NOT NULL DEFAULT '',
  status          thread_status NOT NULL DEFAULT 'open',
  created_at, updated_at
);

CREATE TABLE video_thread_videos (
  thread_id  uuid NOT NULL REFERENCES video_threads(id),
  video_id   uuid NOT NULL REFERENCES videos(id),
  position   integer NOT NULL,
  PRIMARY KEY (thread_id, video_id)
);

CREATE TABLE video_comments (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),   -- clients may supply one
  thread_id     uuid NOT NULL REFERENCES video_threads(id),
  video_id      uuid REFERENCES videos(id),          -- required when timestamp_ms is set
  timestamp_ms  integer CHECK (timestamp_ms >= 0),   -- NULL = general reply in the thread
  body          text NOT NULL CHECK (length(body) BETWEEN 1 AND 4000),
  -- provenance columns (§3.2)
  created_at
);

CREATE TABLE messages (
  id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),   -- clients may supply one
  coach_client_id uuid NOT NULL REFERENCES coach_clients(id),
  kind            message_kind NOT NULL,
  body            text NOT NULL DEFAULT '',
  ref_id          uuid,                              -- video thread or meeting id
  -- provenance columns (§3.2)
  created_at
);

CREATE TABLE meetings (
  id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  coach_client_id uuid NOT NULL REFERENCES coach_clients(id),
  requested_by    uuid NOT NULL REFERENCES actors(id),
  note            text NOT NULL DEFAULT '',
  preferred_times text NOT NULL DEFAULT '',
  status          meeting_status NOT NULL DEFAULT 'requested',
  scheduled_at    timestamptz,
  meet_url        text,                              -- must start with https://meet.google.com/
  handled_by      uuid REFERENCES actors(id),
  created_at, updated_at
);

CREATE TABLE images (
  id            uuid PRIMARY KEY,                    -- client-generated (R-I1)
  owner_id      uuid NOT NULL REFERENCES actors(id),
  purpose       image_purpose NOT NULL,
  status        image_status NOT NULL DEFAULT 'pending',
  content_type  text NOT NULL CHECK (content_type IN ('image/jpeg', 'image/png', 'image/webp')),
  size_bytes    bigint NOT NULL CHECK (size_bytes > 0 AND size_bytes <= 10485760),
  incoming_path text NOT NULL,
  storage_path  text NOT NULL DEFAULT '',
  width         integer NOT NULL DEFAULT 0,
  height        integer NOT NULL DEFAULT 0,
  created_at, updated_at
);
```

## 3.8 Drafts and escalations
```sql
CREATE TABLE drafts (
  id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  coach_client_id uuid NOT NULL REFERENCES coach_clients(id),
  created_by      uuid NOT NULL REFERENCES actors(id),      -- the assistant agent
  kind            draft_kind NOT NULL,
  target_id       uuid,                                     -- session, thread or NULL; see 04 §4.7
  payload         jsonb NOT NULL,                           -- same shape as the matching API request
  status          draft_status NOT NULL DEFAULT 'pending',
  rationale       text NOT NULL DEFAULT '',                 -- optional note from the agent to the coach
  decided_by      uuid REFERENCES actors(id),
  decided_at      timestamptz,
  published_id    uuid,                                     -- id of the created/updated content
  created_at
);

CREATE TABLE escalations (
  id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  coach_client_id uuid NOT NULL REFERENCES coach_clients(id),
  reason          escalation_reason NOT NULL,
  assignee_id     uuid NOT NULL REFERENCES actors(id),      -- a human
  source_type     text NOT NULL,                            -- 'check_in', 'meeting', 'message', 'agent'
  source_id       uuid,
  note            text NOT NULL DEFAULT '',
  status          escalation_status NOT NULL DEFAULT 'open',
  resolved_by     uuid REFERENCES actors(id),
  resolution_note text NOT NULL DEFAULT '',
  created_at, updated_at
);
```

## 3.9 Events
```sql
CREATE TABLE events (
  id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  txid            xid8 NOT NULL DEFAULT pg_current_xact_id(),
  occurred_at     timestamptz NOT NULL,              -- from clock.Clock, not now()
  type            text NOT NULL,
  coach_client_id uuid REFERENCES coach_clients(id), -- NULL for actor-level events
  actor_id        uuid REFERENCES actors(id),        -- who caused it (NULL for the system)
  subject_type    text NOT NULL,
  subject_id      uuid,
  payload         jsonb NOT NULL DEFAULT '{}'
);
CREATE INDEX events_feed ON events (txid, id);
CREATE INDEX events_link ON events (coach_client_id, txid, id);
```
See `06-events.md` for event types, payloads and the feed's ordering guarantee.

## 3.10 Seed data
- A migration seeds the shared exercise library (about 60 common exercises: squat variants, hinges, presses, rows, pull-ups, carries, core, conditioning) with name, muscle group, equipment and a one-line description.
- Demo actors are **not** seeded by migrations. They come from `spotter seed-demo` (see `07-testing.md`).
