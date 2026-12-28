# Eshu Helm Chart

## Purpose

This chart renders Eshu split-service Kubernetes workloads: schema bootstrap,
API, MCP, ingester, reducer, workflow coordinator, optional webhook satellite,
optional collectors, and optional bundled NornicDB (not supported for
deployment; local development and disposable non-production experiments only).

## Ownership Boundary

`deploy/helm/eshu` owns Helm defaults, schema validation, render-time
guardrails, and Kubernetes templates. Operator walkthroughs and value-by-value
guidance belong in the public Kubernetes docs.

## Chart Surface

- `values.yaml` defines defaults.
- `values.schema.json` validates values shape.
- `templates/validate.yaml` fails impossible combinations early.
- `templates/` renders workloads, services, ServiceMonitors, policies, schema
  bootstrap, and optional collector resources.

## Gotchas / Invariants

- Render locally with `helm template eshu ./deploy/helm/eshu` after value or
  template changes.
- API and MCP pods currently start through the `eshu` CLI wrapper; most other
  long-running workloads use direct `/usr/local/bin/eshu-*` binaries.
- Claim-driven collectors require an active workflow coordinator with claims
  enabled.
- Production resolution-engine renders reject
  `ESHU_GENERATION_RETENTION_ENABLED=false` in global, workload, lane, or
  maintenance env so superseded generation cleanup always runs beside reducer
  work.
- `resolutionEngine.maintenance.enabled=true` (default `false`) pairs non-empty `resolutionEngine.lanes` with one
  singleton `eshu-resolution-engine-maintenance` Deployment
  (`ESHU_REDUCER_WORKERS=0`, `replicas <= 1`, no claim domains) and metrics
  Service while pinning all four maintenance-loop toggles to `"false"` on every
  worker lane Deployment. The chart fails closed on `maintenance.replicas > 1`,
  empty `lanes`, reserved lane name `maintenance`, or conflicting worker/claim/
  maintenance env overrides. `ci/reducer-four-plus-one-lanes.values.yaml`
  defines the canonical 4+1 layout across all reducer domains (`KnownDomains()`).
  Because `eshu`'s 4+1 contract test pins this file ahead of additive reducer
  domains landing in core, pair it with an `eshu` core build that includes the
  latest additive domains (`terraform_state_cloud_materialization`,
  `dns_record_materialization`, `terraform_catalog_projection`,
  `cloudflare_resource_materialization`,
  `cloud_security_finding_materialization`,
  `kubernetes_topology_materialization`,
  `cloud_resource_ownership_correlation`,
  `gcp_iam_binding_read_model`, `work_item_read_model`); the chart's
  default `0.1.0` image includes all nine additive domains — only
  pre-`0.1.0` images such as `0.0.3-pre-release-18` predated them.
- `resolutionEngine.producerActivationConsumerEnabled` (default `false`, typed
  boolean) wires `ESHU_PRODUCER_ACTIVATION_CONSUMER_ENABLED` onto the reducer
  Deployment (or solely onto `eshu-resolution-engine-maintenance` when
  `resolutionEngine.maintenance.enabled=true`, while worker lanes stay pinned
  to `"false"`). Raw `ESHU_PRODUCER_ACTIVATION_CONSUMER_ENABLED` overrides in
  `env`, `resolutionEngine.env`, `resolutionEngine.lanes[].env`, or
  `resolutionEngine.maintenance.env` fail closed — upgrade overlays that
  previously used a raw `env` key must migrate to
  `resolutionEngine.producerActivationConsumerEnabled`.
