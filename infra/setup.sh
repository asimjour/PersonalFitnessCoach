#!/usr/bin/env bash
# Idempotent Google Cloud bootstrap script for Spotter 24/7 (docs/spec/09-infra.md §9.2).
# Run once per GCP project (e.g. in Cloud Shell):
#   ./infra/setup.sh <PROJECT_ID> [REGION] [GITHUB_REPO] [WEB_ORIGINS]
set -euo pipefail

if [[ $# -lt 1 ]]; then
  echo "Usage: $0 PROJECT_ID [REGION] [GITHUB_REPO] [WEB_ORIGINS]" >&2
  exit 1
fi

PROJECT_ID="$1"
REGION="${2:-us-central1}"
GITHUB_REPO="${3:-asimjour/PersonalFitnessCoach}"
WEB_ORIGINS="${4:-${WEB_ORIGINS:-https://${PROJECT_ID}.web.app,https://${PROJECT_ID}.firebaseapp.com,http://localhost:5173}}"

ARTIFACT_REPO="spotter"
DB_INSTANCE="spotter-db"
DB_NAME="spotter"
DB_USER="spotter"
VIDEO_BUCKET="${PROJECT_ID}-videos"
API_SA_NAME="spotter-api"
DEPLOYER_SA_NAME="github-deployer"
API_SA_EMAIL="${API_SA_NAME}@${PROJECT_ID}.iam.gserviceaccount.com"
DEPLOYER_SA_EMAIL="${DEPLOYER_SA_NAME}@${PROJECT_ID}.iam.gserviceaccount.com"
WIF_POOL="github"
WIF_PROVIDER="github-oidc"
SERVICE_NAME="spotter-api"
SCHEDULER_JOB="spotter-tick"

PROJECT_NUMBER="$(gcloud projects describe "${PROJECT_ID}" --format='value(projectNumber)' --quiet)"

echo "==> Project: ${PROJECT_ID} (#${PROJECT_NUMBER}), Region: ${REGION}, Repo: ${GITHUB_REPO}"

echo "==> 1. Enabling required Google Cloud APIs..."
gcloud services enable \
  run.googleapis.com \
  sqladmin.googleapis.com \
  artifactregistry.googleapis.com \
  iam.googleapis.com \
  iamcredentials.googleapis.com \
  sts.googleapis.com \
  secretmanager.googleapis.com \
  storage.googleapis.com \
  cloudscheduler.googleapis.com \
  firebase.googleapis.com \
  firebasehosting.googleapis.com \
  fcm.googleapis.com \
  aiplatform.googleapis.com \
  --project="${PROJECT_ID}" \
  --quiet

echo "==> 2. Ensuring Artifact Registry Docker repo '${ARTIFACT_REPO}'..."
if ! gcloud artifacts repositories describe "${ARTIFACT_REPO}" \
  --location="${REGION}" \
  --project="${PROJECT_ID}" >/dev/null 2>&1; then
  gcloud artifacts repositories create "${ARTIFACT_REPO}" \
    --repository-format=docker \
    --location="${REGION}" \
    --description="Spotter 24/7 container images" \
    --project="${PROJECT_ID}" \
    --quiet
fi

echo "==> 3. Ensuring Cloud SQL Postgres 16 instance '${DB_INSTANCE}'..."
if ! gcloud sql instances describe "${DB_INSTANCE}" \
  --project="${PROJECT_ID}" >/dev/null 2>&1; then
  gcloud sql instances create "${DB_INSTANCE}" \
    --database-version=POSTGRES_16 \
    --edition=ENTERPRISE \
    --tier=db-f1-micro \
    --region="${REGION}" \
    --storage-size=10GB \
    --storage-auto-increase \
    --backup-start-time=03:00 \
    --project="${PROJECT_ID}" \
    --quiet
fi

if ! gcloud sql databases describe "${DB_NAME}" \
  --instance="${DB_INSTANCE}" \
  --project="${PROJECT_ID}" >/dev/null 2>&1; then
  gcloud sql databases create "${DB_NAME}" \
    --instance="${DB_INSTANCE}" \
    --project="${PROJECT_ID}" \
    --quiet
fi

DB_PASSWORD=""
if ! gcloud sql users list \
  --instance="${DB_INSTANCE}" \
  --project="${PROJECT_ID}" \
  --filter="name=${DB_USER}" \
  --format="value(name)" | grep -qx "${DB_USER}"; then
  DB_PASSWORD="$(openssl rand -hex 24)"
  gcloud sql users create "${DB_USER}" \
    --instance="${DB_INSTANCE}" \
    --password="${DB_PASSWORD}" \
    --project="${PROJECT_ID}" \
    --quiet
fi

echo "==> 4. Ensuring Secret Manager secrets (database-url, tick-secret)..."
if ! gcloud secrets describe database-url --project="${PROJECT_ID}" >/dev/null 2>&1; then
  gcloud secrets create database-url \
    --replication-policy=automatic \
    --project="${PROJECT_ID}" \
    --quiet
fi

if ! gcloud secrets versions list database-url \
  --project="${PROJECT_ID}" \
  --filter="state=ENABLED" \
  --limit=1 \
  --format="value(name)" | grep -q .; then
  if [[ -z "${DB_PASSWORD}" ]]; then
    DB_PASSWORD="$(openssl rand -hex 24)"
    gcloud sql users set-password "${DB_USER}" \
      --instance="${DB_INSTANCE}" \
      --password="${DB_PASSWORD}" \
      --project="${PROJECT_ID}" \
      --quiet
  fi
  CONNECTION_NAME="${PROJECT_ID}:${REGION}:${DB_INSTANCE}"
  printf "postgres://%s:%s@/%s?host=/cloudsql/%s" \
    "${DB_USER}" "${DB_PASSWORD}" "${DB_NAME}" "${CONNECTION_NAME}" \
    | gcloud secrets versions add database-url --data-file=- --project="${PROJECT_ID}" --quiet
fi

if ! gcloud secrets describe tick-secret --project="${PROJECT_ID}" >/dev/null 2>&1; then
  gcloud secrets create tick-secret \
    --replication-policy=automatic \
    --project="${PROJECT_ID}" \
    --quiet
fi

if ! gcloud secrets versions list tick-secret \
  --project="${PROJECT_ID}" \
  --filter="state=ENABLED" \
  --limit=1 \
  --format="value(name)" | grep -q .; then
  openssl rand -hex 32 \
    | tr -d '\n' \
    | gcloud secrets versions add tick-secret --data-file=- --project="${PROJECT_ID}" --quiet
fi

echo "==> 5. Ensuring private Cloud Storage bucket 'gs://${VIDEO_BUCKET}'..."
if ! gcloud storage buckets describe "gs://${VIDEO_BUCKET}" --project="${PROJECT_ID}" >/dev/null 2>&1; then
  gcloud storage buckets create "gs://${VIDEO_BUCKET}" \
    --location="${REGION}" \
    --uniform-bucket-level-access \
    --public-access-prevention \
    --project="${PROJECT_ID}" \
    --quiet
fi

LIFECYCLE_FILE="$(mktemp)"
CORS_FILE="$(mktemp)"
trap 'rm -f "${LIFECYCLE_FILE}" "${CORS_FILE}"' EXIT
cat >"${LIFECYCLE_FILE}" <<'EOF'
{
  "lifecycle": {
    "rule": [
      {
        "action": {"type": "Delete"},
        "condition": {
          "age": 190,
          "matchesPrefix": ["videos/"]
        }
      }
    ]
  }
}
EOF

ORIGIN_JSON=""
IFS=',' read -r -a RAW_ORIGINS <<< "${WEB_ORIGINS}"
for raw_origin in "${RAW_ORIGINS[@]}"; do
  trimmed="${raw_origin#"${raw_origin%%[![:space:]]*}"}"
  trimmed="${trimmed%"${trimmed##*[![:space:]]}"}"
  if [[ -z "${trimmed}" ]]; then
    continue
  fi
  if [[ -n "${ORIGIN_JSON}" ]]; then
    ORIGIN_JSON="${ORIGIN_JSON}, "
  fi
  ORIGIN_JSON="${ORIGIN_JSON}\"${trimmed}\""
done

cat >"${CORS_FILE}" <<EOF
[
  {
    "origin": [${ORIGIN_JSON}],
    "method": ["PUT", "POST", "GET", "OPTIONS"],
    "responseHeader": [
      "Content-Type",
      "Content-Range",
      "x-goog-resumable",
      "Location",
      "Origin",
      "Access-Control-Request-Method",
      "Access-Control-Request-Headers"
    ],
    "maxAgeSeconds": 3600
  }
]
EOF

gcloud storage buckets update "gs://${VIDEO_BUCKET}" \
  --uniform-bucket-level-access \
  --public-access-prevention \
  --lifecycle-file="${LIFECYCLE_FILE}" \
  --cors-file="${CORS_FILE}" \
  --project="${PROJECT_ID}" \
  --quiet

echo "==> 6. Ensuring service accounts and IAM bindings..."
if ! gcloud iam service-accounts describe "${API_SA_EMAIL}" --project="${PROJECT_ID}" >/dev/null 2>&1; then
  gcloud iam service-accounts create "${API_SA_NAME}" \
    --display-name="Spotter API runtime" \
    --project="${PROJECT_ID}" \
    --quiet
fi

if ! gcloud iam service-accounts describe "${DEPLOYER_SA_EMAIL}" --project="${PROJECT_ID}" >/dev/null 2>&1; then
  gcloud iam service-accounts create "${DEPLOYER_SA_NAME}" \
    --display-name="GitHub Actions deployer" \
    --project="${PROJECT_ID}" \
    --quiet
fi

# Runtime SA permissions
for role in \
  roles/cloudsql.client \
  roles/secretmanager.secretAccessor \
  roles/firebasecloudmessaging.admin \
  roles/aiplatform.user; do
  gcloud projects add-iam-policy-binding "${PROJECT_ID}" \
    --member="serviceAccount:${API_SA_EMAIL}" \
    --role="${role}" \
    --condition=None \
    --quiet >/dev/null
done

gcloud storage buckets add-iam-policy-binding "gs://${VIDEO_BUCKET}" \
  --member="serviceAccount:${API_SA_EMAIL}" \
  --role="roles/storage.objectAdmin" \
  --quiet >/dev/null

# Allow spotter-api to sign GCS URLs using its own identity (no static keys)
gcloud iam service-accounts add-iam-policy-binding "${API_SA_EMAIL}" \
  --member="serviceAccount:${API_SA_EMAIL}" \
  --role="roles/iam.serviceAccountTokenCreator" \
  --project="${PROJECT_ID}" \
  --quiet >/dev/null

# Deployer SA permissions
for role in \
  roles/run.admin \
  roles/run.viewer \
  roles/firebasehosting.admin \
  roles/artifactregistry.writer; do
  gcloud projects add-iam-policy-binding "${PROJECT_ID}" \
    --member="serviceAccount:${DEPLOYER_SA_EMAIL}" \
    --role="${role}" \
    --condition=None \
    --quiet >/dev/null
done

gcloud iam service-accounts add-iam-policy-binding "${API_SA_EMAIL}" \
  --member="serviceAccount:${DEPLOYER_SA_EMAIL}" \
  --role="roles/iam.serviceAccountUser" \
  --project="${PROJECT_ID}" \
  --quiet >/dev/null

echo "==> 7. Ensuring Workload Identity Federation pool '${WIF_POOL}' & provider '${WIF_PROVIDER}'..."
if ! gcloud iam workload-identity-pools describe "${WIF_POOL}" \
  --location=global \
  --project="${PROJECT_ID}" >/dev/null 2>&1; then
  gcloud iam workload-identity-pools create "${WIF_POOL}" \
    --location=global \
    --display-name="GitHub Actions" \
    --project="${PROJECT_ID}" \
    --quiet
fi

if ! gcloud iam workload-identity-pools providers describe "${WIF_PROVIDER}" \
  --location=global \
  --workload-identity-pool="${WIF_POOL}" \
  --project="${PROJECT_ID}" >/dev/null 2>&1; then
  gcloud iam workload-identity-pools providers create-oidc "${WIF_PROVIDER}" \
    --location=global \
    --workload-identity-pool="${WIF_POOL}" \
    --display-name="GitHub OIDC" \
    --issuer-uri="https://token.actions.githubusercontent.com" \
    --attribute-mapping="google.subject=assertion.sub,attribute.actor=assertion.actor,attribute.repository=assertion.repository" \
    --attribute-condition="assertion.repository=='${GITHUB_REPO}'" \
    --project="${PROJECT_ID}" \
    --quiet
fi

gcloud iam service-accounts add-iam-policy-binding "${DEPLOYER_SA_EMAIL}" \
  --project="${PROJECT_ID}" \
  --role="roles/iam.workloadIdentityUser" \
  --member="principalSet://iam.googleapis.com/projects/${PROJECT_NUMBER}/locations/global/workloadIdentityPools/${WIF_POOL}/attribute.repository/${GITHUB_REPO}" \
  --quiet >/dev/null

echo "==> 8. Ensuring Cloud Scheduler job '${SCHEDULER_JOB}'..."
SERVICE_URL="$(gcloud run services describe "${SERVICE_NAME}" \
  --region="${REGION}" \
  --project="${PROJECT_ID}" \
  --format='value(status.url)' \
  --quiet 2>/dev/null || true)"

if [[ -n "${SERVICE_URL}" ]]; then
  TICK_SECRET_VAL="$(gcloud secrets versions access latest --secret=tick-secret --project="${PROJECT_ID}" --quiet)"
  if gcloud scheduler jobs describe "${SCHEDULER_JOB}" \
    --location="${REGION}" \
    --project="${PROJECT_ID}" >/dev/null 2>&1; then
    gcloud scheduler jobs update http "${SCHEDULER_JOB}" \
      --location="${REGION}" \
      --schedule="*/15 * * * *" \
      --uri="${SERVICE_URL}/internal/tick" \
      --http-method=POST \
      --update-headers="X-Tick-Secret=${TICK_SECRET_VAL}" \
      --project="${PROJECT_ID}" \
      --quiet >/dev/null
  else
    gcloud scheduler jobs create http "${SCHEDULER_JOB}" \
      --location="${REGION}" \
      --schedule="*/15 * * * *" \
      --uri="${SERVICE_URL}/internal/tick" \
      --http-method=POST \
      --headers="X-Tick-Secret=${TICK_SECRET_VAL}" \
      --project="${PROJECT_ID}" \
      --quiet >/dev/null
  fi
else
  echo "Cloud Run service '${SERVICE_NAME}' does not exist yet."
  echo "After the first deploy succeeds, re-run this script (or run the command below) to create '${SCHEDULER_JOB}':"
  echo ""
  echo "  SERVICE_URL=\$(gcloud run services describe ${SERVICE_NAME} --region=${REGION} --project=${PROJECT_ID} --format='value(status.url)')"
  echo "  TICK_SECRET_VAL=\$(gcloud secrets versions access latest --secret=tick-secret --project=${PROJECT_ID})"
  echo "  gcloud scheduler jobs create http ${SCHEDULER_JOB} --location=${REGION} --schedule='*/15 * * * *' --uri=\"\${SERVICE_URL}/internal/tick\" --http-method=POST --headers=\"X-Tick-Secret=\${TICK_SECRET_VAL}\" --project=${PROJECT_ID}"
fi

echo ""
echo "======================================================================"
echo "Setup complete! Add these GitHub repository variables in"
echo "https://github.com/${GITHUB_REPO}/settings/variables/actions :"
echo ""
echo "  GCP_PROJECT_ID=${PROJECT_ID}"
echo "  GCP_PROJECT_NUMBER=${PROJECT_NUMBER}"
echo "  GCP_REGION=${REGION}"
echo ""
echo "For web deployment (Firebase Hosting), also set:"
echo "  WEB_PUBLIC_URL=https://${PROJECT_ID}.web.app"
echo "  FIREBASE_WEB_API_KEY, FIREBASE_WEB_AUTH_DOMAIN, FIREBASE_WEB_PROJECT_ID, FIREBASE_WEB_APP_ID"
echo "======================================================================"
