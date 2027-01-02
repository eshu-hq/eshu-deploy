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
# The standalone eshu-api (3+1 cohesive Postgres pools, Neo4j graphRead,
# post-migration roleGrants Job/ConfigMap) and headless core-api commit
# listener render when configured (eshu-hq/eshu-deploy#88).
helm template eshu "${chart}" --namespace eshu \
  --set extractedApi.enabled=true \
  --set extractedApi.postgres.secretName=eshu-api-postgres \
  --set extractedApi.drain.budgetSeconds=390 \
  --set extractedApi.unifiedAuth=true \
  --set extractedApi.graphRead.enabled=true \
  --set extractedApi.graphRead.uri=bolt://neo4j.eshu.svc:7687 \
  --set extractedApi.graphRead.auth.secretName=eshu-graph-read \
  --set extractedApi.roleGrants.enabled=true \
  --set api.commitListener.enabled=true \
  --set api.commitListener.manifestPath=/etc/eshu/manifest.json \
  --set api.commitListener.claimPlaneURL=http://eshu-workflow-coordinator:8080 \
  --set api.commitListener.sourceSystem=github \
  --set api.commitListener.scopeKind=repository \
  --set api.commitListener.instanceID=gh-primary > /dev/null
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
# The four digest-pinned scanner satellite activations render under
# componentExtensionCollector.activations (eshu-hq/eshu-deploy#111).
helm template eshu "${chart}" --namespace eshu \
  -f "${chart}/ci/scanner-activations.values.yaml" \
  --set-string neo4j.auth.password=CI-Test-Value-1234 > /dev/null
# Worked fail-closed restricted egress example renders cleanly.
helm template eshu "${chart}" --namespace eshu \
  -f "${chart}/examples/values-restricted-egress.yaml" > /dev/null
# Opt-in autoscaling/v2 HPAs for extractedApi, mcpServer, and resolutionEngine
# (single deployment and 4+1 worker lanes) render cleanly.
helm template eshu "${chart}" --namespace eshu \
  --set extractedApi.autoscaling.enabled=true \
  --set extractedApi.autoscaling.targetMemoryUtilizationPercentage=80 \
  --set mcpServer.autoscaling.enabled=true \
  --set resolutionEngine.autoscaling.enabled=true > /dev/null
helm template eshu "${chart}" --namespace eshu \
  -f "${chart}/ci/reducer-four-plus-one-lanes.values.yaml" \
  --set resolutionEngine.autoscaling.enabled=true > /dev/null
# Opt-in digest-pinned external rule packs (ESHU_RULE_PACK_DIR) and gated
# Tier-3 reducer plugins render cleanly in single-Deployment and 4+1 modes.
helm template eshu "${chart}" --namespace eshu \
  -f "${chart}/ci/rule-packs.values.yaml" > /dev/null
helm template eshu "${chart}" --namespace eshu \
  -f "${chart}/ci/reducer-four-plus-one-lanes.values.yaml" \
  -f "${chart}/ci/rule-packs.values.yaml" > /dev/null
# Digest-pinned eshu-collector-http activations with ConfigMap subPath and
# seed.Install pack staging.
helm template eshu "${chart}" --namespace eshu \
  -f "${chart}/ci/collector-pack.values.yaml" \
  --set-string neo4j.auth.password=CI-Test-Value-1234 > /dev/null

# Published chart versions are immutable: a content change needs a version bump
# (eshu-hq/eshu-deploy#27). The test is hermetic; the check reads the published
# chart anonymously.
bash scripts/test-verify-chart-version-bumped.sh
bash scripts/ci/verify-chart-version-bumped.sh

printf 'charts: pass\n'
