---
trigger: glob
globs: "server/internal/httpapi/**, api/openapi.yaml"
description: Rules for HTTP handlers and the OpenAPI contract
---

# API contract

- The endpoint list and shapes are in `docs/spec/05-api.md`. Follow its paths, methods, field names and status codes exactly.
- Update `api/openapi.yaml` in the same change as any handler change. API tests validate every response against it.
- All endpoints are under `/v1` except `/healthz` and `/internal/tick`.
- Errors always use the body `{"error": {"code": "<code>", "message": "<human readable>"}}` with the codes listed in `docs/spec/05-api.md`.
- Reject unknown JSON fields with 400. Limit request bodies to 1 MiB (videos never pass through the API).
- List endpoints use cursor pagination: `?limit=` (default 50, max 200) and `?cursor=`; responses include `next_cursor` (null at the end).
- Every response that contains user-visible content includes its `provenance` object.
- Handlers never contain business rules; they call `internal/domain`.
