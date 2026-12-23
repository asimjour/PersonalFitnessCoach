# Spotter 24/7: spec package for Antigravity

Copy everything in this folder into the root of the new, empty repository, including the hidden `.agents/` folder:

```
AGENTS.md                         always-on instructions (scope, stack, how to work)
.agents/rules/go-code.md          applies when editing Go files
.agents/rules/migrations-and-queries.md   applies to the database folder
.agents/rules/api-contract.md     applies to handlers and api/openapi.yaml
.agents/rules/web-code.md         applies to the web app in web/
docs/spec/01-product.md … 09-infra.md     the server specification
docs/spec/10-web-app.md, 11-web-milestones.md   the web app specification and milestones
```

Antigravity reads `AGENTS.md` in the workspace root on every turn and applies the files in `.agents/rules/` when it edits matching files. The spec files are read on demand; `AGENTS.md` says which one to read for each kind of task.

## Suggested first prompt

> Read AGENTS.md and every file in docs/spec/. Then implement milestone S0 from docs/spec/08-milestones.md. Do not start S1. Before writing code, list any questions or contradictions you find in the spec. When you finish, show the output of `make check` and list how each "Done when" item of S0 is met.

## For each next milestone

> Implement milestone S<n> from docs/spec/08-milestones.md. Re-read the spec files AGENTS.md §7 lists for this area. Write tests that name the rule ids they cover. Finish with `make check` output and the "Done when" checklist.

## What you need to provide along the way
- S0: the new GitHub repository; a Google Cloud project id; run `infra/setup.sh` in Cloud Shell and add the printed GitHub variables.
- S1: add Firebase to the Google Cloud project and turn on Google and email sign-in (only needed for the deployed server; local work uses dev tokens).
- W0: once the dev server is deployed, register a Web app in the Firebase console and add its config as GitHub repository variables `FIREBASE_WEB_API_KEY`, `FIREBASE_WEB_AUTH_DOMAIN`, `FIREBASE_WEB_PROJECT_ID`, `FIREBASE_WEB_APP_ID`. Re-run `infra/setup.sh` after W0 merges (it adds Firebase Hosting access and the video bucket's CORS policy).
- W6: two Firebase test users (one member, one coach), and a phone to try the deployed web app.

## Web app milestones

If the repository already has the server spec, copy in only the new and changed files: `AGENTS.md`, `README.md`, `.agents/rules/web-code.md`, `docs/spec/01-product.md`, `docs/spec/08-milestones.md`, `docs/spec/10-web-app.md` and `docs/spec/11-web-milestones.md`.

Each web milestone needs some server milestones first (table at the top of `11-web-milestones.md`). W0 and W1 need S2; W2 needs S3; W3 and W4 need S5; W5 needs S4 and S6; W6 needs S7.

### First web prompt

> Read AGENTS.md, docs/spec/10-web-app.md and docs/spec/11-web-milestones.md fully. Check that the server milestones W0 depends on are done. Then implement milestone W0, including its server changes. Do not start W1. Before writing code, list any questions or contradictions you find between the web spec and the server spec. When you finish, show the output of `make check`, `make web-check` and `make web-e2e`, and list how each "Done when" item of W0 is met.

### For each next web milestone

> Implement milestone W<n> from docs/spec/11-web-milestones.md. Re-read the sections it names. If a screen needs data the API does not return, stop and propose the server change instead of computing it in the browser. Write the journeys it lists, named with their J ids. Finish with `make check`, `make web-check` and `make web-e2e` output and the "Done when" checklist.
