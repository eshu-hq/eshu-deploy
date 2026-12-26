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

Aligned with the current published GA release in `helm/eshu/Chart.yaml`
(`version: 0.3.0`, `appVersion: "0.1.0"`) and the pinned defaults in
`helm/eshu/values.yaml` and `compose/docker-compose.yaml`. Earlier pre-release
pairs (such as chart `0.0.3-pre-release-35` / core `0.0.3-pre-release-18` and
the extraction-time pair `0.0.3-pre-release-26` per `eshu-hq/eshu#8871`) are
superseded. Oldest and newest converge on this pair until a later release
records a wider tested range.

| Component | Oldest supported | Newest tested |
| --- | --- | --- |
| eshu core (`ghcr.io/eshu-hq/eshu`) | `0.1.0` | `0.1.0` (includes all nine additive 4+1 canonical profile domains and per-activation `scanInterval`) |
| eshu chart (`eshu`) | `0.3.0` | `0.3.0` |
| Loki collector (digest-pinned) | `sha256:9c2c6712d6aa3e368feaf5137c5d82b16c3d02fbfe7f71148a32d2d23b649c6e` | `sha256:9c2c6712d6aa3e368feaf5137c5d82b16c3d02fbfe7f71148a32d2d23b649c6e` |
| Tempo collector (digest-pinned) | `sha256:3cd533ba373f1c10cd4d78642c424f4fec56e4f9f92a9febab8934bcb3e0d8b1` | `sha256:3cd533ba373f1c10cd4d78642c424f4fec56e4f9f92a9febab8934bcb3e0d8b1` |
| Vulnerability-intelligence collector (digest-pinned) | `sha256:645c897aa4da450a8eb7650ea3e1ddd39528a111f157710b052676ccd73847be` | `sha256:645c897aa4da450a8eb7650ea3e1ddd39528a111f157710b052676ccd73847be` |
| Postgres | `postgres:18-alpine` | `postgres:18-alpine` |
| Neo4j (default; sole supported deployed graph backend) | `neo4j:2026-community@sha256:eabfbb042bdaca2fd5e1950db1329b22c794eee80f0eacc4e7a729d44b2e863f` | `neo4j:2026-community@sha256:eabfbb042bdaca2fd5e1950db1329b22c794eee80f0eacc4e7a729d44b2e863f` |
| NornicDB (`nornicdb-amd64-cpu`; local development / CI test-only, unsupported for deployment) | `v1.5.2-hotfix@sha256:ece888de07a150a353f8fbf4755bb92f1126b3878828b81b964fcefaec956ac5` | `v1.5.2-hotfix@sha256:ece888de07a150a353f8fbf4755bb92f1126b3878828b81b964fcefaec956ac5` |

Credential handling: ArgoCD overlays carry secret-reference examples only,
no credential material; claim-driven collectors mount redaction keys at
runtime. Artifact provenance: release image from the core `Dockerfile` in
`eshu-hq/eshu`; chart published via the `chart-release` lane to
`oci://ghcr.io/<owner>/charts`. Vulnerability response ownership is named
in `SECURITY.md`.
