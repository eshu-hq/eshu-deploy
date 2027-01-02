# Helm Values Reference

Canonical operator reference for `helm/eshu`. The chart source of truth is
[`helm/eshu/values.yaml`](../../helm/eshu/values.yaml),
[`helm/eshu/values.schema.json`](../../helm/eshu/values.schema.json), and
`helm/eshu/templates/`. For first-time setup see
[Helm Quickstart](helm-quickstart.md); for upgrade and recovery runbooks see
[Upgrade and Rollback](upgrades-rollbacks.md) and
[Backup and Restore Proof](backup-restore-proof.md).

## Core Image, Air-Gap, and Security

| Value | Default | Purpose |
| --- | --- | --- |
| `image.repository` | `ghcr.io/eshu-hq/eshu` | Core Eshu image for ingester, reducer, schema bootstrap, and component-extension hosts. |
| `image.tag` | `"0.1.2"` | Semver tag without leading `v` (schema-enforced). Falls back to `Chart.appVersion` when empty. |
| `image.digest` | `""` | Optional `sha256:<64 hex>` pin. When set, core workloads render `<repository>@<digest>` instead of `<repository>:<tag>`. |
| `image.pullPolicy` | `IfNotPresent` | Pull policy shared across core containers and jobs. |
| `imagePullSecrets` | `[]` | Global `LocalObjectReference` list (`[{ name: regcred }]`) applied to every chart workload PodSpec (Deployments, StatefulSet, Jobs). |
| `serviceAccount.create` | `true` | Creates the release ServiceAccount (`serviceAccount.name`, `annotations`). |
| `serviceAccount.automountServiceAccountToken` | `false` | Disables K8s API token automounting on the default ServiceAccount. Set `true` only if an extension requires Kubernetes API access. |
| `podSecurityContext` / `containerSecurityContext` / `initContainerSecurityContext` | Non-root UID/GID `10001`, `readOnlyRootFilesystem: true`, `allowPrivilegeEscalation: false`, `drop: [ALL]`, `RuntimeDefault` seccomp | Hardened pod and container defaults. |
| `podDisruptionBudget.maxUnavailable` | `1` | Shared `maxUnavailable` (>= 1) with `unhealthyPodEvictionPolicy: AlwaysAllow` for all non-`extractedApi` PDBs. |

Air-gap / private mirror example:

```yaml
image:
  repository: registry.internal.local/eshu/core
  digest: "sha256:<64-hex>"
imagePullSecrets:
  - name: private-registry-creds
schemaBootstrap:
  precheckImage:
    repository: registry.internal.local/library/postgres
    tag: "18-alpine"
    digest: "sha256:<64-hex>"
```

## Storage and Graph Backend

**Neo4j is the sole supported deployed graph backend.** Bundled NornicDB was
removed in chart `0.6.0`; setting `nornicdb.enabled=true` or
`ESHU_GRAPH_BACKEND=nornicdb` fails closed at render time. See
[Storage](storage.md) for Postgres and Neo4j provisioning details.

| Value | Default | Purpose |
| --- | --- | --- |
| `contentStore.secretName` / `dsnKey` | `""` / `dsn` | Preferred Postgres Secret ref rendering `ESHU_CONTENT_STORE_DSN` and `ESHU_POSTGRES_DSN`. Mutually exclusive with inline `contentStore.dsn`. |
| `env.ESHU_GRAPH_BACKEND` | `neo4j` | Canonical graph adapter (only `neo4j` supported). |
| `env.DEFAULT_DATABASE`, `env.NEO4J_DATABASE` | `neo4j` | Bolt database name. |
| `neo4j.uri` | `bolt://neo4j:7687` | External Neo4j Bolt endpoint. |
| `neo4j.auth.secretName` | `eshu-neo4j` | Secret holding `usernameKey` (`username`) and `passwordKey` (`password`). |
| `ingester.persistence.*` | enabled, `ReadWriteOnce`, `100Gi` | StatefulSet workspace PVC (`existingClaim` forbidden when `ingester.replicas > 1`). |

## Exposure, NetworkPolicy, and Observability

