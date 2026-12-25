# Helm Runtime Values

Use this page for values owned by steady-state runtime behavior: schema
bootstrap, global env, connection tuning, reducer lanes, and repository sync.

## Schema Bootstrap

`schemaBootstrap.enabled=true` renders one Job that runs
`/usr/local/bin/eshu-bootstrap-data-plane`. With
`schemaBootstrap.useHelmHooks=true`, it runs before install and upgrade
workloads.

Defaults: enabled, Helm hooks on, `backoffLimit=1`,
`activeDeadlineSeconds=3600`, `ttlSecondsAfterFinished=86400`, empty service
account and annotations, and `100m/128Mi` requests with `1000m/1Gi` limits.

Do not combine Helm hooks with chart-managed NornicDB. Hooks run before normal
chart resources exist, so the NornicDB Service is unavailable. Deploy NornicDB
outside the release first, or set `schemaBootstrap.useHelmHooks=false` and
order the Job outside Helm.

For retained NornicDB graphs where graph schema objects already exist but the
Postgres `graph_schema_applications` marker is empty, bootstrap automatically
inspects existing constraints and indexes, records the compatible schema
fingerprint, and skips live DDL. Brand-new installs still create schema because
inspection finds missing objects. Set
`env.ESHU_GRAPH_SCHEMA_ADOPT_EXISTING: "false"` only to force live DDL.

No-Regression Evidence: default Helm rendering emits one schema-bootstrap Job
and no `db-migrate` init containers; the runtime DDL binary and environment
contract remain unchanged.

Observability Evidence: bootstrap logs emit schema start/apply/adoption events,
and Kubernetes exposes bounded Job state through `activeDeadlineSeconds`,
`backoffLimit`, and Job success/failure status.

## Env And Connection Tuning

Global `env` renders first. Workload-specific `env` renders second and can
override a global value.

| Block | Applies to |
| --- | --- |
| `env` | API, MCP, ingester, reducer, workflow coordinator, schema bootstrap, collectors. |
| `api.env`, `mcpServer.env`, `ingester.env`, `workflowCoordinator.env` | One named workload. |
| `resolutionEngine.env` | Single reducer Deployment, or shared across worker lanes and maintenance. |
| `resolutionEngine.lanes[].env` | One reducer worker lane Deployment. |
| `resolutionEngine.maintenance.env` | Dedicated singleton reducer maintenance Deployment when enabled. |

`api.extraEnv` and `mcpServer.extraEnv` add Kubernetes `EnvVar` entries only to
those serving pods. These fields accept standard EnvVar values and references;
they do not enforce Secret-only credential storage. Use an operator-managed
Secret for a reader DSN that contains credentials:

```yaml
api:
  extraEnv:
    - name: ESHU_POSTGRES_READ_DSN
      valueFrom:
        secretKeyRef:
          name: eshu-reader-connection
          key: dsn
mcpServer:
  extraEnv:
    - name: ESHU_POSTGRES_READ_DSN
      valueFrom:
        secretKeyRef:
          name: eshu-reader-connection
          key: dsn
```

Keep the writer on `contentStore.secretName` and `contentStore.dsnKey`. With
both `extraEnv` arrays empty, no reader variable is rendered and API/MCP use
the writer connection for reads. The chart rejects duplicate reader entries,
a reader entry that also appears in the service's effective `env` maps, and
`secretKeyRef.optional: true` for this variable. The chart schema checks that
`extraEnv` is an array of objects; Kubernetes validates each EnvVar's nested
shape when you apply it.

Do not set `ESHU_GENERATION_RETENTION_ENABLED=false` in global,
`resolutionEngine.env`, `resolutionEngine.lanes[].env`, or
`resolutionEngine.maintenance.env`. The chart rejects
that production render because generation retention must run beside reducer
work. The binary-level disable path is reserved for explicit local or test runs.

Connection tuning renders environment variables only when values are non-empty.
The chart owns those mappings in `helm/eshu/templates/_helpers.tpl`; keep
operator docs at the values-block level unless a page needs one exact variable.

The default global `env` also renders the hosted reducer partition defaults:
`ESHU_SHARED_PROJECTION_PARTITION_COUNT=8`,
`ESHU_SHARED_PROJECTION_WORKERS=8`,
`ESHU_CODE_CALL_PROJECTION_PARTITION_COUNT=8`, and
`ESHU_CODE_CALL_PROJECTION_WORKERS=4`. Change code-call partition count only
between clean drains or after old shared-projection leases have released or
expired; the runtime serializes same-domain lease claims with a
transaction-scoped advisory lock and refuses active leases from two partition
counts so remapped file partitions cannot overlap.

## Resolution Engine Lanes

`resolutionEngine.lanes=[]` renders one resolution-engine Deployment. Non-empty
lanes render one Deployment and metrics Service per lane, and each lane gets
`ESHU_REDUCER_CLAIM_DOMAINS` from its `domains` list.

