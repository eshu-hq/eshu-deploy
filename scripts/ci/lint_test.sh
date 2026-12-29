#!/usr/bin/env bash
# Regression test for the dashboard-metrics gate in scripts/ci/lint.sh (#125):
# the lane must run the verifier, and the verifier must fail closed when the
# pinned registry snapshot is missing instead of silently skipping.
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
lint_script="${repo_root}/scripts/ci/lint.sh"
verifier="${repo_root}/scripts/verify-dashboard-metrics.sh"

for needle in 'bash scripts/verify-dashboard-metrics.sh' 'bash scripts/test-verify-dashboard-metrics.sh'; do
  if ! grep -Fq -- "${needle}" "${lint_script}"; then
    printf 'lint_test: FAIL: scripts/ci/lint.sh does not run: %s\n' "${needle}" >&2
    exit 1
  fi
done

tmp_root="$(mktemp -d)"
trap 'rm -rf "${tmp_root}"' EXIT
mkdir -p "${tmp_root}/scripts" "${tmp_root}/grafana/dashboards"
cp "${verifier}" "${tmp_root}/scripts/verify-dashboard-metrics.sh"
printf '%s\n' '{"title":"t","panels":[{"targets":[{"expr":"rate(eshu_dp_facts_emitted_total[5m])"}]}]}' \
  >"${tmp_root}/grafana/dashboards/fixture.json"

if bash "${tmp_root}/scripts/verify-dashboard-metrics.sh" >/dev/null 2>&1; then
  printf 'lint_test: FAIL: verifier passed without a metric registry (must fail closed)\n' >&2
  exit 1
fi

mkdir -p "${tmp_root}/specs"
printf '%s\n' '{"schema_version":"v1","data_plane_metrics":["eshu_dp_facts_emitted_total"],"runtime_metrics":[]}' \
  >"${tmp_root}/specs/telemetry-registry.v1.json"
bash "${tmp_root}/scripts/verify-dashboard-metrics.sh" >/dev/null

printf 'lint_test: pass\n'
