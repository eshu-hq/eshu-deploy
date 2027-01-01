# eshu-deploy

> **New to Eshu?** Start at [eshu-hq/eshu](https://github.com/eshu-hq/eshu) ([Start Here](https://github.com/eshu-hq/eshu/blob/main/docs/public/start-here.md) · [Glossary](https://github.com/eshu-hq/eshu/blob/main/docs/public/glossary.md) · [Repository Map](https://github.com/eshu-hq/eshu/blob/main/REPOSITORIES.md)).

Status: pre-release deployment assets for Eshu. You use this repo to run Eshu.
The Eshu programs themselves live in [eshu](https://github.com/eshu-hq/eshu).

Eshu is a **self-hosted context graph** linking your code, dependencies,
infrastructure, and runtime into one graph you can query, with evidence. This
repo holds the files that start it:
a Helm chart for Kubernetes, Compose files for your laptop, GitOps examples,
and the guides in `docs/`. There's no Eshu application code here, and no
secrets. Images and schema setup stay owned by `eshu`. Learn what Eshu does
there. Come back here to run it.

## Pick your path

```mermaid
flowchart TD
  Start["Where will Eshu run?"]
  Laptop["Your laptop"]
  Team["A shared team service"]
  Compose["Docker Compose"]
  Helm["Kubernetes with Helm"]
  EKS["EKS variant"]
  GitOps["Argo CD variant"]
  Start --> Laptop --> Compose
  Start --> Team --> Helm
  Helm --> EKS
  Helm --> GitOps
```

In words: run Compose if Eshu lives on your laptop. Run Helm if your team
shares it. EKS and Argo CD are Helm with different wrapping, so start from
the Helm guide either way. The chart lives at `helm/eshu`, Compose files at
`compose/`, and GitOps examples at `gitops/`.

## When to use this repo, and when not to

Use this repo to run Eshu on your laptop, on Kubernetes, on Amazon EKS, or
through Argo CD. Don't use it to change how Eshu behaves. It won't build the
Eshu programs for you, and it won't create your cloud account, cluster,
database, or secrets. For code changes, head to
[eshu](https://github.com/eshu-hq/eshu) instead.

## What you need

| Path | Tools | Backing services | Source checkouts |
| --- | --- | --- | --- |
| Helm, published chart | `kubectl`, Helm 3.8+ | External PostgreSQL and Neo4j that you provide (Neo4j is the sole supported deployed graph backend) | None. The chart comes from `oci://ghcr.io/eshu-hq/charts/eshu` and runs the pre-built `ghcr.io/eshu-hq/eshu` image. |
| Helm, from this repo | `kubectl`, Helm 3.8+ | External PostgreSQL and Neo4j that you provide (Neo4j is the sole supported deployed graph backend) | A clone of this repo (`./helm/eshu`). No `eshu` checkout. |
| Docker Compose | Docker with Compose | Started for you as containers: default stack runs PostgreSQL + Neo4j (**Neo4j is the only validated graph backend**) | A clone of this repo only for `compose/docker-compose.yaml` (published pre-built images, no source build); add an `eshu` checkout (`ESHU_REPO_ROOT`) for local source builds with `compose/docker-compose.neo4j.yml`. |
| Local binaries (unvalidated) | Go toolchain | Embedded Postgres and embedded NornicDB inside the `eshu` process (not currently validated) | A checkout of `eshu` only. Use Docker Compose with Neo4j for local development until an embedded backend is qualified; see [Local binaries](docs/run-locally/local-binaries.md). |

Satellite repositories, such as extracted collectors, are never required for
a first install. You add them later, one at a time, through the chart values
described in [Run an extracted collector](docs/kubernetes/run-an-extracted-collector.md).

## Quickstart

Want a 60-second zero-Docker start on a single local git repository? Use
standalone [`eshu-local`](https://github.com/eshu-hq/eshu-local) (`eshu-local index`,
`eshu-local dead-code`, `eshu-local mcp` on embedded SQLite). For a
zero-credential org-scale demo on Docker, run `eshu demo up` using
[`eshu/scripts/install.sh`](https://github.com/eshu-hq/eshu/blob/main/scripts/install.sh);
see [Demo mode](https://github.com/eshu-hq/eshu/blob/main/docs/public/getting-started/first-five-questions.md).

### Shared service with the published Helm chart

Read [Prerequisites](docs/kubernetes/prerequisites.md) and
[Storage](docs/kubernetes/storage.md) first. You'll need a PostgreSQL database
and a Neo4j graph backend ready (Neo4j is the sole supported deployed graph
backend), because the chart installs neither for you. The
[Helm Quickstart](docs/kubernetes/helm-quickstart.md) covers the secrets and
the `values.eshu.yaml` you'll write. Then render and install the published
chart. Chart versions before `0.1.0` were pre-releases (stability is pre-GA
and breaking chart changes are tracked in
[`helm/eshu/Chart.yaml`](helm/eshu/Chart.yaml) and Eshu's
[`CHANGELOG.md`](https://github.com/eshu-hq/eshu/blob/main/CHANGELOG.md)), so
always pass `--version`; the `version:` in
[`helm/eshu/Chart.yaml`](helm/eshu/Chart.yaml) names the newest one:

```bash
export ESHU_CHART_VERSION="0.6.1"
helm template eshu oci://ghcr.io/eshu-hq/charts/eshu \
  --version "$ESHU_CHART_VERSION" --namespace eshu -f values.eshu.yaml
helm upgrade --install eshu oci://ghcr.io/eshu-hq/charts/eshu \
  --version "$ESHU_CHART_VERSION" --namespace eshu -f values.eshu.yaml
```

To install from a clone of this repo instead, use `./helm/eshu` as the chart:

```bash
helm template eshu ./helm/eshu --namespace eshu -f values.eshu.yaml
helm upgrade --install eshu ./helm/eshu --namespace eshu -f values.eshu.yaml
```

You're up when the render is clean, the schema Job completes, and the API
rollout succeeds. On EKS, use the same install with the steps in
[Deploy To EKS](docs/eks/index.md). With Argo CD, start from
`gitops/argocd/base/` and read [Argo CD and GitOps](docs/kubernetes/argocd.md).

### Full stack on a laptop with Docker Compose

You need Docker and a clone of this repo. The default stack pulls the
published pre-built images, so there is nothing to compile and no second
repository to clone. Point `ESHU_FILESYSTEM_HOST_ROOT` at a directory of
repositories to index, then run this from the root of this repo:

```bash
export ESHU_FILESYSTEM_HOST_ROOT="/path/to/repos"
docker compose -f compose/docker-compose.yaml up -d
curl -sS http://localhost:8080/health
```

You're up when the API on port 8080 and the MCP server on port 8081 answer.
The MCP server speaks Streamable HTTP at `http://localhost:8081/mcp` (the
legacy SSE transport remains available at `http://localhost:8081/sse`).
Copy what you need from [`.env.example`](.env.example) into a `.env` file and
pass it with `--env-file .env` (Compose does not read a `.env` at the root of
this repo on its own).

> **Local development only:** The Compose stacks ship default `change-me`
> passwords, a publicly known all-zero dev `ESHU_AUTH_SECRET_ENC_KEY`
> placeholder,
> and published host ports for workstation convenience. Never expose the
> Compose stack on a shared or untrusted network — use the Helm chart on
> Kubernetes for shared deployments.

The [Docker Compose guide](docs/run-locally/docker-compose.md) takes you the
rest of the way, including the other Compose files and how to tell whether
indexing finished.

## How it works, in short

You supply settings and secrets. These assets start the Eshu services. A
setup job prepares the databases, the ingester stores facts in Postgres, and
the reducer links them into your graph backend. You read it back through the
API and MCP server. [Concepts](docs/concepts/README.md) explains both the
Compose and Kubernetes shapes in plain words,
[Diagrams](docs/diagrams/README.md) draws them, and
[Guides](docs/guides/README.md) covers day-to-day running.

## Documentation

| You want to | Read |
| --- | --- |
| Browse everything | [Documentation index](docs/README.md) |
| Get running, shortest path | [Getting started](docs/getting-started/README.md) |
| Understand what runs where | [Concepts](docs/concepts/README.md) and [Diagrams](docs/diagrams/README.md) |
| Operate, upgrade, or recover | [Guides](docs/guides/README.md) |
| Look up versions and settings | [Reference](docs/reference/README.md) |
| Wire traces, metrics, and scraping | [Telemetry](docs/reference/telemetry.md) |
| Run Eshu on your laptop | [Run locally](docs/run-locally/index.md) |
| Run the full local stack | [Docker Compose](docs/run-locally/docker-compose.md) |
| Run a shared Kubernetes service | [Deploy to Kubernetes](docs/kubernetes/index.md) |
| Install with Helm, step by step | [Helm Quickstart](docs/kubernetes/helm-quickstart.md) |
| Run on Amazon EKS | [Deploy To EKS](docs/eks/index.md) |
| Sync from Git with Argo CD | [Argo CD and GitOps](docs/kubernetes/argocd.md) |
| See a tiny manifest example only | [Minimal manifests](docs/kubernetes/index.md#minimal-manifests) |
| Check tested version pairs | [Compatibility Matrix](docs/compatibility-matrix.md) |

Once Eshu is running, head to
[Start Here](https://github.com/eshu-hq/eshu/blob/main/docs/public/start-here.md),
read the [Glossary](https://github.com/eshu-hq/eshu/blob/main/docs/public/glossary.md),
browse the [Repository Map](https://github.com/eshu-hq/eshu/blob/main/REPOSITORIES.md), or check
[Collector and Reducer Readiness](https://github.com/eshu-hq/eshu/blob/main/docs/public/reference/collector-reducer-readiness.md) before enabling
opt-in collectors.

## Contributing, security, and license

See [CONTRIBUTING.md](CONTRIBUTING.md) for local checks. Run `make ci`
before you push. Please use the [Security policy](SECURITY.md) for
vulnerabilities, not a public issue. The license is MIT; see [LICENSE](LICENSE). The chart metadata in `helm/eshu/Chart.yaml` also lists `MIT`
for the chart.
