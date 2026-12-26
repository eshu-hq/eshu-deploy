# Helm Collector And Satellite Runtime Values

Use this page for optional worker, extracted collector, and webhook-satellite
runtime values: `scannerWorker`, `vulnerabilityIntelligenceCollector`, and
`webhookSatellite`. For core steady-state runtime values (`schemaBootstrap`,
`env`, `resolutionEngine`, `repoSync`, `extractedApi`, `podDisruptionBudget`,
and `ssmHostInventory`), see [Helm Runtime Values](helm-runtime-values.md). For
high-level collector contracts and render checks, see
[Collector and Webhook Values](helm-collector-and-webhook-values.md).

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
