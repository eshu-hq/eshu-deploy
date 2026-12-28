# Deploy To EKS

Use this guide when Eshu will run as a shared service on Amazon EKS.

This is the EKS path through the supported Helm chart. It assumes your platform
team already owns the EKS cluster lifecycle. Eshu's chart installs Eshu
workloads; it does not create the EKS cluster, RDS database, IAM roles,
Secrets Manager records, DNS zones, or external graph service for you.

## Target Shape

```mermaid
flowchart LR
  Dev["Engineers and AI clients"] --> ALB["AWS Load Balancer / Ingress"]
  ALB --> API["Eshu API"]
  ALB --> MCP["Eshu MCP Server"]
  API --> PG[("RDS Postgres")]
  MCP --> PG
  Ingester["Ingester StatefulSet"] --> PG
  Reducer["Resolution Engine"] --> PG
  Reducer --> Graph[("External Neo4j")]
  Ingester --> PVC[("Workspace PVC")]
  ESO["External Secrets"] --> K8sSecrets["Kubernetes Secrets"]
  IRSA["IRSA roles"] --> Collectors["Optional AWS collectors"]
```

## Prerequisites

You need:

- `kubectl` pointed at the target EKS cluster.
- Helm 3.8+ (OCI chart support; the chart release workflow uses Helm v4.2.3).
- an `eshu` namespace.
- a Postgres database reachable from the cluster with `pg_trgm` enabled.
- an external Neo4j Bolt endpoint. **Neo4j is the sole supported deployed graph
  backend** (and the chart default). NornicDB is not supported for deployment.
- an ingester workspace storage class and enough capacity for indexed repos.
- an API bearer token stored as a Kubernetes Secret or ExternalSecret.
- Git credentials for repository sync.
- AWS Load Balancer Controller when using ALB Ingress.
- External Secrets Operator when syncing from AWS Secrets Manager.
- IRSA only for workloads that need AWS permissions, such as AWS cloud
  collection.

## 1. Create Namespace

```bash
kubectl create namespace eshu
```

## 2. Create Or Sync Required Secrets

For a direct Kubernetes Secret setup:

```bash
kubectl -n eshu create secret generic eshu-api-auth \
  --from-literal=api-key="$ESHU_API_KEY"

kubectl -n eshu create secret generic eshu-postgres \
  --from-literal=dsn="$ESHU_POSTGRES_DSN"

kubectl -n eshu create secret generic eshu-neo4j \
  --from-literal=username="$NEO4J_USERNAME" \
  --from-literal=password="$NEO4J_PASSWORD"

kubectl -n eshu create secret generic github-app-credentials \
  --from-literal=app-id="$GITHUB_APP_ID" \
  --from-literal=installation-id="$GITHUB_INSTALLATION_ID" \
  --from-file=private-key="$GITHUB_APP_PRIVATE_KEY_FILE"
```

For AWS Secrets Manager, start from
`gitops/argocd/overlays/aws/externalsecret-examples.yaml` and replace the
SecretStore name, remote keys, and properties with your platform values.

## 3. Write Minimal EKS Values

Create `values.eks.yaml`:

```yaml
contentStore:
  secretName: eshu-postgres
  dsnKey: dsn

env:
  ESHU_GRAPH_BACKEND: neo4j
  DEFAULT_DATABASE: neo4j
  NEO4J_DATABASE: neo4j

neo4j:
  uri: bolt://neo4j.platform.svc.cluster.local:7687
  auth:
    secretName: eshu-neo4j

apiAuth:
  secretName: eshu-api-auth
  key: api-key

repoSync:
  auth:
    method: githubApp
  source:
    mode: githubOrg
    githubOrg: your-github-org
    rules:
      - type: exact
        value: your-github-org/your-service

ingester:
  persistence:
    enabled: true
    storageClass: gp3
    size: 100Gi

exposure:
  ingress:
    enabled: true
    backend: api
    className: alb
    annotations:
      alb.ingress.kubernetes.io/scheme: internal
      alb.ingress.kubernetes.io/target-type: ip
    hosts:
      - host: eshu.internal.example.com
        paths:
          - path: /
            pathType: Prefix
```

Replace placeholder values before rendering. Helm does not expand shell
variables inside `values.eks.yaml` by itself. See
[Kubernetes Storage](../kubernetes/storage.md) for Postgres and Neo4j details,
and [Helm Quickstart](../kubernetes/helm-quickstart.md#2-create-required-secrets)
for mounting the auth data-encryption key Secret (`eshu-auth-secret-enc-key`)
when using the default `ESHU_AUTH_BOOTSTRAP_MODE=generated`.

## 4. Render Before Installing

```bash
helm template eshu ./helm/eshu \
  --namespace eshu \
  -f values.eks.yaml
```

Fix render errors before touching the cluster. The chart deliberately fails
impossible combinations such as Gateway API and Ingress exposure at the same
time.

## 5. Install

```bash
helm upgrade --install eshu ./helm/eshu \
  --namespace eshu \
  -f values.eks.yaml
```

## 6. Check Rollout

```bash
kubectl -n eshu get pods
kubectl -n eshu rollout status deployment/eshu-api
kubectl -n eshu rollout status deployment/eshu-extracted-api
kubectl -n eshu rollout status deployment/eshu-mcp-server
kubectl -n eshu rollout status statefulset/eshu
kubectl -n eshu rollout status deployment/eshu-resolution-engine
kubectl -n eshu get ingress
```

Pod health only proves process readiness. Check indexing and queue state before
trusting answers:

```bash
curl -fsS https://eshu.internal.example.com/healthz
curl -fsS https://eshu.internal.example.com/admin/status
curl -fsS -H "Authorization: Bearer $ESHU_API_KEY" \
  https://eshu.internal.example.com/api/v0/index-status
```

## 7. Connect MCP

The chart deploys a separate MCP server. Expose it with a dedicated Ingress,
Gateway route, or private service path that your MCP clients can reach.

Set:

```bash
export ESHU_MCP_URL="https://mcp.eshu.internal.example.com"
export ESHU_MCP_TOKEN="$ESHU_API_KEY"
```

Then configure clients with [Connect MCP](https://github.com/eshu-hq/eshu/blob/main/docs/public/mcp/index.md).

## 8. Add Optional Collectors

Enable optional collectors one family at a time. Claim-driven collectors require
an active workflow coordinator and digest-pinned satellite activations under
`componentExtensionCollector.activations` (or the dedicated satellite-backed
blocks `lokiCollector`, `tempoCollector`, and
`vulnerabilityIntelligenceCollector`). Provision IRSA for the extracted AWS
cloud collector satellite using the IAM guide below.

Start with:

- [Collector and Webhook Values](../kubernetes/helm-collector-and-webhook-values.md)
- [AWS Cloud Collector IAM Policy And IRSA Setup](../kubernetes/aws-collector-iam-policy.md)
- [AWS Cloud Collector](https://github.com/eshu-hq/eshu/blob/main/docs/public/services/collector-aws-cloud.md)
- [AWS Collector Security And Config](https://github.com/eshu-hq/eshu/blob/main/docs/public/services/collector-aws-cloud-security.md)

## Production Gate

Before a team depends on the deployment, finish the
[Production Checklist](../kubernetes/production-checklist.md), then wire
[Health Checks](https://github.com/eshu-hq/eshu/blob/main/docs/public/operate/health-checks.md),
[Telemetry](https://github.com/eshu-hq/eshu/blob/main/docs/public/operate/telemetry.md), and the
[Tuning Playbook](https://github.com/eshu-hq/eshu/blob/main/docs/public/operate/tuning-playbook.md) into your runbook.
