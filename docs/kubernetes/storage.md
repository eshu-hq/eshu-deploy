# Storage

Use this page to choose the Kubernetes storage shape. Value names and render
details live in [Routing and Storage Values](helm-routing-and-storage-values.md).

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

**NornicDB is not supported for deployment.** It is only for local development
(for example, local embedded core `eshu graph start` or
`compose/docker-compose.demo.yaml`).

## Bundled NornicDB

> **Not supported for deployment.** NornicDB is for local development only and
> is not supported for deployed Kubernetes environments. Use external Neo4j
> (above) for every shared or production cluster.

The chart retains an opt-in `nornicdb.enabled` flag for disposable,
non-production chart experiments only. Always store credentials in a Kubernetes
Secret (`neo4j.auth.secretName` — for example `eshu-neo4j`), never inline
passwords:

```yaml
nornicdb:
  enabled: true
  image:
    repository: registry.example.com/platform/nornicdb
    tag: "relationship-identity-verified@sha256:<immutable-digest>"
  capabilities:
    relationshipMergePropertyIdentity: true
  bindAddress: 0.0.0.0

neo4j:
  uri: bolt://eshu-nornicdb:7687
  auth:
    secretName: eshu-neo4j

schemaBootstrap:
  useHelmHooks: false
```

The capability acknowledgement (`relationshipMergePropertyIdentity: true`) is
required by the chart guard whenever `nornicdb.enabled=true` or an external
NornicDB endpoint is selected. Do not use Helm hooks for schema bootstrap when
the graph pod is created by the same release, because hooks run before the
Service exists.

If you are migrating an existing non-production cluster off a legacy
`<release>-nornicdb-data` volume or rebuilding a graph on Neo4j, follow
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
