# Helm Routing And Storage Values

Use this page for graph backend selection, Postgres wiring, API/MCP exposure,
webhook ingress, NetworkPolicy, and observability values. Storage concepts live
in [Storage](storage.md).

## Storage Values

Eshu needs Postgres plus a Bolt-compatible graph backend.

| Value | Default | Owns |
| --- | --- | --- |
| `contentStore.dsn` | empty | Renders `ESHU_CONTENT_STORE_DSN` and `ESHU_POSTGRES_DSN`. |
| `env.ESHU_GRAPH_BACKEND` | `neo4j` | Runtime graph adapter. |
| `env.DEFAULT_DATABASE`, `env.NEO4J_DATABASE` | `neo4j` | Bolt database name. |
| `neo4j.uri` | `bolt://neo4j:7687` | Bolt endpoint for Neo4j (the sole supported deployed graph backend). |
| `neo4j.auth.secretName` | `eshu-neo4j` | Secret for Bolt username/password keys. |
| `ingester.persistence.*` | enabled, `ReadWriteOnce`, `100Gi` | Repository workspace PVC. |

For bundled no-auth NornicDB, set `neo4j.auth.secretName=""`. Eshu still renders
literal Bolt client credentials because the shared client config rejects empty
auth fields even when the backend does not enforce auth.

## NornicDB Compatibility Acknowledgement

Whenever an enabled rendered workload's effective environment selects
`ESHU_GRAPH_BACKEND=nornicdb`, the chart fails closed unless
`nornicdb.capabilities.relationshipMergePropertyIdentity=true`. This applies to
platform-owned external Bolt endpoints as well as the bundled Deployment. Set
the acknowledgement only after verifying the selected immutable backend build
includes orneryd/NornicDB#290 or a later compatible implementation.

## Bundled NornicDB

> **Not supported for deployment.** Neo4j is the sole supported deployed graph
> backend. `nornicdb.enabled=true` is retained for disposable, non-production
> chart experiments only.

`nornicdb.enabled=false` by default. When enabled for non-production
experiments, the chart renders one NornicDB Deployment, Service, and optional
PVC. Use the verified default digest or independently prove an immutable
override, select `ESHU_GRAPH_BACKEND=nornicdb`, and enable the capability
acknowledgement before routing workloads to it.

Key defaults: image repository `ghcr.io/eshu-hq/nornicdb-amd64-cpu`, image tag
`v1.5.2-hotfix@sha256:ece888de07a150a353f8fbf4755bb92f1126b3878828b81b964fcefaec956ac5` (built from upstream main at the v1.5.2-hotfix release commit; self-reports 1.5.2-hotfix),
persistence enabled with `500Gi`, no server auth, async writes off, Heimdall
off, Qdrant gRPC off, embeddings off, BM25 and vector indexes disabled,
BM25/vector warming set to `lazy`, search index persistence off, and
`GOMEMLIMIT=48GiB`. The chart preserves the image entrypoint and sets
`NORNICDB_ADDRESS` from `nornicdb.bindAddress`; the default `0.0.0.0` makes the
charted HTTP and Bolt ports reachable through the ClusterIP Service.

No-Regression Evidence: Helm render proof on Kubernetes 1.32 showed the
bundled NornicDB Deployment preserves the pinned image entrypoint, sets
`NORNICDB_ADDRESS=0.0.0.0`, and exposes the charted HTTP and Bolt ports through
the Service. A Linux amd64 Docker proof with the same pinned backend image and
entrypoint-preserving environment reached HTTP health and accepted a Bolt TCP
connection through published ports. This changes only the Kubernetes startup
contract for the bundled graph backend; it does not change Eshu queue workers,
graph query text, reducer batching, or API/MCP read paths.

No-Observability-Change: the chart keeps the existing NornicDB HTTP health
probes, named `http` and `bolt` container ports, and the existing Service
targetPorts. Operators still diagnose this path through the same pod readiness,
container logs, Service endpoints, and graph-backed Eshu readiness checks.

The immutable index digest is the artifact identity. A container started from
the v1.3.2 image reported `NornicDB v1.3.1` because upstream did not update the
embedded VERSION file for that tag; v1.3.3 corrects it and reports
`NornicDB v1.3.3`. The published image does not carry an OCI
source revision label, so verify the v1.3.3 tag plus digest and do not
substitute either the binary string alone or an absent label for artifact
identity.

The bundled default has passed the relationship-identity and restart graph-truth
proofs. The acknowledgement remains explicit because it also covers external
endpoints selected outside the chart. Verify that the effective endpoint uses
this digest, or prove an override independently, before acknowledging the flag.

Neo4j is the sole supported deployed graph backend; bundled NornicDB
(`nornicdb.enabled=true`) is for disposable, non-production experiments only
and is not supported for deployment. When bundled NornicDB is enabled for
experiments, search index persistence stays off because BM25/vector indexing is
disabled for the graph lane. Do not enable BM25/vector indexing unless a
non-production proof records startup, memory, index-size, document-count,
vector-count, and failure-mode evidence.

Do not combine `nornicdb.enabled=true` with
`schemaBootstrap.useHelmHooks=true`; the chart rejects that render because the
hook runs before bundled NornicDB exists. Use an existing NornicDB endpoint or
provide release ordering outside the hook.

## Exposure

The chart always renders the main API Service. Defaults:

- `service.type=ClusterIP`
- `service.port=8080`
- `mcpServer.enabled=true`
- `exposure.ingress.enabled=false`
- `exposure.gateway.enabled=false`
- exposure `backend=api`

