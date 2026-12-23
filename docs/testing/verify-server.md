# Verification run: test the server built so far

This file tells the coding agent how to check that the server built so far meets the spec. Use it after any milestone, and before starting the next one. It does **not** add features.

## Prompt to give the agent

> Read AGENTS.md, every file in docs/spec/, and docs/testing/verify-server.md. Then do the verification run described in verify-server.md for every milestone that is built so far. Do not change any non-test code. Do not fix bugs. Write the report to docs/test-reports/<today's date>.md and show me its summary table at the end.

---

## 0. Ground rules for this run

1. **This is a test run, not a build task.** Do not change files outside `*_test.go`, `server/scenarios/`, `internal/testkit/` and `docs/test-reports/`. If something is broken, report it. Do not fix it, do not "make the test pass".
2. **Never weaken a test.** Do not skip, delete, loosen or add `t.Skip` to any test. Do not add `time.Sleep` (T-4).
3. **You may add missing tests** (section 4) on a separate branch named `test/verify-<date>`, in their own commit. A new test that fails is a finding, not something to fix. Mark it in the report.
4. **Black-box first.** The manual checks (sections 6 to 8) go through the HTTP API and the `spotter` CLI only. The only allowed direct database access is the read-only checks in section 8.
5. **Ask, don't guess.** If the spec is unclear, write the question in the report under "Spec questions" and move on.
6. **Show evidence.** For every check, keep the command you ran and the relevant part of its output in the report.

## 1. Find out what is built

Before testing, decide which milestones (S0 to S7 in `docs/spec/08-milestones.md`) exist.

- Read `git log --oneline`, the merged pull requests, and the folders under `server/internal/domain/`, `server/internal/db/migrations/` and `server/scenarios/`.
- A milestone counts as **built** if its pull request is merged or its tables and endpoints exist.
- A milestone counts as **partly built** if some of its tables or endpoints exist.
- Test every built and partly built milestone. Mark the others "not built" in the report and do not test them.
- In the report, list the commit SHA you tested.

## 2. Environment

Run, and record versions:

```sh
go version                 # must be 1.25 or newer
docker --version
make db-up                 # Postgres 16 from docker-compose.yml
psql --version || true
```

If any of these fail, stop and report the failure. Do not continue on a broken setup.

## 3. Automated gate

Run each command from a clean checkout. Record pass/fail, duration, and the last 30 lines of output for any failure.

| # | Command | Pass when |
|---|---|---|
| A1 | `make check` | exits 0 (gofmt, go vet, staticcheck, all tests) |
| A2 | `make scenarios` | exits 0 |
| A3 | `cd server && go test -race ./...` | exits 0, no data races reported |
| A4 | `cd server && go test -count=3 ./scenarios/... ./internal/httpapi/...` | exits 0 all three times (catches flaky tests) |
| A5 | `cd server && go test -coverprofile=/tmp/cover.out ./internal/domain/... && go tool cover -func=/tmp/cover.out \| tail -1` | total ≥ 80% (T-5). List every domain package below 80% |
| A6 | Migration round trip test (S0 "done when") | a test applies all migrations on an empty database, rolls all back, and applies them again |
| A7 | `make run`, then `curl -s localhost:8080/healthz` | `{"status":"ok","version":"…"}` |
| A8 | Stop Postgres (`docker compose stop`), then `curl -i localhost:8080/healthz` | 503. Start Postgres again afterwards |
| A9 | Latest CI run on the default branch (GitHub Actions) | green, and it runs `make check`, the scenarios and the coverage report |

## 4. Traceability audit (T-1)

Every rule id in `04-domain-rules.md` and every EV id in `06-events.md` must appear in at least one test name or test comment. Run from the repository root:

```sh
ids=$(grep -ohE '\*\*(R-[A-Z]+[0-9]+|EV-[0-9]+)' docs/spec/04-domain-rules.md docs/spec/06-events.md | tr -d '*' | sort -u)
for id in $ids; do
  p=${id%%-*}; r=${id#*-}
  if grep -rqE "[^[:alnum:]]${p}[-_]${r}([^0-9]|$)" --include='*_test.go' server; then
    echo "covered  $id"
  else
    echo "MISSING  $id"
  fi
done
```

The pattern accepts both `R-Q2` (in comments) and `R_Q2` (in test names), and does not count `R-Q10` as `R-Q1`.

- Only rules belonging to built milestones need to be covered. The milestone that owns each rule is listed in `08-milestones.md`.
- A test that only **mentions** an id is not enough. For each covered id, open the test and check that it actually asserts the rule. List any id whose test does not.
- For S1, also check that unit tests cover **every cell** of the capability matrix in R-X3 (relation × action, 6 × 15). List any missing cell.
- For every missing id or matrix cell, you may write the test (rule 3 in section 0). Name it with the id.