- `ssmHostInventory` sets
  the SSM host inventory freshness bounds (`maxCaptureAge: "24h"`,
  `maxCrossTypeSkew: "1h"`, `maxPlatformObservationAge: "72h"`) and renders
  `ESHU_SSM_HOST_MAX_CAPTURE_AGE`, `ESHU_SSM_HOST_MAX_CROSS_TYPE_SKEW`, and
  `ESHU_SSM_HOST_MAX_PLATFORM_OBSERVATION_AGE` onto standalone `eshu-api`
  (`eshu-extracted-api`), MCP server (`eshu-mcp-server`), and every
  resolution-engine Deployment (single Deployment, per-lane worker Deployments,
  and singleton maintenance Deployment; not headless `core-api`). All three must be
  positive Go durations and `maxCrossTypeSkew <= maxCaptureAge` (validated in
  both `values.schema.json` and `templates/validate.yaml`); raw overrides of
  `ESHU_SSM_HOST_MAX_*` in `env`, `api.{env,extraEnv}`,
  `extractedApi.{env,extraEnv}`, `mcpServer.{env,extraEnv}`, or
  `resolutionEngine.{env,lanes[].env,maintenance.env}` fail closed. When
  upgrading from `<= 0.0.3-pre-release-52` with `helm upgrade --reuse-values`,
  use `--reset-then-reuse-values` (or pass all three `ssmHostInventory.*`
  values explicitly) so the required `ssmHostInventory` block is populated.
- Production Postgres DSNs should use `contentStore.secretName` and
  `contentStore.dsnKey`; inline `contentStore.dsn` is for local-only or private
  operator contexts.
- Ingress and Gateway API exposure are mutually exclusive.
- Helm-hook schema bootstrap cannot run against chart-managed NornicDB in the
  same install because hooks run before that backend exists. The same holds
  for the ArgoCD PreSync hook variant (`schemaBootstrap.argocdPreSync`).
- The `argocdPreSync` switch (default off, enabled in the QA overlay first)
  reuses the schema-bootstrap Job as an ArgoCD PreSync hook at a negative
  sync wave; it is mutually exclusive with `useHelmHooks` because ArgoCD also
  processes `helm.sh/hook` annotations. Keep the 3600 s chart deadline default
  and set at least 3600 s in environment overlays.
- **Bundled NornicDB is not supported for deployment.** Neo4j is the sole
  supported deployed graph backend. `nornicdb.enabled=true` is retained for
  disposable, non-production chart experiments only. Any enabled workload
  whose effective environment selects `ESHU_GRAPH_BACKEND=nornicdb` fails closed unless
  `nornicdb.capabilities.relationshipMergePropertyIdentity=true`, including
  external platform-owned endpoints. The bundled default pins the validated
  `ghcr.io/eshu-hq/nornicdb-amd64-cpu:v1.5.2-hotfix` image by digest. The acknowledgement
  stays off because the chart cannot prove that an operator-selected external
  endpoint uses that artifact; verify the endpoint actually selected before
  turning it on.
- Bundled defaults to the live-proven amd64 platform and a retained,
  versioned PVC. A live upgrade preserves any legacy chart-owned PVC and fails
  closed until `nornicdb.persistence.allowFreshVolumeMigration=true`
  acknowledges fresh storage and a graph rebuild. `existingClaim` accepts only
  an operator-provisioned v1.3.3-compatible claim, never the legacy claim name.
- `workspace-setup` is a non-root init container. It must keep dropped
  capabilities, avoid ownership mutation, and rely on pod `fsGroup` handling for
  supported persistent volumes.
- `api.extraVolumes`/`api.extraVolumeMounts` (and the `mcpServer` equivalents)
  mount extra read-only material such as an operator-managed scoped-token
  registry Secret. Pair them with `api.env`/`mcpServer.env` to point
  `ESHU_SCOPED_TOKENS_FILE` at the mounted path. Only set
  `ESHU_SCOPED_TOKENS_FILE` once the Secret exists: a missing file makes the API
  fail closed at startup.
