# Local MCP

MCP is how most AI assistants talk to Eshu. For local development and
evaluation, use the **Docker Compose MCP service** backed by Neo4j. The
workspace-local embedded owner (`eshu graph start` / workspace-local
`eshu mcp start`) depended on NornicDB, which is retired and unsupported
(ADR-001).

## Use the Compose MCP service (recommended)

From the root of this repository, start the default Neo4j Compose stack
(published pre-built images, binds `127.0.0.1` by default):

```bash
export ESHU_FILESYSTEM_HOST_ROOT="/path/to/repos"
export ESHU_API_KEY="$(openssl rand -hex 24)"
docker compose -f compose/docker-compose.yaml up -d
```

To build containers from a local `eshu` checkout while developing Eshu, use the
source-build Neo4j stack instead:

```bash
export ESHU_REPO_ROOT="/path/to/eshu"
export ESHU_FILESYSTEM_HOST_ROOT="/path/to/repos"
export ESHU_API_KEY="$(openssl rand -hex 24)"
docker compose -f compose/docker-compose.neo4j.yml up -d --build
```

The MCP service listens on `http://localhost:8081`:

- `compose/docker-compose.yaml` pins `ghcr.io/eshu-hq/eshu-mcp:0.4.0` with
  `ESHU_MCP_TRANSPORT: http`, serving Streamable HTTP at
  `http://localhost:8081/mcp`.
- `compose/docker-compose.neo4j.yml` builds from `ESHU_REPO_ROOT`'s
  `eshu/Dockerfile`; its embedded `eshu-mcp` version, transport path, and tool
  surface follow that `eshu` checkout.

## Configure an MCP client

For the default Compose stack (`http://localhost:8081/mcp`), point your MCP
client at `http://localhost:8081/mcp` with `Authorization: Bearer $ESHU_API_KEY`,
or follow [Connect MCP](https://github.com/eshu-hq/eshu/blob/main/docs/public/mcp/index.md)
in `eshu` for copy-paste client configs and `eshu-cli` setup commands (including
source-build `eshu/Dockerfile` transport details and hosted token/SSO
endpoints).

## Workspace-local owner (NornicDB retired)

> **NornicDB is retired and unsupported.** The workspace-local owner
> (`eshu graph start` and `eshu mcp start --workspace-root`) relied on
> embedded NornicDB. ADR-001 retires that backend for deployment and for
> local workspace runs. Use the Docker Compose MCP service above for local
> graph-backed development.

`eshu graph start` fails closed: managed local graph startup is not supported
for Neo4j. Point graph-backed MCP clients at the Compose MCP service, or at a
hosted Eshu deployment.

For a zero-Docker single-repository code graph, use standalone
[`eshu-local`](https://github.com/eshu-hq/eshu-local) (`eshu-local mcp`) on
embedded SQLite.

## What to ask first

Start with concrete questions:

- "Find `process_payment`."
- "Who calls this function?"
- "Trace this service to its deployment manifests."
- "What infrastructure does this workload use?"

For more examples, see [Ask from an Assistant](https://github.com/eshu-hq/eshu/blob/main/docs/public/tutorials/ask-from-assistant.md).
