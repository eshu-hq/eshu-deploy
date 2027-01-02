# Local binaries

> **NornicDB is retired and unsupported.** Neo4j is Eshu's only supported
> graph backend for Helm deployments and local Docker Compose (ADR-001).
> The embedded workspace-local owner (`eshu graph start` and workspace-local
> `eshu mcp start`) relied on NornicDB. Use [Docker Compose](docker-compose.md)
> with Neo4j for local graph development (`compose/docker-compose.yaml` for
> pre-built images, or `compose/docker-compose.neo4j.yml` with
> `ESHU_REPO_ROOT` to build from your local `eshu` checkout).

Use this page when you need locally built host helper binaries (`eshu index`,
`eshu admin`) from an `eshu` checkout. Those helpers talk to Compose or
another external Neo4j and Postgres. They are not a substitute for the
Compose graph stack.

`eshu graph start` fails closed: managed local graph startup is not supported
for Neo4j, and NornicDB is retired for local workspace runs.

## Install helper binaries from a checkout

```bash
git clone https://github.com/eshu-hq/eshu.git
cd eshu

./scripts/install-local-binaries.sh
export PATH="$(go env GOPATH)/bin:$PATH"
```

Do not use `go install .../cmd/eshu@latest` as your first local setup path. That
command installs only the `eshu` binary. It does not install
`eshu-ingester`, `eshu-reducer`, `eshu-mcp-server`, `eshu-bootstrap-index`, or
the other helper binaries that local service mode expects on `PATH`.

Plain `go install` names binaries after the command directory, so `./cmd/api`
becomes `api`, not `eshu-api`. Local Eshu service mode expects the
ESHU-prefixed runtime names on `PATH`, so use the repo installer when you are
developing Eshu:

```bash
./scripts/install-local-binaries.sh
```

By default the script installs to `GOBIN`, or to `$(go env GOPATH)/bin` when
`GOBIN` is unset.

The script installs these core binaries from `eshu-hq/eshu` (ingester and
projector are core-embedded, not a separate repository):

- owner and API binaries: `eshu`, `eshu-api`, `eshu-mcp-server`
- indexing and runtime binaries: `eshu-bootstrap-index`, `eshu-ingester`
  (embeds source-local projection in deployed stacks), `eshu-reducer`,
  `eshu-projector` (standalone local verification helper)
- collector binaries: `eshu-collector-git`, `eshu-collector-component-extension`
  (workflow coordination moved to the standalone
  [`eshu-workflow`](https://github.com/eshu-hq/eshu-workflow) satellite
  `claim-plane` and `workflow-coordinator` binaries, and extracted provider
  collectors ship in their own satellite images)
- operator helpers: `eshu-bootstrap-data-plane`, `eshu-admin-status`

Set `ESHU_VERSION=<version>` before running the script when you want the
installed binaries to report a specific build version. The default is `dev`.
Every installed Eshu binary supports a safe version probe before opening
telemetry, Postgres, the graph backend, queues, or HTTP listeners:

```bash
eshu --version
eshu-api --version
eshu-ingester -v
eshu-reducer -v
```

The service binaries (`eshu-api`, `eshu-ingester`, `eshu-reducer`, and friends)
are deployment-style binaries that connect to an external graph endpoint.

## Graph backend

Neo4j is the only supported graph backend for Eshu (Helm deployments and local
Docker Compose). NornicDB is retired and unsupported. Do not set
`ESHU_GRAPH_BACKEND=nornicdb`, and do not install or start a NornicDB process
for Eshu.

Start the graph with [Docker Compose](docker-compose.md). For a 60-second
zero-Docker code graph on one local git repository, use standalone
[`eshu-local`](https://github.com/eshu-hq/eshu-local).

## Use MCP

Connect assistants to the Compose MCP service. See [Local MCP](mcp-local.md)
for client setup.

## What still needs an API

Read-side CLI commands such as `eshu list`, `eshu stats`, and
`eshu analyze ...` call the HTTP API. Use Docker Compose or run `eshu-api`
separately when you need those API-backed commands.
