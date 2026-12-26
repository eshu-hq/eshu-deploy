#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
verifier="${repo_root}/scripts/verify-hosted-ops-alert-pack.sh"

tmp_dir="$(mktemp -d)"
trap 'rm -rf "${tmp_dir}"' EXIT

expect_pass() {
	if ! "${verifier}" "$@" >"${tmp_dir}/pass.out" 2>"${tmp_dir}/pass.err"; then
		printf 'expected hosted ops alert pack verifier to pass\n' >&2
		sed -n '1,160p' "${tmp_dir}/pass.err" >&2
		exit 1
	fi
}

expect_fail() {
	local label="$1"
	local expected="$2"
	shift 2
	if "${verifier}" "$@" >"${tmp_dir}/${label}.out" 2>"${tmp_dir}/${label}.err"; then
		printf 'expected %s to fail\n' "${label}" >&2
		exit 1
	fi
	rg --fixed-strings --quiet -- "${expected}" "${tmp_dir}/${label}.err" \
		|| { printf 'expected %s failure to include %s\n' "${label}" "${expected}" >&2; sed -n '1,160p' "${tmp_dir}/${label}.err" >&2; exit 1; }
}

fake_go_root="${tmp_dir}/fake-go"
mkdir -p "${fake_go_root}/internal/telemetry"
cat >"${fake_go_root}/internal/telemetry/instruments.go" <<'EOF'
package telemetry

const (
	_ = "eshu_runtime_status_summary_stale"
	_ = "eshu_runtime_status_snapshot_available"
	_ = "eshu_dp_reducer_admission_source_consult_duration_seconds"
)
EOF

expect_pass
expect_pass --go-root "${fake_go_root}"

bad_dashboard="${tmp_dir}/bad-dashboard.json"
jq 'del(.panels)' "${repo_root}/grafana/dashboards/eshu-hosted-operations.json" >"${bad_dashboard}"
expect_fail bad_dashboard "dashboard must include panels" --dashboard "${bad_dashboard}"

bad_alerts="${tmp_dir}/bad-alerts.yaml"
cp "${repo_root}/observability/hosted-operations-alerts.yaml" "${bad_alerts}"
perl -0pi -e 's/EshuHostedDeadLettersPresent/EshuHostedDeadLettersRenamed/' "${bad_alerts}"
expect_fail bad_alerts "missing required alert" --alerts "${bad_alerts}"

# A checked alert that names a metric the code does not define is silent
# forever. Rename the reader's stale gauge in a copy of each file and expect the
# existence check to fail when --go-root supplies the telemetry package (#7009).
bad_metric_alerts="${tmp_dir}/bad-metric-alerts.yaml"
sed 's/eshu_runtime_status_summary_stale/eshu_runtime_status_summary_stale_renamed/' \
	"${repo_root}/observability/hosted-operations-alerts.yaml" >"${bad_metric_alerts}"
expect_fail bad_metric_alerts "alert references a metric that does not exist" \
	--go-root "${fake_go_root}" --alerts "${bad_metric_alerts}"

bad_metric_rule="${tmp_dir}/bad-metric-rule.yaml"
sed 's/eshu_runtime_status_snapshot_available/eshu_runtime_status_snapshot_available_renamed/' \
	"${repo_root}/observability/hosted-operations-prometheus-rule.yaml" >"${bad_metric_rule}"
expect_fail bad_metric_rule "alert references a metric that does not exist" \
	--go-root "${fake_go_root}" --prometheus-rule "${bad_metric_rule}"

bad_status_alert="${tmp_dir}/bad-status-alert.yaml"
cp "${repo_root}/observability/hosted-operations-alerts.yaml" "${bad_status_alert}"
perl -0pi -e 's/EshuHostedStatusSnapshotUnavailable/EshuHostedStatusSnapshotRenamed/' "${bad_status_alert}"
expect_fail bad_status_alert "missing required alert" --alerts "${bad_status_alert}"

# The chronic reopen-breaker parking alert (#11594) is required in both rule
# files; dropping it from either must fail closed.
bad_breaker_alerts="${tmp_dir}/bad-breaker-alerts.yaml"
cp "${repo_root}/observability/hosted-operations-alerts.yaml" "${bad_breaker_alerts}"
perl -0pi -e 's/EshuReopenBreakerChronicParking/EshuReopenBreakerRenamed/' "${bad_breaker_alerts}"
expect_fail bad_breaker_alerts "missing required alert" --alerts "${bad_breaker_alerts}"

# The p95-100ms source consult-cost alert (#13183) is required in both rule
# files, must keep the 0.1 s (100 ms) p95 threshold, and must reference the
# registered histogram metric.
bad_consult_alerts="${tmp_dir}/bad-consult-alerts.yaml"
cp "${repo_root}/observability/hosted-operations-alerts.yaml" "${bad_consult_alerts}"
perl -0pi -e 's/EshuHostedSourceConsultLatencyHigh/EshuHostedSourceConsultRenamed/' "${bad_consult_alerts}"
expect_fail bad_consult_alerts "missing required alert" --alerts "${bad_consult_alerts}"

