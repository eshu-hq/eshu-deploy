#!/usr/bin/env bash
# Regression test for scripts/ci/charts.sh scanner-activations render coverage (#111).
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
charts_script="${repo_root}/scripts/ci/charts.sh"

# Verify scripts/ci/charts.sh exercises scanner-activations.values.yaml.
if ! grep -Fq 'scanner-activations.values.yaml' "${charts_script}"; then
  printf 'charts_test: FAIL: scripts/ci/charts.sh does not render scanner-activations.values.yaml\n' >&2
  exit 1
fi

# Verify the referenced values file renders cleanly with helm template.
helm template eshu "${repo_root}/helm/eshu" --namespace eshu \
  -f "${repo_root}/helm/eshu/ci/scanner-activations.values.yaml" \
  --set-string neo4j.auth.password=CI-Test-Value-1234 >/dev/null

# Verify scripts/ci/charts.sh exercises collector-pack.values.yaml.
if ! grep -Fq 'collector-pack.values.yaml' "${charts_script}"; then
  printf 'charts_test: FAIL: scripts/ci/charts.sh does not render collector-pack.values.yaml\n' >&2
  exit 1
fi
helm template eshu "${repo_root}/helm/eshu" --namespace eshu \
  -f "${repo_root}/helm/eshu/ci/collector-pack.values.yaml" \
  --set-string neo4j.auth.password=CI-Test-Value-1234 >/dev/null

printf 'charts_test: pass\n'