- Headless `core-api` and standalone `extractedApi`:
  - `api.headless` defaults to `true`: `Deployment/<release>-api` runs
    `/usr/local/bin/eshu-core-api --addr :8080` with Postgres and telemetry
    only (zero Neo4j credentials, liveness on `GET /health`, readiness on
    `GET /readyz`, no `:8080` API `Service`). Optional `:8089`
    `CommitClaimFacts` intake is configured via `api.commitListener` (dark by
    default; renders `Service/<release>-api-commit` and opens port `8089`
    ingress when enabled).
  - `extractedApi.enabled` defaults to `true`: `Deployment/<release>-extracted-api`
    runs standalone `/eshu-api --addr :8080` (`--core-base-url` was removed in
    ADR-0002 P8 and setting `extractedApi.coreBaseURL` fails render).
    `Ingress`/`HTTPRoute` with `backend: api` route to
    `Service/<release>-extracted-api`.
  - Cohesive 3+1 Postgres pools (`extractedApi.postgres`): configure `extractedApi.postgres.secretName` (or
    per-pool `secretName`) to mount `ESHU_API_READ_DSN` (`maxConns: 12`, min 4),
    `ESHU_API_AUTH_WRITE_DSN` (`maxConns: 6`, min 2), `ESHU_API_ADMIN_WRITE_DSN`
    (`maxConns: 4`, min 2), and optional `ESHU_API_AUDIT_WRITE_DSN`
    (`auditWrite.enabled: true`, `maxConns: 2`, min 2). Summed `maxConns` must
    not exceed `124`; `*_MAX_CONNS` is emitted only when its matching `*_DSN` is
    configured. Legacy `ESHU_API_*_COMPUTE` flags and legacy per-lane
    `ESHU_API_*_{DSN,MAX_CONNS}` variables fail render (`ESHU_API_UNIFIED_AUTH`
    is supported via `extractedApi.unifiedAuth`).
  - Optional Neo4j graph reader (`extractedApi.graphRead`): wires
    `ESHU_API_GRAPH_READ_*` (credentials via `secretKeyRef`, `maxConns` 1..4)
    and fails render unless effective `ESHU_GRAPH_BACKEND=neo4j`.
  - Optional post-migration role-grant Job (`extractedApi.roleGrants.enabled`,
    default `false`): applies verbatim SQL from
    `helm/eshu/files/api-role-grants/*.sql` (360 GRANTs in 3-role mode or 361
    GRANTs in 4-role audit-isolation mode) after `schemaBootstrap` (`hook-weight:
    "-5"` / ArgoCD `syncWave: "-5"`). Operators running SQL outside Helm can use
    `scripts/render-api-role-grants.sh`.
  - Graceful drain:
    `extractedApi.drain.readinessDelaySeconds` (default `5`) and
    `extractedApi.drain.budgetSeconds` (default `60`; **must be `>= 387` when
    `ESHU_API_ADMIN_WRITE_DSN` is wired — recommended `390`**) derive
    `terminationGracePeriodSeconds` as `delay + budget + 25` (`90` at zero-DSN
    defaults, `420` at `budgetSeconds: 390`). See
    `docs/kubernetes/helm-runtime-values.md`.
  - `mcpServer.image` pin renders `/eshu-mcp` with `--core-base-url` from
    `mcpServer.coreBaseURL`; empty falls back to the shared core image.
- Chart workload PodDisruptionBudgets (`pdb.yaml`,
  `pdb-component-extension-collector.yaml`, and
  `pdb-component-activation.yaml`) use
  `maxUnavailable: 1` (from `podDisruptionBudget.maxUnavailable`, integer
  `>= 1`) and `unhealthyPodEvictionPolicy: AlwaysAllow`, matching
  `extractedApi`'s PDB (`extractedApi.podDisruptionBudget.maxUnavailable`).
  `minAvailable: 1` at the default single replica blocks node drains; with
  `maxUnavailable: 1` the budget is a no-op at one replica and bounds
  concurrent voluntary evictions at `replicas >= 2`. `unhealthyPodEvictionPolicy`
  is GA in Kubernetes 1.31 (beta and on by default since 1.27). When upgrading
  from `<= 0.0.3-pre-release-41` with `helm upgrade --reuse-values`, pass
  `--set podDisruptionBudget.maxUnavailable=1` or use
  `--reset-then-reuse-values`.
