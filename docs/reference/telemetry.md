# Telemetry

How the Helm chart and the Compose stacks wire OpenTelemetry traces/metrics
and Prometheus scraping for every Eshu workload, and how the dashboard
metrics in this repo are kept honest against the metric registry owned by
[eshu](https://github.com/eshu-hq/eshu).

Metric names and their semantics are defined in `eshu`, not here. This repo
only packages the wiring: chart values, `ServiceMonitor`s, the Compose
telemetry overlay, dashboards, and alert rules.

## Helm values

All knobs live under `observability` in
[`helm/eshu/values.yaml`](../../helm/eshu/values.yaml) (schema:
`helm/eshu/values.schema.json`). There are no `telemetry.*` or
`monitoring.*` values; `observability.*` is the whole surface.

| Value | Default | What it does |
| --- | --- | --- |
| `observability.environment` | `""` | Rendered as `ESHU_DEPLOYMENT_ENVIRONMENT` on every workload when OTEL is on. |
| `observability.otel.enabled` | `false` | Renders the `OTEL_*` env block (`eshu.renderOtelEnv`) on every long-running workload. |
| `observability.otel.endpoint` | `""` | `OTEL_EXPORTER_OTLP_ENDPOINT`, e.g. `http://otel-collector:4317`. |
| `observability.otel.protocol` | `grpc` | `OTEL_EXPORTER_OTLP_PROTOCOL` (`grpc` or `http/protobuf`). |
| `observability.otel.insecure` | `true` | `OTEL_EXPORTER_OTLP_INSECURE`. |
| `observability.otel.headers` | `{}` | `OTEL_EXPORTER_OTLP_HEADERS`, joined as `key=value` pairs. Keep secrets out of values files; use your collector's own auth where possible. |
| `observability.otel.tracesExporter` | `otlp` | `OTEL_TRACES_EXPORTER`. |
| `observability.otel.metricsExporter` | `otlp` | `OTEL_METRICS_EXPORTER`. |
| `observability.otel.logsExporter` | `none` | `OTEL_LOGS_EXPORTER`. The binaries log to stdout; see [Logs](#logs). |
| `observability.otel.metricExportIntervalSeconds` | `30` | Rendered as `OTEL_METRIC_EXPORT_INTERVAL` in milliseconds. |
| `observability.otel.resourceAttributes` | `{}` | `OTEL_RESOURCE_ATTRIBUTES`, joined as `key=value` pairs. |
| `observability.prometheus.enabled` | `false` | Renders the `ESHU_PROMETHEUS_METRICS_*` env block (`eshu.renderPrometheusEnv`), metrics container ports, and metrics Services. |
| `observability.prometheus.host` | `0.0.0.0` | `ESHU_PROMETHEUS_METRICS_HOST`. |
| `observability.prometheus.port` | `9464` | `ESHU_PROMETHEUS_METRICS_PORT` and the metrics Service port. |
| `observability.prometheus.path` | `/metrics` | Scrape path on `ServiceMonitor` endpoints. |
| `observability.prometheus.serviceMonitor.enabled` | `false` | Renders every `ServiceMonitor` below (needs `prometheus.enabled` too). |
| `observability.prometheus.serviceMonitor.interval` | `30s` | Scrape interval. |
| `observability.prometheus.serviceMonitor.scrapeTimeout` | `10s` | Scrape timeout. |
| `observability.prometheus.serviceMonitor.labels` | `{}` | Extra labels on each `ServiceMonitor`, e.g. the Prometheus Operator release label your stack selects on. |

Each workload also gets `OTEL_SERVICE_NAME=eshu-<component>` (for example
`eshu-webhook-satellite`, `eshu-workflow-claim-plane`), so traces and
metrics stay attributable per service.

Extracted satellite binaries (webhook satellite, workflow claim plane,
workflow coordinator, extracted API) serve Prometheus metrics on their own
HTTP or admin listener, so their `ServiceMonitor`s scrape that port's
`/metrics` path instead of the shared `9464` metrics port. Core workloads
scrape the dedicated `metrics` port.

## ServiceMonitor inventory

Rendered only when both `observability.prometheus.enabled` and
`observability.prometheus.serviceMonitor.enabled` are true, and only for
workloads that are themselves enabled. Selectors match the labels on each
workload's metrics Service (`helm.sh/chart`, `app.kubernetes.io/*`, plus the
component label).

| ServiceMonitor | Template | Scrapes |
| --- | --- | --- |
| `<release>-api-metrics` | `servicemonitor.yaml` | api `metrics` port |
| `<release>-extracted-api` | `servicemonitor.yaml` | extracted-api `http` port, `/metrics` |
| `<release>-mcp-server-metrics` | `servicemonitor.yaml` | mcp-server `metrics` port |
| `<release>-ingester-metrics` | `servicemonitor.yaml` | ingester `metrics` port |
| `<release>-resolution-engine-metrics` | `servicemonitor.yaml` | resolution-engine `metrics` port |
| `<release>-workflow-coordinator-metrics` | `servicemonitor.yaml` | workflow-coordinator `metrics` port (targets its admin listener) |
| `<release>-workflow-claim-plane` | `servicemonitor.yaml` | workflow-claim-plane `admin` port, `/metrics` |
| `<release>-derived-planner-metrics` | `servicemonitor.yaml` | derived-planner `metrics` port |
| `<release>-webhook-satellite-metrics` | `servicemonitor.yaml` | webhook-satellite `http` port, `/metrics` (cluster-internal only; never on Ingress/HTTPRoute) |
| `<release>-loki-collector-metrics` | `servicemonitor.yaml` | loki-collector `metrics` port |
| `<release>-tempo-collector-metrics` | `servicemonitor.yaml` | tempo-collector `metrics` port |
| `<release>-vulnerability-intelligence-collector-metrics` | `servicemonitor.yaml` | vulnerability-intelligence-collector `metrics` port |
| `<release>-component-extension-collector-metrics` | `servicemonitor-component-extension-collector.yaml` | legacy single component-extension-collector `metrics` port (not rendered in activations mode) |
| `<release>-cx-<instance>-metrics` (one per activation) | `servicemonitor-component-activation.yaml` | that activation's metrics Service, selected by `eshu.dev/component-instance` |

Without the Prometheus Operator CRDs, leave
`serviceMonitor.enabled=false` and scrape the same metrics Services with
your own Prometheus configuration. Standalone rule files live in
[`observability/`](../../observability/README.md).

## Compose telemetry stack

[`compose/docker-compose.telemetry.yml`](../../compose/docker-compose.telemetry.yml)
layers Jaeger plus an OpenTelemetry Collector
([`observability/otel-collector-config.yaml`](../../observability/otel-collector-config.yaml))
onto a base stack and forwards `OTEL_*` env to every Eshu service:
`bootstrap-index`, `eshu`, `core-api`, `mcp-server`, `ingester`,
`claim-plane`, `workflow-coordinator`, `resolution-engine`, `projector`,
and — behind their base-stack profiles — `webhook-satellite`,
`webhook-intake` (profile `webhook`), and `component-extension-collector`
(profile `component-extension-collector`).

```bash
docker compose -f compose/docker-compose.yaml \
  -f compose/docker-compose.telemetry.yml up -d
docker compose -f compose/docker-compose.neo4j.yml \
  -f compose/docker-compose.telemetry.yml config -q
```

The profile-gated entries repeat their base profile in the overlay, so the
same overlay also validates on `docker-compose.neo4j.yml`, which has no
webhook or component-extension services: those entries stay inactive there
instead of becoming image-less services. Jaeger serves its UI on
`${JAEGER_UI_PORT:-16686}`; the collector exposes OTLP on 4317/4318 and
Prometheus metrics on `${OTEL_COLLECTOR_PROMETHEUS_PORT:-9464}`.

## Dashboards and the pinned metric registry

Dashboards live in [`grafana/dashboards/`](../../grafana/dashboards/).
Every `eshu_dp_*` metric a dashboard references must exist in the pinned
registry snapshot at
[`specs/telemetry-registry.v1.json`](../../specs/telemetry-registry.v1.json),
a verbatim copy of that file from `eshu` at commit
`9fc34157ee1cd4f579d550c041aebe058dfbc296` (see
[`specs/README.md`](../../specs/README.md)).

```bash
bash scripts/verify-dashboard-metrics.sh        # dashboards vs snapshot
bash scripts/verify-dashboard-metrics.sh --table # per-panel coverage table
bash scripts/test-verify-dashboard-metrics.sh   # the verifier's own tests
```

The lint lane (`scripts/ci/lint.sh`, part of `make ci`) runs both. The
verifier fails closed when the snapshot is missing: a green run always
means the dashboards were actually cross-checked. Inside a full `eshu`
checkout it falls back to scanning that repo's Go telemetry package.

To update the snapshot: copy `specs/telemetry-registry.v1.json` from the
newer `eshu` commit, record the new commit in `specs/README.md` and here,
rerun the verifier, and fix any dashboard panel whose metric the newer
registry dropped or renamed. Never hand-edit the snapshot and never add
ignore lists to the verifier to make drift pass.

## Logs

There is no chart-managed log pipeline. Eshu binaries write structured
logs to stdout, and `observability.otel.logsExporter` defaults to `none`.
Ship pod stdout with your cluster's log collector (Fluent Bit, Vector, the
OpenTelemetry Collector's filelog receiver, or your platform default), and
use the `app.kubernetes.io/component` pod label plus the
`OTEL_SERVICE_NAME` values above to correlate logs with traces. In Compose,
`docker compose logs` reads the same stdout streams.
