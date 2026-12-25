# Spotter 24/7 Web App

One React + TypeScript web application serving both the **member view** (phone-first) and the **coach view** (laptop-first).

## Local development with two browser windows

In local mode (`VITE_AUTH_MODE=dev`), dev tokens are stored in `sessionStorage`, so two browser tabs or windows can be signed in as two different actors at the same time (for example a member and a coach).

1. Start PostgreSQL (if not already running on `localhost:5432`):
   ```bash
   make db-up
   ```
2. Start the Go API server (runs with dev auth, controllable clock, `SPOTTER_ADMIN_EMAILS=admin@example.com`, and `PUBLIC_URL=http://localhost:5173`):
   ```bash
   make run
   ```
3. Optionally seed demo actors and sample data in a second terminal:
   ```bash
   make seed
   ```
4. Start the Vite dev server (proxies `/v1`, `/health`, and `/dev-storage` to `http://localhost:8080`):
   ```bash
   make web-dev
   ```
5. Open `http://localhost:5173` in two browser windows:
   - In window 1, pick a member quick sign-in button (e.g., **Maya (Member)**) or enter any custom `uid` and `email` to open the phone-first member view at `/app`.
   - In window 2, pick a coach quick sign-in button (e.g., **Sara (Coach)** — after running `make seed`, or after promoting an account via the admin CLI) to open the coach view at `/coach`.

## Useful commands

Run from the repository root:

- `make web-dev` — run the Vite dev server on `http://localhost:5173`
- `make web-check` — run TypeScript typecheck, oxlint, Prettier check, Vitest unit/component tests, and production build
- `make web-e2e` — build and start a local API server against a fresh Postgres database, start Vite in test mode, and run the Playwright journeys

Run inside `web/`:

- `npm run gen:api` — regenerate `src/api/schema.d.ts` from `../api/openapi.yaml`
- `npm run format` — format files with Prettier