## 5. Scenario audit

For each scenario S-1 to S-9 in `07-testing.md` §7.3 whose milestone is built:

1. Find the test in `server/scenarios/`. Its name must include the scenario id (for example `TestS1_HumanCoachWeek`).
2. Read the scenario text in the spec sentence by sentence and check that each step is **performed and asserted** in the test. Make a table: step, asserted yes/no, line number.
3. Note the deferrals the milestones allow (for example S-1's escalation step until S4, S-3's meeting step until S5). A deferred step is fine only if the later milestone is not built yet.

Missing steps are findings.

## 6. Manual end-to-end run with the CLI

Start the server with `make run` (dev auth and controllable clock on). Use only the `spotter` CLI, and `curl` where the CLI has no command. Dev tokens have the form `dev:<firebase_uid>:<email>`. Record each command and its output.

### 6.0 The first admin (open question)
The spec does not yet say how the first admin account is created. Before anything else:
- Check whether the code has a way (for example an environment variable listing admin emails, a CLI command, or a seed step). Describe exactly what you find.
- If there is one, use it to make `amir@example.com` an admin.
- If there is none, write it in the report as **blocker B-0**, skip the steps below that need an admin, and continue with the rest. **Do not add a bootstrap mechanism yourself**; the owner is deciding how it should work.

### 6.1 Walkthrough
Only run the parts for built milestones.

**S1: actors, roles, matching**
1. `spotter login --profile amir --dev-uid amir --email amir@example.com`, `spotter --profile amir me`: an actor exists with role `client`, then `admin` after 6.0.
2. Sign in Sara (`sara@example.com`) and client Lea (`lea@example.com`). Both are `client`.
3. As Sara: try `spotter admin make-coach sara@example.com`: 403 (R-R2). As Amir: the same command works.
4. As Sara: update the coach profile (bio, specialties, `accepting_clients`, `max_clients: 1`).
5. As Lea: `spotter coaches` lists Sara with `kind: human` (R-M1). `spotter pick-coach <sara>` creates a link.
6. Sign in a second client. `spotter coaches` no longer lists Sara (full). Picking Sara directly gives 409.
7. As Sara: create an invitation. As the second client: accept it. It works even though Sara is full (R-M3). Accept again: no-op. A third client accepting the same token: 409. Advance the clock 15 days with a fresh invitation: 410.
8. As Amir: create agent Max as coach (`spotter admin create-agent`). Save the API key. Max is **not** listed in `coaches` until `spotter admin set-supervisor` sets Sara (R-R3). After that it is listed with `kind: agent`.
9. `spotter login --profile max --api-key spk_…`, `spotter --profile max me` works. Revoke the key as Amir; `me` as Max now gives 401.
10. As Lea, pick Max: Lea's link to Sara ends (R-M4). Lea and Sara can still read the old link, but writes to it are refused (R-X2).

**S2: event feed**
11. `spotter --profile sara events`: shows `link.started` for her links, never events from links she has no relation to.
12. Run `spotter events --follow` in one terminal while doing S3 steps in another; every new event appears once.

**S3: sessions, logging, profile**
13. As Sara: create 5 sessions for a client. The client's `spotter sessions` shows 4, `next_reveal_at` null.
14. Client logs session 1 (`spotter log <id> --set squat:5x100`) and checks in (`--effort 8 --feeling 4`). Client sees 3 sessions, `next_reveal_at` = completion + 24 h.
15. `spotter clock advance 24h`: client sees 4.
16. Sara edits a visible session; the client's events have `session.updated` with `visible_to_client: true`.
17. Client tries to log a hidden session: 404. Log with `completed_at` in the future: 400. Check-in with `--pain` and no area: 400. Check-in 8 days after the log: rejected.
18. Profile: client sets goals; client sending `summary`: 403; write with an old `base_version`: 409.
19. History and progress endpoints return the logged sets; check the Epley 1RM by hand for one set.

**S4: AI infrastructure**
20. Check-in with pain on `knee_left`: an escalation is assigned to Sara, a system message appears, Sara resolves it with a note. Resolving without a note fails.
21. Run the stub agent (`stubagent --api http://localhost:8080 --key spk_…`) as AI coach Max with a new client: it creates 5 sessions and posts a welcome message labeled "Max (AI coach)".
22. Link a stub assistant to Sara. Its writes return 202 drafts; the client sees nothing; Sara approves one with edits and the client sees "Drafted by AI, edited and approved by Sara". A rejected draft publishes nothing.

