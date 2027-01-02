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
(`version: 0.6.5`, `appVersion: "0.1.2"`) and the pinned defaults in
`helm/eshu/values.yaml` and `compose/docker-compose.yaml`. Earlier pre-release
pairs are superseded. Oldest and newest converge on this pair until a later
release records a wider tested range.

| Component | Oldest supported | Newest tested |
| --- | --- | --- |
| eshu core (`ghcr.io/eshu-hq/eshu`) | `0.1.1` | `0.1.2` (`sha256:e30141167864e7c8e7954c63ebfb6df5b3705979898582e1b92eccf4d2a35f9b`; declarative `correlation-pack/v1` rule packs, Tier-3 `reducer/extensionhost` package + `templates/reducer` [Helm `ESHU_REDUCER_PLUGINS_DIR` staging remains ahead of automatic `eshu-reducer` launch], core `hcl/v2` IaC parser removal, and `eshu-sdk` `rulepack`/`registry`/`reducer` v0.1.0 cutover; builds on `0.1.1` core-api retirement and 4+1 canonical profile domains) |
| eshu API (`ghcr.io/eshu-hq/eshu-api`) | `0.7.0` | `0.8.0` (`sha256:e3c81381d4e2f8a4f89374657099c92d045e7a8f193f29afad0ecbff76a019b1`) |
| eshu MCP (`ghcr.io/eshu-hq/eshu-mcp`) | `0.3.2` | `0.4.0` (`sha256:df22197c73e3062da876ecf1ed8a49f0bcda326a98ecc204c419179d9d3ed975`; adds `list_rule_packs`/`describe_rule_pack` and rule-pack provenance summaries) |
| eshu chart (`eshu`) | `0.6.0` | `0.6.5` (fail-closed `eshu-collector-http` pack staging via `seed.Install` or ConfigMap `subPath` plus `pack_digest`; builds on `0.6.4` retired `aws_freshness_triggers` grant removal, `0.6.3` lockstep `0.1.2`/`0.8.0`/`0.4.0` multi-arch digests, `0.6.2` symlink-safe `resolutionEngine.rulePacks`/`plugins` staging, `0.6.1` opt-in HPAs, and `0.6.0` air-gap digests) |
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
