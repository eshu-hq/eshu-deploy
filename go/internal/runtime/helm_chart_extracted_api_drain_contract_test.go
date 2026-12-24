// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"strings"
	"testing"
)

// extractedAPIEnvValue returns the literal value of a container env entry and
// whether the entry exists, failing the test when the name renders twice.
func extractedAPIEnvValue(t *testing.T, container map[string]any, name string) (string, bool) {
	t.Helper()

	var (
		value string
		found bool
	)
	items, _ := container["env"].([]any)
	for _, item := range items {
		entry := helmMap(item)
		if entry["name"] != name {
			continue
		}
		if found {
			t.Fatalf("env %s renders more than once", name)
		}
		found = true
		value, _ = entry["value"].(string)
	}
	return value, found
}

func extractedAPIGracePeriod(t *testing.T, deployment helmManifest) int {
	t.Helper()

	spec := helmMap(helmMap(helmMap(deployment["spec"])["template"])["spec"])
	switch grace := spec["terminationGracePeriodSeconds"].(type) {
	case int:
		return grace
	case int64:
		return int(grace)
	case float64:
		return int(grace)
	default:
		t.Fatalf("terminationGracePeriodSeconds = %#v, want an integer", spec["terminationGracePeriodSeconds"])
		return 0
	}
}

// TestHelmExtractedApiDrainDefaults pins the eshu-hq/eshu-deploy#58 contract:
// the chart always pins the drain env, derives the grace period from it
// (readinessDelay + budget + 25 s), and renders a PodDisruptionBudget whose
// selector matches the Deployment.
func TestHelmExtractedApiDrainDefaults(t *testing.T) {
	t.Parallel()

	manifests := requireExtractedAPIEnabled(t)
	deployment := requireHelmManifest(t, manifests, "Deployment", "eshu-extracted-api")
	container := requireHelmContainer(t, deployment, "extracted-api")

	if got := extractedAPIGracePeriod(t, deployment); got != 90 {
		t.Fatalf("default terminationGracePeriodSeconds = %d, want 90", got)
	}
	for name, want := range map[string]string{
		"ESHU_API_DRAIN_READINESS_DELAY": "5s",
		"ESHU_API_DRAIN_BUDGET":          "60s",
	} {
		got, ok := extractedAPIEnvValue(t, container, name)
		if !ok || got != want {
			t.Fatalf("env %s = %q (present=%t), want %q", name, got, ok, want)
		}
	}

	pdb := requireHelmManifest(t, manifests, "PodDisruptionBudget", "eshu-extracted-api")
	spec := helmMap(pdb["spec"])
	if got := spec["maxUnavailable"]; got != 1 && got != int64(1) && got != float64(1) {
		t.Fatalf("PDB maxUnavailable = %#v, want 1", got)
	}
	if _, ok := spec["minAvailable"]; ok {
		t.Fatal("PDB sets minAvailable, want maxUnavailable only (minAvailable blocks node drains at one replica)")
	}
	if got := spec["unhealthyPodEvictionPolicy"]; got != "AlwaysAllow" {
		t.Fatalf("PDB unhealthyPodEvictionPolicy = %#v, want AlwaysAllow", got)
	}
	selector := helmMapToStrings(helmMap(spec["selector"])["matchLabels"])
	want := helmMapToStrings(helmMap(helmMap(deployment["spec"])["selector"])["matchLabels"])
	if len(selector) == 0 || len(selector) != len(want) {
		t.Fatalf("PDB selector = %#v, want Deployment matchLabels %#v", selector, want)
	}
	for key, value := range want {
		if selector[key] != value {
			t.Fatalf("PDB selector %q = %q, want %q", key, selector[key], value)
		}
	}
}

