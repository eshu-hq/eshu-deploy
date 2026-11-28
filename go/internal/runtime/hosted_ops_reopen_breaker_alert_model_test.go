// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import "testing"

// Model of the PromQL semantics the chronic-parking rule relies on. No PromQL
// engine or promtool is available to the Go test suite, so the semantics that
// matter are written out and the rule shapes are evaluated over hourly timelines:
//
//   - the parked counter is created lazily, so before the first trip the series
//     is absent and sum by (domain)(increase(...[1h])) yields no sample;
//   - a subquery evaluates its inner expression at each step and drops steps
//     that produce no sample;
//   - "> bool 0" turns a present sample into 1 or 0 and leaves an absent one absent;
//   - Prometheus 2.x subqueries include both range ends (K+1 points for a K*W
//     range); 3.x excludes the left end (K points).
type hourStep struct {
	present   bool    // the series exists in this window
	increases float64 // increase(...[1h]) at the step end when present
}

// chronicPoints returns the bool-comparison values the subquery holds at the
// last step of timeline, for an engine that includes `points` steps.
func chronicPoints(timeline []hourStep, points int) []float64 {
	start := len(timeline) - points
	if start < 0 {
		start = 0
	}
	var values []float64
	for _, step := range timeline[start:] {
		if !step.present {
			continue
		}
		if step.increases > 0 {
			values = append(values, 1)
		} else {
			values = append(values, 0)
		}
	}
	return values
}

// legacyFires evaluates the first shape: min_over_time(bool subquery) == 1.
func legacyFires(values []float64) bool {
	if len(values) == 0 {
		return false
	}
	for _, v := range values {
		if v != 1 {
			return false
		}
	}
	return true
}

// chronicFires evaluates min_over_time(B) == 1 and count_over_time(B) >= K.
func chronicFires(values []float64, k int) bool {
	return legacyFires(values) && len(values) >= k
}

func TestReopenBreakerChronicParkingTimelines(t *testing.T) {
	t.Parallel()

	absent := hourStep{}
	parked := hourStep{present: true, increases: 4}
	quiet := hourStep{present: true, increases: 0}

	cases := []struct {
		name       string
		timeline   []hourStep
		wantLegacy bool // documents the defect in the first shape
		want       bool // the rule must fire
	}{
		{"three parked windows after the series exists", []hourStep{absent, parked, parked, parked}, true, true},
		{"four parked windows", []hourStep{parked, parked, parked, parked}, true, true},
		{"series first appears in the newest window", []hourStep{absent, absent, absent, parked}, true, false},
		{"series first appears two windows ago", []hourStep{absent, absent, parked, parked}, true, false},
		{"quiet window in the middle", []hourStep{parked, quiet, parked, parked}, false, false},
		{"newest window quiet", []hourStep{parked, parked, parked, quiet}, false, false},
		{"parked, quiet, parked, parked across the 2.x range", []hourStep{parked, parked, quiet, parked}, false, false},
		{"never parked, series absent", []hourStep{absent, absent, absent, absent}, false, false},
	}
	for _, tc := range cases {
		for _, engine := range []struct {
			name   string
			points int
		}{{"2.x inclusive range", reopenBreakerK + 1}, {"3.x left-open range", reopenBreakerK}} {
			values := chronicPoints(tc.timeline, engine.points)
			// A 3.x range holds fewer steps than the 2.x case lists, so the
			// 4-step "three parked" timeline trims its oldest absent step.
			if got := legacyFires(values); got != tc.wantLegacy {
				t.Errorf("%s (%s): legacy shape fires=%v, want %v", tc.name, engine.name, got, tc.wantLegacy)
			}
			if got := chronicFires(values, reopenBreakerK); got != tc.want {
				t.Errorf("%s (%s): rule fires=%v, want %v", tc.name, engine.name, got, tc.want)
			}
		}
	}
}