| Value | Default | Purpose |
| --- | --- | --- |
| `service.type` / `service.port` | `ClusterIP` / `8080` | Inherited by `Service/<release>-extracted-api` unless `extractedApi.service.type` overrides it. |
| `exposure.ingress.enabled` / `backend` | `false` / `api` | Ingress (`api` routes to `extractedApi`; `mcp` requires `mcpServer.enabled=true`). Mutually exclusive with Gateway API. |
| `exposure.gateway.enabled` / `backend` | `false` / `api` | Gateway API `HTTPRoute`. |
| `networkPolicy.enabled` | `true` | Renders per-workload NetworkPolicies. |
| `networkPolicy.egress.mode` | `broad` | Compatibility default. Set `restricted` for hosted deployments and populate `dns`, `datastores`, `graph`, `internalServices`, and `classes.{api,mcp,repoSync,collectorProviders,semanticProviders,extensions}`. See [`helm/eshu/examples/values-restricted-egress.yaml`](../../helm/eshu/examples/values-restricted-egress.yaml). |
| `observability.otel.enabled` | `false` | Emits OTLP exporter env vars (`endpoint`, `protocol`, `insecure`, `headers`, `resourceAttributes`). |
| `observability.prometheus.enabled` / `serviceMonitor.enabled` | `false` / `false` | Exposes Prometheus metrics (`9464` on core workers; `/metrics` on `http` for `extractedApi` and `webhookSatellite`) and renders `ServiceMonitor` objects. See [Telemetry](../reference/telemetry.md). |

### Restricted Egress NetworkPolicy

Start from [`helm/eshu/examples/values-restricted-egress.yaml`](../../helm/eshu/examples/values-restricted-egress.yaml)
to switch every rendered `NetworkPolicy` to fail-closed egress (`mode: restricted`).
Replace the placeholder RFC 1918 / RFC 5737 CIDRs with your cluster's Postgres,
Neo4j, DNS, and Git/provider endpoints, then render and verify zero
unrestricted (`{}`) rules before applying:

```bash
helm template eshu ./helm/eshu --namespace eshu \
  -f values.eshu.yaml \
  -f ./helm/eshu/examples/values-restricted-egress.yaml
scripts/verify-hosted-network-policy-egress.sh \
  -f values.eshu.yaml \
  -f ./helm/eshu/examples/values-restricted-egress.yaml
```

The verification step passes only when the script prints
`verified restricted NetworkPolicy egress` (a `broad` render exits `0` with a
governance warning).

### Horizontal Pod Autoscaling (Opt-In)

`autoscaling/v2` `HorizontalPodAutoscaler` support is built into
`extractedApi`, `mcpServer`, and `resolutionEngine` and defaults to
`autoscaling.enabled: false` for single-replica simplicity. When enabled on a
workload:

- The chart renders `HorizontalPodAutoscaler/<workload-fullname>` targeting the
  corresponding `apps/v1` `Deployment` and omits `spec.replicas` from that
  `Deployment` so `helm upgrade` and ArgoCD syncs do not overwrite live HPA
  replica counts.
- `maxReplicas` must be `>= minReplicas` (>= 1), and at least one of
  `targetCPUUtilizationPercentage` or `targetMemoryUtilizationPercentage` must
  be non-null (fail-closed in `validate.yaml`). Optional `annotations` and
  `behavior` (`scaleUp` / `scaleDown`) pass through verbatim.
- In 4+1 reducer mode (`resolutionEngine.lanes` non-empty),
  `resolutionEngine.autoscaling` applies to every stateless worker lane
  Deployment, and individual lanes may override it via
  `resolutionEngine.lanes[].autoscaling` (including `enabled: false` to opt a
  lane out). The singleton `resolutionEngine.maintenance` Deployment is never
  autoscaled.
- Size PostgreSQL `max_connections` to cover the worst-case sum across
  `maxReplicas` for `extractedApi`, `mcpServer`, and `resolutionEngine` (for
  `extractedApi`, `maxReplicas * sum(extractedApi.postgres.*.maxConns)`).