Each lane needs a Kubernetes label-safe lowercase `name` and at least one
domain. `replicas`, `env`, `connectionTuning`, and `resources` fall back to the
parent `resolutionEngine` block when omitted.

Do not set global `env.ESHU_REDUCER_CLAIM_DOMAIN` or
`env.ESHU_REDUCER_CLAIM_DOMAINS` with lanes. The chart rejects that combination
because lane domains must be owned per lane.

### Dedicated Maintenance Lane (`resolutionEngine.maintenance`)

Set `resolutionEngine.maintenance.enabled=true` alongside non-empty
`resolutionEngine.lanes` to separate periodic maintenance loops from stateless
worker lanes (Refs `eshu-hq/eshu#11939`). Leaving `maintenance.enabled=false`
preserves single-Deployment and legacy custom-lane behavior.

When enabled:

- Each worker lane Deployment sets `ESHU_REDUCER_MAINTENANCE_ENABLED=false`,
  `ESHU_SUPPLY_CHAIN_IMPACT_WINNERS_ENABLED=false`,
  `ESHU_ADVISORY_CATALOG_ROLLUP_ENABLED=false`, and
  `ESHU_SECRET_LINES_REPAIR_ENABLED=false`, so worker lanes can scale
  horizontally (`replicas >= 2`) with independent `connectionTuning` and
  per-lane `env.ESHU_REDUCER_WORKERS`.
- The chart renders one dedicated `eshu-resolution-engine-maintenance`
  Deployment (label `eshu.io/reducer-lane: "maintenance"`) and metrics Service
  with `ESHU_REDUCER_WORKERS=0`, `ESHU_REDUCER_MAINTENANCE_ENABLED=true`,
  `ESHU_SUPPLY_CHAIN_IMPACT_WINNERS_ENABLED=true`,
  `ESHU_ADVISORY_CATALOG_ROLLUP_ENABLED=true`,
  `ESHU_SECRET_LINES_REPAIR_ENABLED=true`, and no `ESHU_REDUCER_CLAIM_DOMAINS`.
- `maintenance.replicas` is bounded to `0..1` in both `values.schema.json` and
  template validation so maintenance loops stay singleton (scale to `0` during
  stop-and-wait upgrades). `connectionTuning`, `resources`, and
  `revisionHistoryLimit` inherit from `resolutionEngine` when omitted or empty.
- The chart fails closed when `maintenance.enabled=true` is paired with empty
  `resolutionEngine.lanes`, a worker lane named `maintenance`, `ESHU_REDUCER_WORKERS`
  or claim-domain overrides in `env`/`resolutionEngine.env`/`maintenance.env`,
  an override of `ESHU_REDUCER_MAINTENANCE_ENABLED` on maintenance, or
  conflicting maintenance-loop toggles in `env`/`resolutionEngine.env`/`lanes[].env`.
- Use `helm/eshu/ci/reducer-four-plus-one-lanes.values.yaml` as the canonical
  4+1 baseline covering all reducer domains (`KnownDomains()`) across four worker lanes
  (`reducer-vuln-impact`, `reducer-code-search`, `reducer-cloud-infra`,
  `reducer-correlation`) plus the isolated maintenance Deployment. Because
  `eshu`'s 4+1 contract test pins this file ahead of additive reducer domains
  landing in core, pair this profile with an `eshu` core build that includes
  `terraform_state_cloud_materialization`, `dns_record_materialization`,
  `terraform_catalog_projection`, `cloudflare_resource_materialization`,
  `cloud_security_finding_materialization`,
  `kubernetes_topology_materialization`,
  `cloud_resource_ownership_correlation`, `gcp_iam_binding_read_model`, and
  `work_item_read_model`; the chart's default `0.1.0` image includes all nine
  additive domains — only pre-`0.1.0` images such as
  `0.0.3-pre-release-18` predated them.

### Producer-Activation Consumer (`resolutionEngine.producerActivationConsumerEnabled`)

Set `resolutionEngine.producerActivationConsumerEnabled=true` (default `false`)
to enable the reducer's cross-scope producer-activation consumer
(`ESHU_PRODUCER_ACTIVATION_CONSUMER_ENABLED`). When enabled, newly activated
`state_snapshot:*` generations reopen matching AWS drift runs immediately instead
of waiting for the 24-hour audit leg.

- **Single Deployment (`lanes=[]`) and legacy custom lanes
  (`maintenance.enabled=false`):** renders
  `ESHU_PRODUCER_ACTIVATION_CONSUMER_ENABLED` as `"true"` or `"false"` on every
  rendered resolution-engine Deployment.
- **4+1 lanes (`maintenance.enabled=true`):** renders
  `ESHU_PRODUCER_ACTIVATION_CONSUMER_ENABLED` from the value only on the
  singleton `eshu-resolution-engine-maintenance` Deployment (which runs
  `ESHU_REDUCER_MAINTENANCE_ENABLED=true`). Worker lane Deployments stay pinned
  to `ESHU_PRODUCER_ACTIVATION_CONSUMER_ENABLED=false` alongside the other
  maintenance-loop toggles.
