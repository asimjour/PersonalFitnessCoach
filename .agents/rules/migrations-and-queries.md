---
trigger: glob
globs: "server/internal/db/**"
description: Rules for SQL migrations and sqlc queries
---

# Migrations and queries

- The schema source of truth is `docs/spec/03-data-model.md`. Read it before changing the schema.
- One goose migration file per change: `NNNNN_short_name.sql` with `-- +goose Up` and `-- +goose Down`. Never edit a migration that is already merged; add a new one.
- Every table has `created_at timestamptz NOT NULL DEFAULT now()`. Mutable tables also have `updated_at`.
- Primary keys are `uuid DEFAULT gen_random_uuid()`, except `events.id` (bigint identity). Client-created rows accept a client-supplied UUID.
- Use enums via `CREATE TYPE ... AS ENUM` as listed in the data model.
- Add indexes for every foreign key used in lookups and for every query in `queries/*.sql` that filters on a non-key column.
- Write all SQL in `queries/*.sql` and regenerate with `sqlc generate`. Commit the generated code. Do not hand-write SQL strings in Go except in `internal/testkit`.
- After changing queries, run `make sqlc` and `make check`.
