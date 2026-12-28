# Deploy to Kubernetes

Use this path when Eshu will run as a shared service for a team.

The Helm chart is the supported Kubernetes entry point. It renders separate
workloads for the API, MCP server, ingester, optional workflow coordinator, and
resolution engine. It renders a short-lived schema bootstrap Job before
workload rollout. It can also render optional collectors for Confluence
documentation, OCI registries, Terraform state, AWS cloud facts, package
registries, and webhook-triggered refresh events from GitHub, GitLab,
Bitbucket, or AWS freshness EventBridge deliveries. The bootstrap Job runs
`eshu-bootstrap-data-plane` once per install or upgrade so individual runtime
pods do not all re-run graph schema verification during rolling updates.
Before enabling several collector families together, read
[Collector And Reducer Readiness](https://github.com/eshu-hq/eshu/blob/main/docs/public/reference/collector-reducer-readiness.md)
to check which collectors are implemented, which reducers can consume their
facts, and which workflow-coordinator proof gates still apply.

## What gets deployed

| Workload | Kubernetes shape | Purpose |
| --- | --- | --- |
| API | `Deployment` | Serves HTTP query, admin, health, and metrics traffic. |
| MCP server | `Deployment` | Serves MCP transport and mounted query routes. |
| Ingester | `StatefulSet` | Owns repository sync, parsing, fact emission, and the workspace PVC. |
| Workflow coordinator | `Deployment` | Optional dark-mode control-plane validation. Disabled by default. |
| Confluence collector | `Deployment` | Optional documentation collector that writes section facts to Postgres. |
| Webhook satellite | `Deployment` | Optional extracted `eshu-webhook` provider edge that verifies webhook deliveries and forwards refresh triggers to core intake. |
| OCI registry collector | `Deployment` | Optional registry scanner that writes digest-addressed image facts to Postgres. |
| Terraform-state collector | `Deployment` | Optional claim-driven worker that reads exact Terraform state sources and writes redacted facts to Postgres. |
| AWS cloud collector | `Deployment` | Optional claim-driven worker that observes AWS account/region/service work and writes reported cloud facts to Postgres. |
| Package registry collector | `Deployment` | Optional claim-driven worker that fetches explicit package metadata targets and writes package-registry facts to Postgres. |
| Resolution engine | `Deployment` | Drains queued projection work and writes canonical graph state. |
| Schema bootstrap | `Job` | Applies Postgres and graph schema DDL before workload rollout. |

The chart does not install Postgres or Neo4j; both are provisioned outside the
chart.

## Graph backend selection

**Neo4j is the sole supported deployed graph backend**
(`env.ESHU_GRAPH_BACKEND=neo4j`, `env.DEFAULT_DATABASE=neo4j`, and
`env.NEO4J_DATABASE=neo4j` are the chart defaults). Point `neo4j.uri` at your
external Neo4j Bolt endpoint and supply credentials via `neo4j.auth.secretName`.

**NornicDB is not supported for deployment.** It is for local development (such
as local embedded core `eshu graph start` and `compose/docker-compose.demo.yaml`)
and disposable non-production chart experiments only. See
[Backend Conformance](https://github.com/eshu-hq/eshu/blob/main/docs/public/reference/backend-conformance.md)
for backend verification details.

Unsupported graph backends are not official.

## Read next

1. [Prerequisites](prerequisites.md) for cluster, secret, and tool requirements.
2. [Storage](storage.md) for Postgres and Neo4j requirements.
3. [Helm Quickstart](helm-quickstart.md) for the install flow.
4. [Helm Rollout Proof](helm-rollout-proof.md) for install, upgrade, rollback,
   API/MCP readback, queue-state, and first-query evidence.
5. [Compatibility Matrix](../compatibility-matrix.md) for tested deployment
   artifact pairs and Compose/Helm parity verification.
6. [Hosted Operations Runbook](https://github.com/eshu-hq/eshu/blob/main/docs/public/operate/hosted-operations-runbook.md) for
   Compose, API/MCP, Kubernetes, GitOps, and steady-state proof order.
7. [Production Checklist](production-checklist.md) before exposing the service.
8. [Collector Cutover Hygiene](collector-cutover-hygiene.md) when migrating
   from legacy in-tree collectors to extracted satellites.
9. [AWS Cloud Collector IAM Policy And IRSA Setup](aws-collector-iam-policy.md)
   when provisioning IRSA and the read-only IAM policy for the extracted AWS
   cloud collector satellite.
10. [Terraform And OpenTofu Remote State Collector Setup](terraform-state-collector-setup.md)
    when wiring `eshu-collector-terraform-state v0.2.0` across S3, GCS,
    AzureRM, or HCP Terraform/TFE remote state backends.

## Minimal manifests

Use `gitops/manifests/minimal` when you need a small raw Kubernetes example.
Use Helm for the supported split-service deployment.

The minimal kustomize example creates:

- a namespace
- a config map
- an example graph secret reference
- one API-serving `StatefulSet`
- one `ClusterIP` service

Apply it with:

```bash
kubectl apply -k gitops/manifests/minimal
```

This is not the production shape. It does not include the MCP runtime,
ingester, workflow coordinator, resolution engine, schema bootstrap Job, or
`ServiceMonitor` resources.
