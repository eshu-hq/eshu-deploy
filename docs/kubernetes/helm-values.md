# Helm Values

Use this page to choose the right values page before editing
`helm/eshu`. The chart source of truth is `values.yaml`,
`values.schema.json`, and `templates/`.

## Page Map

| Need | Read |
| --- | --- |
| First split-service install | [Helm Quickstart](helm-quickstart.md) |
| Postgres, graph backend, PVCs, exposure, NetworkPolicy, observability | [Routing and Storage Values](helm-routing-and-storage-values.md) and [Storage](storage.md) |
| Schema bootstrap, global env, connection tuning, reducer lanes, repo sync, `extractedApi`, PDBs, SSM freshness | [Runtime Values](helm-runtime-values.md) |
| Scanner worker, vulnerability-intelligence collector, webhook satellite runtime details | [Collector Runtime Values](helm-collector-runtime-values.md) |
| Workflow coordinator, optional collectors, webhook satellite overview | [Collector and Webhook Values](helm-collector-and-webhook-values.md) |
| Production readiness | [Production Checklist](production-checklist.md) |

## Defaults To Review First

| Area | Default |
| --- | --- |
| Image | `image.repository=ghcr.io/eshu-hq/eshu`, `image.tag=0.1.0`, `image.pullPolicy=IfNotPresent`. |
| Storage | `contentStore.dsn=""`, `contentStore.secretName=""`, `env.ESHU_GRAPH_BACKEND=neo4j`, `neo4j.uri=bolt://neo4j:7687`. |
| Schema bootstrap | `schemaBootstrap.enabled=true`, `schemaBootstrap.useHelmHooks=true`. |
| Core runtimes | API, MCP, ingester, and resolution engine enabled; ingester PVC size `100Gi`. |
| Optional runtimes | Workflow coordinator, webhook satellite, and hosted collectors disabled. |
| Exposure | API Service `ClusterIP`; Ingress and Gateway API disabled. |
| Observability | Prometheus and ServiceMonitor disabled. |
| Security | Non-root pods, read-only root filesystem, dropped capabilities, runtime-default seccomp. |

Pin the image tag per rollout. For production, prefer
`contentStore.secretName` plus `contentStore.dsnKey` over inline
`contentStore.dsn` so Postgres credentials stay in Kubernetes Secrets or
External Secrets. Claim-driven collectors require an active workflow
coordinator.

## Render Before Applying

```bash
helm template eshu ./helm/eshu
helm template eshu ./helm/eshu -f values.eshu.yaml
scripts/verify-hosted-security-posture.sh -f values.eshu.yaml
helm lint ./helm/eshu
helm lint ./helm/eshu -f values.eshu.yaml
```

## Guardrails

The chart fails render for combinations that would create idle or unreachable
workloads:

- Ingress and Gateway API exposure cannot both be enabled.
- `backend: mcp` requires `mcpServer.enabled=true`.
- `repoSync.auth.method=ssh` cannot be used with
  `repoSync.source.mode=githubOrg`.
- `repoSync.source.mode=gitlabGroup` requires a non-empty
  `repoSync.source.gitlabGroup` and `repoSync.auth.method=token`.
- Helm-hook schema bootstrap cannot run with chart-managed NornicDB (not
  supported for deployment; deprecated, disposable non-production experiments /
  legacy migration-off-NornicDB only).
- Claim-driven collectors require active workflow coordination and collector
  instances.
- OCI registry, Confluence, Terraform-state, and webhook satellite enablement
  require their own target, credential, intake, or provider values.

## Override Pattern

Use global values for shared defaults and workload values for deliberate
overrides. Workload `env` renders after global `env`.

```yaml
env:
  ESHU_GRAPH_BACKEND: neo4j
  DEFAULT_DATABASE: neo4j
  NEO4J_DATABASE: neo4j

neo4j:
  uri: bolt://neo4j.platform.svc.cluster.local:7687
  auth:
    secretName: eshu-neo4j

api:
  replicas: 2
  resources:
    requests:
      cpu: 250m
      memory: 512Mi

resolutionEngine:
  env:
    ESHU_PPROF_ADDR: "127.0.0.1:6061"
  connectionTuning:
    neo4j:
      maxConnectionPoolSize: "150"
```

Neo4j is the sole supported deployed graph backend. Any `nornicdb.*` or
`ESHU_GRAPH_BACKEND: nornicdb` override is not supported for deployment
(deprecated; disposable non-production experiments / legacy
migration-off-NornicDB only) — see [Storage](storage.md#bundled-nornicdb) if
you must render a disposable NornicDB experiment.

Enable `ESHU_PPROF_ADDR` only on the workload that owns the slow stage and keep
the port private.

## Which image runs what

Most workloads run the shared core image by default. A few satellite images
also exist: the extracted API image in `values.yaml`, and digest-pinned
collector seed images for Loki, Tempo, and vulnerability intelligence. For
example, `mcpServer.image` is empty by default, so the MCP server runs the
core image unless you set it. Don't guess. Render the chart and check before
you assume a workload runs a satellite image.

## Related References

- [Service Runtimes](https://github.com/eshu-hq/eshu/blob/main/docs/public/deployment/service-runtimes.md)
- [Core Runtime Services](https://github.com/eshu-hq/eshu/blob/main/docs/public/deployment/service-runtimes-core.md)
- [Collector Runtime Services](https://github.com/eshu-hq/eshu/blob/main/docs/public/deployment/service-runtimes-collectors.md)
- [Bootstrap Runtime Services](https://github.com/eshu-hq/eshu/blob/main/docs/public/deployment/service-runtimes-bootstrap.md)