- `webhookSatellite` (default `enabled: false`) renders the extracted distroless `eshu-webhook`
  provider edge (`Deployment`, ClusterIP `Service` on port `http`/`8080`,
  `PodDisruptionBudget` with `maxUnavailable` + `AlwaysAllow`, dedicated
  `ServiceAccount`, and `ServiceMonitor` when Prometheus ServiceMonitors are
  enabled). By default it creates a dedicated `eshu-webhook-satellite`
  ServiceAccount with `automountServiceAccountToken: false` on both the
  ServiceAccount and the Pod spec, requires a dedicated `webhookSatellite.intake`
  (`url`, `secretName`, `secretKey`, rejecting reuse of `apiAuth.secretName`),
  runs hardened as UID/GID `65532` with `readOnlyRootFilesystem: true`, and
  exposes `/metrics` only via the in-cluster `Service` and `ServiceMonitor`
  (never on a public `Ingress` or `HTTPRoute`). Upgrading from
  `<= 0.0.3-pre-release-42` with `helm upgrade --reuse-values` safely keeps
  `webhookSatellite` disabled; enabling `webhookSatellite` during such an
  upgrade requires `--reset-then-reuse-values` so the chart defaults for the
  `webhookSatellite` block are merged. The legacy in-tree webhook intake has
  been retired and removed from the chart.
- Bootstrap identity seeding and scoped-token continuation cursor sealing:
  - The data-encryption key (`ESHU_AUTH_SECRET_ENC_KEY`): configured via top-level `auth.secretEncKey` (defaults
    `secretName: eshu-auth-secret-enc-key`, `key: key`), which injects
    `ESHU_AUTH_SECRET_ENC_KEY` via `valueFrom.secretKeyRef` identically on
    `api`, `extractedApi`, and `mcpServer` so every replica shares the same
    key. Required when `ESHU_AUTH_BOOTSTRAP_MODE=generated` (the default); the
    chart fails fast at render time if `auth.secretEncKey.secretName` is
    cleared under `generated` mode without an explicit `extraEnv`
    `secretKeyRef` or `ESHU_AUTH_SECRET_ENC_KEY_FILE` override. Clusters using
    `ESHU_AUTH_BOOTSTRAP_MODE=sso-only` or `disabled` (without scoped-token
    cursor paging) must clear `auth.secretEncKey.secretName: ""` unless the
    `eshu-auth-secret-enc-key` Secret exists, and an
    `ESHU_ADMIN_USERNAME`/`ESHU_ADMIN_PASSWORD(_FILE)`-seeded deployment does
    not need it for bootstrap unless a later reset needs it (when upgrading
    from chart `< 0.2.0` without an `eshu-auth-secret-enc-key` Secret, or when
    retaining a manual `ESHU_AUTH_SECRET_ENC_KEY_FILE` mount, set
    `auth.secretEncKey.secretName: ""` explicitly).
    **Shared with `extractedApi` and `mcpServer` on any deployment
    serving scoped tokens.** The same DEK seals the
    `GET /api/v0/images/tag-history` continuation cursor, and every replica of
    `api`, `extractedApi`, and `mcpServer` must hold the SAME key or a cursor
    one issued will not open on another. Without it that route still serves
    correct pages to every caller, but a grant-filtered caller cannot page:
    `next_cursor` is omitted from a truncated page (`truth.reason` says so) and
    a request carrying a cursor is refused with a 503. Unscoped and all-scope
    callers are unaffected.
  - The bootstrap admin's own credential: for
    `ESHU_ADMIN_USERNAME`/`ESHU_ADMIN_PASSWORD` env-seeding, create a Secret
    named `eshu-initial-admin` holding the username and password, mount it
    read-only via `api.extraVolumes`/`api.extraVolumeMounts`, and point
    `ESHU_ADMIN_USERNAME`/`ESHU_ADMIN_PASSWORD_FILE` at it via `api.env`. For
    `ESHU_AUTH_BOOTSTRAP_MODE=generated`, the credential is instead generated
    at startup and sealed into Postgres; retrieve it with
    `eshu admin initial-credential` (or `eshu admin reset-initial-credential`
    to rotate it) and, if the deployment's runbook wants a
    Kubernetes-native copy for audit or GitOps, store that CLI output into
    the same `eshu-initial-admin` Secret name as a follow-up operator step —
    the chart does not write to it automatically; the API process holds no
    Kubernetes Secret-write RBAC.
