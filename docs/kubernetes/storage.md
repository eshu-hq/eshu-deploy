# Storage

Use this page to choose the Kubernetes storage shape. Value names and render
details live in [Helm Values Reference](helm-values.md#storage-and-graph-backend).

## Postgres

Postgres is required. It stores facts, durable queues, status, content, and
recovery data. Helm maps `contentStore.secretName` and `contentStore.dsnKey`
into `ESHU_CONTENT_STORE_DSN` and `ESHU_POSTGRES_DSN` without putting
credentials inline in values files:

```yaml
contentStore:
  secretName: eshu-postgres
  dsnKey: dsn
```

Create the referenced Secret before install (see
[Helm Quickstart](helm-quickstart.md#2-create-required-secrets)). Do not place
inline `contentStore.dsn` strings with plaintext passwords in hosted values
files (see [Production checklist](production-checklist.md)).

The database must support `pg_trgm`; Eshu creates trigram indexes for file and
entity content search.

## Graph Backend

**Neo4j is the sole supported deployed graph backend.** The chart defaults
already select Neo4j (`env.ESHU_GRAPH_BACKEND: neo4j`, `DEFAULT_DATABASE: neo4j`,
`NEO4J_DATABASE: neo4j`). Point `neo4j.uri` at your external Bolt endpoint and
supply credentials through an existing Kubernetes Secret:

```yaml
env:
  ESHU_GRAPH_BACKEND: neo4j
  DEFAULT_DATABASE: neo4j
  NEO4J_DATABASE: neo4j
neo4j:
  uri: bolt://neo4j.platform.svc.cluster.local:7687
  auth:
    secretName: eshu-neo4j
```

**NornicDB is not supported for deployment and was removed from the Helm chart
in `0.6.0`.** Setting `nornicdb.enabled=true` or `ESHU_GRAPH_BACKEND=nornicdb`
fails closed at render time. If you are migrating an older non-production
cluster off a legacy NornicDB volume onto Neo4j, follow
[Rebuild the graph from facts](https://github.com/eshu-hq/eshu/blob/main/docs/public/operate/graph-rebuild-from-facts.md)
from the preserved Postgres fact store and verify terminal queues and API/MCP
graph truth before cutting traffic over.

## Workspace PVC

The ingester is the only long-running Kubernetes workload that should mount the
repository workspace.

```yaml
ingester:
  persistence:
    enabled: true
    size: 100Gi
    storageClass: ""
```

Set `ingester.persistence.existingClaim` when your platform owns the PVC. Set
`ingester.persistence.enabled=false` only for short-lived experiments.
Keep the default StatefulSet `volumeClaimTemplates` shape when
`ingester.replicas` is greater than one so each sharded ingester owns a distinct
workspace claim. The chart rejects `ingester.persistence.existingClaim` for
horizontal ingesters because a shared PVC would let multiple shards mutate the
same checkout tree.

The `workspace-setup` init container runs as the Eshu UID/GID, drops all Linux
capabilities, and relies on the pod `fsGroup`/`fsGroupChangePolicy` contract
for supported persistent volumes. It prepares `/data/.eshu`, `/data/repos`, and
an idempotently replaced `/data/repos/.eshuignore` before the ingester starts.
