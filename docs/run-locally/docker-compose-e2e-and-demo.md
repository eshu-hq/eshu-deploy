# Docker Compose E2E, Demo, And Profile Stacks

This companion page covers optional Compose profiles, the standalone demo and
remote collector proof stacks, and the SSO and MCP-identity auth E2E stacks.
For the default local Neo4j stack, bootstrap credentials, semantic provider
modes, Ask Eshu, source-build Neo4j, and telemetry overlays, see
[Docker Compose](docker-compose.md).

## Optional Profiles

The default `docker-compose.yaml` also defines services that are off unless you
enable a profile.

| Profile | Service | Provides | Use it when |
| --- | --- | --- | --- |
| `workflow-coordinator` | `workflow-db-init` | One-shot Postgres init creating the dedicated `eshu_workflow` database (ADR-0001: zero shared tables with core `eshu`). | You need to inspect scheduler state or run an active claim proof. |
| `workflow-coordinator` | `claim-plane` | Extracted `eshu-workflow` claim-plane satellite serving `/workflow.v1/*` on `18085` and `/healthz`, `/readyz`, `/metrics` on `18086`. | You need to inspect scheduler state or run an active claim proof. |
| `workflow-coordinator` | `workflow-coordinator-config` | One-shot config renderer converting `ESHU_COLLECTOR_INSTANCES_JSON` into the `--instances-file` JSON expected by `eshu-workflow`. | You need to inspect scheduler state or run an active claim proof. |
| `workflow-coordinator` | `workflow-coordinator` | Extracted `eshu-workflow` coordinator (`/workflow-coordinator`) speaking HTTP to `claim-plane`, serving `/healthz`, `/readyz`, and `/metrics` on `18082`. | You need to inspect scheduler state or run an active claim proof. |
| `component-extension-collector` | `component-extension-collector` | Process-backed component extension worker on `18084`, with metrics on `19470`. | You need a fenced process-adapter component claim proof after the coordinator has planned work. |
| `webhook` | `webhook-satellite` | Provider edge for GitHub, GitLab, Bitbucket, AWS, PagerDuty, and Jira freshness events on `18083`; verifies signatures and submits to the intake host. | You need to test webhook-driven refresh behavior. |
| `webhook` | `webhook-intake` | Core intake host: authenticates the satellite and persists durable triggers in Postgres. Serves no provider-facing routes. | You need to test webhook-driven refresh behavior. |

