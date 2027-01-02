#!/usr/bin/env bash
# Regression test for scripts/ci/manifests.sh scanner-activations schema coverage (#111).
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
manifests_script="${repo_root}/scripts/ci/manifests.sh"

# Verify scripts/ci/manifests.sh renders scanner-activations.values.yaml and passes it to kubeconform.
if ! grep -Fq 'helm/eshu/ci/scanner-activations.values.yaml' "${manifests_script}"; then
  printf 'manifests_test: FAIL: scripts/ci/manifests.sh missing scanner-activations.values.yaml render\n' >&2
  exit 1
fi
if ! grep -Fq 'render-scanner-activations.yaml' "${manifests_script}"; then
  printf 'manifests_test: FAIL: scripts/ci/manifests.sh missing render-scanner-activations.yaml validation\n' >&2
  exit 1
fi
if ! grep -Fq 'ServiceMonitor' "${manifests_script}"; then
  printf 'manifests_test: FAIL: scripts/ci/manifests.sh missing ServiceMonitor CRD skip\n' >&2
  exit 1
fi
if ! grep -Fq 'helm/eshu/ci/collector-pack.values.yaml' "${manifests_script}"; then
  printf 'manifests_test: FAIL: scripts/ci/manifests.sh missing collector-pack.values.yaml render\n' >&2
  exit 1
fi
if ! grep -Fq 'render-collector-pack.yaml' "${manifests_script}"; then
  printf 'manifests_test: FAIL: scripts/ci/manifests.sh missing render-collector-pack.yaml validation\n' >&2
  exit 1
fi

printf 'manifests_test: pass\n'
