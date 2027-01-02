# Eshu Helm Chart

Helm chart for self-hosted split-service Eshu deployments on Kubernetes:
schema bootstrap, standalone `eshu-api` (`extractedApi`), MCP server,
ingester (`StatefulSet`), resolution engine (single or 4+1 lanes), and
optional workflow, webhook, and extracted collector satellites.

**Neo4j is the sole supported deployed graph backend.** External PostgreSQL
and Neo4j are provisioned outside this chart (bundled NornicDB was removed in
chart `0.6.0`).

## Chart Surface

- `Chart.yaml` — chart metadata (`version: 0.6.5`, `appVersion: "0.1.2"`).
- `values.yaml` — defaults for core `v0.1.1+`, air-gap `imagePullSecrets` and
  `image.digest` pins, hardened `serviceAccount.automountServiceAccountToken: false`,
  opt-in `autoscaling/v2` HPAs, and optional satellites.
- `values.schema.json` — JSON Schema validation for values shape and digest
  patterns.
- `examples/values-restricted-egress.yaml` — worked fail-closed
  `networkPolicy.egress.mode: restricted` values overlay.
- `templates/validate.yaml` — render-time fail-closed guardrails (NornicDB
  rejection, retired monolith collectors, auth DEK, drain floors, HPA bounds,
  exposure, and claim-driven collector contracts).

## Key Invariants (Chart `0.6.5` / Core `0.1.2`)

- **Core `v0.1.1` lockstep:** `extractedApi.enabled=true` deploys standalone
  `ghcr.io/eshu-hq/eshu-api` (`/eshu-api`) for `/api/*` and auth/session
  lifecycle. Legacy `api.enabled` defaults to `false` (`/usr/local/bin/eshu-core-api`
  was removed in core `v0.1.1`); optional `:8089` `CommitClaimFacts` intake
  (`api.commitListener.enabled=true`) is hosted by `eshu-ingester`.
- **Air-gap ready:** Set top-level `imagePullSecrets` (propagated to every
  Deployment, StatefulSet, and Job PodSpec) and `image.digest` /
  `schemaBootstrap.precheckImage.digest` / `extractedApi.roleGrants.image.digest`
  to pin immutable `<repository>@<digest>` references.
- **Least-privilege defaults:** `serviceAccount.automountServiceAccountToken`
  defaults to `false`; pods run non-root (`10001` / `65532` distroless) with
  `readOnlyRootFilesystem: true`, `drop: [ALL]`, and `RuntimeDefault` seccomp.
- **Neo4j only:** Setting `nornicdb.enabled=true` or
  `ESHU_GRAPH_BACKEND=nornicdb` fails closed at render time.
- **Drain-safe PDBs & opt-in HPAs:** All chart PodDisruptionBudgets use
  `maxUnavailable` (default `1`) and `unhealthyPodEvictionPolicy: AlwaysAllow`.
  `autoscaling` (`autoscaling/v2`) defaults to `enabled: false` on
  `extractedApi`, `mcpServer`, and `resolutionEngine` (and worker lanes in
  4+1 mode; singleton `resolutionEngine.maintenance` is never autoscaled).
  When enabled, `spec.replicas` is omitted from the Deployment so Helm/ArgoCD
  syncs do not fight the HPA.
- **Generation retention & typed guards:** `ESHU_GENERATION_RETENTION_ENABLED=false`
  and raw overrides of `ESHU_SSM_HOST_MAX_*`,
  `ESHU_PRODUCER_ACTIVATION_CONSUMER_ENABLED`, `ESHU_RULE_PACK_DIR` (when
  `resolutionEngine.rulePacks.enabled=true`), or `ESHU_REDUCER_PLUGINS_DIR`
  (when `resolutionEngine.plugins.enabled=true`) fail closed.
- **Symlink-safe rule packs & Tier-3 plugins:** `resolutionEngine.rulePacks`
  and `resolutionEngine.plugins` default to `enabled: false`. When enabled,
  digest-only OCI seed initContainers (`repository@sha256:<64 hex>`) and a
  staging initContainer materialize regular non-symlink files into read-only
  `emptyDir` volumes across all `resolutionEngine` Deployments (single,
  per-lane, and maintenance), satisfying `eshu-reducer`'s `os.OpenRoot`
  non-symlink requirement (`ESHU_RULE_PACK_DIR` requires a core image built
  from `eshu` `0.1.2+`; `ESHU_REDUCER_PLUGINS_DIR` is gated staging
  ahead of core's Tier-3 `reducer/extensionhost` runtime wiring). See
  `helm/eshu/ci/rule-packs.values.yaml`.
- **Symlink-safe collector packs:** `eshu-collector-http` activations stage a
  `collector-pack/v1` file either from the digest-pinned seed image
  (`seed.Install`) or from a ConfigMap `subPath` mount with a
  `sha256:<64 hex>` `pack_digest` pin. A directory-level ConfigMap mount
  fails closed because kubelet `..data` symlinks trip `openat(O_NOFOLLOW)`.
  Credential-named `extraEnv` entries must use `secretKeyRef`, literal
  `componentExtensionCollector.env` and `activation.env` maps fail closed on
  credential-named keys, and `claimLeaseTTL` must be strictly greater than
  `config.max_retry_after_seconds`. See
  `helm/eshu/ci/collector-pack.values.yaml`.

## Local Verification

```bash
helm lint ./helm/eshu
helm template eshu ./helm/eshu --namespace eshu
scripts/verify_generation_retention_helm_guard.sh
scripts/verify-hosted-security-posture.sh
scripts/verify-hosted-network-policy-egress.sh
```

## Documentation

- [Helm Quickstart](../../docs/kubernetes/helm-quickstart.md)
- [Helm Values Reference](../../docs/kubernetes/helm-values.md)
- [Storage](../../docs/kubernetes/storage.md)
- [Upgrade and Rollback](../../docs/kubernetes/upgrades-rollbacks.md)
- [Backup and Restore Proof](../../docs/kubernetes/backup-restore-proof.md)
- [Run an Extracted Collector](../../docs/kubernetes/run-an-extracted-collector.md)
- [Terraform State Collector Setup](../../docs/kubernetes/terraform-state-collector-setup.md)
