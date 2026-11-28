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

// reopenBreakerBool is the per-window signal: 1 when a window saw parking, 0
// when the series exists but did not park. A window where the series does not
// exist yet is absent, not 0 (the counter is created lazily on the first trip).
func reopenBreakerBool(k int, window string) string {
	return fmt.Sprintf(
		"(sum by (domain) (increase(%s[%s])) > bool 0)[%dh:%s]",
		reopenBreakerMetric, window, k, window,
	)
}

// reopenBreakerExpr renders the recommended rule for K consecutive windows of
// length W. min_over_time(...) == 1 rejects any present window without parking.
// count_over_time(...) >= K rejects a subquery that holds fewer than K windows,
// which happens when the series is absent earlier in the range: a subquery
// drops empty steps, so min_over_time alone would fire on the one window the
// series exists in.
func reopenBreakerExpr(k int, window string) string {
	inner := reopenBreakerBool(k, window)
	return fmt.Sprintf(
		"min_over_time(%s) == 1 and count_over_time(%s) >= %d",
		inner, inner, k,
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

// reopenBreakerBoolPattern matches reopenBreakerBool and captures, in order,
// the increase window, the subquery range in hours, and the subquery step.
const reopenBreakerBoolPattern = `\(sum by \(domain\) \(increase\(` + reopenBreakerMetric +
	`\[(\d+[smhd])\]\)\) > bool 0\)\[(\d+)h:(\d+[smhd])\]`

var reopenBreakerShape = regexp.MustCompile(
	`^min_over_time\(` + reopenBreakerBoolPattern + `\) == 1 and count_over_time\(` +
		reopenBreakerBoolPattern + `\) >= (\d+)$`)

// checkReopenBreakerShape reports why expr is not the chronic-parking shape,
// or "" when it is. It pins the properties that make the rule correct, not
// only the literal text: a "bool" inner comparison, min_over_time == 1 and
// count_over_time >= K over the same subquery, a subquery step equal to the
// inner window, and K >= 2 matching the contract.
func checkReopenBreakerShape(expr string) string {
	match := reopenBreakerShape.FindStringSubmatch(normalizePromQL(expr))
	if match == nil {
		return "expression does not match min_over_time(B) == 1 and count_over_time(B) >= K, B = (sum by (domain) (increase(metric[W])) > bool 0)[K*W:W]"
	}
	if match[1] != match[4] || match[2] != match[5] || match[3] != match[6] {
		return "min_over_time and count_over_time must use the same subquery"
	}
	inner, rangeHours, step, countFloor := match[1], match[2], match[3], match[7]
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
	if countFloor != rangeHours {
		return fmt.Sprintf("count_over_time floor %s must equal K=%s so absent windows cannot satisfy it", countFloor, rangeHours)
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
		"no == 1 comparison":              strings.Replace(good, ") == 1", ")", 1),
		"old shape, no count floor":       strings.Split(good, " and ")[0],
		"count floor below K":             strings.Replace(good, ">= 3", ">= 1", 1),
		"count over a different range":    strings.Replace(good, "count_over_time((sum by (domain) (increase(eshu_dp_maintenance_reopen_parked_by_breaker_total[1h])) > bool 0)[3h:1h])", "count_over_time((sum by (domain) (increase(eshu_dp_maintenance_reopen_parked_by_breaker_total[1h])) > bool 0)[6h:1h])", 1),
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
