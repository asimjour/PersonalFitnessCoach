# Spotter 24/7: spec package for Antigravity

Copy everything in this folder into the root of the new, empty repository, including the hidden `.agents/` folder:

```
AGENTS.md                         always-on instructions (scope, stack, how to work)
.agents/rules/go-code.md          applies when editing Go files
.agents/rules/migrations-and-queries.md   applies to the database folder
.agents/rules/api-contract.md     applies to handlers and api/openapi.yaml
docs/spec/01-product.md … 09-infra.md     the specification
```

Antigravity reads `AGENTS.md` in the workspace root on every turn and applies the files in `.agents/rules/` when it edits matching files. The spec files are read on demand; `AGENTS.md` says which one to read for each kind of task.

## Suggested first prompt

> Read AGENTS.md and every file in docs/spec/. Then implement milestone S0 from docs/spec/08-milestones.md. Do not start S1. Before writing code, list any questions or contradictions you find in the spec. When you finish, show the output of `make check` and list how each "Done when" item of S0 is met.

## For each next milestone

> Implement milestone S<n> from docs/spec/08-milestones.md. Re-read the spec files AGENTS.md §7 lists for this area. Write tests that name the rule ids they cover. Finish with `make check` output and the "Done when" checklist.

## What you need to provide along the way
- S0: the new GitHub repository; a Google Cloud project id; run `infra/setup.sh` in Cloud Shell and add the printed GitHub variables.
- S1: add Firebase to the Google Cloud project and turn on Google and email sign-in (only needed for the deployed server; local work uses dev tokens).
