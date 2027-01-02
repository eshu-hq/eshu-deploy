# Getting started

The shortest path to a running Eshu. Pick the row that matches where Eshu
will live, and follow the linked guide. The detail lives there, not here.

## What you need

| Path | Tools | Backing services | Source checkouts |
| --- | --- | --- | --- |
| Helm, published chart | `kubectl`, Helm 3.8+ | External Postgres and Neo4j that you provide | None. The chart and the `ghcr.io/eshu-hq/eshu` image are pre-built. |
| Helm, from this repo | `kubectl`, Helm 3.8+ | External Postgres and Neo4j that you provide | A clone of this repo. No `eshu` checkout. |
| Docker Compose | Docker with Compose | Started for you as containers (Postgres + Neo4j) | A clone of this repo only for `compose/docker-compose.yaml` (published pre-built images); add an `eshu` checkout for local source builds (`compose/docker-compose.neo4j.yml`). |
| Local binaries (unvalidated) | Go toolchain | Embedded Postgres and embedded NornicDB inside the `eshu` process (not currently validated) | A checkout of `eshu` only. Use Docker Compose with Neo4j for local development until an embedded backend is qualified. |

Satellite repositories, such as extracted collectors, are never required for
a first install. They ship as release images that you enable later through
chart values; see
[Run an extracted collector](../kubernetes/run-an-extracted-collector.md).

## As a shared team service

Read [Prerequisites](../kubernetes/prerequisites.md) and
[Storage](../kubernetes/storage.md) first. You'll need a Postgres database
and a Neo4j graph backend ready, because the chart installs neither for you.
Then follow the [Helm Quickstart](../kubernetes/helm-quickstart.md), which
covers the secrets and the `values.eshu.yaml` you'll write.

With the published chart, no checkout is needed. Versions before `0.1.0`
were pre-releases, so always pass `--version`; the `version:` in
[`helm/eshu/Chart.yaml`](../../helm/eshu/Chart.yaml) names the newest one:

```bash
export ESHU_CHART_VERSION="0.6.2"
helm template eshu oci://ghcr.io/eshu-hq/charts/eshu \
  --version "$ESHU_CHART_VERSION" --namespace eshu -f values.eshu.yaml
helm upgrade --install eshu oci://ghcr.io/eshu-hq/charts/eshu \
  --version "$ESHU_CHART_VERSION" --namespace eshu -f values.eshu.yaml
```

From a clone of this repo, use `./helm/eshu` as the chart:

```bash
helm template eshu ./helm/eshu --namespace eshu -f values.eshu.yaml
helm upgrade --install eshu ./helm/eshu --namespace eshu -f values.eshu.yaml
```

You're up when the render is clean, the schema Job completes, and the API
rollout succeeds. On EKS, use the same install with the steps in
[Deploy To EKS](../eks/index.md). With Argo CD, start from
`gitops/argocd/base/` and read
[Argo CD and GitOps](../kubernetes/argocd.md).

## On your laptop

For a 60-second zero-Docker code graph on a single local git repository, use
standalone [`eshu-local`](https://github.com/eshu-hq/eshu-local) (`eshu-local index`,
`eshu-local dead-code`, `eshu-local mcp` on embedded SQLite). For a
zero-credential org-scale demo on Docker, run `eshu demo up` using
[`eshu/scripts/install.sh`](https://github.com/eshu-hq/eshu/blob/main/scripts/install.sh);
see [Demo mode](https://github.com/eshu-hq/eshu/blob/main/docs/public/getting-started/first-five-questions.md).

For the full stack, you need Docker and a clone of this repo. The default
stack pulls the published pre-built images, so there is nothing to compile
and no second repository to clone. Point `ESHU_FILESYSTEM_HOST_ROOT` at a
directory of repositories to index, then run this from the root of this repo:

```bash
export ESHU_FILESYSTEM_HOST_ROOT="/path/to/repos"
docker compose -f compose/docker-compose.yaml up -d
curl -sS http://localhost:8080/health
```

You're up when the API on port 8080 and the MCP server on port 8081 answer.
The MCP server speaks Streamable HTTP at `http://localhost:8081/mcp` (the
legacy SSE transport remains available at `http://localhost:8081/sse`).
Then follow the [Docker Compose guide](../run-locally/docker-compose.md). It
lists the other Compose files and explains how to tell whether indexing
finished. The [Run locally](../run-locally/index.md) page compares the local
paths, including local binaries and local MCP.

## Before you start

- Copy what you need from [`.env.example`](../../.env.example) into a `.env`
  file and pass it with `docker compose --env-file .env ...` (Compose does not
  read a `.env` at the root of this repo on its own). **Local development
  only:** the Compose stacks ship default `change-me` passwords and a publicly
  known all-zero dev `ESHU_AUTH_SECRET_ENC_KEY` placeholder for workstation
  convenience, with host ports bound to `127.0.0.1` by default
  (`ESHU_BIND_ADDR`). Never expose Compose on a shared or untrusted network —
  use the Helm chart with real Kubernetes Secrets instead.
- New to Eshu itself? Learn what it does in
  [eshu](https://github.com/eshu-hq/eshu) first. This repo only runs it.
- Want the shapes first? [Diagrams](../diagrams/README.md) draws both paths.
