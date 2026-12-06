#!/usr/bin/env bash
# charts lane: helm lint plus a helm template render check per values set.
#
# Rendered output is schema-validated in the manifests lane; this lane proves
# the chart lints and renders, and that a changed chart carries a version bump.
# No cluster, no push.
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "${repo_root}"
# shellcheck source=versions.sh
. scripts/ci/versions.sh

command -v helm >/dev/null 2>&1 || { printf 'charts: helm is required (see CONTRIBUTING.md)\n' >&2; exit 1; }
printf 'charts: %s\n' "$(helm version --short)"

chart=helm/eshu
helm lint "${chart}"
helm template eshu "${chart}" --namespace eshu > /dev/null
helm template eshu "${chart}" --namespace eshu \
  -f "${chart}/ci/governance-two-team-k8s.values.yaml" > /dev/null
# The extracted-api edge (Deployment, drain env, PodDisruptionBudget) renders
# only when enabled; no other lane exercises it (eshu-hq/eshu-deploy#58).
helm template eshu "${chart}" --namespace eshu \
  --set extractedApi.enabled=true > /dev/null
# The extracted webhook satellite (Deployment, ClusterIP Service, dedicated
# ServiceAccount, PodDisruptionBudget) renders only when enabled
# (eshu-hq/eshu-deploy#35, eshu-hq/eshu-webhook#33).
helm template eshu "${chart}" --namespace eshu \
  --set webhookSatellite.enabled=true \
  --set webhookSatellite.intake.url=http://eshu-webhook-intake:8080 \
  --set webhookSatellite.intake.secretName=eshu-webhook-intake > /dev/null
# The 4+1 reducer topology (4 stateless worker lanes + 1 singleton maintenance
# Deployment) renders only when lanes and maintenance are enabled
# (eshu-hq/eshu#11939).
helm template eshu "${chart}" --namespace eshu \
  -f "${chart}/ci/reducer-four-plus-one-lanes.values.yaml" > /dev/null

# Published chart versions are immutable: a content change needs a version bump
# (eshu-hq/eshu-deploy#27). The test is hermetic; the check reads the published
# chart anonymously.
bash scripts/test-verify-chart-version-bumped.sh
bash scripts/ci/verify-chart-version-bumped.sh

printf 'charts: pass\n'
