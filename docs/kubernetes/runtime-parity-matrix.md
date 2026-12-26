# Runtime Parity Matrix

Use this matrix when comparing local Compose, remote E2E Compose, and Helm
before promoting a hosted deployment. It records which contract must match,
which differences are intentional, and which static verifier protects the
release evidence path.

Run the verifier from the repository root:

```bash
scripts/verify-compose-helm-runtime-parity.sh
```

The verifier renders:

- `docker-compose.yaml`;
- `docker-compose.remote-e2e.yaml`;
- remote E2E observability collectors for Loki and Tempo (`--profile loki --profile tempo`);
- `helm/eshu` with Prometheus `ServiceMonitor` resources enabled.

It fails when required services are missing, critical Postgres or graph
environment wiring disappears, health or metrics probes disappear, Helm core
workloads stop rendering, or enabled Helm collector families lose
`ServiceMonitor` template coverage.

## Core Runtime Contracts

| Runtime | Local Compose | Remote E2E Compose | Helm | Static parity contract |
| --- | --- | --- | --- | --- |
| Postgres | `postgres` service | `postgres` service | platform-owned external dependency | Compose must render Postgres; Helm values must wire `contentStore.dsn` and Postgres env. |
| NornicDB or graph backend | `neo4j` service by default | `nornicdb` service by default | external Neo4j by default; external or bundled NornicDB when explicitly selected and acknowledged | Compose and Helm must wire `ESHU_GRAPH_BACKEND`, `NEO4J_URI`, and graph database env together. |
| Schema bootstrap | `db-migrate` one-shot | `db-migrate` one-shot | `schema-bootstrap` Job, usually Helm hook | Bootstrap must run before long-lived API, MCP, ingester, reducer, and collectors. |
| Bootstrap index | `bootstrap-index` one-shot | `bootstrap-index` one-shot | operator-run helper, not steady-state chart workload | Compose validates initial indexing before hosted collector proof; Helm promotion uses API/MCP and queue readback instead. |
| API | `eshu` service | `eshu` service | `Deployment/eshu-api` | Must expose health, metrics, Postgres, graph, and bounded read-surface wiring. |
| MCP server | `mcp-server` service | `mcp-server` service | `Deployment/eshu-mcp-server` | Must expose HTTP MCP transport, health, metrics, Postgres, and graph wiring. |
| Ingester | `ingester` service | `ingester` service | `StatefulSet/eshu` | Owns repository workspace storage; no other long-lived Kubernetes runtime should mount the workspace PVC. |
| Git collector satellite | `git-satellite-seed` one-shot | `git-satellite-seed` one-shot | `StatefulSet/eshu` `git-satellite-seed` init container | Seeds the digest-pinned `eshu-collector-git` binary into `/data/.eshu/collector-git/collector` and sets `ESHU_COLLECTOR_GIT_SATELLITE_BINARY` on `ingester` (and `bootstrap-index` in Compose). |
| Resolution engine | `resolution-engine` service | `resolution-engine` service | `Deployment/eshu-resolution-engine` | Owns reducer queue drain, graph projection, retry, replay, and recovery. |
| Workflow coordinator | optional profile, dark by default | active service | optional `Deployment` | Claim-driven collectors require active deployment mode, claims enabled, and matching collector instances. |
| Webhook satellite | `webhook` profile (`webhook-satellite` and `webhook-intake`) | active `webhook-satellite` and `webhook-intake` | optional `webhook-satellite` `Deployment` | Dedicated `ServiceAccount` (`automountServiceAccountToken: false`), dedicated intake secret, cluster-internal `/metrics` only, and only configured provider webhook paths exposed. |

## Hosted Collector Contracts

In-tree monolith collector templates and remote-E2E monolith services were
retired (`eshu-hq/eshu-deploy#111`) after those binaries were removed from
`ghcr.io/eshu-hq/eshu`. All remaining hosted collectors run through the
component-extension worker over digest-pinned satellite images.

| Collector family | Remote E2E service | Helm component | Static parity contract |
| --- | --- | --- | --- |
| Loki | `collector-loki` observability profile, after `-seed`, `-reconcile`, and `-preflight` | `loki-collector`, with seed and reconcile init containers | Host image runs `eshu-collector-component-extension` over the digest-pinned Loki satellite; observability overlay proof plus charted metrics and `ServiceMonitor` coverage. |
| Tempo | `collector-tempo` observability profile, after `-seed`, `-reconcile`, and `-preflight` | `tempo-collector`, with seed and reconcile init containers | Host image runs `eshu-collector-component-extension` over the digest-pinned Tempo satellite; observability overlay proof plus charted metrics and `ServiceMonitor` coverage. |
| Vulnerability intelligence | `collector-vulnerability-intelligence`, after its `-seed` and `-reconcile` one-shots | `vulnerability-intelligence-collector`, with seed and reconcile init containers | Host image runs `eshu-collector-component-extension` over the digest-pinned satellite. Claim-driven vulnerability source facts, queue state, and metrics coverage. |
| Component extension (all other extracted collectors & scanners) | `component-extension-collector` profile / overlays | `component-extension-collector` (`componentExtensionCollector.activations` or mounted registry) | Trusted registry-backed extension host with health, readiness, metrics, NetworkPolicy, PDB, and `ServiceMonitor` template coverage when enabled (see [Run An Extracted Collector](run-an-extracted-collector.md) and `helm/eshu/ci/scanner-activations.values.yaml`). |

## Intentional Differences

- Helm does not install Postgres by default; Compose does.
- Helm uses external Neo4j by default; local Compose starts `neo4j` by default, while the demo and remote-E2E Compose stacks retain `nornicdb`.
- Helm schema bootstrap normally runs as a hook Job; Compose uses the
  `db-migrate` one-shot service.
- `bootstrap-index` is a Compose/operator-run helper, not a steady-state Helm
  workload.
- Local Compose exposes host ports for developer access. Helm exposes cluster
  Services, optional Ingress or Gateway resources, and optional
  `ServiceMonitor` resources.
- Pprof is opt-in in both shapes and must stay private.

## Evidence Rules

Use remote Compose as the validation bed before Kubernetes or EKS promotion.
The parity verifier is static release evidence; it does not replace live
runtime-state proof, API/MCP readback, queue/completeness evidence, or
operator-local collector runs.

No-Regression Evidence: `scripts/test-verify-compose-helm-runtime-parity.sh`,
`scripts/verify-compose-helm-runtime-parity.sh`, `helm lint helm/eshu`,
the strict MkDocs build, and `git diff --check` validate the static parity
matrix, verifier behavior, chart renderability, docs, and repository hygiene.

No-Observability-Change: this gate changes no runtime behavior. It verifies
existing Compose healthchecks, metrics ports, Helm `ServiceMonitor` coverage,
Postgres wiring, graph wiring, and documented deployment topology.
