-- +goose Up
CREATE TYPE actor_kind  AS ENUM ('human', 'agent');
CREATE TYPE actor_role  AS ENUM ('client', 'coach', 'admin', 'none');
CREATE TYPE unit_pref   AS ENUM ('kg', 'lb');
CREATE TYPE link_status AS ENUM ('active', 'ended');
CREATE TYPE link_source AS ENUM ('picked', 'assigned', 'invited', 'admin');

CREATE TABLE actors (
  id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  kind                actor_kind NOT NULL,
  role                actor_role NOT NULL DEFAULT 'client',
  display_name        text NOT NULL,
  display_name_custom boolean NOT NULL DEFAULT false,
  email               text NOT NULL DEFAULT '',
  photo_url           text NOT NULL DEFAULT '',
  firebase_uid        text UNIQUE,
  unit_pref           unit_pref NOT NULL DEFAULT 'kg',
  timezone            text NOT NULL DEFAULT 'UTC',
  last_active_at      timestamptz,
  created_at          timestamptz NOT NULL DEFAULT now(),
  updated_at          timestamptz NOT NULL DEFAULT now(),
  CHECK ((kind = 'human') = (firebase_uid IS NOT NULL)),
  CHECK (
    (kind = 'human' AND role IN ('client', 'coach', 'admin'))
    OR (kind = 'agent' AND role IN ('coach', 'none'))
  )
);

CREATE INDEX actors_role_kind_idx ON actors (role, kind, created_at, id);
CREATE INDEX actors_email_lower_idx ON actors (lower(email));

CREATE TABLE api_keys (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  actor_id     uuid NOT NULL REFERENCES actors(id) ON DELETE CASCADE,
  prefix       text NOT NULL UNIQUE,
  key_hash     bytea NOT NULL,
  label        text NOT NULL DEFAULT '',
  last_used_at timestamptz,
  revoked_at   timestamptz,
  created_at   timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX api_keys_actor_idx ON api_keys (actor_id);

CREATE TABLE coach_profiles (
  actor_id          uuid PRIMARY KEY REFERENCES actors(id) ON DELETE CASCADE,
  bio               text NOT NULL DEFAULT '',
  specialties       text[] NOT NULL DEFAULT '{}',
  accepting_clients boolean NOT NULL DEFAULT true,
  max_clients       integer NOT NULL DEFAULT 30 CHECK (max_clients >= 0),
  supervisor_id     uuid REFERENCES actors(id),
  created_at        timestamptz NOT NULL DEFAULT now(),
  updated_at        timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX coach_profiles_supervisor_idx ON coach_profiles (supervisor_id);

CREATE TABLE assistant_links (
  assistant_id uuid NOT NULL REFERENCES actors(id) ON DELETE CASCADE,
  coach_id     uuid NOT NULL REFERENCES actors(id) ON DELETE CASCADE,
  created_at   timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (assistant_id, coach_id)
);

CREATE INDEX assistant_links_coach_idx ON assistant_links (coach_id);

CREATE TABLE coach_clients (
  id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  coach_id            uuid NOT NULL REFERENCES actors(id),
  client_id           uuid NOT NULL REFERENCES actors(id),
  status              link_status NOT NULL DEFAULT 'active',
  source              link_source NOT NULL,
  started_at          timestamptz NOT NULL,
  ended_at            timestamptz,
  low_queue_alerted   boolean NOT NULL DEFAULT false,
  inactive_alerted_at timestamptz,
  created_at          timestamptz NOT NULL DEFAULT now(),
  updated_at          timestamptz NOT NULL DEFAULT now(),
  CHECK (coach_id <> client_id)
);

CREATE UNIQUE INDEX coach_clients_one_active ON coach_clients (client_id) WHERE status = 'active';
CREATE INDEX coach_clients_coach_status_idx ON coach_clients (coach_id, status);
CREATE INDEX coach_clients_client_idx ON coach_clients (client_id);

CREATE TABLE invitations (
  id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  coach_id   uuid NOT NULL REFERENCES actors(id),
  token      text NOT NULL UNIQUE,
  expires_at timestamptz NOT NULL,
  used_by    uuid REFERENCES actors(id),
  used_at    timestamptz,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX invitations_coach_idx ON invitations (coach_id, created_at DESC, id DESC);

CREATE TABLE devices (
  id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  actor_id   uuid NOT NULL REFERENCES actors(id) ON DELETE CASCADE,
  fcm_token  text NOT NULL UNIQUE,
  platform   text NOT NULL CHECK (platform IN ('android', 'ios', 'web')),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX devices_actor_idx ON devices (actor_id);

CREATE TABLE exercises (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  name           text NOT NULL,
  description    text NOT NULL DEFAULT '',
  muscle_group   text NOT NULL DEFAULT '',
  equipment      text NOT NULL DEFAULT '',
  owner_coach_id uuid REFERENCES actors(id) ON DELETE CASCADE,
  created_at     timestamptz NOT NULL DEFAULT now(),
  updated_at     timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX exercises_shared_name ON exercises (lower(name)) WHERE owner_coach_id IS NULL;
CREATE UNIQUE INDEX exercises_coach_name  ON exercises (owner_coach_id, lower(name)) WHERE owner_coach_id IS NOT NULL;
CREATE INDEX exercises_owner_idx ON exercises (owner_coach_id);

-- +goose Down
DROP TABLE IF EXISTS exercises;
DROP TABLE IF EXISTS devices;
DROP TABLE IF EXISTS invitations;
DROP TABLE IF EXISTS coach_clients;
DROP TABLE IF EXISTS assistant_links;
DROP TABLE IF EXISTS coach_profiles;
DROP TABLE IF EXISTS api_keys;
DROP TABLE IF EXISTS actors;

DROP TYPE IF EXISTS link_source;
DROP TYPE IF EXISTS link_status;
DROP TYPE IF EXISTS unit_pref;
DROP TYPE IF EXISTS actor_role;
DROP TYPE IF EXISTS actor_kind;
