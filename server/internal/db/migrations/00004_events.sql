-- +goose Up
CREATE TABLE events (
  id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  txid            xid8 NOT NULL DEFAULT pg_current_xact_id(),
  occurred_at     timestamptz NOT NULL,
  type            text NOT NULL,
  coach_client_id uuid REFERENCES coach_clients(id),
  actor_id        uuid REFERENCES actors(id),
  subject_type    text NOT NULL,
  subject_id      uuid,
  payload         jsonb NOT NULL DEFAULT '{}',
  created_at      timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX events_feed  ON events (txid, id);
CREATE INDEX events_link  ON events (coach_client_id, txid, id);
CREATE INDEX events_actor ON events (actor_id, txid, id);

-- +goose Down
DROP TABLE IF EXISTS events;
