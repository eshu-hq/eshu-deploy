# Reference

Facts to look up: tested versions, settings, and chart values. For steps,
see [Guides](../guides/README.md). For first install, see
[Getting started](../getting-started/README.md).

## Telemetry

- [Telemetry](telemetry.md) — `observability.*` Helm values, the
  `ServiceMonitor` inventory, the Compose telemetry overlay, and how
  dashboard metrics are verified against the pinned telemetry registry.

## Tested version pairs

- [Compatibility Matrix](../compatibility-matrix.md) — the published
  cross-repository contract. It records the tested deployment artifact
  pairs. Check it before you mix versions.

## Helm values

The chart source of truth is
[`helm/eshu/values.yaml`](../../helm/eshu/values.yaml),
`values.schema.json`, and `templates/`. Use the single canonical
[Helm Values Reference](../kubernetes/helm-values.md) together with
[Helm Quickstart](../kubernetes/helm-quickstart.md),
[Storage](../kubernetes/storage.md),
[Upgrade and Rollback](../kubernetes/upgrades-rollbacks.md), and
[Backup and Restore Proof](../kubernetes/backup-restore-proof.md).

## Settings you'll actually touch

Set only what your path needs. The full list lives in
[Helm Values](../kubernetes/helm-values.md), the chart defaults in
[`helm/eshu/values.yaml`](../../helm/eshu/values.yaml), and the local examples in
[`.env.example`](../../.env.example). These are the usual suspects:

| Name | When you need it | What it does |
| --- | --- | --- |
| `image.repository` / `image.tag` / `image.digest` | Helm | The core Eshu image most workloads run. Defaults to `ghcr.io/eshu-hq/eshu` at `0.1.2`. Set `image.digest` (and `imagePullSecrets`) for air-gap/private mirrors. |
| `contentStore.secretName` / `contentStore.dsnKey` | Helm | Names the Secret and key that hold your Postgres connection string. |
| `neo4j.uri` | Helm | The Bolt address of your graph backend. The name is historical. Both graph options use this shape. |
| `ESHU_GRAPH_BACKEND` | Helm, in `env` | Picks your graph backend. Set it with the matching database names from the quickstart. |
| `ESHU_REPO_ROOT` | Compose builds | Points at your `eshu` checkout and its `Dockerfile`. |
| `ESHU_POSTGRES_PASSWORD`, `ESHU_NEO4J_PASSWORD` | Compose | Local database passwords (default `change-me`). **Local development only:** Compose also ships a publicly known all-zero dev `ESHU_AUTH_SECRET_ENC_KEY` placeholder and binds host ports to `127.0.0.1` by default (`ESHU_BIND_ADDR`); never expose Compose on a shared network — use Helm with real Kubernetes Secrets instead. |
| `ESHU_API_KEY` | API auth | An optional explicit key for the API and MCP server. |
| `ESHU_HTTP_PORT` | If you want | Moves the local API port. It defaults to `8080`. |
