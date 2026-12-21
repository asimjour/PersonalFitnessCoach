---
trigger: glob
globs: "server/**/*.go"
description: Go coding conventions for the Spotter server
---

# Go conventions

- Wrap errors with context: `fmt.Errorf("create session: %w", err)`. Never discard an error silently.
- Domain packages return typed sentinel errors (for example `domain.ErrNotFound`, `ErrForbidden`, `ErrConflict`, `ErrValidation`). Only `internal/httpapi` maps them to HTTP status codes.
- Pass `context.Context` as the first argument to anything that does I/O.
- No package-level mutable state. Dependencies (pool, clock, storage, notifier, logger) are passed in through constructors.
- Domain code must not import `net/http` or `internal/httpapi`.
- Never call `time.Now()` outside `internal/clock`. Use the injected `clock.Clock`.
- Use database transactions through a single helper (for example `db.InTx(ctx, pool, func(q *Queries) error)`), and write events inside the same transaction as the change.
- JSON field names are `snake_case`. Timestamps are RFC 3339 in UTC. IDs are UUID strings. Weights are in kilograms (`_kg` suffix).
- Table-driven tests with `t.Run`. Database tests use `internal/testkit` to get a fresh, migrated database per test, and run in parallel.
- Keep functions short. Prefer clear names over comments; comment the *why* of non-obvious rules and link the spec section, for example `// Reveal rule: docs/spec/04-domain-rules.md §4.3`.