| Value | Default | Purpose |
| --- | --- | --- |
| `extractedApi.autoscaling.*` | `enabled: false`, `minReplicas: 2`, `maxReplicas: 10`, CPU `70%` | Opt-in HPA for `Deployment/<release>-extracted-api`. |
| `mcpServer.autoscaling.*` | `enabled: false`, `minReplicas: 2`, `maxReplicas: 10`, CPU `70%` | Opt-in HPA for `Deployment/<release>-mcp-server`. |
| `resolutionEngine.autoscaling.*` | `enabled: false`, `minReplicas: 2`, `maxReplicas: 6`, CPU `75%` | Opt-in HPA for single `Deployment/<release>-resolution-engine` or all worker lanes in 4+1 mode (overridable per lane via `resolutionEngine.lanes[].autoscaling`). |

## Schema Bootstrap

`schemaBootstrap` runs `Job/<release>-schema-bootstrap` (`/usr/local/bin/eshu-bootstrap-data-plane`)
with an `xmin-precheck` init container (`precheckImage.repository`, `tag`,
optional `digest`) that refuses to start when another Postgres session holds
`backend_xmin` older than 5 minutes.

| Value | Default | Purpose |
| --- | --- | --- |
| `schemaBootstrap.enabled` | `true` | Enables the schema bootstrap Job. |
| `schemaBootstrap.useHelmHooks` | `true` | Runs as Helm `pre-install,pre-upgrade` hook (`weight: -10`). Mutually exclusive with `argocdPreSync.enabled`. |
| `schemaBootstrap.argocdPreSync.enabled` | `false` | Runs as ArgoCD `PreSync` hook (`syncWave: "-10"`). Requires `useHelmHooks: false`. |
| `schemaBootstrap.activeDeadlineSeconds` | `3600` | Job deadline (keep >= 3600s for large concurrent index builds). |
| `schemaBootstrap.precheckImage.*` | `docker.io/library/postgres:18-alpine`, `digest: ""` | Init container image for `xmin-precheck`. |

## API, Auth, and MCP Server

On core `v0.1.1+`, standalone `extractedApi` (`ghcr.io/eshu-hq/eshu-api`,
`/eshu-api`) serves `/api/*` and owns the auth/session lifecycle. Legacy
`api` (`Deployment/<release>-api`, `/usr/local/bin/eshu-core-api`) is retired
and defaults to `api.enabled: false`; enable it only when pinning a pre-`0.1.1`
core image.

| Value | Default | Purpose |
| --- | --- | --- |
| `extractedApi.enabled` | `true` | Standalone `eshu-api` Deployment (`ghcr.io/eshu-hq/eshu-api`, digest-pinned), Service, PDB, NetworkPolicy, and ServiceMonitor. |
| `extractedApi.postgres.*` | `secretName: ""` | 3+1 cohesive least-privilege Postgres pools (`read` max 12, `authWrite` max 6, `adminWrite` max 4, optional `auditWrite.enabled` max 2; total <= 124 per replica; distinct Secret keys required). |
| `extractedApi.unifiedAuth` | `false` | Sets `ESHU_API_UNIFIED_AUTH=true` (requires `authWrite` pool). |
| `extractedApi.graphRead.*` | `enabled: false`, `maxConns: 4` | Optional Neo4j read-only graph pool (`ESHU_API_GRAPH_READ_*`, Bolt URI, Secret-backed auth). |
| `extractedApi.roleGrants.*` | `enabled: false` | Optional post-migration Job applying verbatim least-privilege SQL (`files/api-role-grants/*.sql`, hook weight `-5` / ArgoCD `syncWave: "-5"`). Supports `image.digest`. |
| `extractedApi.drain.*` | `readinessDelaySeconds: 5`, `budgetSeconds: 60` | Graceful SIGTERM drain. **Must set `budgetSeconds >= 387` (recommended `390`) when `adminWrite` is configured.** `terminationGracePeriodSeconds` derives as `delay + budget + 25` (`90` default, `420` at `390`). |
| `extractedApi.podDisruptionBudget.maxUnavailable` | `1` | Independent PDB for `extractedApi`. |
| `apiAuth.secretName` / `key` | `eshu-api-auth` / `api-key` | Shared bearer token Secret (`ESHU_API_KEY`). |
| `auth.secretEncKey.secretName` / `key` | `eshu-auth-secret-enc-key` / `key` | 32-byte base64 DEK (`ESHU_AUTH_SECRET_ENC_KEY`) mounted via `secretKeyRef` identically on `extractedApi` and `mcpServer`. Required under default `ESHU_AUTH_BOOTSTRAP_MODE=generated` and for scoped-token pagination. |
| `api.enabled` | `false` | Retired legacy `Deployment/<release>-api`. Keep `false` on `v0.1.1+`. |
| `api.commitListener.*` | `enabled: false`, port `8089` | Optional `:8089` `CommitClaimFacts` intake. On `v0.1.1+` (`api.enabled=false`), wired onto `StatefulSet/<release>` (`eshu-ingester`) with `Service/<release>-api-commit` and `NetworkPolicy` port `8089`. |
| `mcpServer.enabled` | `true` | Renders `Deployment/<release>-mcp-server` and Service on port `8080`. |
| `mcpServer.image` / `coreBaseURL` | `ghcr.io/eshu-hq/eshu-mcp:0.4.0@sha256:df2219...` / `""` | Runs standalone `/eshu-mcp --core-base-url`. When `coreBaseURL` is empty and `extractedApi.enabled=true`, auto-wires `http://<release>-extracted-api:<extractedApi.port>`; fails closed when both are unset/disabled. |

