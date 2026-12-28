# 09. Infrastructure and deployment

## 9.1 Environments
| Env | Where | Auth | Clock | Storage | Push |
|---|---|---|---|---|---|
| `local` | developer machine, `make run` | dev tokens | controllable | local disk | log |
| `test` | `go test`, CI | dev tokens | fake | local disk (temp) | recorder |
| `dev` | Google Cloud project (owner provides the id) | Firebase | controllable | GCS | FCM |
| `prod` | separate Google Cloud project, later | Firebase | real | GCS | FCM |

## 9.2 Google Cloud resources (`infra/setup.sh PROJECT_ID [REGION] [GITHUB_REPO] [WEB_ORIGINS]`)
Write an idempotent bash script (safe to re-run) that the owner runs once per project in Cloud Shell. It must:
- Enable APIs: Cloud Run, Cloud SQL Admin, Artifact Registry, IAM, IAM Credentials, STS, Secret Manager, Cloud Storage, Cloud Scheduler, Firebase Management, Firebase Hosting, Vertex AI (`aiplatform.googleapis.com`).
- Create Artifact Registry repo `spotter` (Docker).
- Create Cloud SQL Postgres 16 instance `spotter-db` (smallest shared-core tier, 10 GB, automatic storage increase, daily backups), database `spotter`, user `spotter` with a random password, and secret `database-url` holding a Cloud SQL Unix-socket URL.
- Create a private bucket `<project>-videos` (uniform access, public access prevention, lifecycle delete after 190 days as a safety net behind R-V7), and set its CORS policy (W-H4) from `WEB_ORIGINS` (4th positional comma-separated argument wins over `WEB_ORIGINS` env var, which wins over default `https://<project>.web.app,https://<project>.firebaseapp.com,http://localhost:5173`).
- Create secret `tick-secret` (random).
- Service accounts: `spotter-api` (Cloud SQL client, Secret Manager accessor, object admin on the bucket, token creator on itself for signed URLs, Firebase Cloud Messaging sender, Vertex AI user `roles/aiplatform.user`) and `github-deployer` (Cloud Run admin, Cloud Run viewer, Firebase Hosting admin, Artifact Registry writer, service account user on `spotter-api`).
- Workload Identity Federation pool `github` with provider `github-oidc`, restricted to the owner's repository, so GitHub Actions deploys **without any service account key**.
- Cloud Scheduler job `spotter-tick`: every 15 minutes, `POST <service-url>/internal/tick` with header `X-Tick-Secret` (created after the first deploy; the script prints the command if the service does not exist yet).
- Print the values the owner must add as GitHub repository variables (`GCP_PROJECT_ID`, `GCP_PROJECT_NUMBER`, `GCP_REGION`).

## 9.3 Container
Multi-stage `server/Dockerfile`: build a static binary with the Go toolchain image, run on `gcr.io/distroless/static-debian12:nonroot`. The same image runs the API; the CLI and stub agent are separate binaries built in CI as artifacts.

## 9.4 CI and deploy (GitHub Actions)
- `ci.yml` on every pull request and push to `main`: Postgres 16 service, `make check`, scenarios, coverage, Docker build.
- `deploy-dev.yml` on push to `main` (and manual dispatch): authenticate through Workload Identity Federation, build and push the image, deploy Cloud Run service `spotter-api` with the `spotter-api` service account, the Cloud SQL instance attached, env vars (`SPOTTER_ENV=dev`, `SPOTTER_VERSION`, `FIREBASE_PROJECT_ID`, `VIDEO_BUCKET`, `PUBLIC_URL` from `WEB_PUBLIC_URL` repo variable when set else the Cloud Run URL, `SPOTTER_CONTROLLABLE_CLOCK=1`, and optional `GEMINI_ENABLED`, `GEMINI_MODEL`, `GEMINI_LOCATION` from repository variables when set — defaulting to the fake proposer otherwise) and secrets (`DATABASE_URL`, `TICK_SECRET`), min instances 0, max 3, unauthenticated invocation allowed (the API does its own auth). Finish with a smoke test of `/health`. Skip the job when `GCP_PROJECT_NUMBER` is not set.

## 9.5 Security checklist
- No secrets in the repository, logs or event payloads.
- API keys stored only as SHA-256 hashes.
- Signed URLs short-lived (upload 1 h, download 15 min).
- Dev auth and the controllable clock refuse to start in `prod`.
- `/internal/tick` requires the secret header.
- Cloud SQL reachable only through the Cloud SQL connector.

## 9.6 Running costs (estimate, about 10 coaches)
Cloud SQL smallest tier is the main fixed cost (roughly $10 to $30 per month). Cloud Run, Scheduler, Firebase Auth and FCM stay in free tiers at this scale. Storage grows with video volume and is capped by 180-day retention.
