# Helm Collector And Webhook Values

Use this page for optional collectors, workflow coordination, and webhook
intake. Runtime ownership lives in
[Collector Runtime Services](https://github.com/eshu-hq/eshu/blob/main/docs/public/deployment/service-runtimes-collectors.md).

## Runtime Blocks

| Block | Runtime | Work source | Default |
| --- | --- | --- | --- |
| `workflowClaimPlane` | Extracted `eshu-workflow` claim plane (`/claim-plane`) | `/workflow.v1/*` claim-plane API over its own dedicated Postgres database (ADR-0001) | disabled |
| `workflowCoordinator` | Extracted `eshu-workflow` workflow coordinator (`/workflow-coordinator`) | collector instance config and claim scheduling over HTTP to `workflowClaimPlane` | disabled |
| `derivedPlanner` | Core derived-target planner (`/usr/local/bin/eshu-derived-planner`) | core-Postgres derived planning (vulnerability, reachability, package registry, tfstate, security alerts, extension activations) admitted via `workflow.v1` | disabled |
| `webhookSatellite` | Extracted `eshu-webhook` provider edge | GitHub, GitLab, Bitbucket, AWS, GCP, PagerDuty, and Jira webhook deliveries forwarded to core intake; see [Webhook Satellite](helm-collector-runtime-values.md#webhook-satellite) | disabled |
| `lokiCollector` | Satellite-backed Loki collector (`eshu-collector-component-extension` host + `eshu-collector-loki` seed) | workflow claims | disabled |
| `tempoCollector` | Satellite-backed Tempo collector (`eshu-collector-component-extension` host + `eshu-collector-tempo` seed) | workflow claims | disabled |
| `vulnerabilityIntelligenceCollector` | Satellite-backed vulnerability-intelligence collector (`eshu-collector-component-extension` host + `eshu-collector-vulnerability-intelligence` seed) | workflow claims | disabled |
| `componentExtensionCollector` | Component extension collector host (`/usr/local/bin/eshu-collector-component-extension`) | component-registry claims (`activations` or mounted registry) | disabled |

Claim-driven collectors require active workflow coordination. Community
extension collectors must also pass the
[Hosted Extension Operator Policy](https://github.com/eshu-hq/eshu/blob/main/docs/public/operate/hosted-extension-policy.md):
the chart can run the component extension host, but the full hosted-extension
policy document remains operator-owned. Use `componentExtensionCollector`
values for the mounted registry path, trust allowlist, and extension egress
policy JSON that both the workflow coordinator and worker must share.

## Retired In-Tree Monolith Collector Blocks

The following 16 legacy top-level keys were retired from the chart after their
in-tree monolith binaries were removed from `ghcr.io/eshu-hq/eshu`:
`awsCloudCollector`, `cicdRunCollector`, `confluenceCollector`,
`gcpCloudCollector`, `grafanaCollector`, `jiraCollector`,
`kubernetesLiveCollector`, `ociRegistryCollector`, `packageRegistryCollector`,
`pagerDutyCollector`, `prometheusMimirCollector`, `sbomAttestationCollector`,
`scannerWorker`, `securityAlertCollector`, `terraformStateCollector`, and
`vaultLiveCollector`.

- Leaving any of these keys unset or set to `enabled: false` (including legacy
  subfields from existing values files) renders cleanly with zero workloads for
  upgrade compatibility.
- Setting `<key>.enabled=true` fails closed at render time and directs you to
  configure digest-pinned satellite activations under
  `componentExtensionCollector.activations` (see
  [Run An Extracted Collector](run-an-extracted-collector.md) and
  `helm/eshu/ci/scanner-activations.values.yaml` for scanner workers).

## Claim-Driven Contract

`lokiCollector`, `tempoCollector`, and `vulnerabilityIntelligenceCollector`
require:

- `workflowCoordinator.enabled=true`
- `workflowCoordinator.deploymentMode=active`
- `workflowCoordinator.claimsEnabled=true`
- `workflowCoordinator.collectorInstances` with an enabled claim-driven
  instance for that collector kind
- `<collector>.collectorInstances` with a matching enabled claim-driven
  instance
- non-empty `<collector>.instanceId`

The coordinator runs the extracted `eshu-workflow` satellite image
(`/workflow-coordinator`) and receives its normalized instance list at
`/config/instances.json` (rendered from `workflowCoordinator.collectorInstances`
in static mode, or exported by `eshu component export-instances` during init in
component-extension mode). It speaks exclusively over HTTP to
`WORKFLOW_COORDINATOR_CLAIM_PLANE_URL` (defaulting to the in-chart
`workflowClaimPlane` Service when `workflowClaimPlane.enabled=true`) with no
direct Postgres or Neo4j handle, so `workflowCoordinator.connectionTuning` is
removed and the satellite intentionally scopes its environment to
`WORKFLOW_COORDINATOR_CLAIM_PLANE_URL`, `workflowCoordinator.env`, and
`workflowCoordinator.extraEnv` rather than inheriting global `.Values.env`.
Each claim-driven collector receives `ESHU_WORKFLOW_CLAIM_PLANE_URL` pointing
to the same claim plane, plus its own `ESHU_COLLECTOR_INSTANCES_JSON`; keep the
selected `instanceId` aligned with that list.

`componentExtensionCollector` is also claim-driven, but its instance source is
the trusted component registry mounted at `componentHome`, not a static
collector instance list. When it is enabled, the chart passes the same
component home, trust settings, and `extensionEgressPolicyJSON` to the
workflow coordinator and the worker. Set `trustMode=allowlist` with `allowIds`
and `allowPublishers` values that each contain at least one non-empty CSV token,
so the rendered worker can trust at least one component activation. Mount the
same registry volume into both workloads with
`workflowCoordinator.extraVolumes` /
`workflowCoordinator.extraVolumeMounts` and
`componentExtensionCollector.extraVolumes` /
`componentExtensionCollector.extraVolumeMounts`.

To run extracted collectors from their own release images, fill
`componentExtensionCollector.activations` instead. The chart then renders one
worker per activation, seeds each from a digest-pinned image, and wires the
coordinator's registry itself, so the volume values above stay empty. See
[Run An Extracted Collector](run-an-extracted-collector.md).

## Collector Values

| Collector | Required when enabled | Notes |
| --- | --- | --- |
| Loki | `instanceId`, `collectorInstances` with a matching enabled claim-driven `loki` instance, `workflowCoordinator.collectorInstances` with an enabled claim-driven `loki` instance, digest-pinned `seed.image`, `componentId`/`componentVersion` matching the seeded manifest, `host.scope` matching the planned Loki scope | No in-tree producer remains: the host image runs the component-extension worker, seeded from `ghcr.io/eshu-hq/eshu-collector-loki` through init containers. Keep credentials in `extraEnv` Secret refs. See [Run An Extracted Collector](run-an-extracted-collector.md). |
| Tempo | `instanceId`, `collectorInstances` with a matching enabled claim-driven `tempo` instance, `workflowCoordinator.collectorInstances` with an enabled claim-driven `tempo` instance, digest-pinned `seed.image`, `componentId`/`componentVersion` matching the seeded manifest, `componentExtensionCollector.allowIds` carrying the component ID, `host.scope` matching the planned Tempo scope | No in-tree producer remains: the host image runs the component-extension worker, seeded from `ghcr.io/eshu-hq/eshu-collector-tempo` through init containers. Keep the activation `config.targets` in sync with the collector target and credentials in `extraEnv` Secret refs. See [Run An Extracted Collector](run-an-extracted-collector.md). |
| Vulnerability intelligence | `instanceId`, `collectorInstances` with a `vulnerability_intelligence` instance matching `instanceId`, `workflowCoordinator.collectorInstances` with an enabled claim-driven `vulnerability_intelligence` instance, digest-pinned `seed.image`, `componentId`/`componentVersion` matching the seeded manifest, `componentExtensionCollector.trustMode=allowlist` with `allowIds` carrying the component ID and `allowPublishers` carrying `eshu-hq`, `config.targets` listing every scope the coordinator plans | No in-tree producer remains: the host image runs the component-extension worker, seeded from `ghcr.io/eshu-hq/eshu-collector-vulnerability-intelligence` through init containers that grant, install, and enable the component in a pod-local registry. Bounded source targets only (CISA KEV, FIRST EPSS, explicit NVD IDs or modified windows, OSV package-version queries, or derived owned-package targets). Name credentials with `api_key_env` and provide them through `extraEnv` Secret refs. See [Run An Extracted Collector](run-an-extracted-collector.md). |
| Component extension | `componentHome`, `trustMode=allowlist`, `allowIds` with at least one non-empty CSV token, `allowPublishers` with at least one non-empty CSV token, `extensionEgressPolicyJSON`, plus either `activations` entries or shared registry volume mounts for coordinator and worker | Runs verified claim-capable component activations through `/usr/local/bin/eshu-collector-component-extension`. Use `componentExtensionCollector.activations` for all other extracted collectors and scanners (AWS, GCP, Terraform state, Kubernetes live, Vault live, OCI registry, package registry, SBOM attestation, security alerts, CI/CD runs, Confluence, Jira, PagerDuty, Grafana, Prometheus/Mimir, and scanner workers). Keep provider credentials in private mounts or Secrets; reducers own graph truth. |

All optional collectors support `replicas`, `revisionHistoryLimit`, `resources`,
Postgres connection tuning, global pod labels/annotations, and global
scheduling values.

## Webhook Satellite

The extracted `eshu-webhook` satellite verifies provider credentials and forwards
refresh triggers to core intake (`webhookSatellite.intake.url` with a dedicated
`webhookSatellite.intake.secretName` Secret). It does not mount the repository
workspace PVC and does not connect to Postgres or the graph backend. See
[Webhook Satellite](helm-collector-runtime-values.md#webhook-satellite) for the full
security, intake, and `/metrics` contract.

Defaults: disabled, `maxBodyBytes=1048576`, empty `defaultBranch`, all
providers disabled, provider paths `/webhooks/github`, `/webhooks/gitlab`,
`/webhooks/bitbucket`, `/webhooks/aws/eventbridge`,
`/webhook/gcp-freshness`, `/webhooks/pagerduty`, and `/webhooks/jira`.

When enabled, `webhookSatellite.intake.url`, `webhookSatellite.intake.secretName`
(never `apiAuth.secretName`), and `webhookSatellite.intake.secretKey` are
required, and each enabled provider needs its Secret name (and key). PagerDuty
and Jira also require `scopeId`, matching the configured claim-driven collector
target allowed to receive the freshness wake-up. The chart renders a cluster-internal
`ClusterIP` Service (`<release>-webhook-satellite`) only; route only enabled
provider paths when exposing it through an operator-managed Ingress or Gateway.

`webhookSatellite.gcpFreshness` gates the GCP Cloud Asset Inventory (CAI)
change-feed intake route (`/webhook/gcp-freshness` by default). It is
default-off like every other provider and requires either `secretName` (the
shared push token, mounted read-only via `secretKeyRef`) or `oidc.enabled=true`
with both `oidc.audience` and `oidc.allowedServiceAccountEmail` once enabled.

Current auth posture: the route accepts two independent, fail-closed auth
paths — either is sufficient, and enabling one never weakens the other.

- **Shared bearer token** (`X-Eshu-GCP-Freshness-Token` or
  `Authorization: Bearer`), compared with a constant-time `hmac.Equal` check
  performed before the request body is read. Fails closed when no token is
  configured.
- **Pub/Sub push OIDC** (`webhookSatellite.gcpFreshness.oidc`): validates the
  Google-signed push token's signature against Google's public certs (via
  `google.golang.org/api/idtoken`), checks the `aud` claim against
  `oidc.audience`, and checks the token's `email` claim against
  `oidc.allowedServiceAccountEmail` with `email_verified=true`. Fails closed
  on any missing token, signature failure, audience mismatch, unverified
  email, or disallowed principal. Default-off (`oidc.enabled: false`); setting
  it renders `ESHU_GCP_FRESHNESS_OIDC_AUDIENCE` and
  `ESHU_GCP_FRESHNESS_OIDC_ALLOWED_SA` as plain env values (these are a
  reference audience URL and a service-account email, never secret
  material — no `secretKeyRef` is needed for them).

If neither path is configured, the route is not mounted at all (no
regression from the prior shared-token-only behavior). See
[GCP Change Feed Operator Setup](gcp-freshness-operator-setup.md) for the
end-to-end provisioning walkthrough, including when a push-forwarder is still
useful versus pointing a native push subscription directly at this route.

## Render Checks

Rendering fails for:

- any of the 16 retired monolith collector keys set to `enabled: true`
- inactive workflow coordination with claim-driven collectors or empty
  collector instance lists
- enabled `webhookSatellite` without dedicated intake settings, with
  `apiAuth.secretName` reuse, with shadowed intake env vars, with enabled
  webhook providers missing Secret/key values (or missing GCP auth when
  `gcpFreshness.enabled=true`), or with PagerDuty or Jira webhook providers
  missing `scopeId`
- `lokiCollector`, `tempoCollector`, or `vulnerabilityIntelligenceCollector`
  when the collector-local instance list does not contain a matching enabled
  claim-driven instance, when `workflowCoordinator.collectorInstances` does not
  contain an enabled claim-driven instance for that collector kind, when the
  satellite seed image is not digest-pinned, or when `host.scope` is absent
- `tempoCollector` when `componentId` is unlisted in
  `componentExtensionCollector.allowIds` or `seed.command` contains disallowed
  characters
- `vulnerabilityIntelligenceCollector` when
  `componentExtensionCollector.trustMode` is not `allowlist`, when
  `allowPublishers` omits `eshu-hq`, when
  `componentExtensionCollector.coreVersion` is empty while `image.tag` is not
  an in-range core release (`>=0.0.5 <0.2.0`, such as `0.1.0`), when
  `config.targets` or the derive sections in `config` do not cover what the
  coordinator plans, when the coordinator plans a scope the satellite cannot
  resolve (`slot_scopes`, `derive_from_findings` against a pre-v0.1.5 worker
  pin or without the worker findings section, or rolling NVD windows), when
  `instanceId` is not a DNS label, when the heartbeat is not shorter than the
  lease, or when `config` or `process` holds a credential-shaped key or value
- `componentExtensionCollector` when the workflow coordinator is not active
  with claims enabled, when `componentHome` is empty, when trust mode is not
  `allowlist`, when `extensionEgressPolicyJSON` is missing, or when the
  coordinator and worker do not both mount `componentHome` in legacy mount mode

## Related Docs

- [Helm Values](helm-values.md)
- [Runtime Values](helm-runtime-values.md)
- [Collector Runtime Values](helm-collector-runtime-values.md)
- [Run An Extracted Collector](run-an-extracted-collector.md)
- [Routing And Storage Values](helm-routing-and-storage-values.md)
- [AWS Cloud Collector IAM Policy And IRSA Setup](aws-collector-iam-policy.md)
- [Terraform And OpenTofu Remote State Collector Setup](terraform-state-collector-setup.md)