- `componentExtensionCollector` is off by default. When enabled, it renders the
  process/OCI component extension host and passes the same component registry,
  trust allowlist, and extension egress policy env to the workflow coordinator
  and worker. Mount the same component registry volume into both workloads;
  strict trust mode is not charted until provenance verifier values are
  first-class chart inputs. `componentExtensionCollector.activations` runs
  extracted collectors instead: one worker Deployment per entry (keeping
  `seed-<instanceId>` and `reconcile-<instanceId>` init containers), two shared
  ConfigMaps when the workflow coordinator is enabled
  (`<release>-component-activations` and
  `<release>-workflow-coordinator-reconcile`), and on the workflow coordinator
  one deduplicated `seed-<12hex>` init container per unique
  `(image, command, pullPolicy)` tuple (hardlinked into each activation's
  runtime directory on `emptyDir`) plus one `reconcile-activations` init
  container (`kubectl logs <pod> -c reconcile-activations`), with the registry
  volume managed by the chart. The reconcile script writes each producer
  grant once per unique `(component, version, kind, scope)` before the first
  activation of that component, and the render fails when activations of one
  component disagree on a grant's `schemaVersions` or `expiresIn`. An activation
  may set `scanInterval` (a Go duration such as `24h`, requiring core
  `v0.0.3-pre-release-19` or newer; older cores ignore the key without error
  and run on the reconcile interval); it renders as the
  top-level `scan_interval` key of the activation file, is omitted when unset,
  and must be at least `1s`, at least the coordinator reconcile interval, and an
  integer multiple of it (`ESHU_WORKFLOW_COORDINATOR_RECONCILE_INTERVAL`,
  default `30s`; the chart leaves it unset). See
  `docs/public/deploy/kubernetes/run-an-extracted-collector.md`.
- The 16 legacy in-tree monolith collector keys (`awsCloudCollector`,
  `cicdRunCollector`, `confluenceCollector`, `gcpCloudCollector`,
  `grafanaCollector`, `jiraCollector`, `kubernetesLiveCollector`,
  `ociRegistryCollector`, `packageRegistryCollector`, `pagerDutyCollector`,
  `prometheusMimirCollector`, `sbomAttestationCollector`, `scannerWorker`,
  `securityAlertCollector`, `terraformStateCollector`, and `vaultLiveCollector`)
  are retired because their monolith binaries were removed from
  `ghcr.io/eshu-hq/eshu`. Setting any of them to `enabled: true` fails closed at
  render time; leaving them unset or `enabled: false` renders cleanly with zero
  workloads. Migrate extracted collectors and scanners to digest-pinned
  activations under `componentExtensionCollector.activations` (or use the
  dedicated satellite-backed blocks `lokiCollector`, `tempoCollector`, and
  `vulnerabilityIntelligenceCollector`).

## Verification

```bash
helm template eshu ./deploy/helm/eshu
scripts/verify_generation_retention_helm_guard.sh
scripts/verify-hosted-security-posture.sh
scripts/verify-hosted-network-policy-egress.sh
helm lint ./deploy/helm/eshu
```

## Notes

- **Horizontal ingester sharding and workspace setup:** Charted horizontal
  ingesters (`ingester.replicas > 1`) require each replica to keep a
  StatefulSet-owned workspace claim on Kubernetes 1.32 or newer, rendering
  `ESHU_REPO_SHARD_COUNT` from the replica count and `ESHU_REPO_SHARD_INDEX`
  from `metadata.labels['apps.kubernetes.io/pod-index']` while rejecting static
  shard env overrides and shared `ingester.persistence.existingClaim` storage.
  The `workspace-setup` init container runs as UID/GID `10001` with `drop: ALL`,
  creates `/data/.eshu` and `/data/repos`, and atomically replaces `.eshuignore`
  via a same-PVC temp file before `mv -f`.
- **Hosted projection concurrency defaults:** Resolution-engine pods render
  `ESHU_SHARED_PROJECTION_PARTITION_COUNT=8`,
  `ESHU_SHARED_PROJECTION_WORKERS=8`,
  `ESHU_CODE_CALL_PROJECTION_PARTITION_COUNT=8`, and
  `ESHU_CODE_CALL_PROJECTION_WORKERS=4` by default. Diagnose code-call partition
  throughput, retries, and dead letters through resolution-engine logs,
  `/admin/status`, partition-lease backlog, graph-write metrics, and pprof.
