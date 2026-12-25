// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"strings"
	"testing"
)

// reconcileInitContainers returns both rendered reconcile init containers for
// pagerduty-a: the activation worker's reconcile-pagerduty-a and the workflow
// coordinator's consolidated reconcile-activations.
func reconcileInitContainers(t *testing.T, manifests []helmManifest) []map[string]any {
	t.Helper()

	want := []struct {
		deployment string
		initName   string
	}{
		{deployment: "eshu-cx-pagerduty-a", initName: "reconcile-pagerduty-a"},
		{deployment: "eshu-workflow-coordinator", initName: "reconcile-activations"},
	}
	var found []map[string]any
	for _, tc := range want {
		deployment := requireHelmManifest(t, manifests, "Deployment", tc.deployment)
		var matched map[string]any
		for _, init := range helmMapSlice(helmPodSpec(t, deployment)["initContainers"]) {
			if init["name"] == tc.initName {
				matched = init
				break
			}
		}
		if matched == nil {
			t.Fatalf("%s missing init container %s", tc.deployment, tc.initName)
		}
		found = append(found, matched)
	}
	return found
}

// TestHelmComponentActivationReconcilePassesCoreVersion proves the reconcile
// init containers, which run `eshu component install`, receive
// componentExtensionCollector.coreVersion as ESHU_COMPONENT_CORE_VERSION. On a
// main-branch image the build version is a commit SHA, so without it every
// install fails its compatibleCore check (#9090).
func TestHelmComponentActivationReconcilePassesCoreVersion(t *testing.T) {
	t.Parallel()

	t.Run("set", func(t *testing.T) {
		t.Parallel()

		header := strings.Replace(componentActivationsHeader,
			"  allowPublishers: example\n", "  allowPublishers: example\n  coreVersion: \"0.1.0\"\n", 1)
		if header == componentActivationsHeader {
			t.Fatal("component activations header changed; update the core version test")
		}
		manifests := renderComponentActivations(t, header+"  activations:\n"+pagerDutyActivationValues)
		for _, init := range reconcileInitContainers(t, manifests) {
			env := helmEnvByName(init)
			entry, ok := env["ESHU_COMPONENT_CORE_VERSION"]
			if !ok {
				t.Fatalf("reconcile init container has no ESHU_COMPONENT_CORE_VERSION; env = %v", env)
			}
			if got := entry["value"]; got != "0.1.0" {
				t.Fatalf("ESHU_COMPONENT_CORE_VERSION = %v, want 0.1.0", got)
			}
		}
		// The worker runtime and coordinator reconcile init container install
		// and verify components, so both must carry the same core version.
		worker := requireHelmManifest(t, manifests, "Deployment", "eshu-cx-pagerduty-a")
		assertHelmLiteralEnv(t, helmEnvByName(requireHelmContainer(t, worker, "component-extension-collector")), "ESHU_COMPONENT_CORE_VERSION", "0.1.0")
		coordinator := requireHelmManifest(t, manifests, "Deployment", "eshu-workflow-coordinator")
		assertHelmLiteralEnv(t, helmEnvByName(requireHelmInitContainer(t, coordinator, "reconcile-activations")), "ESHU_COMPONENT_CORE_VERSION", "0.1.0")
	})

	t.Run("unset", func(t *testing.T) {
		t.Parallel()

		manifests := renderComponentActivations(t, componentActivationsHeader+"  activations:\n"+pagerDutyActivationValues)
		for _, init := range reconcileInitContainers(t, manifests) {
			if _, ok := helmEnvByName(init)["ESHU_COMPONENT_CORE_VERSION"]; ok {
				t.Fatal("ESHU_COMPONENT_CORE_VERSION rendered with no coreVersion set")
			}
		}
	})
}
