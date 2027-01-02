# Run locally

Use these docs when you want Eshu running on your laptop. For a 60-second
zero-Docker code graph on one local git repository, use standalone
[`eshu-local`](https://github.com/eshu-hq/eshu-local) (embedded SQLite, CLI +
stdio MCP). For the full org-scale stack on your laptop, **Docker Compose with
Neo4j** is the supported local path for both evaluation and local Eshu
development. Embedded NornicDB local binary mode (`eshu graph start`) is **not
currently validated** until NornicDB or another embedded graph backend is
qualified.

If this is your first time with Eshu, use
[First Successful Run](https://github.com/eshu-hq/eshu/blob/main/docs/public/getting-started/first-successful-run.md) before
choosing a deeper local mode. It closes the loop from startup to one indexed
repository and one useful answer.

## What you need

The default Docker Compose stack (`compose/docker-compose.yaml`) pulls the
published pre-built images (`ghcr.io/eshu-hq/eshu:0.1.2`, `eshu-api:0.8.0`,
`eshu-mcp:0.4.0`) with
Neo4j and Postgres and needs only a clone of this repo plus a local directory
of repositories to index; the SSO/MCP E2E stack (`compose/docker-compose.e2e.yaml`)
likewise pulls digest-pinned pre-built GHCR images for its Eshu and mock
services (alongside the base Postgres and Neo4j images) with no source build
and no `eshu` checkout. Source-build Compose variants (`docker-compose.neo4j.yml`,
demo, and remote-E2E stacks) and host helper binaries require a checkout of
[eshu](https://github.com/eshu-hq/eshu).

| Path | Tools | Backing services | Checkouts |
| --- | --- | --- | --- |
| Docker Compose (supported) | Docker with Compose | Postgres and Neo4j start as containers (published pre-built images for the default and SSO/MCP E2E stacks; source-build overlays use `ESHU_REPO_ROOT`) | A clone of this repo (plus an `eshu` checkout only for source-build, demo, or remote-E2E overlays) |
| Local binaries (unvalidated) | Go toolchain | Embedded Postgres and embedded NornicDB inside the `eshu` process (not currently validated) | An `eshu` checkout only; `./scripts/install-local-binaries.sh` lives there |

No satellite repository is needed for any local path.

## Pick a path

| Path | Status | Start here when | Runtime shape |
| --- | --- | --- | --- |
| [Docker Compose](docker-compose.md) | Supported | You are evaluating Eshu, developing Eshu locally, or need the HTTP API and MCP services running together. | Containers for Neo4j, Postgres, schema migration, bootstrap indexing, API, MCP server, ingester, reducer, and projector. Use `compose/docker-compose.yaml` for published images or `compose/docker-compose.neo4j.yml` to build from a local `eshu` checkout. |
| [Local binaries](local-binaries.md) | Unvalidated (embedded NornicDB) | You are installing host helper binaries (`eshu index`, `eshu admin`) or explicitly validating NornicDB for future embedded local work. | The local `eshu` owner process starts embedded Postgres, embedded NornicDB, the core-embedded ingester/projector (`eshu-ingester`), and `eshu-reducer` (built from `eshu-hq/eshu`, not a separate repository). Embedded NornicDB is not currently validated; use Docker Compose for local development instead. |

## Quick choice

- Start with [Docker Compose (`compose/docker-compose.yaml`)](docker-compose.md)
  for the full Neo4j + Postgres stack with published pre-built images (no
  `eshu` checkout or source build needed).
- Use [Docker Compose (`compose/docker-compose.neo4j.yml`)](docker-compose.md)
  with `ESHU_REPO_ROOT` when you are developing Eshu and want your local source
  changes built into the containers.
- Use [Local MCP](mcp-local.md) to connect an assistant or editor client to the
  Compose MCP service (`http://localhost:8081/mcp` on the default stack).
- Avoid embedded [Local binaries](local-binaries.md) (`eshu graph start`) for
  routine local development until NornicDB or another embedded graph backend is
  validated.

## Important setup difference

The default Docker Compose stack and the SSO/MCP E2E stack
(`docker-compose.e2e.yaml`) pull published pre-built images and run Neo4j with
no source build; source-build overlays (`docker-compose.neo4j.yml`, demo, and
remote-E2E stacks) build containers from an `eshu` checkout. Host binary
installs use `./scripts/install-local-binaries.sh`, run from the `eshu`
checkout, because `go install .../cmd/eshu@latest` installs only the `eshu`
binary, not the Eshu-prefixed helper binaries on `PATH`.

## Next Steps

- [Run Docker Compose](docker-compose.md)
- [Docker Compose E2E, Demo, and Profile Stacks](docker-compose-e2e-and-demo.md)
- [Connect MCP locally](mcp-local.md)
- [Local binaries (unvalidated embedded mode)](local-binaries.md)
- [Index repositories](https://github.com/eshu-hq/eshu/blob/main/docs/public/use/index-repositories.md)
