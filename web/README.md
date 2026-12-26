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

## Try it yourself

Walk through the full coaching loop using two browser windows (a narrow phone-sized window for the member and a laptop-sized window for the coach — or a real phone and laptop against the deployed dev URL):

1. **Start locally (or open your deployed dev URL):**
   - Locally, run `make run`, `make seed`, and `make web-dev`, then open `http://localhost:5173`.
   - On deployed dev, open `https://<project>.web.app` on your phone (and tap **Add to Home Screen** if desired) and on your laptop.
2. **Sign in as a member and a coach:**
   - **Phone / window 1 (Member):** Sign in as **Maya (Member)** (or your member Firebase test user). You land on the phone-first member shell (`/app`) with Today, History, Videos, Chat, and Me.
   - **Laptop / window 2 (Coach):** Sign in as **Sara (Coach)** (or your coach Firebase test user). You land on the Coach Desk (`/coach`) with Today, Clients, Videos, Drafts, Escalations, Exercises, Profile, and Invitations.
3. **Walk through a workout session:**
   - As Sara, open **Clients → Maya → Queue** and add a session with 1–2 exercises (notice the `visible` / `hidden` queue badges).
   - As Maya, open **Today**, tap the session, tap **Start workout**, check off sets, and tap **Finish** followed by a quick post-workout **Check-in**.
   - As Sara, open Maya's **History** and **Progress** tabs to see the logged sets and chart.
4. **Walk through video form feedback:**
   - As Maya, open **Videos → New video**, pick a short `.mp4` or `.mov` clip (≤ 3 min), add a question, and tap **Send**.
   - As Sara, open **Videos**, select Maya's waiting thread, scrub or play the clip, tap **Comment at m:ss.d**, and post a timestamped cue.
   - As Maya, open the thread (now marked `answered`), tap the timestamp chip to jump straight to that moment, and send a reply.
5. **Walk through chat and meetings:**
   - As Maya, open **Chat**, send a message, and tap **Request a meeting**.
   - As Sara, open **Clients → Maya → Chat** to reply (notice the **New** dot), then switch to **Meetings**, enter a Google Meet link (`https://meet.google.com/...`), and schedule it.
   - As Maya, see the scheduled meeting card and clickable **Join** link in **Chat**.

## Useful commands

Run from the repository root:

- `make web-dev` — run the Vite dev server on `http://localhost:5173`
- `make web-check` — run TypeScript typecheck, oxlint, Prettier check, Vitest unit/component tests, and production build
- `make web-e2e` — build and start a local API server against a fresh Postgres database, start Vite in test mode, and run the Playwright journeys

Run inside `web/`:

- `npm run gen:api` — regenerate `src/api/schema.d.ts` from `../api/openapi.yaml`
- `npm run format` — format files with Prettier
