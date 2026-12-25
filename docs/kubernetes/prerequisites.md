# Kubernetes prerequisites

Before installing Eshu, prepare the cluster and external services.

## Tools

You need:

- `kubectl` access to the target cluster
- Helm 3.8+ (required for OCI chart support; the chart release workflow uses
  Helm v4.2.3)
- a namespace for Eshu, usually `eshu`
- access to create `Secret`, `Deployment`, `StatefulSet`, `Service`, and PVC
  resources
- Prometheus Operator only if you enable `ServiceMonitor`
- Gateway API CRDs only if you use `exposure.gateway`
- AWS Load Balancer Controller only if you use ALB Ingress on EKS
- External Secrets Operator only if you sync secrets from AWS Secrets Manager or
  another external secret store

## Storage services

Eshu expects external storage:

- Postgres (`pg_trgm` enabled) for facts, queues, status, content, and recovery
  data
- Neo4j for the graph. **Neo4j is the sole supported deployed graph backend**
  and is the chart default (`env.ESHU_GRAPH_BACKEND=neo4j`). NornicDB is not
  supported for deployment.

The chart creates the ingester workspace PVC by default (`100Gi`). Postgres and
Neo4j are always provisioned outside the chart.

For EKS, use [Deploy to EKS](../eks/index.md) after reading this page.

## Resource Sizing & Footprint

The table below gives starting capacity tiers grounded in the chart defaults in
[`helm/eshu/values.yaml`](../../helm/eshu/values.yaml) (five steady-state pods
by default: `api`, `extractedApi`, `mcpServer`, `ingester`, and
`resolutionEngine`, plus the one-shot `schemaBootstrap` Job). External Postgres
and Neo4j capacity are additional and should be sized separately for your
repository count and query traffic.

| Tier | Eshu pod CPU (requests / limits) | Eshu pod RAM (requests / limits) | Workspace PVC | External backing services | Notes |
| --- | --- | --- | --- | --- | --- |
| Laptop evaluation (Docker Compose / Demo) | 2–4 vCPU total | 8–16 GiB RAM total | Local Docker volume | Containerized locally | Prefer `eshu demo up` or [Docker Compose](../run-locally/docker-compose.md) over Kubernetes for local evaluation. |
| Small team (chart defaults, 1 replica each) | 3.0 CPU req / up to 22 CPU lim | 8 GiB req / up to 88 GiB lim | `100Gi` (`ingester.persistence.size`) | External Postgres (2–4 vCPU, 4–8 GiB RAM) + External Neo4j (2–4 vCPU, 8–16 GiB RAM) | Matches default `values.yaml`: `api`, `extractedApi`, and `mcpServer` at `500m`/`2Gi` req (`2000m`/`8Gi` lim); `ingester` at `1000m`/`1Gi` req (`8000m`/`32Gi` lim); `resolutionEngine` at `500m`/`1Gi` req (`8000m`/`32Gi` lim). |
| Larger org (multi-replica, high repo volume) | 8–16+ CPU req | 32–64+ GiB req | `200Gi–500Gi+` per ingester shard | Dedicated Postgres (8+ vCPU, 16–32+ GiB RAM) + Dedicated Neo4j (8+ vCPU, 32–64+ GiB RAM) | Scale `extractedApi`, `mcpServer`, `ingester` (StatefulSet `volumeClaimTemplates`), and `resolutionEngine` together with Postgres connection limits. |

## Secrets

| Secret | Default value path | Keys |
| --- | --- | --- |
| API bearer token | `apiAuth.secretName=eshu-api-auth` | `api-key` |
| Postgres DSN | `contentStore.secretName=eshu-postgres` | `dsn` |
| Graph auth | `neo4j.auth.secretName=eshu-neo4j` | `username`, `password` |
| Auth data-encryption key | Mounted via `extraVolumes` (`eshu-auth-secret-enc-key`, see [Helm Quickstart](helm-quickstart.md#2-create-required-secrets)) | `key` |
| GitHub App auth | `repoSync.auth.githubApp.secretName=github-app-credentials` | `app-id`, `installation-id`, `private-key` |
| Git token auth | `repoSync.auth.token.secretName=github-token` | `token` |
| Git SSH auth | `repoSync.auth.ssh.secretName=github-ssh` | `id_rsa`, `known_hosts` |

Only one repository auth method is used at a time. The default is
`repoSync.auth.method=githubApp`.
