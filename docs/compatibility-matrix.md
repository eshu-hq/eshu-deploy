# Compatibility Matrix

This matrix is the published cross-repository contract. It records the tested
deployment artifact pairs. Independent releases widen the range only with tested
pairs recorded here.

Run the verifier from the repository root:

```bash
scripts/verify-compose-helm-runtime-parity.sh
```

## Tested pairs (v0)

Aligned with the current published release in `helm/eshu/Chart.yaml`
(`version: 0.6.2`, `appVersion: "0.1.1"`) and the pinned defaults in
`helm/eshu/values.yaml` and `compose/docker-compose.yaml`. Earlier pre-release
pairs are superseded. Oldest and newest converge on this pair until a later
release records a wider tested range.

| Component | Oldest supported | Newest tested |
| --- | --- | --- |
| eshu core (`ghcr.io/eshu-hq/eshu`) | `0.1.1` | `0.1.1` (`sha256:772ab9250e23e80616be43cc3d9dd94493cee527f420f7d61e523225ec4fa7a5`; retires `eshu-core-api`; `eshu-ingester` hosts `:8089` `CommitClaimFacts` & webhook intake; includes all 4+1 canonical profile domains and per-activation `scanInterval`) |
| eshu API (`ghcr.io/eshu-hq/eshu-api`) | `0.7.0` | `0.7.0` (`sha256:0c4961d840b6b0ecb55ab9213d42633df11024d66fb71c53ce705ee7b55237b1`) |
| eshu MCP (`ghcr.io/eshu-hq/eshu-mcp`) | `0.3.2` | `0.3.2` (`sha256:e1583b1239748e86e6d983e26b0bca1feb9f04e6100c55e6569d1eec9b500d04`) |
| eshu chart (`eshu`) | `0.6.0` | `0.6.2` (adds symlink-safe initContainer staging for opt-in `resolutionEngine.rulePacks` / `ESHU_RULE_PACK_DIR` — requires core builds at or after `eshu` commit `338a9d91b4` — and gated Tier-3 `resolutionEngine.plugins` with `ReducerGrant` validation, plus removes retired NornicDB Compose overlays; builds on `0.6.1` opt-in HPAs and `0.6.0` air-gap digests/v0.1.1 lockstep) |
| Loki collector (digest-pinned) | `sha256:9c2c6712d6aa3e368feaf5137c5d82b16c3d02fbfe7f71148a32d2d23b649c6e` | `sha256:9c2c6712d6aa3e368feaf5137c5d82b16c3d02fbfe7f71148a32d2d23b649c6e` |
| Tempo collector (digest-pinned) | `sha256:3cd533ba373f1c10cd4d78642c424f4fec56e4f9f92a9febab8934bcb3e0d8b1` | `sha256:3cd533ba373f1c10cd4d78642c424f4fec56e4f9f92a9febab8934bcb3e0d8b1` |
| Vulnerability-intelligence collector (digest-pinned) | `sha256:645c897aa4da450a8eb7650ea3e1ddd39528a111f157710b052676ccd73847be` | `sha256:645c897aa4da450a8eb7650ea3e1ddd39528a111f157710b052676ccd73847be` |
| Postgres | `postgres:18-alpine` | `postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5` |
| Neo4j (sole supported deployed graph backend) | `neo4j:2026-community@sha256:eabfbb042bdaca2fd5e1950db1329b22c794eee80f0eacc4e7a729d44b2e863f` | `neo4j:2026-community@sha256:eabfbb042bdaca2fd5e1950db1329b22c794eee80f0eacc4e7a729d44b2e863f` |

NornicDB is not supported for deployment and has been removed from the Helm
chart.

Credential handling: ArgoCD overlays carry secret-reference examples only,
no credential material; claim-driven collectors mount redaction keys at
runtime. Artifact provenance: release image from the core `Dockerfile` in
`eshu-hq/eshu`; chart published, Cosign-signed (keyless OIDC), and SLSA
provenance-attested via `chart-release` to `oci://ghcr.io/<owner>/charts`.
Vulnerability response ownership is named in `SECURITY.md`.