bad_consult_threshold_alerts="${tmp_dir}/bad-consult-threshold-alerts.yaml"
cp "${repo_root}/observability/hosted-operations-alerts.yaml" "${bad_consult_threshold_alerts}"
perl -0pi -e 's/eshu_dp_reducer_admission_source_consult_duration_seconds_bucket\[5m\]\)\)\) > 0\.1/eshu_dp_reducer_admission_source_consult_duration_seconds_bucket[5m]))) > 0.5/' "${bad_consult_threshold_alerts}"
expect_fail bad_consult_threshold_alerts "p95-100ms consult-cost alert" --alerts "${bad_consult_threshold_alerts}"

# Mutate both files identically to verify shape (not merely dual-file parity)
# rejects grouping drift and rate-window drift.
bad_consult_group_alerts="${tmp_dir}/bad-consult-group-alerts.yaml"
bad_consult_group_rule="${tmp_dir}/bad-consult-group-rule.yaml"
cp "${repo_root}/observability/hosted-operations-alerts.yaml" "${bad_consult_group_alerts}"
cp "${repo_root}/observability/hosted-operations-prometheus-rule.yaml" "${bad_consult_group_rule}"
perl -0pi -e 's/sum by \(service_name, source_system, collector_kind, le\)/sum by (service_name, le)/' \
	"${bad_consult_group_alerts}" "${bad_consult_group_rule}"
expect_fail bad_consult_group "p95-100ms consult-cost alert" \
	--alerts "${bad_consult_group_alerts}" --prometheus-rule "${bad_consult_group_rule}"

bad_consult_window_alerts="${tmp_dir}/bad-consult-window-alerts.yaml"
bad_consult_window_rule="${tmp_dir}/bad-consult-window-rule.yaml"
cp "${repo_root}/observability/hosted-operations-alerts.yaml" "${bad_consult_window_alerts}"
cp "${repo_root}/observability/hosted-operations-prometheus-rule.yaml" "${bad_consult_window_rule}"
perl -0pi -e 's/eshu_dp_reducer_admission_source_consult_duration_seconds_bucket\[5m\]/eshu_dp_reducer_admission_source_consult_duration_seconds_bucket[15m]/' \
	"${bad_consult_window_alerts}" "${bad_consult_window_rule}"
expect_fail bad_consult_window "p95-100ms consult-cost alert" \
	--alerts "${bad_consult_window_alerts}" --prometheus-rule "${bad_consult_window_rule}"

bad_consult_metric_go="${tmp_dir}/bad-consult-go"
mkdir -p "${bad_consult_metric_go}/internal/telemetry"
cat >"${bad_consult_metric_go}/internal/telemetry/instruments.go" <<'EOF'
package telemetry

const (
	_ = "eshu_runtime_status_summary_stale"
	_ = "eshu_runtime_status_snapshot_available"
)
EOF
expect_fail bad_consult_metric "alert references a metric that does not exist" \
	--go-root "${bad_consult_metric_go}"

# The private-label guard had no negative case, and it was blind: it pipes the
# dashboard expressions into `rg` and asks "did anything match". With --quiet,
# rg exits on the first match while printf is still writing, printf takes
# SIGPIPE, and pipefail makes the pipeline non-zero -- so `if match; then die`
# read a REAL match as "no match" and passed. Measured blind at the live
# dashboard size (1433 bytes; macOS pipes buffer 512).
leaky_dashboard="${tmp_dir}/leaky-dashboard.json"
jq '.panels[0].targets[0].expr = "sum(rate(eshu_probe_total{path=\"/etc/secret\"}[5m]))"' \
	"${repo_root}/grafana/dashboards/eshu-hosted-operations.json" >"${leaky_dashboard}"
expect_fail leaky_dashboard "private-data-shaped labels" --dashboard "${leaky_dashboard}"

# `repo_id` is the label name this guard exists to keep out, and the pattern
# missed it: `repo(id|sitory)?` matches repo/repoid/repository, and the
# underscore in repo_id stops the match dead. Found while fixing the SIGPIPE
# blindness above -- the first fixture used repo_id and "passed" for this
# reason rather than the one under test.
repo_id_dashboard="${tmp_dir}/repo-id-dashboard.json"
jq '.panels[0].targets[0].expr = "sum(rate(eshu_probe_total{repo_id=\"leak\"}[5m]))"' \
	"${repo_root}/grafana/dashboards/eshu-hosted-operations.json" >"${repo_id_dashboard}"
expect_fail repo_id_dashboard "private-data-shaped labels" --dashboard "${repo_id_dashboard}"

bad_rule="${tmp_dir}/bad-prometheus-rule.yaml"
cp "${repo_root}/observability/hosted-operations-prometheus-rule.yaml" "${bad_rule}"
perl -0pi -e 's/runbook:/note:/' "${bad_rule}"
expect_fail bad_rule "every hosted alert needs a runbook annotation" --prometheus-rule "${bad_rule}"

printf 'hosted ops alert pack verifier tests passed\n'