- **Fail-closed guards and upgrade migration:** `values.schema.json` requires a
  boolean, and template validation rejects raw
  `ESHU_PRODUCER_ACTIVATION_CONSUMER_ENABLED` entries in `env`,
  `resolutionEngine.env`, `resolutionEngine.lanes[].env`, and
  `resolutionEngine.maintenance.env` so container environments never receive
  duplicate or conflicting entries. When upgrading to chart `0.0.3-pre-release-41`
  or newer, any existing values overlay that previously set
  `env.ESHU_PRODUCER_ACTIVATION_CONSUMER_ENABLED` (or a workload `env` override)
  must remove that raw env key and set
  `resolutionEngine.producerActivationConsumerEnabled: true` (or `false`)
  instead.

See [Collector Cutover Hygiene](collector-cutover-hygiene.md) for enabling this
flag alongside satellite collector cutovers.

Performance Impact Declaration: reducer lanes change queue claims from one
optional domain equality to an optional `ANY(text[])` allowlist over
`fact_work_items`. Expected cardinality is unchanged per lane. Stop threshold:
if claim duration for the same queue shape regresses by more than 10% or queue
age rises while workers are idle, profile the claim query and Postgres indexes
before increasing replicas.

No-Regression Evidence: focused reducer config, Postgres claim SQL, runtime
wiring, and Helm lane render tests passed on 2026-05-15, followed by the full
Go suite.

No-Observability-Change: lanes reuse existing reducer queue and runtime signals:
`reducer.batch_claim`, `eshu_dp_queue_claim_duration_seconds`,
`eshu_dp_reducer_queue_wait_seconds`, `eshu_dp_queue_depth`,
`eshu_dp_queue_oldest_age_seconds`, and `eshu_dp_reducer_executions_total`.

## Scanner Worker

`scannerWorker.enabled=true` renders a separate `eshu-scanner-worker`
Deployment for CPU-heavy and memory-heavy security analyzers. It selects one
claim-capable `scanner_worker` collector instance from
`scannerWorker.collectorInstances`, applies analyzer resource limits, emits
source facts only, and leaves user-facing vulnerability findings to reducers.

Defaults: disabled, one replica, `instanceId=scanner-worker-source`,
`analyzer=source_analysis`, `pollInterval=30s`, `claimLeaseTTL=5m`,
`heartbeatInterval=55s`, `cpuMillis=4000`, `memoryBytes=4294967296`,
`timeout=10m`, `maxInputBytes=2147483648`, `maxFiles=250000`, and
`maxFacts=50000`. Kubernetes defaults request `cpu=1`, `memory=2Gi` and limit
the pod at `cpu=4`, `memory=4Gi`.

The chart rejects scanner-worker rendering unless the workflow coordinator is
enabled with active claims:

- `workflowCoordinator.enabled=true`
- `workflowCoordinator.deploymentMode=active`
- `workflowCoordinator.claimsEnabled=true`

Use separate scanner-worker releases or values overlays when analyzer classes
need different CPU, memory, timeout, input-size, file-count, or fact-count
limits. Do not raise reducer resources to host SBOM generation, image
unpacking, source analysis, OS package extraction, secret scanning, license
scanning, or misconfiguration analysis.

Analyzer-specific target configuration lives in
`scannerWorker.collectorInstances[].configuration`. For
`analyzer=sbom_generation`, configure `sbom_targets[]` with a bounded
`scope_id`, runtime-local `root_path`, and optional `subject_digest`. The
scanner-worker pod reads repository manifests from that root and emits
`sbom.*` source facts only; reducers still own attachment and vulnerability
finding truth. Do not put private repository paths in public docs, metrics, or
failure payloads.

Observability Evidence: the Deployment exposes `/healthz`, `/readyz`,
`/metrics`, `/admin/status`, and optional private pprof through
`ESHU_PPROF_ADDR`. Scanner-worker metrics include queue wait, scan duration,
target count, result count, retry count, dead-letter count, CPU seconds, memory
bytes, and source facts emitted.

## Vulnerability Intelligence Collector

