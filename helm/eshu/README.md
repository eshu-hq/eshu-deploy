# Eshu Helm Chart

## Purpose

This chart renders Eshu split-service Kubernetes workloads: schema bootstrap,
API, MCP, ingester, reducer, workflow coordinator, optional webhook satellite,
optional collectors, and optional bundled NornicDB.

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
- `resolutionEngine.maintenance.enabled=true` (default `false`, Refs
  `eshu-hq/eshu#11939`) pairs non-empty `resolutionEngine.lanes` with one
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
- `ssmHostInventory` (Refs `eshu-hq/eshu-deploy#80`, `eshu-hq/eshu#12453`) sets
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
- The render-safe chart defaults select external Neo4j. Any enabled workload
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
- Headless `core-api` and standalone `extractedApi` (Refs
  `eshu-hq/eshu-deploy#88`, `eshu-hq/eshu#13254`, `eshu-hq/eshu#13260`):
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
  - Cohesive 3+1 Postgres pools (`extractedApi.postgres`, Refs
    `eshu-hq/eshu-api#889`): configure `extractedApi.postgres.secretName` (or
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
  - Graceful drain (Refs `eshu-hq/eshu-deploy#58`, `#88`):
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
  `pdb-component-activation.yaml`; Refs eshu-hq/eshu-deploy#59) use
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
- `webhookSatellite` (default `enabled: false`, Refs `eshu-hq/eshu-deploy#35`,
  `eshu-hq/eshu-webhook#33`) renders the extracted distroless `eshu-webhook`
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
  been retired and removed from the chart (`eshu-hq/eshu-deploy#36`).
- Bootstrap identity seeding (epic #4962/#4963) and scoped-token continuation
  cursor sealing (#6564):
  - The data-encryption key (`ESHU_AUTH_SECRET_ENC_KEY`, epic #4962 PR-1;
    `eshu-deploy#93`): configured via top-level `auth.secretEncKey` (defaults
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
    **Shared with `extractedApi` and `mcpServer` (#6564) on any deployment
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
- `gcpCloudCollector` is off by default. When enabled, it starts only explicit
  claimed-live mode, requires active workflow claims, mounts the redaction key
  from a read-only Secret file, and expects read-only GCP credentials from pod
  identity rather than chart values.
- `kubernetesLiveCollector` is off by default and is not claim-driven. Each entry
  in `kubernetesLiveCollector.clusters` declares its own durable `cluster_id` and
  read-only `auth_mode` (`in_cluster` or `kubeconfig`). For `in_cluster` auth keep
  `serviceAccount.create=true` and `rbac.create=true` so the chart binds a
  read-only (`get`, `list`, `watch`) ClusterRole (namespaces, nodes, pods,
  services, serviceaccounts, persistentvolumeclaims, persistentvolumes,
  configmaps, deployments, replicasets, statefulsets, daemonsets, jobs,
  cronjobs, ingresses, networkpolicies, horizontalpodautoscalers,
  poddisruptionbudgets, roles, rolebindings, clusterroles, clusterrolebindings)
  to the collector ServiceAccount. The ClusterRole also reads these optional
  CRDs by default: externalsecrets, secretproviderclasses, gateways,
  httproutes, grpcroutes, applications, applicationsets, kustomizations, and
  helmreleases. The `externalSecrets` toggle also grants `get` and `list` (no
  `watch`) on `secretstores` and `clustersecretstores`, so the collector can
  resolve each store's provider family. RBAC cannot narrow that grant: `get`
  and `list` return the full store spec, including auth config and secret
  references (not secret values). A rule for a CRD that is not
  installed is inert. Set
  `kubernetesLiveCollector.rbac.optionalCrds.enabled=false` to drop all of
  them, or turn off one group (`externalSecrets`, `secretsStoreCsi`,
  `gatewayApi`, `argocd`, `fluxKustomize`, `fluxHelm`). The default ClusterRole
  never names core `secrets`. Setting
  `kubernetesLiveCollector.rbac.allowSecretMetadataList=true` appends read-only
  `get`, `list`, `watch` on core `secrets`; Kubernetes RBAC cannot limit that
  grant to metadata, so list and watch return full Secret objects. The RBAC
  objects render only when at least one
  configured cluster uses `auth_mode: in_cluster`. For `kubeconfig` auth set
  `kubernetesLiveCollector.kubeconfig.secretName` to an operator-managed read-only
  Secret, point each cluster's `kubeconfig_path` at the mount path, and set
  `rbac.create=false` so kubeconfig-only deployments do not get an unused
  cluster-wide grant; leaving `rbac.create=true` with no `in_cluster` target fails
  render.
- `vaultLiveCollector` is off by default and is claim-driven. When enabled it
  requires an active workflow coordinator with an enabled claim-driven
  `vault_live` instance, a `collectorInstances` entry whose `collector_kind` is
  `vault_live` and whose `instance_id` matches `vaultLiveCollector.instanceId`
  (otherwise the pod would claim nothing and fail at startup), a read-only
  `redaction.secretName` Secret, and a read-only Vault token per target supplied
  through `extraEnv` and referenced by each target's `token_env`. Tokens never
  appear in the targets JSON.

## Verification

```bash
helm template eshu ./deploy/helm/eshu
scripts/verify_generation_retention_helm_guard.sh
scripts/verify-hosted-security-posture.sh
scripts/verify-hosted-network-policy-egress.sh
helm lint ./deploy/helm/eshu
```

## Performance / Observability Evidence

No-Regression Evidence: charted horizontal ingesters render only when each
replica keeps a StatefulSet-owned workspace claim. `ingester.replicas > 1`
sets `ESHU_REPO_SHARD_COUNT` from the replica count and
`ESHU_REPO_SHARD_INDEX` from `metadata.labels['apps.kubernetes.io/pod-index']`;
the chart requires Kubernetes 1.32 or newer for that stable StatefulSet label
and rejects static shard env overrides and shared
`ingester.persistence.existingClaim` storage. `go test ./internal/runtime -run
'TestHelm(RendersShardEnvForHorizontalIngester|RejectsHorizontalIngesterStaticShardEnvOverrides|RejectsHorizontalIngesterWithSharedExistingClaim|RejectsHorizontalIngesterOnOldKubernetes|IngesterDoesNotRenderShardPodIndexEnv)'
-count=1` covers the render contract and guards.

Observability Evidence: horizontal ingester rendering adds no metric, span,
status, or log schema. Shard identity stays visible through rendered env vars
and existing collector, queue, Postgres, and pod-level signals.

No-Regression Evidence: `workspace-setup` runs as UID/GID `10001`, keeps
`drop: ALL` with no added capabilities, creates `/data/.eshu` and `/data/repos`,
and replaces `.eshuignore` through a temp file on the same PVC before `mv -f`.
`go test ./internal/runtime -run
TestHelmWorkspaceSetupInitIsPersistentVolumeRetrySafe -count=1` covers the
default persistent-volume retry contract for horizontal ingesters.

No-Observability-Change: the workspace setup change adds no metric, span, log,
status, queue, or runtime data contract. Operators continue to diagnose init
success or failure through Kubernetes init-container state, pod events, and the
existing ingester probes after the container starts.

The `api.extraVolumes` / `api.extraVolumeMounts` and `mcpServer.extraVolumes` /
`mcpServer.extraVolumeMounts` hooks added for the two-team governance proof are
additive and default to `[]`, so the rendered API/MCP runtime is byte-identical
unless an operator opts in by mounting a read-only Secret (for example the
`ESHU_SCOPED_TOKENS_FILE` registry). The `ci/governance-two-team-k8s.values.yaml`
file is test-only and is not part of any shipped runtime profile.

No-Regression Evidence: these are opt-in, empty-by-default Pod volume hooks; they
add no Cypher, graph write, worker claim, lease, batch, queue, or concurrency
knob and do not change the default-rendered Deployment runtime. Live proof on a
disposable single-node linux/amd64 Minikube v1.39.0 / Kubernetes v1.37.0 cluster:
two-team scoped reads stayed isolated (each team count=1, other team's repo
absent, API/MCP parity), out-of-grant selectors returned 404, unauthenticated
reads returned 401, four restricted NetworkPolicies were applied, all pods
reached Ready, and cleanup removed the namespace. The scoped-token
authorization itself is unchanged graph/SQL already exercised by the merged
scoped-read suites.

No-Observability-Change: the proof reads existing spans/metrics/status and the
documented `/api/v0/repositories` and MCP responses; no telemetry, metric label,
span, or status field is added or altered by the chart hooks.

Performance Evidence: hosted resolution-engine pods render
`ESHU_SHARED_PROJECTION_PARTITION_COUNT=8`,
`ESHU_SHARED_PROJECTION_WORKERS=8`,
`ESHU_CODE_CALL_PROJECTION_PARTITION_COUNT=8`, and
`ESHU_CODE_CALL_PROJECTION_WORKERS=4` by default so the charted `code_calls`
lane no longer falls back to the runtime's old `1/1` ceiling. The chart render
contract is covered by
`go test ./internal/runtime -run TestHelmResolutionEngineRendersCodeCallProjectionConcurrency -count=1`.

No-Observability-Change: these chart defaults only render environment values
for the existing reducer sidecar lanes. They add no metric, span, route, graph
query, queue table, Cypher, graph-write shape, or Kubernetes resource kind.
Operators continue to use resolution-engine logs, `/admin/status`,
partition-lease backlog, graph-write metrics, and pprof surfaces for code-call
partition throughput, retries, and dead-letter diagnosis.

The chart defers repo-dependency concurrency to the runtime's backend-aware
default: `4` for the remotely proven NornicDB path and `1` for unscaled Neo4j
compatibility. Operators may set the resolution-engine environment value to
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

Performance Evidence: charted ingesters render `SCIP_WORKERS=4` from
`ingester.scipWorkers` by default as a concurrency cap. SCIP
language/package-root indexing still requires an explicit `SCIP_INDEXER=1`,
`true`, `yes`, or `on` environment override; when enabled, SCIP no longer runs
serially unless an operator explicitly sets `SCIP_WORKERS=1`, while the runtime
limiter caps external SCIP indexer processes across concurrent repository
snapshots. The render contract is covered by `go test ./internal/runtime -run
'TestHelmIngesterRendersSCIPWorkers(Default|Override)' -count=1`; focused
collector proof on 2026-06-19 used
`go test ./internal/collector -run '^$' -bench BenchmarkSCIPLanguageSubtreeWorkers -benchtime=1x -benchmem -count=1`
and measured the four-subtree synthetic SCIP fixture at `workers_1` 25.367
ms/op and `workers_4` 6.388 ms/op on Apple M4 Pro.

Observability Evidence: `SCIP_WORKERS` saturation is visible through
`eshu_dp_scip_process_wait_seconds{language}` and bounded debug logs for SCIP
process slot acquisition with `wait_seconds`. Operators diagnose SCIP progress
and fallback through `eshu_dp_scip_snapshot_attempts_total`, bounded fallback
logs, parse stage summaries, parse metrics, and collector fact counters.

No-Regression Evidence: `componentExtensionCollector` is opt-in and defaults to
disabled, so the default chart render is unchanged. When enabled, it renders a
separate `eshu-collector-component-extension` Deployment, metrics Service,
ServiceMonitor, NetworkPolicy, and PodDisruptionBudget, while the workflow
coordinator receives the same component registry and trust policy env used by
the worker. The worker reads trusted component activations from the mounted
registry instead of static `ESHU_COLLECTOR_INSTANCES_JSON`, preserving the
existing claim planning and `collector.ClaimedService` retry/commit boundary.
Verified by `go test ./internal/runtime -run
TestHelmComponentExtensionCollector -count=1`,
`scripts/test-verify-remote-e2e-pagerduty-component-extension.sh`, and
`scripts/verify-remote-e2e-pagerduty-component-extension.sh --list`. The live
capture driver is
`scripts/run-remote-e2e-pagerduty-component-extension.sh --artifacts <run-dir>`
once a Compose stack has the trusted PagerDuty reference component installed
and enabled.

No-Regression Evidence (#8894): `componentExtensionCollector.activations` defaults
to an empty list. A `helm template` of the default values and of the legacy
single-worker values is byte-identical before and after the change (checked with
`cmp`). With activations, the chart adds one worker Deployment (keeping
`seed-<instanceId>` and `reconcile-<instanceId>` init containers), metrics
Service and PodDisruptionBudget per entry, two shared ConfigMaps when the
workflow coordinator is enabled (`<release>-component-activations` and
`<release>-workflow-coordinator-reconcile`), and on the coordinator deduplicated
`seed-<12hex>` init containers (one per unique `(image, command, pullPolicy)`
tuple, hardlinked into each activation's runtime directory on `emptyDir`) plus
one `reconcile-activations` init container that run once at pod start; no
steady-state query, queue, lease or graph path changes. Verified by
`go test ./internal/runtime -run 'TestHelmComponentActivation|TestComponentActivationExample|TestGrantKind|TestHelmWorkflowCoordinator' -count=1`.

No-Observability-Change (#8894): `componentExtensionCollector.activations` adds no
metric, span, log key or status field. Each activation worker exposes the same
`/metrics`, `/healthz` and `/readyz` surface as the single worker, and its
metrics Service carries an `eshu.dev/component-instance` label so an operator
can tell workers apart in Prometheus. The init containers print the grant,
install and enable results to the pod log (`kubectl logs <pod> -c
reconcile-<instanceId>` on workers, `kubectl logs <pod> -c
reconcile-activations` on the workflow coordinator).

No-Observability-Change: the chart adds no new metric names, labels, spans,
queue domains, graph writes, or reducer paths. Operators use the existing
workflow coordinator reconcile metrics, collector `/admin/status`, `/metrics`,
health/readiness probes, failure classes, and workflow claim rows to diagnose
component extension progress or denial.

## Related Docs

- `docs/public/deploy/kubernetes/helm-quickstart.md`
- `docs/public/deploy/kubernetes/helm-values.md`
- `docs/public/deploy/kubernetes/helm-runtime-values.md`
- `docs/public/deploy/kubernetes/helm-collector-and-webhook-values.md`
- `docs/public/deployment/service-runtimes.md`