**S5: videos, chat, meetings**
23. Client uploads a small mp4 (`spotter upload`), completes it, opens a thread with a question. Sara downloads it, comments at 12.5 s; thread becomes `answered`. A comment past the video's length: 400. Client comment with a timestamp: rejected.
24. Client says "my knee hurts" in chat on Max's link: the stub agent opens a `health` escalation for Sara.
25. Client on Max's link requests a meeting: escalation goes to Sara; Sara schedules it with a `https://meet.google.com/` link. A non-Meet URL: 400.

**S6: timers and briefing**
26. Call `/internal/tick` without the secret header: refused. With it: works. Call it twice: no duplicate events (R-T2).
27. Advance 8 days: `client.inactive` once. `spotter --profile sara briefing` lists items in the R-B2 order.
28. Advance 181 days and tick: the videos from step 23 are `deleted` and their download fails, but the thread and comments remain (R-V7).

**S7: hardening**
29. `spotter seed-demo` twice: no duplicates, prints API keys.
30. Send 60 requests in one second as one actor: some return 429 `rate_limited`. Error bodies include a request id.
31. `GET /v1/openapi.yaml` returns the contract.

## 7. Contract and error checks

Using `curl` against the local server:

- Every endpoint in `05-api.md` §5.2 exists in `api/openapi.yaml` and in the router. List any missing or extra endpoint (compare the router's routes with the spec table).
- Errors always use `{"error": {"code", "message"}}` with the codes in §5.1.
- No `Authorization` header: 401 `unauthenticated`. Garbage token: 401.
- Unknown JSON field: 400 `bad_request`. Body over 1 MiB: 413 `too_large`.
- List endpoints: `?limit=201` is capped or rejected as the spec says, `next_cursor` is null on the last page, following cursors returns every item once.
- Content responses (sessions, messages, comments, profile versions) include `provenance` with the right `label` (R-P3).
- Idempotency (R-I1): send the same session log, check-in, message, video and thread twice with the same id: second response is 200 and no duplicate. Same id, different body: 409.

## 8. Security and configuration checks

- `SPOTTER_ENV=prod SPOTTER_DEV_AUTH=1` must refuse to start. Same for `SPOTTER_CONTROLLABLE_CLOCK=1` in prod.
- With the controllable clock off, `POST /v1/admin/clock/advance` returns 404.
- **Read-only database checks** (`psql "$DATABASE_URL"`, `SELECT` only):
  - `api_keys` holds hashes and prefixes only, never a full `spk_` key.
  - `SELECT payload FROM events` contains no tokens, API keys or signed URLs (EV-2). Search for `spk_`, `X-Goog-Signature` and `token`.
  - Events are never updated or deleted (EV-3): check there is no `UPDATE events` or `DELETE FROM events` in `server/internal/db/queries/`.
- `grep -rn "time.Now()" server --include='*.go' | grep -v internal/clock | grep -v _test.go` returns nothing.
- No secrets in the repository: search for private keys, `spk_` keys and service account JSON.
- Access isolation (S-7) by hand: an unrelated coach, client and agent get 404 on another client's link, session, video and thread, and see none of its events.

## 9. Deployed dev server (only if S7 is built and deployed)

- `curl <dev-url>/healthz` is ok with the deployed git SHA as version.
- Dev auth is off on the dev server: a `dev:` token gets 401.
- Sign in with a Firebase test user through the CLI (`--firebase-token`) and run `me`.
- The seeded demo data is there; `spotter briefing` works as Sara.
- Cloud Scheduler job `spotter-tick` exists and its last run succeeded.
- Run the scenarios against dev where practical, as `08-milestones.md` S7 says.

## 10. The report

Write `docs/test-reports/<YYYY-MM-DD>.md` with these sections:

1. **Summary table**: one row per milestone S0 to S7 with status (`not built`, `pass`, `pass with findings`, `fail`) and the count of findings.
2. **Tested commit**, environment versions.
3. **Automated gate**: table A1 to A9 with pass/fail and evidence.
4. **Traceability**: missing rule ids, ids whose tests don't really assert the rule, missing matrix cells, and the tests you added (with file names and whether they pass).
5. **Scenarios**: the per-step table for each scenario.
6. **Manual run**: each numbered step from section 6 with pass/fail and output.
7. **Contract, error and security checks**.
8. **Findings**: one entry per problem:
   ```
   F-<n> [blocker|major|minor] <title>
   Rule / spec: R-…, file and section
   Steps to reproduce: exact commands
   Expected: …
   Actual: …
   ```
9. **Spec questions**: anything ambiguous, including the first-admin question (B-0) if it applies.

Finish by showing the summary table and the list of blocker and major findings. Do not start fixing anything until the owner says so.
