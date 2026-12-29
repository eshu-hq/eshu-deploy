# Observability Deployment Assets

## Purpose

`observability/` holds optional local and Kubernetes observability assets:
Prometheus alert rules and a small OpenTelemetry Collector config.

## Ownership Boundary

These files package alert and collector wiring. They do not define metric
contracts, runtime health semantics, or operator runbooks. Metric names are
owned by [eshu](https://github.com/eshu-hq/eshu); this repo pins them in
[`specs/telemetry-registry.v1.json`](../specs/telemetry-registry.v1.json)
(see [`specs/README.md`](../specs/README.md)). Deployment-side guidance lives
in [`docs/reference/telemetry.md`](../docs/reference/telemetry.md).

## Surface

- `alerts.yaml` contains standalone Prometheus rule groups, including the
  `eshu.freshness` group for generation convergence and trigger handoff.
- `prometheus-rule.yaml` wraps the same alert intent for Prometheus Operator
  environments and carries the same `eshu.freshness` group.
- `hosted-operations-alerts.yaml` contains standalone hosted ops rules for
  runtime metrics, queue convergence, dependency health, collector claims,
  schema bootstrap, MCP tool errors, and status summary freshness.
- `hosted-operations-prometheus-rule.yaml` wraps the hosted ops rules for
  Prometheus Operator environments.
  Both hosted ops files carry `EshuReopenBreakerChronicParking`: it fires
  when the maintenance reopen breaker parked in each of the last K=3 hourly
  windows (W=1h), per `domain`. PromQL has no parameters, so
  `go/internal/runtime/hosted_ops_reopen_breaker_alert_test.go` names K and W and
  pins the expression shape in both files: `min_over_time(...) == 1` over a
  `> bool 0` subquery, and `count_over_time(...) >= K` over the same subquery.
  The count floor matters because the counter is created on the first trip, so a
  domain with a younger series has absent windows that the subquery drops; without
  it the rule would fire on one window. Subquery steps align to hour boundaries,
  so firing and resolving can lag by up to W. Change K or W in the rule and the
  test together.
  Both hosted ops files also carry `EshuHostedSourceConsultLatencyHigh`:
  the `p95-100ms` consult-cost alert on
  `eshu_dp_reducer_admission_source_consult_duration_seconds_bucket` (`> 0.1`
  over a 5m rate window for 10m, grouped by `service_name`, `source_system`,
  `collector_kind`, and `le`). The rule stays inert while
  `ESHU_SOURCE_BACKPRESSURE_*` is unset because disabled consult legs emit no
  samples. `go/internal/runtime/hosted_ops_source_consult_alert_test.go` pins
  the expression and metadata in both files.
- `graph-orphan-prometheus-rule.yaml` wraps the graph orphan and gauge
  snapshot staleness alerts for Prometheus Operator environments.
- `id-anchor-census-prometheus-rule.yaml` wraps the id-anchor census alerts
  (`EshuGraphIDAnchorUnreachableNodes`, `EshuGraphIDAnchorCensusStale`)
  for Prometheus Operator environments; `alerts.yaml` carries the same rules in
  `eshu.pipeline`, and the census alert rule test in the `eshu` repository
  keeps the two aligned.
- `otel-collector-config.yaml` receives OTLP, batches telemetry, exports traces
  to Jaeger, and exposes Prometheus metrics. The Compose telemetry overlay
  that runs it is [`compose/docker-compose.telemetry.yml`](../compose/docker-compose.telemetry.yml).
- The freshness/convergence dashboard lives at
  [`grafana/dashboards/eshu-freshness-convergence.json`](../grafana/dashboards/eshu-freshness-convergence.json);
  its operator guide is `docs/public/operate/freshness-convergence.md` in the
  `eshu` repository.
- The hosted operations dashboard lives at
  [`grafana/dashboards/eshu-hosted-operations.json`](../grafana/dashboards/eshu-hosted-operations.json);
  its operator guidance lives under `docs/public/operate/` in the `eshu`
  repository.

## Gotchas / Invariants

- Alert expressions must use bounded labels only.
- Keep standalone Prometheus and `PrometheusRule` intent aligned.
- Change thresholds in rule files, not prose.
- Some metric names still carry legacy `neo4j` wording. Do not rename them
  without a telemetry compatibility plan.

## Verification

After changing this directory, validate YAML with the target deployment tool,
confirm rule groups load, and check dashboard metrics against the pinned
registry with `bash scripts/verify-dashboard-metrics.sh` (the lint lane runs
it, and it fails closed when the snapshot is missing).

## Related Docs

- [`docs/reference/telemetry.md`](../docs/reference/telemetry.md) — Helm
  `observability.*` values, `ServiceMonitor` inventory, Compose telemetry
  stack, and the pinned registry update workflow.
- [`specs/README.md`](../specs/README.md) — provenance of the pinned
  `telemetry-registry.v1.json` snapshot.
- In the `eshu` repository: `docs/public/reference/telemetry/` (metric and
  runtime-signal contracts) and `docs/public/operate/` (operator runbooks).
