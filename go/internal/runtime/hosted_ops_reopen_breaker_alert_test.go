// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

// Chronic reopen-breaker parking alert contract (eshu-hq/eshu#11594).
//
// PromQL has no parameters, so K and W are named here and the rule expression
// is generated from them. The rule files carry the rendered literal; the test
// fails when the file drifts from the K/W the contract names.
const (
	reopenBreakerAlertName   = "EshuReopenBreakerChronicParking"
	reopenBreakerMetric      = "eshu_dp_maintenance_reopen_parked_by_breaker_total"
	reopenBreakerK           = 3
	reopenBreakerWindow      = time.Hour
	reopenBreakerWindowLabel = "1h"
)

// reopenBreakerExpr renders the recommended rule for K consecutive windows of
// length W. The inner "> bool 0" keeps windows without parking as 0 instead of
// dropping them, so min_over_time sees them and cannot fire on one window.
func reopenBreakerExpr(k int, window string) string {
	return fmt.Sprintf(
		"min_over_time((sum by (domain) (increase(%s[%s])) > bool 0)[%dh:%s]) == 1",
		reopenBreakerMetric, window, k, window,
	)
}

type promRule struct {
	Alert       string            `yaml:"alert"`
	Expr        string            `yaml:"expr"`
	For         string            `yaml:"for"`
	Labels      map[string]string `yaml:"labels"`
	Annotations map[string]string `yaml:"annotations"`
}

type promGroup struct {
	Rules []promRule `yaml:"rules"`
}

type promRuleFile struct {
	Groups []promGroup `yaml:"groups"`
	Spec   struct {
		Groups []promGroup `yaml:"groups"`
	} `yaml:"spec"`
}

func loadPromRule(t *testing.T, relativePath, alert string) promRule {
	t.Helper()

	raw := readRepositoryFile(t, deployRepositoryRoot(t), relativePath)
	var doc promRuleFile
	if err := yaml.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatalf("parse %s: %v", relativePath, err)
	}
	groups := doc.Groups
	if len(groups) == 0 {
		groups = doc.Spec.Groups
	}
	var found []promRule
	for _, group := range groups {
		for _, rule := range group.Rules {
			if rule.Alert == alert {
				found = append(found, rule)
			}
		}
	}
	if len(found) != 1 {
		t.Fatalf("%s: want exactly one alert %q, found %d", relativePath, alert, len(found))
	}
	return found[0]
}

// whitespaceRun collapses the newlines and indentation a YAML block scalar
// adds, so the test compares the PromQL and not its layout.
var whitespaceRun = regexp.MustCompile(`\s+`)

func normalizePromQL(expr string) string {
	collapsed := strings.TrimSpace(whitespaceRun.ReplaceAllString(expr, " "))
	collapsed = strings.ReplaceAll(collapsed, "( ", "(")
	return strings.ReplaceAll(collapsed, " )", ")")
}

var reopenBreakerShape = regexp.MustCompile(
	`^min_over_time\(\(sum by \(domain\) \(increase\(` + reopenBreakerMetric +
		`\[(\d+[smhd])\]\)\) > bool 0\)\[(\d+)h:(\d+[smhd])\]\) == 1$`)

// checkReopenBreakerShape reports why expr is not the chronic-parking shape,
// or "" when it is. It pins the properties that make the rule correct, not
// only the literal text: a "bool" inner comparison, a min_over_time over a
// subquery whose step equals the inner window, K >= 2 steps, and == 1.
func checkReopenBreakerShape(expr string) string {
	match := reopenBreakerShape.FindStringSubmatch(normalizePromQL(expr))
	if match == nil {
		return "expression does not match min_over_time((sum by (domain) (increase(metric[W])) > bool 0)[K*W:W]) == 1"
	}
	inner, rangeHours, step := match[1], match[2], match[3]
	if inner != step {
		return fmt.Sprintf("subquery step %s must equal the increase window %s", step, inner)
	}
	if step != "1h" {
		return fmt.Sprintf("window %s is not the contract window %s", step, reopenBreakerWindowLabel)
	}
	var k int
	if _, err := fmt.Sscanf(rangeHours, "%d", &k); err != nil || k < 2 {
		return fmt.Sprintf("K=%s must be at least 2 consecutive windows", rangeHours)
	}
	if k != reopenBreakerK {
		return fmt.Sprintf("K=%d does not match the contract K=%d", k, reopenBreakerK)
	}
	return ""
}