Port rename (#9950): the old `webhook-listener` service is gone with the
extracted satellite. `ESHU_WEBHOOK_LISTENER_HTTP_PORT` no longer has any effect;
set `ESHU_WEBHOOK_SATELLITE_HTTP_PORT` (default `18083`) to move the satellite
publish port.

Start the `eshu-workflow` satellite (`claim-plane` + `workflow-coordinator`) in its default dark mode:

```bash
docker compose -f compose/docker-compose.yaml --profile workflow-coordinator up -d claim-plane workflow-coordinator
```

Both `claim-plane` and `workflow-coordinator` run from the digest-pinned
distroless `ghcr.io/eshu-hq/eshu-workflow` image (no shell or `curl`), so
readiness is observed externally via `http://localhost:18086/readyz`
(`claim-plane`) and `http://localhost:18082/readyz` (`workflow-coordinator`).
Per ADR-0001, `claim-plane` owns its own Postgres database (`eshu_workflow` by
default, configurable via `ESHU_WORKFLOW_POSTGRES_DB` and created by
`workflow-db-init`) and shares no tables with core `eshu`;
`workflow-coordinator` holds no database handle and speaks only to
`claim-plane` over HTTP. Claim-aware Compose collectors claim from
`http://claim-plane:8080` (`ESHU_WORKFLOW_CLAIM_PLANE_URL`) and commit directly
to core Postgres fenced via `claim-plane`'s `ValidateAndPinClaimForCommit`
route, so `core-api`'s optional single-component `:8089` `CommitClaimFacts`
listener remains dark by default (`CLAIMPLANE_CORE_COMMIT_URL` unset).

The satellite coordinator starts dark by default:

- `ESHU_WORKFLOW_COORDINATOR_DEPLOYMENT_MODE=dark`
- `ESHU_WORKFLOW_COORDINATOR_CLAIMS_ENABLED=false`

`workflow-coordinator-config` renders `ESHU_COLLECTOR_INSTANCES_JSON` into
`/config/instances.json` (converting object-typed `configuration` blocks into
JSON-encoded strings for `workflowv1.DesiredCollectorInstance`) before
`workflow-coordinator` starts.

The `component-extension-collector` worker mounts the shared Eshu data volume
at `/data` and reads component activations from `/data/.eshu/components`, with
trust failing closed by default (`ESHU_COMPONENT_TRUST_MODE=disabled`). Use
active mode (`ESHU_WORKFLOW_COORDINATOR_DEPLOYMENT_MODE=active`,
`ESHU_WORKFLOW_COORDINATOR_CLAIMS_ENABLED=true`) and component allowlists
(`ESHU_COMPONENT_TRUST_MODE=allowlist`, matching `ESHU_COMPONENT_ALLOW_IDS` and
`ESHU_COMPONENT_ALLOW_PUBLISHERS`) only in fenced proof runs. When pairing the
generic `--profile component-extension-collector` worker with
`--profile workflow-coordinator`, also set
`ESHU_WORKFLOW_CLAIM_PLANE_URL=http://claim-plane:8080`,
`ESHU_EXTENSIONHOST_CUTOVER_ENABLED=true`,
`ESHU_EXTENSIONHOST_CUTOVER_PRODUCER_ID`, and
`ESHU_EXTENSIONHOST_CUTOVER_PRODUCER_VERSION` (pinned to the installed
component manifest's `metadata.id` and `metadata.version`; the Scorecard,
PagerDuty, Tier-2 Terraform state, and remote E2E overlays set these
automatically).

For a signed artifact proof, use `ESHU_COMPONENT_TRUST_MODE=strict` with the
same allowlist plus `ESHU_COMPONENT_PROVENANCE_CERTIFICATE_IDENTITY`,
`ESHU_COMPONENT_PROVENANCE_OIDC_ISSUER`, and optional
`ESHU_COMPONENT_COSIGN_BINARY`. Keep registry credentials in Cosign's normal
auth configuration, not in Compose values.

Start the process-backed component extension collector only after installing
and enabling a trusted process-adapter component:

```bash
docker compose -f compose/docker-compose.yaml --profile component-extension-collector up component-extension-collector
```

For the PagerDuty reference component parity proof, use the dedicated overlay.
It builds the fixture component image, installs and enables
`dev.eshu.examples.pagerduty` into the shared component home, starts the
`eshu-workflow` satellite (`claim-plane` + `workflow-coordinator`) in active
claims mode, and runs the component-extension collector:

```bash
docker build -t eshu:local -f Dockerfile .
docker compose -p pd-ce-proof \
  -f compose/docker-compose.yaml \
  -f compose/fragments/docker-compose.component-extension-pagerduty.yaml \
  --profile component-extension-collector up -d --build
scripts/run-remote-e2e-pagerduty-component-extension.sh --artifacts <run-dir>
```

Set `ESHU_COMPONENT_COLLECTOR_INSTANCE_ID` when more than one trusted
claim-capable activation exists. If the activation config has a `host` block,
the worker sends `host.scope.kind` in the SDK claim. OCI adapter execution is
not implemented in this worker; use it only for process-adapter proof runs until
the digest-pinned OCI adapter path lands.

No-Observability-Change: `claim-plane` and `workflow-coordinator` expose
Prometheus `/metrics`, `/healthz`, and `/readyz` on their admin listeners
(`18086` and `18082`); the component extension worker reports process-backed
claim state through the existing collector `/admin/status`, failure-class,
commit counter, and metrics paths.

No-Regression Evidence: Compose `eshu-workflow` satellite and component
extension wiring is covered by
`go test ./go/internal/runtime -run 'Test(DefaultComposeWiresComponentExtensionCollector|ComposeWorkflowSatellite)' -count=1`.

## Tier-2 Terraform State Overlays (retired)

The Tier-2 and v2.5 Terraform state drift overlays
(`docker-compose.tier2-tfstate.yaml`,
`docker-compose.tier2-tfstate-v25.yaml`) were retired with the #8868 in-tree
collector removal: they drove the deleted in-tree binary against MinIO, which
the extracted satellite does not serve. Tier 1 (handcrafted facts through the
same reducer drift handler) remains; see
[Verification Gates](https://github.com/eshu-hq/eshu/blob/main/docs/public/reference/local-testing/verification-gates.md#targeted-graph-and-terraform-gates).
Do not treat collector end-to-end drift as proven until the satellite-based
revival follow-up (linked from the removal evidence doc) lands.

## Remote Collector E2E Stack

Use `docker-compose.remote-e2e.yaml` on a VPN-attached or account-local test
machine for the default runtime plus claim-driven Terraform state, OCI
registry, package registry, provider security alerts, vulnerability
intelligence, scanner-worker, AWS cloud, and optional Confluence, Jira, and
PagerDuty collectors. Add `docker-compose.remote-e2e.observability.yaml` for
optional Grafana, Prometheus/Mimir, Loki, and Tempo workers. The stack is
standalone and defaults the Compose project to `eshu-remote-e2e`.
The root file is the stable operator entrypoint; it includes foundation,
runtime/collector, and seed fragments that own the service groups.
The `collector-vulnerability-intelligence` service runs the component-extension
worker from the Eshu image. Before it starts,
`collector-vulnerability-intelligence-seed` copies the digest-pinned satellite
into the `vulnerability_intelligence_component_home` volume, and
`collector-vulnerability-intelligence-reconcile` grants, installs, and enables
it. Those two one-shots exit 0 and stay stopped. Pulling the seed image needs
`linux/amd64` or emulation, because the release image is `linux/amd64` only.
Run `scripts/verify-compose-helm-runtime-parity.sh` before treating Compose and
Helm deployment evidence as aligned. The verifier checks this stack against the
static service-contract shape in
[Runtime Parity Matrix](../kubernetes/runtime-parity-matrix.md).
Its package-registry and vulnerability-intelligence derived target planners run
with `planning_mode=single_pass` so representative proofs stay bounded by the
configured derived target budget instead of rotating through a new owned-package
slice on every coordinator reconcile bucket.
The scanner-worker service accepts the same
`ESHU_COLLECTOR_INSTANCES_JSON` analyzer configuration as Helm. For
`sbom_generation`, keep `sbom_targets[].root_path` runtime-local and private;
Compose proofs should report target count, fact count, CPU, memory, queue
state, retries, dead letters, and pprof availability rather than raw repository
paths.
The remote proof profile also overrides the code-call sidecar defaults with
`ESHU_CODE_CALL_PROJECTION_PARTITION_COUNT=4` and
`ESHU_CODE_CALL_PROJECTION_WORKERS=2` so full-corpus CALLS materialization
proves file-scoped partition concurrency; tune those values in a private env
file for larger hosts.
It keeps `ESHU_REPO_DEPENDENCY_PROJECTION_WORKERS=4` for the retained
full-corpus proof on the remote-E2E NornicDB test overlay (whereas the default
local stack `compose/docker-compose.yaml` now runs Neo4j, and the source-build
Neo4j Compose file `compose/docker-compose.neo4j.yml` remains at `1` until that
overlay has equivalent headroom proof). The dedicated lane accepts only `1`,
`2`, or `4`, and unsupported values fall back to the backend default. Fixed
source-repository acceptance-unit sharding keeps one repository's complete
retract-then-rewrite cycle serialized and ordered while unrelated repositories
can project concurrently. This is a repo-dependency-specific knob and does not
inherit `ESHU_REDUCER_WORKERS`. Repo-dependency cycles use a `45s` whole-cycle
deadline and a `5m` shard lease. The lease must exceed that deadline plus
`ESHU_CANONICAL_WRITE_TIMEOUT` and a `30s` margin. The remote profile's `120s`
canonical-write timeout therefore remains inside the default safety budget.
Any error, cycle deadline, or ambiguous commit quarantines only the affected shard until lease expiry (a process shutdown before the
acceptance-unit transaction opened releases the lease at once; after that point the quarantine holds); other shards keep processing independent repositories.
Performance Evidence: the #2624 baseline remote proof rendered file-scoped
`code_calls` work but leased the domain with `partition_count=1`, while the
queue held 3,454 distinct code-call partition keys and 18,857 pending
file-scoped intents. After this configuration change,
`docker compose --env-file .env.remote-e2e.example -f docker-compose.remote-e2e.yaml config`
renders the code-call sidecar at 4 partitions and 2 workers for the runtime
services. The terminal #2599 remote proof must confirm `code_calls`
`partition_count > 1`, zero dead letters, and drained or bounded queue state on
the pinned NornicDB backend.
No-Observability-Change: this only wires reducer sidecar environment values.
The existing shared-projection lease rows, queue status, reducer logs, metrics,
and pprof surfaces remain the operator evidence for partition count,
throughput, retries, and dead letters.

For the service list, proof commands, AWS credential requirements, pprof ports,
and acceptance evidence, see
[Remote Collector E2E](https://github.com/eshu-hq/eshu/blob/main/docs/public/reference/local-testing/remote-collector-e2e.md)
and [Profiling And Concurrency](https://github.com/eshu-hq/eshu/blob/main/docs/public/reference/local-testing/profiling-and-concurrency.md#remote-e2e-worker-profiles).
The optional `docker-compose.remote-e2e.pprof.yaml` overlay binds host pprof
ports to `127.0.0.1`; pair it with
`docker-compose.remote-e2e.observability.pprof.yaml` when the observability
collector overlay is enabled. Keep profiler access private and use it only for
focused proof runs.

Jira, PagerDuty, Grafana, Prometheus/Mimir, Loki, and Tempo are disabled by
default and render only when their explicit profile is selected with a private
env file and, for the observability collectors, the observability overlay.
The observability overlay runs a one-shot preflight before each Grafana,
Prometheus/Mimir, Loki, or Tempo worker. Selecting one of those profiles without
the matching `ESHU_REMOTE_E2E_*_ENABLED=true` flag or required private target
configuration fails the preflight once instead of restart-looping the disabled
collector binary.
Their disabled
registrations can keep blank private target fields and the claim-capable flag,
so preserved-volume restarts do not need placeholder provider values.
The Jira registration uses `jql_env` for `ESHU_JIRA_JQL`; keep private JQL in
the env file so spaces, quotes, and operators are not interpolated into the
collector instance JSON.
Missing rendered services remain
`skipped` proof rows; rendered services with zero source facts fail the hosted
collector proof.

## Demo Stack

Use `docker-compose.demo.yaml` for a working, credential-free correlated-graph
demo. It boots the same corpus family the golden-corpus gate proves
(`scripts/verify-golden-corpus-gate.sh`) — the manifest-declared subset of
fixtures and cassette families in `specs/demo-first-answers.v1.yaml` — so the
five demo-first-answers questions answer correctly over HTTP with zero
credential environment variables.

From an `eshu-deploy` checkout, invoke `compose/docker-compose.demo.yaml` in
either of two ways:

- Set `ESHU_REPO_ROOT` to your `eshu` checkout and run directly from the
  `eshu-deploy` root (`ESHU_REPO_ROOT="$HOME/src/eshu" docker compose -f compose/docker-compose.demo.yaml up -d --build --wait`).
- Pass `--project-directory "$ESHU_REPO_ROOT"` with `ESHU_DEPLOY_CHECKOUT` set
  to your `eshu-deploy` root (`ESHU_DEPLOY_CHECKOUT="$PWD" docker compose --project-directory "$ESHU_REPO_ROOT" -f compose/docker-compose.demo.yaml up -d --build --wait`).

Both modes anchor `eshu`-owned build contexts, fixture/cassette bind mounts,
and orchestrator scripts on `ESHU_REPO_ROOT` (or `--project-directory`) while
anchoring `include:`, `extends:`, and `db-api-roles` grants on
`ESHU_DEPLOY_CHECKOUT`. You can also start the demo via `eshu demo up`
([Demo mode](https://github.com/eshu-hq/eshu/blob/main/docs/public/getting-started/demo-mode.md));
teaching `eshu demo up` (`ResolveComposeFile`) to probe
`compose/docker-compose.demo.yaml` directly from an `eshu-deploy` root is
tracked on the `eshu` CLI side in
[`eshu-hq/eshu#13283`](https://github.com/eshu-hq/eshu/issues/13283).

The stack is standalone and defaults the Compose project to `eshu-demo`. The
root file (`compose/docker-compose.demo.yaml`) is the operator entrypoint; it
includes a corpus fragment (`compose/docker-compose.demo.corpus.yaml`) and a
runtime fragment (`compose/docker-compose.demo.runtime.yaml`) that own the
service groups.

| Service | Responsibility |
| --- | --- |
| `demo-corpus-staging` | One-shot: copies (not symlinks) each manifest-declared repo fixture into the shared source corpus dir `/data/corpus` (`ESHU_FILESYSTEM_ROOT`). bootstrap-index syncs from there into `/data/repos` (`ESHU_REPOS_DIR`); the two must differ because the non-direct filesystem mode cleans the repos dir before copying. The filesystem discovery walker does not follow symlinks, so a symlinked fixture collapses to a single scope and breaks cross-repo edges. |
| `collector-kubernetes-live`, `collector-oci-registry`, `collector-gcp-cloud`, `collector-package-registry`, `collector-pagerduty`, `collector-tempo`, `collector-prometheus-mimir`, `collector-grafana` | `-mode=cassette` replays of `testdata/cassettes/<family>/supply-chain-demo.json`. Each replays its recorded fixture, commits its facts, then keeps its status server up (cassette collectors run as a hosted service, not a one-shot). The orchestrator gates on `service_healthy` and then verifies every collector's facts landed in `ingestion_scopes` before running bootstrap, so a collector that is up but has not yet committed cannot advance the pipeline on a partial corpus. Loki instead runs the host-image-plus-seed lane (#9202, see `docker-compose.demo.corpus.yaml`): the `collector-loki-seed` one-shot runs the satellite `collector seed` into a named component volume, the `collector-loki-reconcile` one-shot grants/installs/enables the allowlisted component, and `collector-loki` runs the component-extension worker. The credential-free demo ships no live Loki target so the worker idles healthy until an operator supplies live targets; the `testdata/cassettes/loki` bind is retained for the follow-up replay wiring. |
| `demo-corpus-orchestrator` | One-shot: `bootstrap-index` -> drain -> deferred-relationship maintenance pass x2 (`bootstrap-index` rerun + drain each), mirroring the golden-corpus gate's approximation of the ingester's continuous `RunDeferredRelationshipMaintenance` loop. Required for the cross-repo `DEPENDS_ON` (rc-3) and `RUNS_IMAGE` (rc-4) correlations Q2 and Q4 depend on to converge; a single bootstrap+reducer pass is not sufficient. |
| `eshu` | HTTP API, gated on `demo-corpus-orchestrator` completion. |
| `mcp-server` | MCP HTTP runtime, gated on `demo-corpus-orchestrator` completion. |

The demo corpus is a trimmed, manifest-declared subset of the golden-corpus
gate's proven 20-repo/17-cassette set: the union of repos and cassette
families each of the five questions' `artifacts` declares in
`specs/demo-first-answers.v1.yaml` (6 repos, 9 cassette families). Every
collector not needed by one of the five questions (for example
`collector-vault-live`, which the product Dockerfile does not build) is
omitted.

Host ports default off both the base stack (`8080`/`15432`/`7687`/`7474`) and
the golden-corpus gate's ports (`18080`/`18091`) to avoid a collision when both
run concurrently:

| Variable | Default | Purpose |
| --- | --- | --- |
| `ESHU_DEMO_PROJECT_NAME` | `eshu-demo` | Compose project name. |
| `ESHU_DEMO_BIND_ADDR` | `127.0.0.1` | Host address the API and MCP ports publish on. Loopback by default because the demo serves reads open (no auth header); set it to a specific address or `0.0.0.0` only for intentional network exposure. |
| `ESHU_DEMO_API_PORT` | `18080` | HTTP API port. |
| `ESHU_DEMO_MCP_PORT` | `18091` | MCP HTTP port. |
| `ESHU_DEMO_NORNICDB_HTTP_PORT` | `17474` | NornicDB HTTP port. |
| `ESHU_DEMO_NORNICDB_BOLT_PORT` | `17687` | NornicDB Bolt port. |
| `ESHU_DEMO_POSTGRES_PORT` | `18432` | Postgres port. |
| `ESHU_DEMO_DRAIN_TIMEOUT_SECONDS` | `600` | Per-drain-pass timeout the orchestrator waits before failing. |
| `ESHU_DEMO_DRAIN_POLL_SECONDS` | `3` | Orchestrator drain-residual poll interval. |
| `ESHU_DEMO_DRAIN_SETTLE_SECONDS` | `60` | Settle window before each drain's first poll, so a poll never reads a false 0/0 "drained" before the reducer's first emit; also absorbs contention from other heavy stacks running concurrently on the same host. |

No credential environment variable is required anywhere in the demo path:
`ESHU_GIT_AUTH_METHOD=none`, `ESHU_REPO_SOURCE_MODE=filesystem`, and every
collector replays a recorded cassette instead of calling a live provider. The
demo runtime also force-disables every external-provider knob the base stack
passes through: `DEEPSEEK_API_KEY`, `ESHU_SEMANTIC_PROVIDER_PROFILES_JSON`,
`ESHU_SEMANTIC_EXTRACTION_POLICY_JSON`, `ESHU_SEMANTIC_SEARCH_PROVIDER_PROFILE_ID`,
and the Ask Eshu settings are all overridden to empty or `false`, so the demo
never calls an external LLM even if an operator has those exported in their
shell. `scripts/verify-demo-compose-answers.sh` asserts this two ways: a
grep-level check (no `:?`-required env var, no `*_TOKEN`/external-provider
`*_API_KEY`/cloud-credential reference in the demo compose files or scripts)
and a runtime check that reads the actual env of the running `eshu` and
`mcp-server` containers and fails if any provider credential is present or Ask
Eshu is enabled. It also boots the stack, calls all five questions over HTTP,
and confirms `docker compose down -v --remove-orphans` leaves zero containers,
volumes, or networks for the run's project.

The demo API and MCP serve reads **without an auth header** by default. Unlike
the base stack, the demo runtime sets `ESHU_AUTO_GENERATE_API_KEY=false` and
leaves `ESHU_API_KEY` empty, so `ResolveAPIKey` returns an empty token and the
read auth middleware runs open. This is deliberate: a first-run demo should
answer the five questions with a plain `curl`, no key handling. Because the
read surface is open, the API and MCP ports publish on `127.0.0.1` by default
(via `ESHU_DEMO_BIND_ADDR`) so the unauthenticated surface is not reachable
from the network; set `ESHU_DEMO_BIND_ADDR` to a specific address or `0.0.0.0`
only for intentional exposure. To require a key instead, set `ESHU_DEMO_API_KEY`
before `up`; the API and MCP then reject unauthenticated reads and callers must
send `Authorization: Bearer <key>`.

For the proof gate and its no-regression / no-observability-change evidence,
see
[Demo Compose Stack Proof](https://github.com/eshu-hq/eshu/blob/main/docs/public/reference/local-testing.md#demo-compose-stack-proof).

## SSO Auth E2E Stack

Use `docker-compose.e2e.yaml` for the minimal fresh-stack the browser SSO auth
E2E suite (issue #4971, epic #4962 closer) needs: proving Eshu's OIDC login
flow against a real OIDC counterparty with zero corpus and zero seeded local
identities.

```bash
export ESHU_DEPLOY_CHECKOUT="$(git rev-parse --show-toplevel)"
export ESHU_REPO_ROOT="$HOME/src/eshu"
docker compose -f compose/docker-compose.e2e.yaml up -d --build --wait
```

The `extends:` entries anchor at `$ESHU_DEPLOY_CHECKOUT` and service builds at
`$ESHU_REPO_ROOT`, so the same file renders from any project directory and
builds Eshu source from the Eshu checkout. Export both (absolute paths)
before any direct `docker compose -f compose/...` invocation; `compose.sh`
exports `ESHU_DEPLOY_CHECKOUT` for the render lane (builds only run where an
Eshu checkout provides `ESHU_REPO_ROOT`).

The stack is standalone and defaults the Compose project to `eshu-e2e`.
Reused services extend `docker-compose.yaml` (`neo4j` extends `docker-compose.neo4j.yml`);
only the ports, volumes, and the Postgres/graph settings are overridden for stack isolation,
and the graph services point at Neo4j (`ESHU_GRAPH_BACKEND=neo4j`, database `neo4j`).

| Service | Responsibility |
| --- | --- |
| `neo4j` | Graph database (`neo4j:2026-community`, no published host ports). |
| `postgres` | Facts, queues, status, content, and recovery state. |
| `db-migrate` | One-shot Postgres and graph schema bootstrap. |
| `workspace-setup` | One-shot `/data/.eshu` and `/data/repos` setup. |
| `eshu` | HTTP API runtime. |
| `mock-oidc-idp` | Synthetic OIDC Authorization Code identity provider (`go/cmd/mock-oidc-idp`): discovery, authorization, token, and JWKS endpoints backed by a static, non-secret RSA key and one configured synthetic `example.test` identity. |
| `mock-oidc-idp-admin` | A second `mock-oidc-idp` instance with an admin-mapped group, backing the env/file OIDC provider whose SSO sign-in records the `require_sso` guardrail's admin-proof precondition (a DB-backed group mapping can never mint an AllScopes session — see `apps/console/e2e/authE2EOidcFlow.ts`). |

There is no `ingester`, `resolution-engine`/reducer, `projector`, or any
collector in this stack: the suite this stack supports proves the login flow,
not corpus content, so it needs zero repo facts.

`ESHU_ADMIN_USERNAME`/`ESHU_ADMIN_PASSWORD` are never set, matching the base
stack. With the inherited default `ESHU_AUTH_BOOTSTRAP_MODE=generated`, the
API boots with `GET /api/v0/auth/setup-state` reporting `needs_setup: true`
until an operator or test claims the sealed one-time bootstrap credential (see
[Bootstrap Admin Credential](docker-compose.md#bootstrap-admin-credential)).

| Variable | Default | Purpose |
| --- | --- | --- |
| `ESHU_E2E_PROJECT_NAME` | `eshu-e2e` | Compose project name. |
| `ESHU_E2E_BIND_ADDR` | `127.0.0.1` | Host address the API and mock IdP ports publish on. |
| `ESHU_E2E_API_PORT` | `28080` | HTTP API port. |
| `ESHU_E2E_MOCK_OIDC_PORT` | `28090` | Mock OIDC IdP port. |
| `ESHU_E2E_MOCK_OIDC_ADMIN_PORT` | `28091` | Admin-mapped mock OIDC IdP (`mock-oidc-idp-admin`) port. |
| `ESHU_E2E_POSTGRES_PORT` | `28432` | Postgres port. |
| `ESHU_E2E_POSTGRES_PASSWORD` | `change-me` | Postgres password for this stack's isolated `postgres` container. |
| `ESHU_E2E_MOCK_OIDC_ISSUER_URL` | `http://mock-oidc-idp:8080` | The mock IdP's own issuer URL, as Eshu's server-side OIDC connector (on the same Compose network) reaches it. Reaching `/authorize` from a host-side or separately-networked browser needs its own resolvable path to this hostname; that wiring belongs to the browser-auth runner phase, not this foundation. |
| `ESHU_E2E_MOCK_OIDC_SUBJECT` | `member-user-1` | Synthetic identity's `sub` claim. |
| `ESHU_E2E_MOCK_OIDC_EMAIL` | `member.user@example.test` | Synthetic identity's `email` claim. |
| `ESHU_E2E_MOCK_OIDC_GROUPS` | `member` | Comma-separated group claim values for the synthetic identity. |

A browser-auth runner drives this stack end to end for all six #4971
acceptance items: `npm run console:e2e:auth`
(`apps/console/e2e/runAuthE2E.ts`, wrapped by `scripts/run-auth-e2e.sh`,
documented in `apps/console/README.md#browser-auth-e2e-gate`). On a fresh,
zero-identity stack it proves the first-run setup wizard and
bootstrap-credential consumption; configures a DB-backed OIDC provider config
pointing Eshu at the mock IdP through the real Admin UI (add → test → enable);
completes a full browser OIDC redirect → mock IdP → callback login as a
non-admin member and asserts `/admin` 403 gating; enables `require_sso` with
local break-glass; and runs a negative-secret-leakage scan
(`apps/console/e2e/authE2ELeakage.ts`). The `require_sso` guardrail-rejection
assertion passes (its earlier failure caught a real, since-fixed gap — missing
`GET`/`PATCH /api/v0/auth/admin/sign-in-policy` entries in the API
browser-session allowlist, fixed in #5004/#5006). The gate also runs in CI as the `auth-sso-e2e` job in
`.github/workflows/frontend.yml`. Its wrapper builds the exact-source `eshu`
CLI once before launching the browser runner, then gives the direct credential
read its own 15-second timeout; cold Go compilation is not charged to the
Postgres operation. The mock IdP is reachable from both the API container
(Compose network) and the host browser (via Chromium
`--host-resolver-rules`); see `go/cmd/mock-oidc-idp/README.md` for its endpoint
contract.

## MCP-Identity Auth E2E Stack

The same `docker-compose.e2e.yaml` additionally defines an `mcp-server` and a
`mock-github` service that a sibling suite (issue #5170) uses to prove the
auth-identity story on the **MCP HTTP transport** (`GET /sse`,
`POST /mcp/message`, `/.well-known/oauth-protected-resource`). These services
are additive: the #4971 SSO suite above never starts them, so both suites can
run concurrently on one machine.

```bash
bash scripts/run-auth-mcp-e2e.sh
```

The runner (`apps/console/e2e/runAuthMcpE2E.ts`, wrapped by
`scripts/run-auth-mcp-e2e.sh`) owns the full stack lifecycle (fresh
`up --build --wait`, then `down -v`) on an **isolated Compose project
(`eshu-e2e-auth-mcp`) and 29xxx port block**, disjoint from the SSO suite's
`eshu-e2e-auth` / 28xxx block. It drives one stack through three sequential
org-shape phases plus a negative-leakage module:

| Phase | What it proves |
| --- | --- |
| Shape A (token-only) | Zero-provider login page and 404 discovery; a personal API token minted through the console UI; an authenticated MCP `tools/call`; the async allowed-read governance-audit event; the bare (non-OAuth) 401 challenge. |
| Shape C (GitHub, stubbed) | Admin-drawer GitHub provider CRUD against `mock-github`; login DENIED before a team-role mapping, then allowed after; discovery still 404 (GitHub is never a bearer issuer); MCP still works via the personal token; `eshu mcp setup` resolves token posture. |
| Shape B (OIDC via mock IdP) | Provider CRUD; the live discovery flip to 200; a scripted RFC 9728 + PKCE OAuth chain minting a JWT bearer; the challenge-precedence regression (valid token → 200 no challenge; expired/wrong-aud → bare `Bearer`; unknown-issuer → `resource_metadata`); the `require_sso` flip keeping tokens and break-glass working. |
| Negative-leakage | Credential-less probes → 401 with no tool/server/protocol leakage; distinct bad-credential denials (via the oidcbearer resolver's structured-log `outcome` and the RFC 9728 challenge shape); a non-vacuous cross-scope repository row filter; a raw-token-absence scan across logs, audit rows, and the DOM. |

> Satellite static-discovery note: `mcp-server` sets
> `ESHU_AUTH_AUTHORIZATION_SERVERS` from boot (defaulting to the in-network mock IdP issuer),
> so the satellite serves the RFC 9728 discovery document with HTTP 200 from boot — the
> "404 discovery" / "live discovery flip" phrasing in the Shape A, C, and B rows above describes the
> retired in-tree server posture. The eshu-repo Shape A/C/B assertions are being updated to the
> static posture in `eshu-hq/eshu#9731`.

> Core resource-URI note: the satellite verifies a caller's JWT at the edge and then forwards
> the verbatim `Authorization` header to core on `tools/call`. Core verifies it again, and builds
> its OIDC bearer resolver only when `ESHU_AUTH_RESOURCE_URI` is set, so the `eshu` service
> carries the same `ESHU_AUTH_RESOURCE_URI` as `mcp-server`. Without it a JWT caller passes the
> satellite's door and then gets `unauthenticated` from core (`eshu-hq/eshu#9760`). The resolver
> is built in `go/cmd/api/oidc_bearer_wiring.go` (eshu repo). Core also refreshes its provider
> snapshot lazily on a 30 second TTL (`defaultTTL` in `go/internal/oidcbearer/resolver.go`, refresh
> in `currentAndMaybeRebuild` in `go/internal/oidcbearer/cache.go`): the first JWT call after the
> TTL starts the refresh but is still judged against the old snapshot, so a provider created
> through the admin drawer needs a retry or a poll before its JWTs are honored, not a fixed 30
> second wait.

The graph is Neo4j with no published ports; the runner seeds it with `docker compose exec neo4j cypher-shell`.

Two additional verifiers back the suite:

- `scripts/verify-auth-mcp-e2e-manifest.sh` compares the runner's report
  (`e2e-artifacts/auth-mcp-e2e-report.json`) against the named baseline
  `testdata/golden/auth-mcp-e2e-baseline.json` (exact ordered step-id list,
  per-step status, runtime bound). Recapture with
  `scripts/refresh-auth-mcp-e2e-baseline.sh`.
- `scripts/verify-auth-mcp-e2e-sensitivity.sh` proves the negative module is
  live by recreating the `mcp-server` with its credential-source gate disabled
  (`docker-compose.e2e.mutation.yaml`) and asserting the credential-less module
  flips from pass to fail.

Both run in CI as the `auth-mcp-e2e` job in `.github/workflows/frontend.yml`
(registered as the `auth-mcp-e2e` gate in `specs/ci-gates.v1.yaml`), and are
locally runnable with the single command above.

> Denial-reason distinctness is asserted from the oidcbearer resolver's
> structured-log `outcome` values and the RFC 9728 challenge shape. Those
> outcomes now also reach `governance_audit_events.reason_code`, so a denial can
> be queried from the audit table rather than only scraped from logs:
> `expired`, `wrong_audience`, `unknown_issuer`, `bad_signature`, `malformed`,
> and `no_grants` record `decision=denied`, while `grant_resolution_unavailable`
> and `jwks_fetch_failure` record `decision=unavailable` because a dependency
> could not answer, which is not a verdict about the credential. An outcome
> outside that set records `authentication_required`.

| Variable | Default | Purpose |
| --- | --- | --- |
| `ESHU_E2E_MCP_PORT` | `29081` | MCP HTTP transport port (`mcp-server`). |
| `ESHU_E2E_MOCK_GITHUB_PORT` | `29092` | Stubbed GitHub OAuth2/REST counterparty (`mock-github`) port. |
| `ESHU_E2E_OIDC_STATIC_CONFIG_PATH` | `./apps/console/e2e/fixtures/oidc-static-config.json` | Path to the env/file OIDC provider fixture; the MCP suite points it at a port-5195 variant so its own dev server's callback resolves. |

See `go/cmd/mock-github/README.md` for the stubbed GitHub endpoint contract and
`apps/console/e2e/README-auth-mcp-e2e.md` for the suite's module map.
