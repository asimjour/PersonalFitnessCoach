#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
export PATH="/usr/local/go/bin:${HOME}/go/bin:${PATH}"

TEST_DATABASE_URL="${TEST_DATABASE_URL:-postgres://spotter:spotter@localhost:5432/postgres?sslmode=disable}"
SPOTTER_ADMIN_EMAILS="${SPOTTER_ADMIN_EMAILS:-admin@example.com}"
TICK_SECRET="${TICK_SECRET:-local-tick-secret}"
API_PORT="${E2E_API_PORT:-18080}"
WEB_PORT="${E2E_WEB_PORT:-5174}"
API_URL="http://127.0.0.1:${API_PORT}"
WEB_URL="http://127.0.0.1:${WEB_PORT}"

postgres_ready() {
  if command -v pg_isready >/dev/null 2>&1; then
    pg_isready -h localhost -p 5432 >/dev/null 2>&1
  else
    bash -c 'exec 3<>/dev/tcp/127.0.0.1/5432' >/dev/null 2>&1
  fi
}

if ! postgres_ready; then
  echo "==> Postgres not reachable on localhost:5432; starting via make db-up..."
  make -C "${ROOT_DIR}" db-up
fi

DB_NAME="spotter_e2e_$(date +%s)_$$"
STORAGE_DIR="$(mktemp -d)"
LOG_DIR="$(mktemp -d)"
DIST_DIR="$(mktemp -d)"
API_PID=""
WEB_PID=""

cleanup() {
  set +e
  if [[ -n "${WEB_PID}" ]]; then
    kill "${WEB_PID}" >/dev/null 2>&1
    wait "${WEB_PID}" >/dev/null 2>&1
  fi
  if [[ -n "${API_PID}" ]]; then
    kill "${API_PID}" >/dev/null 2>&1
    wait "${API_PID}" >/dev/null 2>&1
  fi
  if [[ -x "${ROOT_DIR}/server/bin/e2edb" ]]; then
    "${ROOT_DIR}/server/bin/e2edb" -action drop -admin-url "${TEST_DATABASE_URL}" -db "${DB_NAME}" >/dev/null 2>&1
  fi
  rm -rf "${STORAGE_DIR}" "${LOG_DIR}" "${DIST_DIR}"
}
trap cleanup EXIT

echo "==> Building Go API, E2E DB helper, and stubagent..."
mkdir -p "${ROOT_DIR}/server/bin"
(
  cd "${ROOT_DIR}/server"
  go build -o ./bin/spotter-api ./cmd/api
  go build -o ./bin/e2edb ./cmd/e2edb
  go build -o ./bin/stubagent ./cmd/stubagent
)

echo "==> Creating fresh E2E database ${DB_NAME}..."
"${ROOT_DIR}/server/bin/e2edb" -action create -admin-url "${TEST_DATABASE_URL}" -db "${DB_NAME}"

# Swap database name in TEST_DATABASE_URL (supports .../postgres?sslmode=disable)
E2E_DB_URL="$(printf '%s' "${TEST_DATABASE_URL}" | sed -E "s#/[^/?]+(\?|$)#/${DB_NAME}\1#")"

echo "==> Starting Go API server on ${API_URL}..."
(
  cd "${ROOT_DIR}/server"
  PORT="${API_PORT}" \
  DATABASE_URL="${E2E_DB_URL}" \
  SPOTTER_ENV="local" \
  SPOTTER_VERSION="e2e" \
  SPOTTER_DEV_AUTH="1" \
  SPOTTER_CONTROLLABLE_CLOCK="1" \
  SPOTTER_ADMIN_EMAILS="${SPOTTER_ADMIN_EMAILS}" \
  TICK_SECRET="${TICK_SECRET}" \
  PUBLIC_URL="${WEB_URL}" \
  LOCAL_STORAGE_DIR="${STORAGE_DIR}" \
  ./bin/spotter-api
) >"${LOG_DIR}/api.log" 2>&1 &
API_PID=$!

for i in $(seq 1 60); do
  if curl -fsS "${API_URL}/health" >/dev/null 2>&1; then
    break
  fi
  if ! kill -0 "${API_PID}" >/dev/null 2>&1; then
    echo "API server exited early:" >&2
    cat "${LOG_DIR}/api.log" >&2
    exit 1
  fi
  sleep 0.25
done
curl -fsS "${API_URL}/health" >/dev/null

echo "==> Building Vite test bundle and starting preview server on ${WEB_URL}..."
(
  cd "${ROOT_DIR}/web"
  npx vite build --mode test --outDir "${DIST_DIR}" --emptyOutDir
) >"${LOG_DIR}/web-build.log" 2>&1 || {
  echo "Vite test build failed:" >&2
  cat "${LOG_DIR}/web-build.log" >&2
  exit 1
}
(
  cd "${ROOT_DIR}/web"
  VITE_API_PROXY_TARGET="${API_URL}" \
  npx vite preview --mode test --outDir "${DIST_DIR}" --host 127.0.0.1 --port "${WEB_PORT}" --strictPort
) >"${LOG_DIR}/web.log" 2>&1 &
WEB_PID=$!

for i in $(seq 1 60); do
  if curl -fsS "${WEB_URL}/health" >/dev/null 2>&1; then
    break
  fi
  if ! kill -0 "${WEB_PID}" >/dev/null 2>&1; then
    echo "Vite server exited early:" >&2
    cat "${LOG_DIR}/web.log" >&2
    exit 1
  fi
  sleep 0.25
done
curl -fsS "${WEB_URL}/health" >/dev/null

echo "==> Running Playwright E2E suite..."
cd "${ROOT_DIR}/web"
E2E_BASE_URL="${WEB_URL}" E2E_API_URL="${API_URL}" npx playwright test "$@"
