# Run locally

Use these docs when you want Eshu running on your laptop. Pick one path first;
the details live on the linked page.

If this is your first time with Eshu, use
[First Successful Run](https://github.com/eshu-hq/eshu/blob/main/docs/public/getting-started/first-successful-run.md) before
choosing a deeper local mode. It closes the loop from startup to one indexed
repository and one useful answer.

## What you need

The default Docker Compose stack (`compose/docker-compose.yaml`) pulls the
published GA images (`ghcr.io/eshu-hq/eshu:0.1.0`, `eshu-api`, `eshu-mcp`) and
needs only a clone of this repo plus a local directory of repositories to index.
Source-build Compose variants (`docker-compose.neo4j.yml`, demo, and E2E stacks)
and the local-binaries path require a checkout of
[eshu](https://github.com/eshu-hq/eshu).

| Path | Tools | Backing services | Checkouts |
| --- | --- | --- | --- |
| Docker Compose | Docker with Compose | Postgres and Neo4j start as containers (published GA images by default; source-build overlays use `ESHU_REPO_ROOT`) | A clone of this repo (plus an `eshu` checkout only for source-build, demo, or E2E overlays) |
| Local binaries | Go toolchain | Embedded Postgres and embedded NornicDB inside the `eshu` process | An `eshu` checkout only; `./scripts/install-local-binaries.sh` lives there |

No satellite repository is needed for any local path.

## Pick a path

| Path | Start here when | Runtime shape |
| --- | --- | --- |
| [Docker Compose](docker-compose.md) | You are evaluating Eshu, testing the full product stack, or need the HTTP API and MCP services running together. | Containers for Postgres, the graph backend, schema migration, bootstrap indexing, API, MCP server, ingester, and reducer. |
| [Local binaries](local-binaries.md) | You are developing Eshu, testing `eshu graph start`, or running one workspace-local service from a checkout. | The local `eshu` owner process starts embedded Postgres, embedded NornicDB, `eshu-ingester`, and `eshu-reducer`. |

## Quick choice

- Start with [Docker Compose](docker-compose.md) when you want the easiest
  full-stack run or need API-backed CLI commands such as `eshu list`,
  `eshu stats`, `eshu find ...`, `eshu analyze ...`, `eshu map`, or
  `eshu trace service ...`.
- Start with [Local binaries](local-binaries.md) when you want fast rebuilds
  from source or want to test the local owner service that `eshu graph start`
  manages.
- Use [Local MCP](mcp-local.md) after the local owner service is running and
  you want an assistant or editor client to attach to the workspace.

## Important setup difference

The default Docker Compose stack pulls published GA images and runs Neo4j with
no source build; source-build overlays (`docker-compose.neo4j.yml`, demo, and
E2E stacks) build containers from an `eshu` checkout. Local binaries use
`./scripts/install-local-binaries.sh`, run from the `eshu` checkout, because
`go install .../cmd/eshu@latest` installs only the `eshu` binary, not the
Eshu-prefixed helper binaries that local service mode expects on `PATH`.

## Next Steps

- [Run Docker Compose](docker-compose.md)
- [Docker Compose E2E, Demo, and Profile Stacks](docker-compose-e2e-and-demo.md)
- [Run local binaries](local-binaries.md)
- [Connect MCP locally](mcp-local.md)
- [Index repositories](https://github.com/eshu-hq/eshu/blob/main/docs/public/use/index-repositories.md)
