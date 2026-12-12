// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"strings"
	"testing"
)

// coordinatorGrantScript renders activations and returns reconcile.sh.
func coordinatorGrantScript(t *testing.T, values string) string {
	t.Helper()

	manifests := renderComponentActivations(t, values)
	cm := requireHelmManifest(t, manifests, "ConfigMap", "eshu-workflow-coordinator-reconcile")
	script := helmString(helmMap(cm["data"])["reconcile.sh"])
	if script == "" {
		t.Fatal("ConfigMap/eshu-workflow-coordinator-reconcile missing reconcile.sh")
	}
	return script
}

func grantLines(script, kind string) []string {
	var lines []string
	for _, line := range strings.Split(script, "\n") {
		if strings.HasPrefix(line, "run_grant ") && strings.Contains(line, "--kind '"+kind+"'") {
			lines = append(lines, line)
		}
	}
	return lines
}

func pagerDutyClone(t *testing.T, base, instance string) string {
	t.Helper()

	clone := strings.Replace(base, "instanceId: pagerduty-a", "instanceId: "+instance, 1)
	if clone == base {
		t.Fatal("pagerduty clone did not change instanceId")
	}
	return clone
}

// TestHelmWorkflowCoordinatorReconcileGrantsDeduped proves issue #84: a grant
// is identified by (component, normalized version, kind, scope) with no
// instance in it, so activations of one component share one grant line.
func TestHelmWorkflowCoordinatorReconcileGrantsDeduped(t *testing.T) {
	t.Parallel()

	t.Run("shared grants emit once before first reconcile for the component", func(t *testing.T) {
		t.Parallel()

		// pagerduty-b is the first activation to declare the second kind; its
		// grant must still land before pagerduty-a is reconciled.
		script := coordinatorGrantScript(t, componentActivationsValues(
			pagerDutyActivationValues,
			pagerDutyClone(t, twoGrantPagerDuty, "pagerduty-b"),
			pagerDutyClone(t, twoGrantPagerDuty, "pagerduty-c"),
		))
		for _, kind := range []string{"incident.record", "incident.lifecycle_event"} {
			if got := grantLines(script, kind); len(got) != 1 {
				t.Fatalf("grant lines for %s = %d, want 1:\n%s", kind, len(got), strings.Join(got, "\n"))
			}
		}
		firstReconcile := strings.Index(script, "reconcile_activation 'pagerduty-a'")
		wantOwner := map[string]string{
			"incident.record":          "pagerduty-a",
			"incident.lifecycle_event": "pagerduty-b",
		}
		for _, kind := range []string{"incident.record", "incident.lifecycle_event"} {
			line := grantLines(script, kind)[0]
			if at := strings.Index(script, line); at < 0 || at > firstReconcile {
				t.Fatalf("grant for %s at %d, want before first reconcile at %d", kind, at, firstReconcile)
			}
			wantPrefix := "run_grant '" + wantOwner[kind] + "' "
			if !strings.HasPrefix(line, wantPrefix) {
				t.Fatalf("grant for %s must attribute to declaring instance %q:\n%s", kind, wantOwner[kind], line)
			}
		}
	})

	t.Run("reordered duplicate schema versions and equivalent expiry spellings dedupe", func(t *testing.T) {
		t.Parallel()

		first := strings.Replace(pagerDutyActivationValues, "expiresIn: 360h", "expiresIn: 720h", 1)
		second := pagerDutyClone(t, pagerDutyActivationValues, "pagerduty-b")
		second = strings.Replace(second, `schemaVersions: ["1.0.0", "1.1.0"]`, `schemaVersions: ["1.1.0", "1.0.0", "1.0.0"]`, 1)
		second = strings.Replace(second, "          expiresIn: 360h\n", "", 1)
		third := pagerDutyClone(t, pagerDutyActivationValues, "pagerduty-c")
		third = strings.Replace(third, "expiresIn: 360h", "expiresIn: 720h0m0s", 1)
		script := coordinatorGrantScript(t, componentActivationsValues(first, second, third))
		if got := grantLines(script, "incident.record"); len(got) != 1 {
			t.Fatalf("grant lines = %d, want 1 (same version set, equivalent 720h expiry):\n%s", len(got), strings.Join(got, "\n"))
		}
		if !strings.Contains(grantLines(script, "incident.record")[0], "--expires-in '720h'") {
			t.Fatalf("expected first raw expiresIn spelling '720h', got:\n%s", grantLines(script, "incident.record")[0])
		}
	})

	t.Run("distinct scope and distinct componentId at same version are not collapsed", func(t *testing.T) {
		t.Parallel()

		otherScope := strings.Replace(pagerDutyClone(t, pagerDutyActivationValues, "pagerduty-b"),
			"scope: pagerduty\n", "scope: pagerduty-eu\n", 1)
		jiraGrant := strings.Replace(jiraActivationValues, "componentVersion: 0.2.0\n", "componentVersion: 0.1.0\n", 1)
		jiraGrant = strings.Replace(jiraGrant, "      replicas: 2\n",
			"      grants:\n        - kind: incident.record\n          schemaVersions: [\"1.0.0\", \"1.1.0\"]\n          scope: pagerduty\n          expiresIn: 360h\n", 1)
		script := coordinatorGrantScript(t, componentActivationsValues(
			pagerDutyActivationValues, otherScope, jiraGrant,
		))
		if got := grantLines(script, "incident.record"); len(got) != 3 {
			t.Fatalf("grant lines = %d, want 3 distinct (scope, componentId):\n%s", len(got), strings.Join(got, "\n"))
		}
	})
}

func TestHelmWorkflowCoordinatorReconcileGrantConflictsFailRender(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		mutate func(t *testing.T) string
	}{
		{
			name: "conflicting schemaVersions",
			mutate: func(t *testing.T) string {
				second := pagerDutyClone(t, pagerDutyActivationValues, "pagerduty-b")
				return componentActivationsValues(pagerDutyActivationValues,
					strings.Replace(second, `["1.0.0", "1.1.0"]`, `["1.0.0"]`, 1))
			},
		},
		{
			name: "conflicting expiresIn",
			mutate: func(t *testing.T) string {
				second := pagerDutyClone(t, pagerDutyActivationValues, "pagerduty-b")
				return componentActivationsValues(pagerDutyActivationValues,
					strings.Replace(second, "expiresIn: 360h", "expiresIn: 999h", 1))
			},
		},
		{
			name: "expiresIn set on one activation and unset on another",
			mutate: func(t *testing.T) string {
				second := pagerDutyClone(t, pagerDutyActivationValues, "pagerduty-b")
				return componentActivationsValues(pagerDutyActivationValues,
					strings.Replace(second, "          expiresIn: 360h\n", "", 1))
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			values := tt.mutate(t)
			for _, args := range [][]string{
				{"-f", writeComponentActivationValues(t, values)},
				{"--skip-schema-validation", "-f", writeComponentActivationValues(t, values)},
			} {
				output := renderHelmChartFailure(t, args...)
				if !strings.Contains(output, "conflicting producer grant") ||
					!strings.Contains(output, "incident.record") ||
					!strings.Contains(output, `"pagerduty-a"`) ||
					!strings.Contains(output, `"pagerduty-b"`) {
					t.Fatalf("helm template error = %q, want conflicting producer grant naming pagerduty-a and pagerduty-b for incident.record", output)
				}
			}
		})
	}
}
