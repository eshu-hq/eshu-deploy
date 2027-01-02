#!/usr/bin/env bash
# Regression test for scripts/ci/compose.sh overlay mount validation (#95).
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"

# Positive: compose.sh passes against the real checkout.
ESHU_COMPOSE_IN_SELF_TEST=1 bash "${repo_root}/scripts/ci/compose.sh" >/dev/null

if ! grep -Fq 'compose/fragments/docker-compose.collector-http.yaml' "${repo_root}/scripts/ci/compose.sh"; then
  printf 'compose_test: FAIL: scripts/ci/compose.sh does not validate docker-compose.collector-http.yaml\n' >&2
  exit 1
fi

# Negative: a broken telemetry bind mount in a copied checkout fails compose.sh.
tmp_repo="$(mktemp -d)"
trap 'rm -rf "${tmp_repo}"' EXIT
cp -a "${repo_root}/compose" "${repo_root}/observability" "${repo_root}/helm" \
  "${repo_root}/scripts" "${repo_root}/.env.remote-e2e.example" "${tmp_repo}/"

sed -i 's#${ESHU_DEPLOY_CHECKOUT:-..}/observability/otel-collector-config.yaml#./deploy/observability/otel-collector-config.yaml#g' \
  "${tmp_repo}/compose/docker-compose.telemetry.yml"

if ESHU_COMPOSE_IN_SELF_TEST=1 bash "${tmp_repo}/scripts/ci/compose.sh" >/dev/null 2>&1; then
  printf 'compose_test: FAIL: compose.sh accepted broken telemetry bind mount\n' >&2
  exit 1
fi

printf 'compose_test: pass\n'
