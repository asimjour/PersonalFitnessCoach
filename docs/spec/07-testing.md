# 07. Testing, CLI, stub agent and demo data

The server must be fully exercisable with no app and no AI.

## 7.1 Test levels
| Level | Where | What |
|---|---|---|
| Unit | next to the code (`*_test.go`) | pure rules: queue invariant (R-Q1 to R-Q10), access relation and matrix (R-X1 to R-X4), provenance labels (R-P3), progress math (R-PR1), cursor encoding |
| Database | `internal/domain/...` | domain services against a real Postgres, fresh database per test |
| API | `internal/httpapi` | real router + real database + `clock.Fake` + `storage` local + `notify.Recorder`; every response validated against `api/openapi.yaml` with kin-openapi |
| Scenario | `server/scenarios` | whole stories through the HTTP API with the fake clock (§7.3) |

Requirements:
- **T-1** Every rule id in `04-domain-rules.md` and every EV id in `06-events.md` has at least one test whose name or comment includes the id (for example `TestQueue_R_Q2_RevealAfter24h`).
- **T-2** Database tests use `internal/testkit.NewDB(t)`: connects to `TEST_DATABASE_URL`, creates a uniquely named database, runs migrations, drops it on cleanup. Tests run in parallel.
- **T-3** `internal/testkit` provides an API test client: `c := testkit.NewAPI(t)`, `sara := c.HumanCoach("sara")`, `max := c.AICoach("max", supervisor)`, `amir := c.Client("amir")`, `asst := c.Assistant("helper", sara)`, `c.Clock.Advance(24*time.Hour)`, typed helpers per endpoint, and `c.Events(actor)` to read the feed.
- **T-4** No test sleeps. Time moves only through the fake clock.
- **T-5** Coverage of `internal/domain/...` stays at or above 80%. CI reports it.

## 7.2 Stub agent (`server/cmd/stubagent`)
A small Go program that proves the AI infrastructure works. **It contains no AI and calls no model.** It authenticates with an API key, polls `GET /v1/events`, and reacts with fixed rules:

| Event | Stub agent as AI coach | Stub agent as assistant |
|---|---|---|
| `link.started` | creates 5 sessions from a fixed template; posts a welcome message | drafts a welcome message |
| `session.completed` | appends one new session to the queue (copy of the last one with +2.5 kg on the first exercise) | drafts the same session |
| `checkin.submitted` with `effort ≥ 9` | updates the next hidden session: −10% weight | drafts that update |
| `video_thread.opened` | posts a timestamped comment at 1000 ms on each video: "Stub review: check depth here" | drafts the comment |
| `message.posted` by the client containing "pain" or "hurt" | opens an escalation (reason `health`) | opens an escalation |

It runs as a long-lived process (`stubagent --api URL --key spk_…`) and as a library used by scenario tests (one poll-and-react step per call, so tests stay deterministic).

## 7.3 Scenarios (`server/scenarios`, run with `make scenarios` and in CI)
Each scenario is a Go test that tells a story through the API. Required scenarios:

1. **S-1 Human coach week.** Admin promotes Sara to coach. Amir signs in, picks Sara. Sara creates 5 sessions; Amir sees 4. Amir logs session 1 with sets and a check-in (no pain). Amir still sees 3 visible; `next_reveal_at` is +24 h. Advance 24 h: Amir sees 4. Sara edits a visible session; Amir's feed has `session.updated` with `visible_to_client: true`. Queue low fires when no hidden sessions remain.
2. **S-2 Pain escalation.** Amir checks in with pain in `knee_left`. An escalation is assigned to Sara, a system message appears in the conversation, Sara gets a push (recorder), and Sara resolves it with a note.
3. **S-3 AI coach with supervisor.** Admin creates agent Max as coach, sets supervisor Sara. Max is listed in `GET /v1/coaches` with `kind: agent`. A client auto-assigns or picks Max. The stub agent (as Max) creates sessions and posts a welcome message labeled "Max (AI coach)". The client requests a meeting: an escalation goes to Sara, and Sara schedules it with a Meet link.
4. **S-4 Assistant drafts.** Admin links stub assistant to Sara. Amir opens a video thread. The assistant's comment becomes a draft (202). Amir cannot see it. Sara edits and approves it; Amir sees the comment with label "Drafted by AI, edited and approved by Sara". A second draft for the same target supersedes the first. A rejected draft publishes nothing.
5. **S-5 Offline replay.** Amir sends the same session log, check-in, message and video thread twice (same ids): no duplicates, second responses are 200. Same id with different content → 409. A log with `completed_at` 2 days ago applies the reveal rule from that time.
6. **S-6 Video feedback.** Amir uploads two clips (local storage), completes them, opens a thread with a question. Sara gets the download URL, posts timestamped comments; the thread becomes `answered`. Comments beyond a clip's duration → 400. After 181 days the tick deletes the videos; comments remain.
7. **S-7 Access isolation.** Another coach, another client, an unrelated agent and a revoked key each get 404 or 401 on Amir's data, and see none of Amir's events.
8. **S-8 Event feed safety.** Two overlapping transactions commit in reverse id order; a consumer polling with cursors sees both exactly once (EV-5).
9. **S-9 Inactivity and briefing.** Advance 8 days with no client activity: `client.inactive` once (tick twice, still once). Sara's briefing lists the escalation, pain check-ins, waiting thread, low queue and inactive client in the R-B2 order.

## 7.4 Command-line client (`server/cmd/spotter`)
A thin CLI over the HTTP API for manual testing against local or dev. It never touches the database directly.
- Profiles: `spotter login --profile amir --dev-uid amir --email amir@example.com` (dev tokens), or `--api-key spk_…` for agents, or `--firebase-token` for real tokens. Stored in `~/.spotter/config.json`.
- Commands mirror the API, for example: `spotter me`, `spotter coaches`, `spotter pick-coach <id>`, `spotter sessions`, `spotter log <session-id> --set squat:5x100`, `spotter checkin <log-id> --effort 8 --feeling 4 --pain knee_left`, `spotter upload <file.mp4>`, `spotter thread create …`, `spotter comment <thread> --at 12.5s "Knees out"`, `spotter messages`, `spotter say "…"`, `spotter drafts`, `spotter approve <draft>`, `spotter events --follow`, `spotter briefing`, `spotter clock advance 24h`, and admin commands (`spotter admin make-coach <email>`, `spotter admin create-agent …`, `spotter admin set-supervisor …`, `spotter admin link-assistant …`).
- Output: readable tables by default, `--json` for raw responses.

## 7.5 Demo data
`spotter seed-demo` (run against a local or dev server with dev auth or an admin token) creates through the API: admin Amir, human coaches Sara and Omid, AI coach Max (supervised by Sara) and an assistant agent linked to Omid, five clients with links, queues, a few weeks of logs and check-ins (one with pain), one video thread with comments, and some chat. It prints the API keys it created. Running it twice does not duplicate data.

## 7.6 Make targets
`make db-up`, `make run` (local server with dev auth, controllable clock, `PUBLIC_URL=http://localhost:5173`, `SPOTTER_ADMIN_EMAILS=admin@example.com`, `TICK_SECRET=local-tick-secret` by default), `make sqlc`, `make test`, `make scenarios`, `make lint`, `make check` (everything CI runs), `make seed`, `make web-dev`, `make web-check`, `make web-e2e` (checks Postgres reachability with `pg_isready -h localhost -p 5432` and runs `make db-up` only when unreachable).