func TestReopenBreakerChronicParkingAlertContract(t *testing.T) {
	t.Parallel()

	files := []string{
		"observability/hosted-operations-alerts.yaml",
		"observability/hosted-operations-prometheus-rule.yaml",
	}
	var rules []promRule
	for _, file := range files {
		rule := loadPromRule(t, file, reopenBreakerAlertName)
		rules = append(rules, rule)

		if got := normalizePromQL(rule.Expr); got != reopenBreakerExpr(reopenBreakerK, reopenBreakerWindowLabel) {
			t.Errorf("%s expr = %q, want %q", file, got, reopenBreakerExpr(reopenBreakerK, reopenBreakerWindowLabel))
		}
		if reason := checkReopenBreakerShape(rule.Expr); reason != "" {
			t.Errorf("%s: %s", file, reason)
		}
		forDuration, err := time.ParseDuration(rule.For)
		if err != nil || forDuration <= 0 || forDuration > reopenBreakerWindow {
			t.Errorf("%s for = %q, want a positive duration of at most W=%s", file, rule.For, reopenBreakerWindow)
		}
		if rule.Labels["severity"] != "warning" {
			t.Errorf("%s severity = %q, want warning (ticket, not page)", file, rule.Labels["severity"])
		}
		for _, key := range []string{"component", "runbook_section"} {
			if rule.Labels[key] == "" {
				t.Errorf("%s missing label %s", file, key)
			}
		}
		for _, key := range []string{"summary", "description", "runbook"} {
			if strings.TrimSpace(rule.Annotations[key]) == "" {
				t.Errorf("%s missing annotation %s", file, key)
			}
		}
		if !strings.Contains(rule.Annotations["runbook"], reopenBreakerMetric) {
			t.Errorf("%s runbook must name %s so the operator reads the same signal", file, reopenBreakerMetric)
		}
	}
	if len(rules) == 2 && normalizePromQL(rules[0].Expr) != normalizePromQL(rules[1].Expr) {
		t.Errorf("standalone and PrometheusRule expressions differ: %q vs %q", rules[0].Expr, rules[1].Expr)
	}
}

// TestReopenBreakerShapeRejectsSeededViolations proves the shape check fails
// closed on each way the rule can silently stop meaning "K consecutive windows".
func TestReopenBreakerShapeRejectsSeededViolations(t *testing.T) {
	t.Parallel()

	if reason := checkReopenBreakerShape(reopenBreakerExpr(reopenBreakerK, reopenBreakerWindowLabel)); reason != "" {
		t.Fatalf("clean expression rejected: %s", reason)
	}
	good := reopenBreakerExpr(reopenBreakerK, reopenBreakerWindowLabel)
	cases := map[string]string{
		"plain > 0 drops empty windows":   strings.Replace(good, "> bool 0", "> 0", 1),
		"max_over_time fires on one":      strings.Replace(good, "min_over_time", "max_over_time", 1),
		"no == 1 comparison":              strings.TrimSuffix(good, " == 1"),
		"single window K=1":               reopenBreakerExpr(1, "1h"),
		"K drift":                         reopenBreakerExpr(5, "1h"),
		"step differs from increase span": strings.Replace(good, ":1h]", ":30m]", 1),
		"window drift":                    reopenBreakerExpr(reopenBreakerK, "2h"),
		"wrong metric":                    strings.Replace(good, reopenBreakerMetric, "eshu_dp_maintenance_reopen_total", 1),
		"missing domain grouping":         strings.Replace(good, "sum by (domain)", "sum", 1),
	}
	for name, expr := range cases {
		if reason := checkReopenBreakerShape(expr); reason == "" {
			t.Errorf("%s: shape check accepted %q", name, expr)
		}
	}
}
