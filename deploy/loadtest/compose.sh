#!/usr/bin/env bash
# Runs docker compose for the load test stack (TMS-89): its own name prefix,
# network and volumes, so it never touches development data.
#
#   LOADTEST_ENV=/somewhere/outside/the/repo.env ./compose.sh up -d backend worker
#
# The env file is created on first use with random values.
set -euo pipefail

ENV_FILE="${LOADTEST_ENV:?LOADTEST_ENV is required: a path outside the repository}"
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"

if [ ! -f "${ENV_FILE}" ] && [ "${1:-}" != "k6" ]; then
  secret() { head -c 48 /dev/urandom | base64 | tr -dc 'A-Za-z0-9' | head -c 40; }
  {
    echo "NAME_PREFIX=loadtest"
    echo "BACKEND_IMAGE=${BACKEND_IMAGE:-clickfix-backend:loadtest}"
    echo "IMAGE_PULL_POLICY=missing"
    echo "FRONTEND_IMAGE=unused"
    echo "AUTH_URL=http://loadtest.local"
    echo "CORS_ALLOWED_ORIGINS=http://loadtest.local"
    echo "CENTRIFUGO_ALLOWED_ORIGINS=http://loadtest.local"
    echo "CENTRIFUGO_WS_URL=ws://centrifugo.loadtest-app:8000/connection/websocket"
    echo "DB_NAME=clickfix_loadtest"
    echo "DB_USER=loadtest"
    echo "S3_BUCKET=loadtest"
    echo "CLAMD_ADDR="
    # One token per virtual user has to last a whole run.
    echo "JWT_ACCESS_TTL=1h"
    echo "APP_ENCRYPTION_KEY=$(head -c 32 /dev/urandom | base64)"
    for name in AUTH_ADAPTER_SECRET AUTH_SECRET CENTRIFUGO_API_KEY CENTRIFUGO_TOKEN_HMAC_SECRET DB_PASSWORD \
      JWT_ACCESS_SECRET JWT_REFRESH_SECRET MEILI_MASTER_KEY REDIS_PASSWORD S3_ACCESS_KEY S3_SECRET_KEY \
      SEAWEEDFS_JWT_READ_KEY SEAWEEDFS_JWT_WRITE_KEY; do
      echo "${name}=$(secret)"
    done
  } >"${ENV_FILE}"
fi

#   ./compose.sh k6 work-list.js [-e VUS=50 ...]
# runs a scenario inside the stack's network with the official k6 image. The
# demo password comes from DEMO_PASSWORD.
if [ "${1:-}" = "k6" ]; then
  script="${2:?usage: compose.sh k6 <script> [k6 options]}"
  shift 2
  : "${DEMO_PASSWORD:?DEMO_PASSWORD is required (the one seed-demo used)}"
  export DEMO_PASSWORD
  exec docker run --rm -i --network loadtest-app -v "${ROOT}/deploy/loadtest:/scripts:ro" -w /scripts \
    -e DEMO_PASSWORD -e API_URL="http://backend.loadtest-app:8080/v1" -e WS_ORIGIN="http://loadtest.local" \
    grafana/k6 run "$@" "${script}"
fi

exec docker compose --env-file "${ENV_FILE}" \
  -f "${ROOT}/compose.prod.yml" -f "${ROOT}/deploy/loadtest/compose.loadtest.yml" "$@"
