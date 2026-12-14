# Compatibility Matrix

This matrix supersedes `docs/kubernetes/runtime-parity-matrix.md` as the
published cross-repository contract. It records the tested deployment
artifact pairs. Independent releases widen the range only with tested pairs
recorded here.

Run the verifier from the repository root:

```bash
scripts/verify-compose-helm-runtime-parity.sh
```

## Tested pairs (v0)

Tested pair refreshed for chart `0.0.3-pre-release-35` (checked against
`origin/main` at `0.0.3-pre-release-34` on 2026-11-20 for
eshu-hq/eshu-deploy#40; appVersion still `v0.0.3-pre-release-18`). The `-34`
to `-35` delta adds the disabled `scannerGoReachability` values block, its
schema, and a NetworkPolicy template that renders nothing while disabled:
`helm template` renders identical manifests from both files except the
`helm.sh/chart` version labels (verified by local default-render diff), so
the `-34` tested pair covers `-35` exactly.
Oldest and newest converge on that range until a later release records a
wider tested range. The extraction-time pair (chart `0.0.3-pre-release-26`
per `eshu-hq/eshu#8871`) is superseded.

| Component | Oldest supported | Newest tested |
| --- | --- | --- |
| eshu core (`ghcr.io/eshu-hq/eshu`) | `v0.0.3-pre-release-18` | `v0.0.3-pre-release-18` (4+1 canonical profile requires a newer core build with `terraform_state_cloud_materialization`, `dns_record_materialization`, `terraform_catalog_projection`, `cloudflare_resource_materialization`, `cloud_security_finding_materialization`, `kubernetes_topology_materialization`, `cloud_resource_ownership_correlation`, `gcp_iam_binding_read_model`, and `work_item_read_model`; per-activation `scanInterval` requires `v0.0.3-pre-release-19` or newer — older cores ignore the key without error and run on the reconcile interval) |
| eshu chart (`eshu`) | `0.0.3-pre-release-34` | `0.0.3-pre-release-35` |
| Loki collector (digest-pinned) | `sha256:12eac89e7abd2988529c6f2854ba63293b5507502630764c3f6b8ffc7e3bf84d` | `sha256:12eac89e7abd2988529c6f2854ba63293b5507502630764c3f6b8ffc7e3bf84d` |
| Tempo collector (digest-pinned) | `sha256:0230e174284bb7a9831babac9b9927be05df02e8620c20e448e91dbb1ac2ecac` | `sha256:0230e174284bb7a9831babac9b9927be05df02e8620c20e448e91dbb1ac2ecac` |
| Vulnerability-intelligence collector (digest-pinned) | `sha256:9807247fc195caec413c2a908d2afb3ffc6b54430bf9bb4e79c170fdde12d0b7` | `sha256:9807247fc195caec413c2a908d2afb3ffc6b54430bf9bb4e79c170fdde12d0b7` |
| Postgres | `postgres:18-alpine` | `postgres:18-alpine` |
| Neo4j (compose default) | `neo4j:2026-community@sha256:eabfbb042bdaca2fd5e1950db1329b22c794eee80f0eacc4e7a729d44b2e863f` | `neo4j:2026-community@sha256:eabfbb042bdaca2fd5e1950db1329b22c794eee80f0eacc4e7a729d44b2e863f` |
| NornicDB (`nornicdb-amd64-cpu`) | `v1.5.2-hotfix@sha256:ece888de07a150a353f8fbf4755bb92f1126b3878828b81b964fcefaec956ac5` | `v1.5.2-hotfix@sha256:ece888de07a150a353f8fbf4755bb92f1126b3878828b81b964fcefaec956ac5` |

Credential handling: ArgoCD overlays carry secret-reference examples only,
no credential material; claim-driven collectors mount redaction keys at
runtime. Artifact provenance: release image from the core `Dockerfile` in
`eshu-hq/eshu`; chart published via the `chart-release` lane to
`oci://ghcr.io/<owner>/charts`. Vulnerability response ownership is named
in `SECURITY.md`.
