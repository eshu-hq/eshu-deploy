# Observability Deployment Assets

## Purpose

`deploy/observability` holds optional local and Kubernetes observability assets:
Prometheus alert rules and a small OpenTelemetry Collector config.

## Ownership Boundary

These files package alert and collector wiring. They do not define metric
contracts, runtime health semantics, or operator runbooks. Metric names live in
`go/internal/telemetry`; public guidance lives under `docs/public/reference/telemetry`.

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
  Both hosted ops files carry `EshuReopenBreakerChronicParking` (#11594): it fires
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
  Both hosted ops files also carry `EshuHostedSourceConsultLatencyHigh`
  (#13183): the `p95-100ms` consult-cost alert on
  `eshu_dp_reducer_admission_source_consult_duration_seconds_bucket` (`> 0.1`
  over a 5m rate window for 10m, grouped by `service_name`, `source_system`,
  `collector_kind`, and `le`). The rule stays inert while
  `ESHU_SOURCE_BACKPRESSURE_*` is unset because disabled consult legs emit no
  samples. `go/internal/runtime/hosted_ops_source_consult_alert_test.go` pins
  the expression and metadata in both files.
- `graph-orphan-prometheus-rule.yaml` wraps the graph orphan and gauge
  snapshot staleness alerts for Prometheus Operator environments.
- `id-anchor-census-prometheus-rule.yaml` wraps the id-anchor census alerts
  (`EshuGraphIDAnchorUnreachableNodes`, `EshuGraphIDAnchorCensusStale`, #7212)
  for Prometheus Operator environments; `alerts.yaml` carries the same rules in
  `eshu.pipeline`, and the census alert rule test in
  `go/internal/reducer/maintenance/census` keeps the two aligned.
- `otel-collector-config.yaml` receives OTLP, batches telemetry, exports traces
  to Jaeger, and exposes Prometheus metrics.
- The freshness/convergence dashboard lives at
  `../grafana/dashboards/eshu-freshness-convergence.json`; its panel-to-metric
  map is documented in `docs/public/operate/freshness-convergence.md`.
- The hosted operations dashboard lives at
  `../grafana/dashboards/eshu-hosted-operations.json`; its alert and dashboard
  contract is documented in `docs/public/operate/hosted-ops-alert-pack.md`.

## Gotchas / Invariants

- Alert expressions must use bounded labels only.
- Keep standalone Prometheus and `PrometheusRule` intent aligned.
- Change thresholds in rule files, not prose.
- Some metric names still carry legacy `neo4j` wording. Do not rename them
  without a telemetry compatibility plan.

## Verification

After changing this directory, validate YAML with the target deployment tool,
confirm rule groups load, and check referenced metrics against
`go/internal/telemetry/instruments.go`.

## Related Docs

- `docs/public/reference/telemetry/index.md`
- `docs/public/reference/telemetry/metrics.md`
- `docs/public/reference/telemetry/runtime-signals.md`
- `docs/public/operate/index.md`
- `docs/public/operate/freshness-convergence.md`
- `docs/public/operate/hosted-ops-alert-pack.md`