Ingress and Gateway API exposure are mutually exclusive. `backend: mcp`
requires `mcpServer.enabled=true`. If API and MCP need separate public hostnames,
add a second Ingress or HTTPRoute in an overlay or GitOps layer.

Webhook ingress is separate from API/MCP exposure. The chart renders only a
cluster-internal `ClusterIP` Service (`<release>-webhook-satellite`) for the
webhook satellite; route only enabled provider paths through an operator-managed
Ingress or Gateway and keep admin, health, and `/metrics` paths internal unless a
protected operator layer owns exposure.

## NetworkPolicy And Observability

`networkPolicy.enabled=true` renders NetworkPolicies for enabled long-running
workloads and schema bootstrap. Leave it on unless another cluster policy
system owns all pod traffic.

`networkPolicy.egress.mode=broad` is the compatibility default and renders
unrestricted outbound egress. It is explicit because hosted operators should
treat it as a governance risk, not as least-privilege proof. Set
`networkPolicy.egress.mode=restricted` for hosted deployments that enforce
Kubernetes NetworkPolicy.

Restricted egress always renders DNS rules unless `networkPolicy.egress.dns` is
disabled, and it adds only the configured datastore, graph, internal-service,
API, MCP, collector-provider, semantic-provider, and extension destinations.
Policies are additive in Kubernetes: do not combine restricted values with
another policy that grants unrestricted egress to the same pods.

Example restricted shape:

```yaml
networkPolicy:
  enabled: true
  egress:
    mode: restricted
    datastores:
      to:
        - podSelector:
            matchLabels:
              app.kubernetes.io/component: postgres
    graph:
      to:
        - podSelector:
            matchLabels:
              app.kubernetes.io/component: neo4j
    classes:
      collectorProviders:
        to:
          - namespaceSelector:
              matchLabels:
                egress.eshu.io/class: collector-provider
      semanticProviders:
        to:
          - namespaceSelector:
              matchLabels:
                egress.eshu.io/class: semantic-provider
      extensions:
        to:
          - namespaceSelector:
              matchLabels:
                egress.eshu.io/class: extension
```

The example uses label selectors only. Note that a bare `podSelector` (such as
`app.kubernetes.io/component: neo4j` under `networkPolicy.egress.graph.to`)
matches pods only in the same namespace; for an external or cross-namespace
Neo4j deployment, pair it with `namespaceSelector` or specify an `ipBlock`
(CIDR) matching your platform Neo4j endpoint instead. Keep concrete provider,
gateway, and database destination details in private operator values.

Restricted egress fails closed. A provider class with no `to` destinations
renders no outbound rule for that class, so missing policy denies provider
egress by default. Setting a class `enabled: false` suppresses its rule even
when destinations are still configured, so denying a provider or revoking an
extension wins over a stale destination. `scripts/verify-hosted-network-policy-egress.sh`
proves all of these cases against the rendered chart: allowed provider, denied
provider, missing policy, broad egress opt-in, and extension revocation;
`scripts/test-verify-hosted-network-policy-egress.sh` self-tests the verifier.

## Go-Reachability Scanner Egress

The go-reachability scanner activation (`eshu.scanner.go-reachability`,
`eshu-hq/eshu-deploy#40`) gets its own policy,
`scannerGoReachability.enabled`, because the per-activation Deployments the
component-extension collector renders are outside the generic workload
policies in `networkpolicy.yaml`. The dedicated
`networkpolicy-scanner-go-reachability.yaml` template selects only the
activation pods and allows DNS plus four destinations: the git host (default
`github.com`), the module proxy (default `proxy.golang.org`), the checksum
database (default `sum.golang.org`), and the vulnerability database (default
`vuln.go.dev`, `GOVULNDB` overrides it). Empty destination lists render no
rule and stay denied — provided no other policy selecting these pods allows
more: Kubernetes unions co-selecting policies, so the generic
component-extension-collector policy must also run in `restricted` mode,
or its broad allow-all still applies. There is no allow-all rule in the
dedicated policy itself.

Name-based rules need a CNI that enforces them. Vanilla Kubernetes
NetworkPolicy matches destination IPs only, so the chart takes operator CIDR
lists under `scannerGoReachability.egress` and cannot express the endpoint
hostnames themselves. Two ways to close that gap:

- Run a CNI with FQDN egress policy (for example Cilium `toFQDNs`) and
  translate the four endpoint names into the CNI-native policy beside this
  chart.
- Mirror the endpoints in-cluster (a git mirror, a module proxy mirror such
  as Athens, a checksum/vuln-DB mirror) and point the operator CIDR lists at
  the mirrors, keeping the scanner's `GOPROXY`/`GOSUMDB`/`GOVULNDB`
  overrides on the same mirrors.

Since the v0.1.0 scanner-worker release, the activation itself is live in
`helm/eshu/ci/scanner-activations.values.yaml` with that release's digest
pinned; enable the policy only together with the live activation.

OpenTelemetry defaults to disabled with OTLP/gRPC settings available under
`observability.otel`. Prometheus defaults to disabled at `0.0.0.0:9464` with
scrape path `/metrics`. `ServiceMonitor` resources render only when both
Prometheus and `observability.prometheus.serviceMonitor.enabled` are true.

`ServiceMonitor` covers long-running workloads: API, MCP, ingester, resolution
engine, workflow coordinator, webhook satellite, and hosted collectors. Schema
bootstrap and bootstrap-index are excluded.
