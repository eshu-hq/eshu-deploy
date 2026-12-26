// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Source backpressure consult-cost (p95-100ms) alert contract
// (eshu-hq/eshu#13183, #11512, #10882).
const (
	sourceConsultAlertName      = "EshuHostedSourceConsultLatencyHigh"
	sourceConsultBaseMetric     = "eshu_dp_reducer_admission_source_consult_duration_seconds"
	sourceConsultBucketMetric   = sourceConsultBaseMetric + "_bucket"
	sourceConsultWindowLabel    = "5m"
	sourceConsultThresholdSec   = "0.1"
	sourceConsultForDuration    = 10 * time.Minute
	sourceConsultRunbookSection = "source-consult-cost"
)

func sourceConsultExpr(window, threshold string) string {
	return fmt.Sprintf(
		"histogram_quantile(0.95, sum by (service_name, source_system, collector_kind, le) (rate(%s[%s]))) > %s",
		sourceConsultBucketMetric, window, threshold,
	)
}

var sourceConsultShape = regexp.MustCompile(
	`^histogram_quantile\(0\.95, sum by \(service_name, source_system, collector_kind, le\) \(rate\(` +
		sourceConsultBucketMetric + `\[(\d+[smhd])\]\)\)\) > ([0-9]+(?:\.[0-9]+)?)$`,
)

func checkSourceConsultShape(expr string) string {
	match := sourceConsultShape.FindStringSubmatch(normalizePromQL(expr))
	if match == nil {
		return "expression does not match histogram_quantile(0.95, sum by (service_name, source_system, collector_kind, le) (rate(" + sourceConsultBucketMetric + "[W]))) > 0.1"
	}
	if match[1] != sourceConsultWindowLabel {
		return fmt.Sprintf("rate window %s does not match contract window %s", match[1], sourceConsultWindowLabel)
	}
	if match[2] != sourceConsultThresholdSec {
		return fmt.Sprintf("threshold %s does not match p95-100ms contract threshold %s", match[2], sourceConsultThresholdSec)
	}
	return ""
}

func TestSourceConsultCostAlertContract(t *testing.T) {
	t.Parallel()

	files := []string{
		"observability/hosted-operations-alerts.yaml",
		"observability/hosted-operations-prometheus-rule.yaml",
	}
	var rules []promRule
	for _, file := range files {
		rule := loadPromRule(t, file, sourceConsultAlertName)
		rules = append(rules, rule)

		wantExpr := sourceConsultExpr(sourceConsultWindowLabel, sourceConsultThresholdSec)
		if got := normalizePromQL(rule.Expr); got != wantExpr {
			t.Errorf("%s expr = %q, want %q", file, got, wantExpr)
		}
		if reason := checkSourceConsultShape(rule.Expr); reason != "" {
			t.Errorf("%s: %s", file, reason)
		}
		forDuration, err := time.ParseDuration(rule.For)
		if err != nil || forDuration != sourceConsultForDuration {
			t.Errorf("%s for = %q, want %s", file, rule.For, sourceConsultForDuration)
		}
		if rule.Labels["severity"] != "warning" {
			t.Errorf("%s severity = %q, want warning", file, rule.Labels["severity"])
		}
		if rule.Labels["component"] != "pipeline" {
			t.Errorf("%s component = %q, want pipeline", file, rule.Labels["component"])
		}
		if rule.Labels["runbook_section"] != sourceConsultRunbookSection {
			t.Errorf("%s runbook_section = %q, want %s", file, rule.Labels["runbook_section"], sourceConsultRunbookSection)
		}
		for _, key := range []string{"summary", "description", "runbook"} {
			if strings.TrimSpace(rule.Annotations[key]) == "" {
				t.Errorf("%s missing annotation %s", file, key)
			}
		}
		if !strings.Contains(rule.Annotations["runbook"], sourceConsultBaseMetric) {
			t.Errorf("%s runbook must name %s", file, sourceConsultBaseMetric)
		}
	}
	if len(rules) == 2 && normalizePromQL(rules[0].Expr) != normalizePromQL(rules[1].Expr) {
		t.Errorf("standalone and PrometheusRule expressions differ: %q vs %q", rules[0].Expr, rules[1].Expr)
	}
}

func TestSourceConsultShapeRejectsSeededViolations(t *testing.T) {
	t.Parallel()

	good := sourceConsultExpr(sourceConsultWindowLabel, sourceConsultThresholdSec)
	if reason := checkSourceConsultShape(good); reason != "" {
		t.Fatalf("clean expression rejected: %s", reason)
	}
	cases := map[string]string{
		"wrong quantile p99":        strings.Replace(good, "0.95", "0.99", 1),
		"wrong threshold 0.2s":      sourceConsultExpr(sourceConsultWindowLabel, "0.2"),
		"wrong threshold 100":       sourceConsultExpr(sourceConsultWindowLabel, "100"),
		"wrong rate window 15m":     sourceConsultExpr("15m", sourceConsultThresholdSec),
		"wrong metric":              strings.Replace(good, sourceConsultBucketMetric, "eshu_dp_postgres_query_duration_seconds_bucket", 1),
		"missing le grouping":       strings.Replace(good, ", le)", ")", 1),
		"missing source_system":     strings.Replace(good, "source_system, ", "", 1),
		"missing collector_kind":    strings.Replace(good, "collector_kind, ", "", 1),
		"missing service_name":      strings.Replace(good, "service_name, ", "", 1),
		"non-bucket histogram name": strings.Replace(good, sourceConsultBucketMetric, sourceConsultBaseMetric, 1),
	}
	for name, expr := range cases {
		if reason := checkSourceConsultShape(expr); reason == "" {
			t.Errorf("%s: shape check accepted %q", name, expr)
		}
	}
}
