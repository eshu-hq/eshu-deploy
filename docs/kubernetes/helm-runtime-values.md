# Helm Runtime Values

Use this page for values owned by core steady-state runtime behavior: schema
bootstrap, global env, connection tuning, reducer lanes, repository sync,
standalone `eshu-api`, workload PodDisruptionBudgets, and SSM host inventory
freshness. For optional worker, vulnerability-intelligence collector, and
webhook-satellite runtime details, see
[Collector Runtime Values](helm-collector-runtime-values.md).

## Schema Bootstrap

`schemaBootstrap.enabled=true` renders one Job that runs
`/usr/local/bin/eshu-bootstrap-data-plane`. With
`schemaBootstrap.useHelmHooks=true`, it runs before install and upgrade
workloads.

Defaults: enabled, Helm hooks on, `backoffLimit=1`,
`activeDeadlineSeconds=3600`, `ttlSecondsAfterFinished=86400`, empty service
account and annotations, and `100m/128Mi` requests with `1000m/1Gi` limits.

Do not combine Helm hooks with chart-managed NornicDB (not supported for
deployment; deprecated, disposable non-production experiments / legacy
migration-off-NornicDB only). Hooks run before normal chart resources exist, so
the NornicDB Service is unavailable. Use external Neo4j for supported
deployments; for disposable NornicDB experiments, deploy NornicDB outside the
release first, or set `schemaBootstrap.useHelmHooks=false` and order the Job
outside Helm.

For retained legacy/non-production NornicDB graphs where graph schema objects
already exist but the Postgres `graph_schema_applications` marker is empty,
bootstrap automatically inspects existing constraints and indexes, records the
compatible schema fingerprint, and skips live DDL. Brand-new installs still
create schema because inspection finds missing objects. Set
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

`ingester.gitSatellite` (default `enabled: true`) seeds the digest-pinned
`ghcr.io/eshu-hq/eshu-collector-git` satellite (`v0.3.0`, adding OpenTofu
`.tofu`/`.tofu.json`/`.tf.json`, `ephemeral`, `_wo`/sensitive redaction,
`lifecycle.enabled`, and modern remote backend declarations) inside the single
ingester StatefulSet pod via a `git-satellite-seed` init container (ordered
after `workspace-setup`, sharing `/data` and `/tmp` under nonroot
`initContainerSecurityContext`) and injects
`ESHU_COLLECTOR_GIT_SATELLITE_BINARY` from `ingester.gitSatellite.binaryPath`
(default `/data/.eshu/collector-git/collector`). Non-digest-pinned images fail
closed. Set `ingester.gitSatellite.enabled=false` (for air-gapped or
bundled-only images) to omit `git-satellite-seed` and fall back to the
image-bundled `/usr/local/bin/eshu-collector-git-satellite`. For pairing this
with the `eshu-collector-terraform-state v0.2.0` remote state collector across
S3, GCS, AzureRM, and HCP Terraform/TFE backends, see
[Terraform And OpenTofu Remote State Collector Setup](terraform-state-collector-setup.md).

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