- **SCIP worker concurrency and signals:** Charted ingesters render
  `SCIP_WORKERS=4` from `ingester.scipWorkers` by default as a concurrency cap.
  SCIP language/package-root indexing remains opt-in via `SCIP_INDEXER=1`,
  `true`, `yes`, or `on` (set `SCIP_WORKERS=1` to run serially). Monitor SCIP
  saturation and fallback through `eshu_dp_scip_process_wait_seconds{language}`,
  `eshu_dp_scip_snapshot_attempts_total`, parse stage summaries, and collector
  fact counters.
- **Component extension activations:** `componentExtensionCollector` defaults to
  disabled and `componentExtensionCollector.activations` defaults to `[]`. When
  enabled, each activation worker exposes `/metrics`, `/healthz`, and `/readyz`
  with an `eshu.dev/component-instance` metrics Service label, and init
  containers log grant, install, and enable results (`kubectl logs <pod> -c
  reconcile-<instanceId>` on workers, `kubectl logs <pod> -c
  reconcile-activations` on the workflow coordinator).

The `api.extraVolumes` / `api.extraVolumeMounts` and `mcpServer.extraVolumes` /
`mcpServer.extraVolumeMounts` hooks are additive and default to `[]`, so the
rendered API/MCP runtime is byte-identical unless an operator opts in by
mounting a read-only Secret (for example the `ESHU_SCOPED_TOKENS_FILE` registry).
The `ci/governance-two-team-k8s.values.yaml` file is test-only and is not part
of any shipped runtime profile.

The chart defers repo-dependency concurrency to the runtime's backend-aware
default: `1` for Neo4j (the sole supported deployed graph backend) and `4` for
local/non-production NornicDB development setups (NornicDB is not supported for
deployment). Operators may set the resolution-engine environment value to
`1`, `2`, or `4`; unsupported values fall back to the backend default. Repo-dependency
workers use fixed source-repository acceptance-unit shards: the same
repository's complete retract-then-rewrite cycle stays serialized and ordered,
while unrelated repositories can project concurrently. The runtime also
appends hostname, PID, and a boot-unique nonce to any configured lease-owner
prefix so separate pod boots cannot share one re-entrant owner identity. A
repo-dependency cycle has a `45s` caller deadline and a `5m` lease. The lease
must exceed the cycle deadline plus the configured canonical graph-write
timeout and a `30s` safety margin. An error, cancellation, or ambiguous commit
quarantines only that shard until its lease expires; other shards keep running.

`ingester.gitSatellite` (default `enabled: true`) keeps the core-embedded
ingester/projector binary (`eshu-ingester`, shipped in `ghcr.io/eshu-hq/eshu` —
not a separate repository) as a
single StatefulSet pod sharing `/data`: a `git-satellite-seed` init container
runs after `workspace-setup` using the digest-pinned `eshu-collector-git`
release image (`v0.3.0`) to write `/data/.eshu/collector-git/collector` and
`manifest.yaml`, and injects `ESHU_COLLECTOR_GIT_SATELLITE_BINARY` on the
`ingester` container. Non-digest-pinned `ingester.gitSatellite.image` values
fail closed; set `ingester.gitSatellite.enabled=false` to omit the init
container and fall back to the image-bundled `/usr/local/bin/eshu-collector-git-satellite`.

For enterprise Terraform/OpenTofu remote state collection (`s3`, `gcs`,
`azurerm`, and HCP Terraform / TFE `remote`/`cloud`) using the digest-pinned
`eshu-collector-terraform-state` (`v0.2.0`) satellite via
`componentExtensionCollector.activations` (with embedded multi-major provider
schemas, least-privilege workload identity or Secret token passthrough, and
safe `ResultPartial` warnings for encrypted OpenTofu and legacy v3 states), see
`docs/kubernetes/terraform-state-collector-setup.md`.

## Related Docs

- `docs/kubernetes/terraform-state-collector-setup.md`
- `docs/public/deploy/kubernetes/helm-quickstart.md`
- `docs/public/deploy/kubernetes/helm-values.md`
- `docs/public/deploy/kubernetes/helm-runtime-values.md`
- `docs/public/deploy/kubernetes/helm-collector-and-webhook-values.md`
- `docs/public/deployment/service-runtimes.md`
