# Spotter 24/7 Infrastructure

This folder contains the one-time Google Cloud bootstrap script for deploying the Spotter API server (`docs/spec/09-infra.md`).

## First-time setup (per GCP project)

Run `setup.sh` in Cloud Shell (or any authenticated `gcloud` terminal):

```bash
./infra/setup.sh personalgymtest us-central1 asimjour/PersonalFitnessCoach
```

The script is idempotent and safe to re-run. It provisions:
- Required Google Cloud APIs
- Artifact Registry Docker repository (`spotter`)
- Cloud SQL PostgreSQL 16 instance (`spotter-db`), database (`spotter`), user (`spotter`), and `database-url` secret
- Private Cloud Storage bucket (`<project>-videos`) with 190-day lifecycle cleanup
- `tick-secret` in Secret Manager
- Least-privilege service accounts (`spotter-api` and `github-deployer`)
- Workload Identity Federation (`github` pool / `github-oidc` provider) restricted to the repository — no static service account keys
- Cloud Scheduler job (`spotter-tick`) once `spotter-api` has been deployed for the first time

After running `setup.sh`, add the printed repository variables (`GCP_PROJECT_ID`, `GCP_PROJECT_NUMBER`, `GCP_REGION`) in GitHub **Settings → Secrets and variables → Actions → Variables** so `.github/workflows/deploy-dev.yml` deploys automatically on pushes to `main`.