`vulnerabilityIntelligenceCollector.enabled=true` renders a separate
`eshu-vulnerability-intelligence-collector` Deployment that claims
`vulnerability_intelligence` work from the workflow coordinator. No in-tree
producer remains (eshu-hq/eshu#9999). The Eshu image stays the host and runs the
component-extension worker. A seed init container copies the collector binary
and manifest out of the digest-pinned
`ghcr.io/eshu-hq/eshu-collector-vulnerability-intelligence` release image, then
a reconcile init container grants, installs, and enables the component in a
pod-local registry. The collector fetches bounded CISA KEV, FIRST EPSS, NVD, and
OSV snapshots, or OSV targets derived from owned packages and installed evidence.

Defaults: disabled, one replica, `instanceId=vulnerability-intelligence-primary`,
`pollInterval=2s`, empty `claimLeaseTTL`/`heartbeatInterval` (worker defaults
apply), the v0.1.15 `seed.image`, grants for the eight `vulnerability.*` kinds the
manifest declares, one CISA KEV target in `config.targets`, and Kubernetes
defaults requesting `cpu=250m`, `memory=512Mi` and limiting the pod at
`cpu=1000m`, `memory=2Gi`. The extension host stops the collector when the
claim's first lease expires, so raise `claimLeaseTTL` for NVD windows and large
derived batches. See
[Set The Claim Lease](run-an-extracted-collector.md#set-the-claim-lease).

The chart rejects vulnerability-intelligence rendering unless:

- `workflowCoordinator.enabled=true`, `deploymentMode=active`, and
  `claimsEnabled=true`.
- `vulnerabilityIntelligenceCollector.collectorInstances` contains a
  `vulnerability_intelligence` instance whose `instance_id` matches
  `vulnerabilityIntelligenceCollector.instanceId`.
- `workflowCoordinator.collectorInstances` contains an enabled,
  claim-driven `vulnerability_intelligence` instance.
- `seed.image` is pinned by digest alone. A tag is refused.
- `componentExtensionCollector.trustMode=allowlist`, its `allowIds` lists
  `componentId`, and its `allowPublishers` lists `eshu-hq`.
- `config.targets` lists every `scope_id` the coordinator's matching instance
  plans. The coordinator plans from `workflowCoordinator.collectorInstances`, and
  the worker serves from `config`, so a target only the coordinator holds would
  fail its claims as `unknown_scope`.
- `config` covers each derive section the coordinator enables. When
  `derive_from_owned_packages` or `derive_from_installed_evidence` is on there,
  `config` must enable derived `osv` targets, and the union of its enabled derive
  sections must list every ecosystem the coordinator's section plans. A blank
  list on the coordinator means `npm` for that section. The satellite defaults
  only an empty union to `npm`, so list ecosystems explicitly.
- The coordinator's matching instance plans no scope the satellite release
  cannot resolve: `derive_from_owned_packages.slot_scopes`,
  `derive_from_findings` (served only by satellite v0.1.5 or later when the
  worker config enables the findings section; the gate still refuses it
  against a pre-v0.1.5 pin), and `derive_nvd_rolling_windows` with two NVD
  modified-window targets. A single-anchor rolling-window plan renders: the
  window release resolves `_window` scopes from the anchor.
- `instanceId` is a lowercase DNS label of at most 53 characters, because it names
  the init containers.
- `claimLeaseTTL` and `heartbeatInterval` are positive durations, and the
  heartbeat is shorter than the lease. The check reads this block's values and
  the worker's defaults (60s and 20s), because this worker never reads
  `componentExtensionCollector.claimLeaseTTL` or `.heartbeatInterval`.
- `config` and `process` hold no key or value that looks like a credential. That
  covers each `process.env` entry, because the activation file is a ConfigMap.
- `componentExtensionCollector.coreVersion` is set, unless `image.tag` is a
  release inside the satellite's `compatibleCore` range.

The chart writes `collector_instance_id` into the activation from `instanceId`,
because the collector ends a claim as terminal `invalid_config` without it.

The v0.1.15 manifest declares `compatibleCore: ">=0.0.5 <0.2.0"`. With no
`coreVersion` value the reconcile init container checks the version built
into the image, so the chart renders with `coreVersion` unset when
`image.tag` is a release inside that range — the default `image.tag`,
`0.1.0`, qualifies (eshu-hq/eshu#9268). A release below the range, a
prerelease, or a commit-SHA tag (not a semantic version) still requires an
explicit `coreVersion`, or install refuses it and the pod stays in
`Init:Error`. These values pass:

- `dev`, which skips the range check. The reference deployment uses it. It skips
  nothing else, so it does not show that the image can host this satellite. Use
  it with an image you have run this satellite on.
- A version inside the range, such as `0.1.0`, when `image.tag` is a release in
  that range.

When `coreVersion` is set, the chart passes it through unchecked. It cannot
compare it with the image or the manifest, so a value outside the range
still renders and stops the pod in `Init:Error` with
`component is incompatible with Eshu core`.

Source targets are bounded by design: only explicit CVE IDs, source-level
snapshots (CISA KEV, FIRST EPSS), OSV package-version queries, NVD modified
windows, or OSV targets derived from owned packages and installed evidence are
accepted. Credentials such as
NVD API keys are named by `api_key_env` in `config.targets` and provided to the
pod through `vulnerabilityIntelligenceCollector.extraEnv` Secret references;
the collector process inherits the worker's environment. Never embed tokens in
chart values.

Observability Evidence: the Deployment exposes `/healthz`, `/readyz`,
`/metrics`, and `/admin/status`. The extension host, not the collector process,
reports each claim on the `eshu_dp_component_extension_*` family:
`results_total` (by `state` and `failure_class`, so `unknown_scope` shows here),
`status_records_total`, `reported_facts_total`, `reported_warnings_total`,
`source_latency_seconds`, and `retry_after_seconds`. The shared claim loop adds
`eshu_dp_workflow_claim_wait_seconds`, `eshu_dp_workflow_claim_retries_total`,
`eshu_dp_workflow_claim_attempt_budget_exhausted_total`,
`eshu_dp_workflow_claim_provider_throttle_total`, and
`eshu_dp_workflow_claim_facts_emitted_total`. Source-state writes count on
`eshu_dp_vulnerability_source_state_stale_writes_skipped_total` and
`eshu_dp_vulnerability_source_state_write_failures_total`. Producer grants count
on `eshu_dp_component_producer_grant_decisions_total`.

## Repository Sync

`repoSync` controls how the ingester discovers repositories.

Defaults: enabled, bootstrap on, `initialDelaySeconds=0`,
`intervalSeconds=900`, `source.mode=githubOrg`, `source.githubOrg=eshu-hq`,
`source.cloneDepth=1`, `source.limit=4000`, and `auth.method=githubApp`.

`repoSync.source.rules` renders to `ESHU_REPOSITORY_RULES_JSON`. SSH auth is
valid only for `explicit` or `filesystem` source modes, not `githubOrg`.

`source.mode=gitlabGroup` discovers one GitLab group including subgroups
(`source.gitlabGroup`, required) with token auth only
(`auth.method=token`); `source.gitlabHost` renders `ESHU_GITLAB_HOST` when
chart-set for a self-managed host, otherwise the `gitlab.com` default
applies.

`ingester.scipWorkers` defaults to `4` and renders `SCIP_WORKERS` for the
ingester. `SCIP_WORKERS` is only a concurrency cap: SCIP language/package-root
indexing still requires an explicit `SCIP_INDEXER=1`, `true`, `yes`, or `on`
environment override. When SCIP is enabled, the default cap keeps indexer
processes concurrent while bounding them across concurrent repository snapshots.
`SCIP_WORKERS=1` remains the explicit serial fallback for memory-constrained
deployments.

Set `ingester.replicas` above `1` to run charted horizontal ingesters. The
chart maps `ESHU_REPO_SHARD_COUNT` to the replica count and maps
`ESHU_REPO_SHARD_INDEX` from the StatefulSet
`apps.kubernetes.io/pod-index` label, so operators must not set either shard
env var manually in global or ingester-specific `env`. Horizontal ingesters
require Kubernetes `1.32` or newer because the chart relies on the stable
StatefulSet pod-index label.

Horizontal ingesters require the default StatefulSet `volumeClaimTemplates`
workspace shape so each shard owns a distinct repository cache. The chart
rejects `ingester.persistence.existingClaim` when `ingester.replicas > 1`
because a shared PVC would let multiple shards mutate one checkout tree.

The ingester's deferred relationship-maintenance hook is fleet-safe under
multi-replica sharding: each shard records its local batch drain in the
Postgres `deferred_maintenance_barriers` epoch, only the shard that completes
the epoch runs global backfill and `deployment_mapping` reopen, and the
maintenance transaction takes an exclusive advisory lock that blocks
next-cycle source commits until maintenance commits or rolls back. Let a
barrier epoch complete before changing `ingester.replicas`; shard-count changes
while an epoch is open fail closed to protect graph truth.

## Standalone `eshu-api` (`extractedApi`) Pools, Role Grants, and Drain

Standalone `eshu-api` (`extractedApi.enabled=true`, default `true`) serves
`/api/*`, `/health`, `/readyz`, and `/metrics` beside headless `core-api`
(`api.headless=true`, default `true`, which runs `/usr/local/bin/eshu-core-api`
with Postgres and telemetry only, liveness on `/health`, zero Neo4j
credentials, no `:8080` API Service, and an optional `:8089` CommitClaimFacts
listener via `api.commitListener`).

### Cohesive 3+1 Postgres Pools & Role Grants

| Key | Default | Renders / Effect |
| --- | --- | --- |
| `extractedApi.postgres.secretName` | `""` | Shared Secret for `read`, `authWrite`, `adminWrite` (and `auditWrite` when enabled) |
| `extractedApi.postgres.read.{secretName,key,maxConns}` | `""` / `read-dsn` / `12` (4..124) | `ESHU_API_READ_DSN` (`secretKeyRef`) + `ESHU_API_READ_MAX_CONNS` |
| `extractedApi.postgres.authWrite.{secretName,key,maxConns}` | `""` / `auth-write-dsn` / `6` (2..124) | `ESHU_API_AUTH_WRITE_DSN` + `ESHU_API_AUTH_WRITE_MAX_CONNS` |
| `extractedApi.postgres.adminWrite.{secretName,key,maxConns}` | `""` / `admin-write-dsn` / `4` (2..124) | `ESHU_API_ADMIN_WRITE_DSN` + `ESHU_API_ADMIN_WRITE_MAX_CONNS` |
| `extractedApi.postgres.auditWrite.{enabled,secretName,key,maxConns}` | `false` / `""` / `audit-write-dsn` / `2` (2..124) | Optional 4th audit-isolation pool (`ESHU_API_AUDIT_WRITE_*`) |
| `extractedApi.graphRead.{enabled,uri,database,maxConns,auth}` | `false` / `""` / `neo4j` / `4` (1..4) | `ESHU_API_GRAPH_READ_*` (requires effective `ESHU_GRAPH_BACKEND=neo4j`) |
| `extractedApi.unifiedAuth` | `false` | `ESHU_API_UNIFIED_AUTH="true"` (requires `authWrite` pool; audit appends ride `authWrite` or optional `auditWrite`) |
| `extractedApi.roleGrants.enabled` | `false` | Renders `ConfigMap`/`Job` applying verbatim SQL (`helm/eshu/files/api-role-grants/*.sql`) at hook weight `-5` / ArgoCD syncWave `-5` |

- `*_MAX_CONNS` is emitted strictly when the matching `*_DSN` is configured.
  Summed `maxConns` across configured pools must not exceed `124`, and no two
  pools may share a `(secretName, key)` login identity.
- Setting retired `extractedApi.coreBaseURL`, any `^ESHU_API_[A-Z0-9_]+_COMPUTE$`
  flag, or any retired per-lane `ESHU_API_*_{DSN,MAX_CONNS}` variable fails
  render closed. `ESHU_API_UNIFIED_AUTH` is not a compute flag and remains
  supported.
- Out-of-band SQL provisioning: `scripts/render-api-role-grants.sh` emits the
  exact 360-statement 3-role SQL (or 361-statement 4-role SQL with
  `--audit-isolation`) for `psql -v ON_ERROR_STOP=1`.

### Graceful Drain

`eshu-api` drains on SIGTERM so in-flight requests and ledger keys finish
before the pod exits (Refs eshu-hq/eshu-deploy#58, `#88`; binary side
eshu-hq/eshu-api#507).

| Key | Default | Renders |
| --- | --- | --- |
| `extractedApi.drain.readinessDelaySeconds` | `5` (0..60) | `ESHU_API_DRAIN_READINESS_DELAY="5s"` |
| `extractedApi.drain.budgetSeconds` | `60` (57..600; **>= 387 with `adminWrite`**) | `ESHU_API_DRAIN_BUDGET="60s"` |
| `extractedApi.terminationGracePeriodSeconds` | `null` (derived) | pod `terminationGracePeriodSeconds` |
| `extractedApi.podDisruptionBudget.maxUnavailable` | `1` | `PodDisruptionBudget/eshu-extracted-api` |

Whenever `ESHU_API_ADMIN_WRITE_DSN` is wired (via `extractedApi.postgres` or
`extractedApi.extraEnv`), `eshu-api` raises its boot-enforced drain floor from
`57s` to **`387s`** (`10s` read + `375s` long admin write + `2s` finalize).
The chart fails render closed if `budgetSeconds < 387` with `adminWrite`
configured — set `extractedApi.drain.budgetSeconds: 390` (deriving
`terminationGracePeriodSeconds: 420`).

Drain values are integer seconds, not Go duration strings, because Helm cannot
do arithmetic on a duration. The bounds mirror the binary, so a bad value fails
`helm template` instead of refusing the pod's boot.

On SIGTERM the binary flips `/readyz` to 503 `draining`, waits the readiness
delay so endpoint removal propagates, then drains for up to the budget. The
kubelet SIGKILLs the pod when the grace period runs out, so the chart derives

```text
terminationGracePeriodSeconds = readinessDelaySeconds + budgetSeconds + 25
```

where 25 is 5 s forced settle, 5 s pool close, and 15 s margin. That is `90` at
the defaults. Leave `terminationGracePeriodSeconds` unset to derive it, or set
it higher to add margin. A value below the minimum fails the render with `below
the <n> s drain minimum`.

The chart always pins both drain env vars, even at the defaults, so the grace
period is computed from what the pod runs and not from a binary default. Setting
`ESHU_API_DRAIN_READINESS_DELAY` or `ESHU_API_DRAIN_BUDGET` in `env`,
`extractedApi.env`, or `extractedApi.extraEnv` fails the render when
`extractedApi.enabled=true`; set them through `extractedApi.drain` instead.

**PodDisruptionBudget.** The budget uses `maxUnavailable: 1`, not
`minAvailable: 1`. At the default single replica `minAvailable: 1` allows zero
voluntary evictions, so a node drain never completes and invites a force-delete
that skips the drain. `unhealthyPodEvictionPolicy: AlwaysAllow` lets a node
drain evict pods that are running but not Ready (for example while Postgres
pools or readiness checks are recovering). At one replica the budget is a
no-op: the drain and the grace period protect the ledger keys, and the budget
only bounds concurrent voluntary evictions at two or more replicas. Run
`replicas >= 2` for real availability during a node drain.
`unhealthyPodEvictionPolicy` is GA in Kubernetes 1.31 (beta and on by default
since 1.27); on an older cluster the API server drops or rejects the field, so
check the cluster version before upgrading to this chart version.

**No `preStop` sleep.** The chart deliberately sets no `lifecycle.preStop`.
The in-process readiness delay covers the same endpoint-propagation window,
counts against the grace period the same way, and tells the process it is
draining (it flips `/readyz` and logs `eshu-api drain started` immediately). The
native `sleep` action is GA only in Kubernetes 1.34 and the chart declares no
`kubeVersion` floor, and a sleep plus a non-zero delay would wait twice. Raise
`drain.readinessDelaySeconds` (up to 60) to cover slow load-balancer
deregistration. This satisfies the `preStop` draining item in eshu-api ADR-0002
by an equivalent mechanism.

**What bypasses the drain.** `kubectl delete --grace-period=<n>` with a value
below the derived minimum, `kubectl delete --force`, an OOM kill, and node loss
all skip or cut short the drain regardless of these values.

## Workload PodDisruptionBudgets

All chart workload PodDisruptionBudgets (`pdb.yaml`,
`pdb-component-extension-collector.yaml`, and `pdb-component-activation.yaml`)
share `podDisruptionBudget.maxUnavailable` (default `1`; integer `>= 1`) and
set `unhealthyPodEvictionPolicy: AlwaysAllow` (Refs eshu-hq/eshu-deploy#59).
`extractedApi` keeps its own `extractedApi.podDisruptionBudget.maxUnavailable`
documented above.

| Key | Default | Renders |
| --- | --- | --- |
| `podDisruptionBudget.maxUnavailable` | `1` (`>= 1`) | `spec.maxUnavailable` on all non-`extractedApi` `PodDisruptionBudget` manifests |

The chart uses `maxUnavailable: 1`, not `minAvailable: 1`. At the default
single replica, `minAvailable: 1` allows zero voluntary evictions and blocks
node drains until the workload is scaled up or force-deleted. With
`maxUnavailable: 1`, a single-replica PDB is a no-op during voluntary drains
and bounds concurrent voluntary evictions once you run `replicas >= 2`.
`unhealthyPodEvictionPolicy: AlwaysAllow` allows a node drain to evict pods
that are running but not Ready. `unhealthyPodEvictionPolicy` is GA in
Kubernetes 1.31 (beta and on by default since 1.27); on an older cluster the
API server drops or rejects the field, so check the cluster version before
upgrading to this chart version. When upgrading from `<= 0.0.3-pre-release-41`
with `helm upgrade --reuse-values`, pass
`--set podDisruptionBudget.maxUnavailable=1` or use `--reset-then-reuse-values`
so the required `podDisruptionBudget` block is present.

## Webhook Satellite

Set `webhookSatellite.enabled=true` (default `false`) to deploy the extracted
stateless `eshu-webhook` provider edge (Refs `eshu-hq/eshu-deploy#35`,
`eshu-hq/eshu-deploy#36`, `eshu-hq/eshu-webhook#33`). Leaving
`webhookSatellite.enabled=false` keeps default renders unchanged. The retired
in-tree webhook intake has been removed from the chart.

| Key | Default | Purpose |
| --- | --- | --- |
| `webhookSatellite.enabled` | `false` | Opt-in switch for the extracted `eshu-webhook` Deployment, Service, ServiceAccount, NetworkPolicy, PDB, and ServiceMonitor. |
| `webhookSatellite.image` | `ghcr.io/eshu-hq/eshu-webhook:v0.2.0@sha256:...` | Distroless image repository, tag, and optional `sha256` digest pin. |
| `webhookSatellite.serviceAccount.create` | `true` | Creates a dedicated `<release>-webhook-satellite` ServiceAccount. When `false`, `serviceAccount.name` is required. |
| `webhookSatellite.serviceAccount.automountServiceAccountToken` | `false` | Rendered explicitly as a boolean on both the ServiceAccount and the Pod spec so the public webhook edge never mounts Kubernetes API tokens by default. |
| `webhookSatellite.intake.url` | `""` | Core intake base URL (`ESHU_WEBHOOK_INTAKE_URL`). Required when enabled. |
| `webhookSatellite.intake.secretName` | `""` | Dedicated Secret carrying the intake bearer token (`ESHU_WEBHOOK_INTAKE_TOKEN`). Required when enabled; fails closed if unset or set to `apiAuth.secretName` (`eshu-api-auth`). |
| `webhookSatellite.intake.secretKey` | `intake-token` | Key inside `webhookSatellite.intake.secretName`. Required non-empty when enabled. |

**Image version note.** `v0.2.0` is the published launch pin. It includes
`/metrics` scraping (`eshu-hq/eshu-webhook#37`) and `gcpFreshness.oidc`
(`eshu-hq/eshu-webhook#51`), which postdated the `v0.1.0` baseline pin, so no
override is needed for either feature.

**Upgrade compatibility.** Upgrading from `<= 0.0.3-pre-release-42` with
`helm upgrade --reuse-values` safely keeps `webhookSatellite` disabled when the
block is absent from the previous release values. Enabling `webhookSatellite`
during such an upgrade requires `--reset-then-reuse-values` so the chart
defaults under `webhookSatellite` are populated.

**Security and isolation.** The Deployment runs the distroless `eshu-webhook`
container with `runAsNonRoot: true`, `runAsUser: 65532`, `runAsGroup: 65532`,
`readOnlyRootFilesystem: true`, `allowPrivilegeEscalation: false`,
`capabilities.drop: [ALL]`, and `seccompProfile.type: RuntimeDefault`.
Provider secrets (`github`, `gitlab`, `bitbucket`, `awsFreshness`,
`gcpFreshness`, `pagerDuty`, `jira`) mount via `secretKeyRef`, and
`webhookSatellite.gcpFreshness.oidc` renders `ESHU_GCP_FRESHNESS_OIDC_AUDIENCE`
and `ESHU_GCP_FRESHNESS_OIDC_ALLOWED_SA`. Liveness probes `GET /healthz` and
readiness probes `GET /readyz` on port `http` (`8080`). Its
`PodDisruptionBudget` follows the shared `podDisruptionBudget.maxUnavailable`
and `unhealthyPodEvictionPolicy: AlwaysAllow` contract.

**In-cluster `/metrics` scraping.** `service-webhook-satellite.yaml` exposes
port `http` (`8080`) on a `ClusterIP` Service only; no `Ingress` or `HTTPRoute`
exposes `/metrics`. When `observability.prometheus.enabled=true` and
`observability.prometheus.serviceMonitor.enabled=true`, `servicemonitor.yaml`
renders `ServiceMonitor/<release>-webhook-satellite-metrics` scraping
`path: /metrics` on `port: http` using the shared `interval`, `scrapeTimeout`,
and `labels` values.

## SSM Host Inventory Freshness (`ssmHostInventory`)

`ssmHostInventory` configures the freshness bounds enforced by Eshu when
materializing and querying AWS SSM host inventory views (Refs
`eshu-hq/eshu-deploy#80`, `eshu-hq/eshu#12453`). The chart renders all three
variables onto standalone `eshu-api` (`eshu-extracted-api`), MCP server
(`eshu-mcp-server`), and every resolution-engine Deployment (single Deployment,
per-lane worker Deployments, and the singleton maintenance Deployment).
Headless `core-api` serves no query routes and does not receive these variables.

| Key | Default | Renders |
| --- | --- | --- |
| `ssmHostInventory.maxCaptureAge` | `"24h"` | `ESHU_SSM_HOST_MAX_CAPTURE_AGE` |
| `ssmHostInventory.maxCrossTypeSkew` | `"1h"` | `ESHU_SSM_HOST_MAX_CROSS_TYPE_SKEW` |
| `ssmHostInventory.maxPlatformObservationAge` | `"72h"` | `ESHU_SSM_HOST_MAX_PLATFORM_OBSERVATION_AGE` |

**Validation and invariants.** All three values must be strictly positive Go
durations (`time.ParseDuration` syntax such as `"24h"`, `"1h30m"`, `"90m"`;
empty, zero, negative, and malformed values fail closed), and
`ssmHostInventory.maxCrossTypeSkew` must be less than or equal to
`ssmHostInventory.maxCaptureAge` (`maxCrossTypeSkew <= maxCaptureAge`, enforced
across units in `templates/validate.yaml` even under
`--skip-schema-validation`). Setting `ESHU_SSM_HOST_MAX_CAPTURE_AGE`,
`ESHU_SSM_HOST_MAX_CROSS_TYPE_SKEW`, or
`ESHU_SSM_HOST_MAX_PLATFORM_OBSERVATION_AGE` directly in `env`,
`api.{env,extraEnv}`, `mcpServer.{env,extraEnv}`, or
`resolutionEngine.{env,lanes[].env,maintenance.env}` fails the render so chart
values stay the single source of truth.

**Upgrade compatibility.** When upgrading from `<= 0.0.3-pre-release-52` with
`helm upgrade --reuse-values`, use `--reset-then-reuse-values` (or pass
`ssmHostInventory.{maxCaptureAge,maxCrossTypeSkew,maxPlatformObservationAge}`
explicitly) so the required `ssmHostInventory` block is merged from the new
chart defaults instead of failing validation.