// TestHelmExtractedApiDrainDerivesGracePeriod proves the grace period tracks
// the drain values and that an explicit override at or above the minimum wins.
func TestHelmExtractedApiDrainDerivesGracePeriod(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name       string
		args       []string
		wantGrace  int
		wantDelay  string
		wantBudget string
	}{
		{"larger budget", []string{"--set", "extractedApi.drain.budgetSeconds=120"}, 150, "5s", "120s"},
		{"zero delay", []string{"--set", "extractedApi.drain.readinessDelaySeconds=0"}, 85, "0s", "60s"},
		{"override above minimum", []string{"--set", "extractedApi.terminationGracePeriodSeconds=120"}, 120, "5s", "60s"},
		{"explicit null derives", []string{"--set", "extractedApi.terminationGracePeriodSeconds=null"}, 90, "5s", "60s"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			deployment := requireHelmManifest(t, requireExtractedAPIEnabled(t, tc.args...), "Deployment", "eshu-extracted-api")
			if got := extractedAPIGracePeriod(t, deployment); got != tc.wantGrace {
				t.Fatalf("terminationGracePeriodSeconds = %d, want %d", got, tc.wantGrace)
			}
			container := requireHelmContainer(t, deployment, "extracted-api")
			if got, _ := extractedAPIEnvValue(t, container, "ESHU_API_DRAIN_READINESS_DELAY"); got != tc.wantDelay {
				t.Fatalf("ESHU_API_DRAIN_READINESS_DELAY = %q, want %q", got, tc.wantDelay)
			}
			if got, _ := extractedAPIEnvValue(t, container, "ESHU_API_DRAIN_BUDGET"); got != tc.wantBudget {
				t.Fatalf("ESHU_API_DRAIN_BUDGET = %q, want %q", got, tc.wantBudget)
			}
		})
	}
}

// TestHelmExtractedApiDrainRejects covers the render-time guards: a grace
// period below the drain minimum, values outside the binary's bounds, and
// drain env set from a second place.
func TestHelmExtractedApiDrainRejects(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"override below minimum", []string{"--set", "extractedApi.terminationGracePeriodSeconds=89"}, "below the 90 s drain minimum"},
		{"budget below floor", []string{"--set", "extractedApi.drain.budgetSeconds=56"}, "schema"},
		{"budget above ceiling", []string{"--set", "extractedApi.drain.budgetSeconds=601"}, "schema"},
		{"delay above ceiling", []string{"--set", "extractedApi.drain.readinessDelaySeconds=61"}, "schema"},
		{"go duration string", []string{"--set-string", "extractedApi.drain.budgetSeconds=60s"}, "schema"},
		{"maxUnavailable zero", []string{"--set", "extractedApi.podDisruptionBudget.maxUnavailable=0"}, "schema"},
		{"maxUnavailable null", []string{"--set", "extractedApi.podDisruptionBudget.maxUnavailable=null"}, "schema"},
		{"grace zero", []string{"--set", "extractedApi.terminationGracePeriodSeconds=0"}, "schema"},
		{"budget in extractedApi.env", []string{"--set-string", "extractedApi.env.ESHU_API_DRAIN_BUDGET=90s"}, "is set from extractedApi.drain"},
		{"delay in global env", []string{"--set-string", "env.ESHU_API_DRAIN_READINESS_DELAY=1s"}, "is set from extractedApi.drain"},
		{"budget in extraEnv", []string{
			"--set", "extractedApi.extraEnv[0].name=ESHU_API_DRAIN_BUDGET",
			"--set-string", "extractedApi.extraEnv[0].value=90s",
		}, "is set from extractedApi.drain"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			args := append([]string{"--set", "extractedApi.enabled=true"}, tc.args...)
			output := renderHelmChartFailure(t, args...)
			if !strings.Contains(output, tc.want) {
				t.Fatalf("rejection missing %q:\n%s", tc.want, output)
			}
		})
	}
}

// TestHelmExtractedApiDrainEnvConflictInertWhenDisabled proves the env
// conflict guard only applies when the extracted-api workload renders.
func TestHelmExtractedApiDrainEnvConflictInertWhenDisabled(t *testing.T) {
	t.Parallel()

	manifests := renderHelmChart(t, "--set", "extractedApi.enabled=false", "--set-string", "env.ESHU_API_DRAIN_BUDGET=1s")
	if helmManifestExists(manifests, "PodDisruptionBudget", "eshu-extracted-api") {
		t.Fatal("disabled render includes extracted-api PodDisruptionBudget, want none")
	}
}
