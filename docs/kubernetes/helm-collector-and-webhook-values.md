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
| `confluenceCollector` | Confluence collector | direct Confluence crawl scope | disabled |
| `ociRegistryCollector` | OCI registry collector | direct target list | disabled |
| `terraformStateCollector` | Terraform-state collector | workflow claims | disabled |
| `awsCloudCollector` | AWS cloud collector | workflow claims | disabled |
| `gcpCloudCollector` | GCP cloud collector | workflow claims | disabled |
| `packageRegistryCollector` | Package-registry collector | workflow claims | disabled |
| `sbomAttestationCollector` | SBOM-attestation collector | workflow claims | disabled |
| `securityAlertCollector` | Provider security-alert collector | workflow claims | disabled |
| `pagerDutyCollector` | PagerDuty incident-context collector | workflow claims | disabled |
| `jiraCollector` | Jira work-item collector | workflow claims | disabled |
| `vulnerabilityIntelligenceCollector` | Vulnerability-intelligence collector | workflow claims | disabled |
| `componentExtensionCollector` | Component extension collector host | component-registry claims | disabled |

Direct collectors render from their own enabled block and required target
values. Claim-driven collectors also require active workflow coordination.
Community extension collectors must also pass the
[Hosted Extension Operator Policy](https://github.com/eshu-hq/eshu/blob/main/docs/public/operate/hosted-extension-policy.md):
the chart can run the component extension host, but the full hosted-extension
policy document remains operator-owned. Use `componentExtensionCollector`
values for the mounted registry path, trust allowlist, and extension egress
policy JSON that both the workflow coordinator and worker must share.

## Claim-Driven Contract

Terraform-state, AWS cloud, GCP cloud, package-registry,
SBOM-attestation, provider
security-alert, PagerDuty, Jira, and vulnerability-intelligence collectors
require:

- `workflowCoordinator.enabled=true`
- `workflowCoordinator.deploymentMode=active`
- `workflowCoordinator.claimsEnabled=true`
- `workflowCoordinator.collectorInstances` with at least one instance
- `<collector>.collectorInstances` with at least one instance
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
| Confluence | `baseUrl`, credentials Secret, exactly one of `spaceId`, `spaceIds`, `rootPageId` | Read-only direct crawler. |
| OCI registry | at least one target with `provider` and `repository` | Use target env fields or `extraEnv` Secret refs for credentials. |
| Terraform state | `instanceId`, `collectorInstances`, redaction Secret, redaction key key, `redaction.rulesetVersion` | Redaction env is mandatory. See [Terraform State Collector](https://github.com/eshu-hq/eshu/blob/main/docs/public/services/collector-terraform-state.md). |
| AWS cloud | `instanceId`, `collectorInstances` | Use `serviceAccount.*` for IRSA; see [AWS Cloud Collector IAM Policy And IRSA Setup](aws-collector-iam-policy.md) for the 114-action read-only IAM policy, security exclusions, and graceful `AccessDenied` degradation. Redaction Secret is optional in Helm but required by the binary when `ecs` is enabled in `allowed_services`. See [AWS Cloud Collector](https://github.com/eshu-hq/eshu/blob/main/docs/public/services/collector-aws-cloud.md). |
| GCP cloud | `instanceId`, `collectorInstances` with a matching enabled `gcp` instance, `live_collection_enabled=true`, at least one enabled scope with `credential_ref`, and redaction Secret/key | Uses `serviceAccount.*` for Workload Identity annotations. Helm mounts redaction material as a read-only Secret file and starts `-mode claimed-live`; credential values must stay out of values. |
| Azure cloud | POC-retired to the `eshu-collector-azure-cloud` satellite: no chart block, no values, no in-tree binary. | The satellite is live-unproven and gated; core retains the fact kinds, reducer admission, and read surfaces as contract only. |
| Package registry | `instanceId`, `collectorInstances` | Claim-driven package metadata fetch. |
| SBOM attestation | `instanceId`, `collectorInstances` with a `sbom_attestation` instance matching `instanceId`, `workflowCoordinator.collectorInstances` with an enabled claim-driven `sbom_attestation` instance | Fetches configured HTTP(S) SBOM documents or OCI referrer blobs and emits typed source facts. Attachment, subject mismatch, parse warnings, and verification status are reducer/read-surface concerns. |
| Security alert | `instanceId`, `collectorInstances` with a `security_alert` instance matching `instanceId`, `workflowCoordinator.collectorInstances` with an enabled claim-driven `security_alert` instance | Fetches bounded GitHub Dependabot repository alert pages and emits only `security_alert.repository_alert` source facts. Target `token_env` values must resolve from `extraEnv` Secret refs; any `api_base_url` override must use HTTPS; repository names and tokens should stay out of public values files. |
| PagerDuty | `instanceId`, `collectorInstances` with a `pagerduty` instance matching `instanceId`, `workflowCoordinator.collectorInstances` with an enabled claim-driven `pagerduty` instance | Fetches bounded PagerDuty incidents, log entries, related change events, and optional live service/integration config facts. Target `token_env` values must resolve from `extraEnv` Secret refs; any `api_base_url` override must use HTTPS; incident titles, service names, integration names, routing keys, PagerDuty URLs, and tokens should stay out of public values files. |
| Jira | `instanceId`, `collectorInstances` with a `jira` instance matching `instanceId`, `workflowCoordinator.collectorInstances` with an enabled claim-driven `jira` instance | Polling-only mode enables `jiraCollector` and passes `token_env` plus optional `email_env` through `extraEnv` Secret refs. Webhook-enabled mode also enables `webhookSatellite.jira` with a matching `scopeId`; webhooks are freshness triggers only and polling remains the recovery path. |
| Vulnerability intelligence | `instanceId`, `collectorInstances` with a `vulnerability_intelligence` instance matching `instanceId`, `workflowCoordinator.collectorInstances` with an enabled claim-driven `vulnerability_intelligence` instance, digest-pinned `seed.image`, `componentId`/`componentVersion` matching the seeded manifest, `componentExtensionCollector.trustMode=allowlist` with `allowIds` carrying the component ID and `allowPublishers` carrying `eshu-hq`, `config.targets` listing every scope the coordinator plans | No in-tree producer remains: the host image runs the component-extension worker, seeded from the satellite release image through init containers that grant, install, and enable the component in a pod-local registry. Bounded source targets only (CISA KEV, FIRST EPSS, explicit NVD IDs or modified windows, OSV package-version queries, or derived owned-package targets). Name credentials with `api_key_env` and provide them through `extraEnv` Secret refs. See [Run An Extracted Collector](run-an-extracted-collector.md) for the seed contract. |
| Component extension | `componentHome`, `trustMode=allowlist`, `allowIds` with at least one non-empty CSV token, `allowPublishers` with at least one non-empty CSV token, `extensionEgressPolicyJSON`, shared registry volume mounts for coordinator and worker | Runs verified claim-capable component activations through `/usr/local/bin/eshu-collector-component-extension`. Keep component config files, provider targets, and credentials in private mounts or Secrets; extension facts still enter through the collector commit boundary and reducers own graph truth. Strict trust mode is not charted until provenance verifier values are first-class chart inputs. |
| Tempo | `instanceId`, `collectorInstances` with a matching enabled claim-driven `tempo` instance, `workflowCoordinator.collectorInstances` with an enabled claim-driven `tempo` instance, digest-pinned `seed.image`, `componentId`/`componentVersion` matching the seeded manifest, `componentExtensionCollector.allowIds` carrying the component ID, `host.scope` matching the planned Tempo scope | No in-tree producer remains: the host image runs the component-extension worker, seeded from the satellite release image through init containers that grant, install, and enable the component in a pod-local registry. Keep the activation `config.targets` in sync with the collector target and credentials in `extraEnv` Secret refs. See [Run An Extracted Collector](run-an-extracted-collector.md) for the seed contract. |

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

Rendering fails for inactive workflow coordination with claim-driven collectors,
empty collector instance lists, missing Confluence or Terraform-state required
values, OCI registry with no targets, enabled `webhookSatellite` without dedicated
intake settings or with `apiAuth.secretName` reuse or shadowed intake env vars,
enabled webhook providers without Secret/key values (or missing GCP auth when
`gcpFreshness.enabled=true`), and PagerDuty or Jira webhook providers without
`scopeId`. For GCP cloud, SBOM-attestation, provider security-alert,
PagerDuty, Jira, and vulnerability-intelligence collectors, rendering
additionally fails when the
collector-local instance list does not contain a matching enabled claim-driven
instance, when required GCP live scope fields are absent, or when
`workflowCoordinator.collectorInstances` does not contain an enabled
claim-driven instance for that collector kind. A tempo rendering additionally
fails when the satellite seed image is not digest-pinned, when the component
ID or version is missing or unlisted in the site allowlist, or when the
activation host scope is absent. A vulnerability-intelligence rendering
additionally fails on those same seed, allowlist, and host-scope conditions, when
`componentExtensionCollector.trustMode` is not `allowlist`, when
`allowPublishers` omits `eshu-hq`, when `componentExtensionCollector.coreVersion`
is empty while `image.tag` is not an in-range core release (`>=0.0.5 <0.2.0`,
such as `0.1.0`) — it can be left empty when `image.tag` is such an in-range
release, when `config.targets` or the derive sections in `config` do not cover
what the coordinator plans, when the coordinator's instance plans a scope the
satellite cannot resolve (`slot_scopes`, `derive_from_findings` against a
pre-v0.1.5 worker pin or without the worker findings section, or rolling
NVD windows), when `instanceId` is not a DNS label, when the heartbeat is not shorter
than the lease, or when `config` or `process` holds a credential-shaped key or
value.
Component extension rendering
fails if the workflow coordinator is not active with claims enabled, if
`componentHome` is empty, if trust mode is not `allowlist`, if the extension
egress policy JSON is missing, or if the coordinator and worker do not both
mount `componentHome`.

## Related Docs

- [Helm Values](helm-values.md)
- [Runtime Values](helm-runtime-values.md)
- [Collector Runtime Values](helm-collector-runtime-values.md)
- [Routing And Storage Values](helm-routing-and-storage-values.md)
- [AWS Cloud Collector IAM Policy And IRSA Setup](aws-collector-iam-policy.md)