## Ingester and Resolution Engine

| Value | Default | Purpose |
| --- | --- | --- |
| `repoSync.enabled` / `source.mode` / `auth.method` | `true` / `githubOrg` / `githubApp` | Controls `StatefulSet/<release>` (`eshu-ingester`). Supports `githubOrg`, `gitlabGroup` (`token` only), `explicit`, and `filesystem`; auth methods `githubApp`, `token`, `ssh`, `none`. |
| `ingester.replicas` / `scipWorkers` | `1` / `4` | Horizontal sharding (`replicas > 1`) requires K8s >= 1.32 (`pod-index` label) and StatefulSet `volumeClaimTemplates`. |
| `ingester.gitSatellite.*` | `enabled: true` (digest-pinned `eshu-collector-git:v0.3.0`) | Runs `git-satellite-seed` init container and sets `ESHU_COLLECTOR_GIT_SATELLITE_BINARY`. |
| `resolutionEngine.enabled` / `replicas` | `true` / `1` | Runs `/usr/local/bin/eshu-reducer`. Setting `ESHU_GENERATION_RETENTION_ENABLED=false` fails render. |
| `resolutionEngine.lanes` / `maintenance.enabled` | `[]` / `false` | 4+1 topology: non-empty disjoint worker lanes plus singleton `eshu-resolution-engine-maintenance` (`ESHU_REDUCER_WORKERS=0`, `replicas <= 1`). See `helm/eshu/ci/reducer-four-plus-one-lanes.values.yaml`. |
| `resolutionEngine.producerActivationConsumerEnabled` | `false` | Typed toggle for `ESHU_PRODUCER_ACTIVATION_CONSUMER_ENABLED` (raw env overrides fail closed). |
| `resolutionEngine.rulePacks.*` | `enabled: false`, `mountPath: /etc/eshu/rule-packs` | Opt-in digest-pinned external `correlation-pack/v1` rule packs staged as regular non-symlink files via initContainers into a read-only `emptyDir` mounted at `ESHU_RULE_PACK_DIR` across single, per-lane, and maintenance Deployments (requires core `0.1.2+`; appends pack domains to their assigned lane's `ESHU_REDUCER_CLAIM_DOMAINS` in 4+1 mode). Enforces `trustPolicy.allowIds`/`allowPublishers`, `@sha256:` image pins, secret-free ConfigMap configs, and conflict-free `ReducerGrant` declarations. See `helm/eshu/ci/rule-packs.values.yaml`. |
| `resolutionEngine.plugins.*` | `enabled: false`, `mountPath: /var/lib/eshu/reducer-plugins` | Gated Tier-3 `reducer-sdk/v1alpha1` OCI plugins staged as regular non-symlink files via initContainers into a read-only `emptyDir` mounted at `ESHU_REDUCER_PLUGINS_DIR` (staging surface ahead of core `reducer/extensionhost` runtime wiring). Enforces digest-only images, `trustPolicy` allowlists, secret-free `config`/`env` (pass credentials via `extraEnv` `secretKeyRef`), and conflict-free `ReducerGrant` declarations. |
| `ssmHostInventory.*` | `maxCaptureAge: 24h`, `maxCrossTypeSkew: 1h`, `maxPlatformObservationAge: 72h` | Typed Go durations rendered onto `extractedApi`, `mcpServer`, and all `resolutionEngine` Deployments (`maxCrossTypeSkew <= maxCaptureAge`; raw `ESHU_SSM_HOST_MAX_*` overrides fail closed). |
| `env.*` | Neo4j + projection concurrency defaults (`ESHU_GRAPH_WRITE_MAX_IN_FLIGHT: "8"`, `ESHU_SHARED_PROJECTION_*`: `"8"`, `ESHU_CODE_CALL_PROJECTION_*`: `"8"`/`"4"`) | Global env merged before workload `env` / `extraEnv`. |

## Collectors, Workflow, and Webhooks

All optional satellites and collectors default to `enabled: false`. Claim-driven
collectors require `workflowCoordinator.enabled=true`, `deploymentMode=active`,
`claimsEnabled=true`, and matching `collectorInstances`.

| Block | Runtime | Purpose |
| --- | --- | --- |
| `workflowClaimPlane` | `eshu-workflow` (`/claim-plane`) | `/workflow.v1/*` claim-plane API over its own dedicated Postgres DB (`secretName` or `databaseURL`). |
| `workflowCoordinator` | `eshu-workflow` (`/workflow-coordinator`) | Reconciles collector instances and schedules claims over HTTP to `claimPlaneURL` (or in-chart `workflowClaimPlane`). |
| `derivedPlanner` | `/usr/local/bin/eshu-derived-planner` | Core-Postgres derived target planner (no graph backend). |
| `webhookSatellite` | `eshu-webhook` (distroless UID `65532`) | Verified provider webhook edge (GitHub, GitLab, Bitbucket, AWS/GCP freshness, PagerDuty, Jira) with dedicated ServiceAccount (`automountServiceAccountToken: false`) and dedicated `intake.secretName` (cannot reuse `apiAuth.secretName`). |
| `lokiCollector`, `tempoCollector`, `vulnerabilityIntelligenceCollector` | `eshu-collector-component-extension` host + digest-pinned seed image | Satellite-backed collectors seeded via init containers. Keep provider secrets in `extraEnv` `secretKeyRef`. |
| `componentExtensionCollector` | `/usr/local/bin/eshu-collector-component-extension` | Runs digest-pinned satellite activations under `componentExtensionCollector.activations` (one Deployment per activation, shared reconcile ConfigMaps, optional `scanInterval`). Collector-pack activations stage the pack with `seed.Install` or a ConfigMap `subPath` mount plus `pack_digest`; directory ConfigMap mounts fail closed. See [Run an Extracted Collector](run-an-extracted-collector.md), `helm/eshu/ci/scanner-activations.values.yaml`, and `helm/eshu/ci/collector-pack.values.yaml`. |

**Retired monolith collector keys (16):** `awsCloudCollector`, `cicdRunCollector`,
`confluenceCollector`, `gcpCloudCollector`, `grafanaCollector`, `jiraCollector`,
`kubernetesLiveCollector`, `ociRegistryCollector`, `packageRegistryCollector`,
`pagerDutyCollector`, `prometheusMimirCollector`, `sbomAttestationCollector`,
`scannerWorker`, `securityAlertCollector`, `terraformStateCollector`, and
`vaultLiveCollector`. Unset or `enabled: false` renders cleanly for upgrade
compatibility; `enabled: true` fails closed and directs migration to
`componentExtensionCollector.activations`.

## Render and Verify Before Applying

```bash
helm lint ./helm/eshu
helm template eshu ./helm/eshu --namespace eshu -f values.eshu.yaml
scripts/verify-hosted-security-posture.sh -f values.eshu.yaml
scripts/verify-hosted-network-policy-egress.sh -f values.eshu.yaml
```

## Related Docs

- [Helm Quickstart](helm-quickstart.md)
- [Storage](storage.md)
- [Upgrade and Rollback](upgrades-rollbacks.md)
- [Backup and Restore Proof](backup-restore-proof.md)
- [Run an Extracted Collector](run-an-extracted-collector.md)
- [Service Runtimes](https://github.com/eshu-hq/eshu/blob/main/docs/public/deployment/service-runtimes.md)
