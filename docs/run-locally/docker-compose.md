# Docker Compose

> **Local development only.** These Compose stacks ship default `change-me`
> passwords and a publicly known all-zero `ESHU_AUTH_SECRET_ENC_KEY`
> placeholder for workstation convenience. Published host ports bind to
> `127.0.0.1` by default (via `ESHU_BIND_ADDR`), so do **not** override them
> onto untrusted networks or use Compose for shared/production deployments —
> use [Helm on Kubernetes](../kubernetes/helm-quickstart.md) with Neo4j
> instead.

Use Docker Compose for both local evaluation and local Eshu development: it
runs the full local product stack (API, MCP, ingestion, reduction, projector,
Postgres, and Neo4j). Use `compose/docker-compose.yaml` for published pre-built
images, or `compose/docker-compose.neo4j.yml` with `ESHU_REPO_ROOT` when
editing Eshu source code. Embedded [Local binaries](local-binaries.md)
(`eshu graph start`) relied on NornicDB, which is retired and unsupported
(ADR-001). Use Compose with Neo4j for local graph development.

## What You Need

- Docker with the Compose plugin.
- For the default stack (`docker-compose.yaml`) and the SSO/MCP E2E stack
  (`docker-compose.e2e.yaml`), nothing else: both pull published pre-built
  images (`ghcr.io/eshu-hq/eshu`, `ghcr.io/eshu-hq/eshu-api`,
  `ghcr.io/eshu-hq/eshu-mcp`, plus the mock identity images for E2E), so there
  is no source build and no [eshu](https://github.com/eshu-hq/eshu) checkout to
  clone. The source-build stacks (`docker-compose.neo4j.yml`, the demo and
  remote-E2E stacks) still build from an `eshu` checkout, as noted below.
- Postgres and Neo4j run as containers inside the stack, so you do not
  provision them yourself.

## Where To Run These Commands

The Compose files live in `compose/` in this repository. Run commands from the
root of this repository with `-f compose/<file>` (if any lower-level reference
example below omits the `-f compose/...` flag, include it when running from
the repository root). The default stack needs only the directory of
repositories to index:

```bash
export ESHU_FILESYSTEM_HOST_ROOT="/path/to/repos"
docker compose -f compose/docker-compose.yaml up -d
```

`docker-compose.neo4j.yml` and
`docker-compose.remote-e2e.runtime.yaml` resolve `eshu` source paths
(`build.context`, `/app-src`, and default `/fixtures`) from `ESHU_REPO_ROOT`
(defaulting to `.`), while `docker-compose.neo4j.yml`,
`docker-compose.e2e.yaml`, and `docker-compose.telemetry.yml` resolve
`eshu-deploy` assets (`compose/` extends targets,
`helm/eshu/files/api-role-grants`, `observability/otel-collector-config.yaml`)
from `ESHU_DEPLOY_CHECKOUT` (defaulting to `..` relative to `compose/`).

Run `docker-compose.neo4j.yml` from the `eshu-deploy` root by setting
`ESHU_REPO_ROOT` (no `--project-directory` needed):

```bash
export ESHU_REPO_ROOT="/path/to/eshu"
docker compose -f compose/docker-compose.neo4j.yml up --build
```

Or pass `--project-directory "$ESHU_REPO_ROOT"` together with
`ESHU_DEPLOY_CHECKOUT` set to your `eshu-deploy` checkout root:

```bash
export ESHU_DEPLOY_CHECKOUT="$(git rev-parse --show-toplevel)"
export ESHU_REPO_ROOT="/path/to/eshu"
docker compose --project-directory "$ESHU_REPO_ROOT" \
  -f compose/docker-compose.neo4j.yml up --build
```

Compose reads `.env` from the project directory: `compose/` by default, or
your `eshu` checkout when you pass `--project-directory`. It does not read a
`.env` at the root of this repository. Keep your copy of `.env.example`
wherever you like and pass it explicitly with `--env-file`, for example
`docker compose --env-file .env -f compose/docker-compose.yaml up -d`.

The demo stack also mounts `eshu` test fixtures and cassettes. Start it with
`eshu demo up` using
[`eshu/scripts/install.sh`](https://github.com/eshu-hq/eshu/blob/main/scripts/install.sh);
see [Demo mode](https://github.com/eshu-hq/eshu/blob/main/docs/public/getting-started/first-five-questions.md).

## Choose A Compose File

| Compose file or profile | What it starts | Use it when |
| --- | --- | --- |
| `docker-compose.yaml` | Default stack (pre-built images, no source build): Neo4j, Postgres, migration, `db-api-roles` (provisions 3 least-privilege Postgres roles for `eshu-api`), workspace setup, bootstrap indexing, published `eshu-api` (3 cohesive Postgres pools, `ESHU_API_DRAIN_BUDGET=390s`, `ESHU_API_GRAPH_READ_*` graph reads), published `eshu-mcp`, ingester, reducer, and an always-on projector (`eshu-ingester --role=project`). | You want the normal local product stack. |
| `docker-compose.neo4j.yml` | Source-build Neo4j variant of the default stack (builds the Eshu services from an `eshu` checkout instead of pulling the published images). Includes the workflow-coordinator profile but not the default webhook profile. | You are developing Eshu itself and want your local changes in the stack. |
| `docker-compose.telemetry.yml` | Jaeger, OpenTelemetry collector, and OTLP export settings. | You need local traces or metrics export. |
| `--profile workflow-coordinator` | Adds the extracted `eshu-workflow` satellite (`workflow-db-init`, `claim-plane`, `workflow-coordinator-config`, `workflow-coordinator`) to the default or Neo4j stack. | You are testing collector claims, scheduling, or control-plane behavior. |
| `--profile webhook` | Adds the webhook satellite (provider edge) and intake host (durable trigger store) to the default stack. | You are testing webhook-driven freshness or external event ingestion locally. |
| `docker-compose.remote-e2e.yaml` | Standalone remote proof stack with runtime services, preflight, workflow coordination, webhook satellite plus intake host, and cloud/package/registry collectors. | You are on an EC2 or VPN-attached host and need a full remote collector proof. |
| `docker-compose.demo.yaml` | Standalone, credential-free demo stack: corpus staging, one-shot cassette collectors, a deferred-relationship maintenance orchestrator, API, and MCP. Answers the five `specs/demo-first-answers.v1.yaml` questions. | You want a working correlated-graph demo with zero credential env, or you are proving the first-five-minutes onboarding path. |
| `docker-compose.e2e.yaml` | Standalone, minimal pre-built fresh-stack for the browser SSO and MCP-identity auth E2E suites (overridable digest-pinned GHCR images, no source build): Neo4j (the digest-pinned image from `docker-compose.neo4j.yml`), Postgres, migration, workspace setup, the API, MCP server, synthetic mock OIDC IdPs, and mock GitHub. No ingester, reducer, projector, or collectors, and zero seeded local identities. | You are proving the SSO login or MCP-identity flow against a fresh, zero-corpus stack. |

## Default Stack

Start the default stack from the repository root. It pulls the published
pre-built images, so there is nothing to compile and no second repository to
clone — just point `ESHU_FILESYSTEM_HOST_ROOT` at a directory of repositories
to index:

```bash
export ESHU_FILESYSTEM_HOST_ROOT="/path/to/repos"
docker compose -f compose/docker-compose.yaml up -d
curl -sS http://localhost:8080/health
```

The default stack uses Neo4j for graph storage (the sole supported deployed
graph backend) and Postgres for relational state, facts, queues, status,
content, and recovery data. The MCP server speaks Streamable HTTP at
`http://localhost:8081/mcp`; the legacy SSE transport remains available at
`http://localhost:8081/sse`.

| Service | Responsibility |
| --- | --- |
| `neo4j` | Graph database. |
| `postgres` | Facts, queues, status, content, recovery, and read-model state. |
| `db-migrate` | One-shot Postgres and graph schema bootstrap. |
| `workspace-setup` | One-shot `/data/.eshu`, `/data/repos`, and optional `.eshuignore` setup. |
| `bootstrap-index` | One-shot initial indexing and first projection pass. |
| `eshu` | HTTP API runtime on `localhost:8080`. |
| `mcp-server` | MCP HTTP runtime on `localhost:8081`. |
| `ingester` | Continuous repository sync, discovery, parsing, and fact emission. |
| `resolution-engine` | Reducer queue drain, graph projection, repair, and shared materialization. |
| `projector` | Always-on source-local projector, gated only on schema + workspace setup (NOT bootstrap-index). Drains stranded `retrying` projector work items that bootstrap-index leaves behind on a canonical-write failure, so a failed bootstrap cannot permanently wedge convergence. Matches the Helm ungated-ingester topology. |

On a fresh Compose database, `db-migrate` sets
`ESHU_DEFER_CONTENT_SEARCH_INDEXES=true`. It creates the content tables without
the four exact substring-search trigram GIN indexes, and `bootstrap-index`
restores those indexes after source-local content projection drains. API and
MCP all-repository substring searches return `503` while the durable lifecycle
is `not_built`, `building`, or `failed`; repository-scoped content reads remain
available. Existing indexes are never dropped, so preserved-volume restarts
and upgrades keep their steady-state read path. A failed or interrupted final
build is retried idempotently by the next `bootstrap-index` run. If your pinned
`POSTGRES_IMAGE` is below PostgreSQL 18.7 (check `SHOW server_version`), a
code-topic or change-surface request whose topic expands to 16 search terms
answers a permanent `503` (`snapshot_export_unqualified`) until you declare the
exact build; see [Postgres Operations](https://github.com/eshu-hq/eshu/blob/main/docs/public/reference/postgres-operations.md).

## Bootstrap Admin Credential

`ESHU_AUTH_BOOTSTRAP_MODE` defaults to `generated`: on first boot, with
no local identities yet, the `eshu` service seals a freshly generated
one-time admin username/password/recovery-code bundle with
`ESHU_AUTH_SECRET_ENC_KEY`, a base64-encoded 32-byte data-encryption key (see
[Environment Variable Reference](https://github.com/eshu-hq/eshu/blob/main/docs/public/reference/env-registry/api-and-auth.md#auth)). Without a
configured DEK, `generated` mode fails closed and the API never starts.

The default and Neo4j Compose files ship a fixed, publicly-known, all-zero
`ESHU_AUTH_SECRET_ENC_KEY` placeholder so the stack boots without extra setup
and survives a `docker compose down`/`up` cycle (a randomly-generated key
would strand the sealed credential after every restart). This value is
**never** appropriate outside local development — set your own
`ESHU_AUTH_SECRET_ENC_KEY` (or `ESHU_AUTH_SECRET_ENC_KEY_FILE`) before
deploying anywhere the stack's data matters. Retrieve the generated
credential with `eshu admin initial-credential`, or set
`ESHU_ADMIN_USERNAME`/`ESHU_ADMIN_PASSWORD` to seed a specific admin instead
(no DEK required: the operator-supplied password is never sealed, only
hashed, and the one-time MFA recovery code prints to the startup banner and
is never retrievable again), or set
`ESHU_AUTH_BOOTSTRAP_MODE=sso-only`/`disabled` to skip local admin seeding
entirely.

## Semantic Provider Modes

The default stack is a no-external-provider semantic mode with deterministic
local hash search vectors enabled. Leave
`ESHU_SEMANTIC_PROVIDER_PROFILES_JSON`,
`ESHU_SEMANTIC_EXTRACTION_POLICY_JSON`, and
`ESHU_SEMANTIC_SEARCH_PROVIDER_PROFILE_ID` unset to keep source-only indexing,
documentation fact reads, API reads, MCP tools, and reducer projection free of
external provider calls. Compose sets
`ESHU_SEMANTIC_SEARCH_LOCAL_EMBEDDER` to
`${ESHU_SEMANTIC_SEARCH_LOCAL_EMBEDDER:-auto_hash}`, so API, MCP, and reducer
share the same selector. `auto_hash` yields to one governed `search_documents`
provider profile when provider profile and source policy variables are set, and
otherwise uses the local hash embedder. In the no-provider mode
`/api/v0/status/semantic-extraction` still reports semantic extraction as
unavailable or policy-disabled instead of failing ingestion, while semantic
search can use local vector rows built from curated search documents.

The `eshu`, `mcp-server`, and `resolution-engine` services pass optional
semantic provider variables through when they are set in the Compose
environment. API, MCP, and reducer use the same selector: `hash` and
`local_hash` force deterministic local vectors, `auto_hash` prefers one
governed `search_documents` provider profile and falls back to local hash, and
an unset local override allows provider-only auto-selection. If more than one
eligible search provider profile is configured, set
`ESHU_SEMANTIC_SEARCH_PROVIDER_PROFILE_ID`.

First-run diagnostic: after bootstrap and reducer projection finish, call
`/api/v0/search/semantic` with a bounded semantic search request and inspect
`retrieval_state`:

```bash
curl -sS http://localhost:8080/api/v0/search/semantic \
  -H 'Content-Type: application/json' \
  -d '{"repo_id":"local","query":"deployment entrypoints","mode":"semantic","limit":5,"timeout_ms":1000}'
```

`semantic_active` means compatible vector rows are ready and serving
`mode=semantic` requests. `index_unready` means the selected embedder is
configured but vector rows are not ready yet; check reducer progress and retry
after projection catches up. `semantic_unavailable` means the service was
started without either an auto/local hash selector or a governed
`search_documents` provider profile. Use
`/api/v0/status/semantic-extraction` to inspect real-provider governance state;
the no-external-provider default keeps semantic extraction unavailable while
local semantic search remains no-network.

For a local gateway or Ollama-style development profile, use the
`local_dev_profile` credential-source kind and store only a profile handle in
the provider JSON. Do not put a local endpoint token, provider key, prompt body,
or provider response in the environment:

```bash
export ESHU_SEMANTIC_PROVIDER_PROFILES_JSON='{"profiles":[{"profile_id":"semantic-local-ollama","provider_kind":"ollama","credential_source":{"kind":"local_dev_profile","handle":"ollama-local"},"model_id":"llama3.1:8b","source_classes":["documentation"],"source_policy_configured":true}]}'
export ESHU_SEMANTIC_EXTRACTION_POLICY_JSON='{"policy_id":"semantic-local-docs","enabled":true,"rules":[{"rule_id":"docs-local","provider_profile_id":"semantic-local-ollama","source_classes":["documentation"],"scopes":[{"kind":"repository","id":"local"}],"source_allowlist":[{"kind":"all","value":"*"}],"settings":{"limits":{"max_chunk_bytes":8192,"max_tokens_per_chunk":2048,"max_daily_tokens":50000},"redaction":{"mode":"strict","policy_ref":"semantic-redaction-v1"},"retention":{"posture":"metadata_only","prompt":"none","response":"hash_only"}}}]}'
docker compose -f compose/docker-compose.yaml up eshu mcp-server
```

For a secret-backed development profile, keep the provider key in the
referenced environment variable and keep the profile JSON to handles and model
metadata:

```bash
# Load DEEPSEEK_API_KEY from a private env file or shell secret manager first.
export ESHU_SEMANTIC_PROVIDER_PROFILES_JSON='{"profiles":[{"profile_id":"semantic-docs-deepseek","provider_kind":"deepseek","credential_source":{"kind":"environment_variable","handle":"DEEPSEEK_API_KEY"},"model_id":"deepseek-chat","source_classes":["documentation"],"source_policy_configured":true}]}'
export ESHU_SEMANTIC_EXTRACTION_POLICY_JSON='{"policy_id":"semantic-local-docs","enabled":true,"rules":[{"rule_id":"docs-local","provider_profile_id":"semantic-docs-deepseek","source_classes":["documentation"],"scopes":[{"kind":"repository","id":"local"}],"source_allowlist":[{"kind":"path_prefix","value":"docs/"}],"settings":{"limits":{"max_chunk_bytes":8192,"max_tokens_per_chunk":2048,"max_daily_tokens":100000,"max_daily_cost_micros":2500000},"redaction":{"mode":"strict","policy_ref":"semantic-redaction-v1"},"retention":{"posture":"metadata_only","prompt":"none","response":"hash_only"}}}]}'
docker compose -f compose/docker-compose.yaml up eshu mcp-server
```

The examples above configure semantic extraction for documentation source
classes. Search embeddings use the same provider-profile registry but require
`source_classes:["search_documents"]`, `embedding_dimensions`, an endpoint
profile id, and source policy for search documents. Hosted deployments should
use the governed provider-profile and source-policy path, with credentials
supplied by Kubernetes Secrets, Vault-style handles, or workload identity rather
than shell history or Compose command lines.

### Pinned Neo4j and pre-built images

Every service in `compose/docker-compose.yaml` defaults to an immutable,
digest-pinned multi-arch image that can be overridden via environment variable:

- `NEO4J_IMAGE`: `neo4j:2026-community@sha256:eabfbb042bdaca2fd5e1950db1329b22c794eee80f0eacc4e7a729d44b2e863f`
- `POSTGRES_IMAGE`: `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5`
- `PYTHON_IMAGE`: `python:3.13-alpine@sha256:2dafa4c95926379dcc636436837cce19e084c7c42cf65f141e011529febca06e` (used by `workflow-coordinator-config`)
- `ESHU_IMAGE`: `ghcr.io/eshu-hq/eshu:0.1.2@sha256:e30141167864e7c8e7954c63ebfb6df5b3705979898582e1b92eccf4d2a35f9b` (core services)
- `ESHU_API_IMAGE`: `ghcr.io/eshu-hq/eshu-api:0.8.0@sha256:e3c81381d4e2f8a4f89374657099c92d045e7a8f193f29afad0ecbff76a019b1` (HTTP API)
- `ESHU_MCP_IMAGE`: `ghcr.io/eshu-hq/eshu-mcp:0.4.0@sha256:df22197c73e3062da876ecf1ed8a49f0bcda326a98ecc204c419179d9d3ed975` (MCP server)
- `ESHU_COLLECTOR_GIT_IMAGE`: `ghcr.io/eshu-hq/eshu-collector-git:v0.3.0@sha256:fd6ecdb23f8f298c6a7a827bde455b0514521fc7b4b8c755256371d2c17dc656` (seeded into `/data/.eshu/collector-git/collector` by `git-satellite-seed` for `bootstrap-index` and `ingester`; override with `ESHU_COLLECTOR_GIT_IMAGE` / `ESHU_COLLECTOR_GIT_IMAGE_REF` / `ESHU_COLLECTOR_GIT_SATELLITE_BINARY`)
- `ESHU_WORKFLOW_IMAGE`: `ghcr.io/eshu-hq/eshu-workflow:v0.3.0@sha256:b388e05c7e3e9622b86f40897f53f359c2afec0e3bd0166328f51e8568a4bbe8` (`--profile workflow-coordinator`)
- `ESHU_WEBHOOK_IMAGE`: `ghcr.io/eshu-hq/eshu-webhook:v0.2.0@sha256:63d7ffdea4af7dece9a4a124d7904de764adda5e5dcc63e560e4f2015d0efb53` (`--profile webhook`)

Starting the stack is a pull, not a build:

```bash
export ESHU_FILESYSTEM_HOST_ROOT="/path/to/repos"
docker compose -f compose/docker-compose.yaml pull
docker compose -f compose/docker-compose.yaml up -d
```

The `eshu-api` and `eshu-mcp` images are distroless (no shell or `curl`), so
those two services carry no Compose healthcheck; probe them from the host at
`http://localhost:8080/health` and `http://localhost:8081/mcp` instead.

### Existing graph volumes

Changing the graph image does not make an existing graph volume safe to
reuse automatically. For an upgrade, stop every Eshu graph writer and
preserve a snapshot or copy of the `neo4j_data` volume first. Follow
[Rebuild the graph from facts](https://github.com/eshu-hq/eshu/blob/main/docs/public/operate/graph-rebuild-from-facts.md)
using the preserved Postgres fact store. Verify terminal queues and the
required API/MCP graph truth before cutting traffic over.

Roll back by restoring the preserved old volume or by rebuilding another
fresh graph from Postgres facts.

Optional semantic extraction is configured separately through provider profiles
and source policy; see
[Search Retrieval Contract](https://github.com/eshu-hq/eshu/blob/main/docs/public/reference/search-retrieval-contract.md).

## Ask Eshu

The Ask Eshu endpoint (`POST /api/v0/ask`) and the `ask` MCP tool are
default-off. Both require `ESHU_ASK_ENABLED=true` **and** a valid
`agent_reasoning` provider profile in `ESHU_SEMANTIC_PROVIDER_PROFILES_JSON`.
When either condition is unmet, the endpoint returns `503` and
`GET /api/v0/status/answer-narration` reports `provider_unavailable`.

The `eshu` and `mcp-server` services pass these variables through when set in
the Compose environment; they are empty by default so the default stack
behaviour is unchanged.

| Variable | Purpose | Default |
| --- | --- | --- |
| `ESHU_ASK_ENABLED` | Set to `true` to enable the ask endpoint and tool. | off |
| `ESHU_ASK_NARRATION_ENABLED` | Set to `true` to permit governed answer narration (requires `ESHU_ASK_ENABLED=true`). | off |
| `ESHU_ASK_MAX_ITERATIONS` | Maximum agent-loop reasoning iterations. Raise it for weaker providers that need more tool-call rounds to reach a supported answer instead of returning empty partial answers; values are clamped to a ceiling of `32`. | engine default (`6`) |
| `ESHU_ASK_MAX_TOOL_CALLS_PER_TURN` | Maximum tool calls dispatched per completion turn; same parse, default, and clamp rules as `ESHU_ASK_MAX_ITERATIONS` (ceiling `16`). | engine default |
| `DEEPSEEK_API_KEY` | API key for DeepSeek; referenced by the example profile below. Keep in a private env file — never commit a real key. | unset |

To enable Ask Eshu with a DeepSeek provider, load the key from a private env
file or shell secret manager and set the profile JSON before starting Compose:

```bash
# Load DEEPSEEK_API_KEY from a private env file or shell secret manager first.
export DEEPSEEK_API_KEY=<your-key>
export ESHU_ASK_ENABLED=true
export ESHU_ASK_NARRATION_ENABLED=true
export ESHU_SEMANTIC_PROVIDER_PROFILES_JSON='{"profiles":[{"profile_id":"ask-deepseek","provider_kind":"deepseek","credential_source":{"kind":"environment_variable","handle":"DEEPSEEK_API_KEY"},"model_id":"deepseek-chat","source_classes":["agent_reasoning"]}]}'
docker compose -f compose/docker-compose.yaml up eshu mcp-server
```

Verify the posture after the stack is healthy:

```bash
curl -sS http://localhost:8080/api/v0/status/answer-narration | jq .
```

`available` means all gates are open. `provider_unavailable` means
`ESHU_ASK_ENABLED` is unset or the provider adapter failed to construct (check
that `DEEPSEEK_API_KEY` is exported and the profile JSON is valid).
`provider_traffic_disabled` means the profile loaded but narration was not
opened (`ESHU_ASK_NARRATION_ENABLED` is unset or not `true`).

## Neo4j Stack (Matches Production)

Start the Neo4j-backed stack from the root of this repository with
`ESHU_REPO_ROOT` pointing at your `eshu` checkout (`ESHU_DEPLOY_CHECKOUT`
defaults to `..` relative to `compose/`):

```bash
export ESHU_REPO_ROOT="/path/to/eshu"
docker compose -f compose/docker-compose.neo4j.yml up --build
```

If you pass `--project-directory "$ESHU_REPO_ROOT"`, also export
`ESHU_DEPLOY_CHECKOUT` to this repository's root so the `db-api-roles`
bind mount resolves against `eshu-deploy`:

```bash
export ESHU_DEPLOY_CHECKOUT="$(git rev-parse --show-toplevel)"
export ESHU_REPO_ROOT="/path/to/eshu"
docker compose --project-directory "$ESHU_REPO_ROOT" \
  -f compose/docker-compose.neo4j.yml up --build
```

`docker-compose.neo4j.yml` is the source-build Neo4j stack: it builds from
your `eshu` checkout while matching `docker-compose.yaml`'s Neo4j backend
(the `neo4j` graph service, `ESHU_GRAPH_BACKEND=neo4j`, and the `neo4j`
database). Service shape and host ports match the default stack. It adds the
`workflow-coordinator` profile, omits `webhook`, and forwards
`ESHU_CANONICAL_WRITE_TIMEOUT` (the transaction timeout, `300s` default on Neo4j)
and `ESHU_GRAPH_WRITE_MAX_IN_FLIGHT` (default 8, conservative and unmeasured
on Neo4j) to every graph writer. Use it when you want local development to match
Neo4j, the sole supported deployed graph backend.

## External Rule Packs Overlay

`compose/docker-compose.yaml` passes an opt-in `ESHU_RULE_PACK_DIR` variable
(blank by default) into `resolution-engine`. Reading `ESHU_RULE_PACK_DIR`
requires core `0.1.2+` (the default `ESHU_IMAGE` pin). To load
external `correlation-pack/v1` rule packs locally without tripping `os.OpenRoot`
symlink rejection, layer `compose/fragments/docker-compose.rule-packs.yaml`:

```bash
ESHU_RULE_PACK_HOST_DIR="/path/to/rule-packs" \
  docker compose \
    -f compose/docker-compose.yaml \
    -f compose/fragments/docker-compose.rule-packs.yaml \
    up -d
```

The one-shot `rule-packs-stage` service rejects symlinks and copies regular
files into the named `eshu_rule_packs` volume, which `resolution-engine` mounts
read-only at `/etc/eshu/rule-packs` (`ESHU_RULE_PACK_DIR`).

## HTTP Collector Pack Overlay

To run `eshu-collector-http` locally with a `collector-pack/v1` file, layer
`compose/fragments/docker-compose.collector-http.yaml`. The overlay seeds the
digest-pinned collector image, copies a regular non-symlink `pack.yaml` into a
named volume (`openat(O_NOFOLLOW)` rejects a relative path, a symlink pack,
ancestor, or destination), reconciles the activation by resolving the admin
CLI (`eshu-admin` when present, as in core `0.1.2`; otherwise `eshu` for
`0.1.1` compatibility) and running `component grant` for the core-owned
`incident_routing.observed_pagerduty_service` and
`incident_routing.observed_pagerduty_integration` kinds, `component install`
and `component enable --claims`, and mounts the pack volume read-only on
`component-extension-collector`:

```bash
ESHU_COLLECTOR_PACK_HOST_DIR="/path/to/pack-dir" \
  docker compose \
    -f compose/docker-compose.yaml \
    -f compose/fragments/docker-compose.collector-http.yaml \
    --profile component-extension-collector \
    up -d
```

Set `ESHU_COLLECTOR_PACK_DIGEST` to a `sha256:<64 lowercase hex>` pin when you
want staging to refuse a malformed digest. `eshu-collector-http` then enforces
the canonical `collectorpack.Pack.Digest()` on load. Pass the API token through
`ESHU_COLLECTOR_HTTP_API_TOKEN`; the overlay never hardcodes it, and
`collector-http-reconcile` writes only the env var name `api_token_env`.
Optional `ESHU_COLLECTOR_HTTP_MAX_RETRY_AFTER_SECONDS` lands in the activation
config. `ESHU_COMPONENT_COLLECTOR_CLAIM_LEASE_TTL` defaults to `5m`.

## Telemetry Overlay

The telemetry overlay layers tracing and metrics export onto the default or
Neo4j stack. It resolves `observability/otel-collector-config.yaml` through
`ESHU_DEPLOY_CHECKOUT` (defaulting to `..` relative to `compose/`). From the
root of this repository:

Default stack with telemetry:

```bash
docker compose -f compose/docker-compose.yaml -f compose/docker-compose.telemetry.yml up
```

Neo4j stack with telemetry:

```bash
export ESHU_REPO_ROOT="/path/to/eshu"
docker compose -f compose/docker-compose.neo4j.yml -f compose/docker-compose.telemetry.yml up --build
```

When passing `--project-directory "$ESHU_REPO_ROOT"`, set
`ESHU_DEPLOY_CHECKOUT` to this repository's root so both the telemetry config
and `db-api-roles` mounts resolve against `eshu-deploy`:

```bash
export ESHU_DEPLOY_CHECKOUT="$(git rev-parse --show-toplevel)"
export ESHU_REPO_ROOT="/path/to/eshu"
docker compose --project-directory "$ESHU_REPO_ROOT" \
  -f compose/docker-compose.neo4j.yml -f compose/docker-compose.telemetry.yml up --build
```

The overlay adds Jaeger on `http://localhost:16686`, an OpenTelemetry collector
on `4317`, `4318`, and `9464`, and OTLP env overrides for API, MCP, ingester,
reducer, bootstrap index, and workflow coordinator.

## E2E, Demo, And Optional Profile Stacks

Optional profiles and standalone proof/demo stacks live in
[Docker Compose E2E, Demo, And Profile Stacks](docker-compose-e2e-and-demo.md):

- [Optional Profiles](docker-compose-e2e-and-demo.md#optional-profiles)
  (`workflow-coordinator`, `component-extension-collector`, `webhook`)
- [Tier-2 Terraform State Overlays (retired)](docker-compose-e2e-and-demo.md#tier-2-terraform-state-overlays-retired)
- [Remote Collector E2E Stack](docker-compose-e2e-and-demo.md#remote-collector-e2e-stack)
- [Demo Stack](docker-compose-e2e-and-demo.md#demo-stack)
- [SSO Auth E2E Stack](docker-compose-e2e-and-demo.md#sso-auth-e2e-stack)
- [MCP-Identity Auth E2E Stack](docker-compose-e2e-and-demo.md#mcp-identity-auth-e2e-stack)

## Point CLI Commands At Compose

The API is available at `http://localhost:8080` by default. The MCP service is
available at `http://localhost:8081` by default.

For repository indexing from the host CLI, including the environment variables
needed to point `eshu scan` or `eshu index` at Compose stores, see
[Index repositories](https://github.com/eshu-hq/eshu/blob/main/docs/public/use/index-repositories.md#host-cli-into-compose-stores).

See [Connect MCP locally](mcp-local.md) for MCP client setup.
