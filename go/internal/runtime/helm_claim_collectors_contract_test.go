// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"strings"
	"testing"
)

func assertClaimCollector(
	t *testing.T,
	manifests []helmManifest,
	component string,
	binary string,
	wantEnv map[string]string,
) {
	t.Helper()

	deployment := requireHelmManifest(t, manifests, "Deployment", "eshu-"+component)
	container := requireHelmContainer(t, deployment, component)
	if command := helmStringSlice(container["command"]); !stringSlicesEqual(command, []string{"/usr/local/bin/" + binary}) {
		t.Fatalf("%s command = %#v, want %s", component, command, binary)
	}
	env := helmEnvByName(container)
	for name, want := range wantEnv {
		assertHelmLiteralEnv(t, env, name, want)
	}
	if value := helmString(env["ESHU_COLLECTOR_INSTANCES_JSON"]["value"]); !strings.Contains(value, `"claims_enabled":true`) {
		t.Fatalf("%s collector instances JSON = %q, missing claims_enabled=true", component, value)
	}
	requireHelmManifest(t, manifests, "Service", "eshu-"+component+"-metrics")
	requireHelmManifest(t, manifests, "ServiceMonitor", "eshu-"+component+"-metrics")
	requireHelmManifest(t, manifests, "NetworkPolicy", "eshu-"+component)
	requireHelmManifest(t, manifests, "PodDisruptionBudget", "eshu-"+component)
}

func assertHelmValueFromEnv(t *testing.T, manifests []helmManifest, component, name string) {
	t.Helper()

	container := requireHelmContainer(t, requireHelmManifest(t, manifests, "Deployment", "eshu-"+component), component)
	env := helmEnvByName(container)
	if _, ok := env[name]["valueFrom"]; !ok {
		t.Fatalf("%s env %s = %#v, want valueFrom", component, name, env[name])
	}
}
