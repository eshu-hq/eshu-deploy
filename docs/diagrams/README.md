# Diagrams

These are the two deployment shapes this repo can start for you. Same Eshu,
different wrapping. If you want the ideas in plain words first, read
[Concepts](../concepts/README.md). If you want to run one, start at
[Getting started](../getting-started/README.md).

## On your laptop with Compose

*Figure 1: the default Compose stack in `compose/docker-compose.yaml`.*

```mermaid
flowchart LR
  Repos["Your repositories"]
  Setup["One-shot setup: db-migrate, workspace-setup, bootstrap-index"]
  Roles["One-shot: db-api-roles (3 least-privilege Postgres roles)"]
  Ingester["ingester"]
  Pg[("postgres: facts and queues")]
  Reducer["resolution-engine (reducer)"]
  Projector["projector"]
  Graph[("neo4j: graph")]
  API["eshu (standalone eshu-api :8080)"]
  CoreAPI["core-api (headless, Postgres only)"]
  MCP["mcp-server :8081"]
  You["You and your assistants"]
  Setup --> Pg
  Setup --> Graph
  Setup --> Roles
  Roles -->|"role grants"| Pg
  Repos --> Ingester
  Ingester -->|"facts"| Pg
  Pg -->|"queued work"| Reducer
  Pg --> Projector
  Reducer -->|"linked graph"| Graph
  You --> API
  You --> MCP
  API -->|"3 Postgres pools"| Pg
  API -->|"graphRead (Neo4j)"| Graph
  CoreAPI -->|"Postgres only"| Pg
  MCP --> API
  MCP --> Pg
  MCP --> Graph
```

In words: `db-migrate`, `workspace-setup`, and `bootstrap-index` prepare
Postgres, the workspace, and Neo4j, and `db-api-roles` runs after `db-migrate`
to provision the three least-privilege Postgres roles for `eshu-api`. The
ingester feeds facts into Postgres while the reducer links them into Neo4j and
the projector drains source-local projection work. You query the standalone
`eshu` API on port 8080 (backed by its three cohesive Postgres pools plus Neo4j
graph-read) or `mcp-server` on port 8081. Headless `core-api` runs alongside
with Postgres only and no graph connection.

## As a shared service with Helm

*Figure 2: the Helm chart in `helm/eshu`, rendering separate workloads.*

```mermaid
flowchart LR
  You["You: values file and Secrets"]
  Helm["Helm or Argo CD"]
  Job["schemaBootstrap Job (wave -10, runs first)"]
  RoleGrants["Optional: api-role-grants Job (wave -5)"]
  ExtractedAPI["extracted-api Deployment + Service (HTTP API :8080)"]
  CoreAPI["core-api Deployment (headless, optional :8089 commit listener)"]
  MCP["MCP Deployment"]
  Ingester["Ingester StatefulSet + PVC"]
  Reducer["Resolution Engine Deployment"]
  Extra["Optional: workflow coordinator, collectors, webhook"]
  Pg[("Your Postgres (chart does not install it)")]
  Graph[("Your Neo4j (sole supported deployment backend)")]
  You --> Helm
  Helm --> Job
  Helm -.-> RoleGrants
  Job -.->|"then"| RoleGrants
  Helm --> ExtractedAPI
  Helm --> CoreAPI
  Helm --> MCP
  Helm --> Ingester
  Helm --> Reducer
  Helm -.-> Extra
  Job --> Pg
  Job --> Graph
  RoleGrants -.->|"role grants"| Pg
  Ingester -->|"facts"| Pg
  Pg -->|"queued work"| Reducer
  Reducer -->|"linked graph"| Graph
  Extra -->|"facts"| Pg
  ExtractedAPI -->|"3+1 Postgres pools"| Pg
  ExtractedAPI -.->|"optional graphRead (Neo4j)"| Graph
  CoreAPI -->|"Postgres only"| Pg
  MCP --> Pg
  MCP --> Graph
```

In words: Helm (or Argo CD) runs `schemaBootstrap` first at wave `-10`,
followed by the optional `api-role-grants` Job at wave `-5` when enabled to
apply least-privilege Postgres grants. It then rolls out `extracted-api`
(Deployment and Service serving the HTTP API on `:8080` over 3+1 cohesive
Postgres pools plus an optional Neo4j `graphRead` pool), headless `core-api`
(Postgres-only lifecycle and optional `:8089` CommitClaimFacts listener, with
zero graph connection and no `:8080` API Service), MCP server, ingester, and
resolution engine as separate workloads. Postgres and Neo4j are yours to provide, because the chart does not install
either. Neo4j is the sole supported deployment graph backend; the chart retains
an opt-in bundled NornicDB flag that is deprecated and unsupported for
deployment (disposable, non-production experiments only).

## Related diagrams

- The EKS target shape is drawn in [Deploy To EKS](../eks/index.md).
- The "pick your path" choice is drawn in the [repo README](../../README.md).
- Why the shapes look like this: [Architecture](../architecture/README.md).
