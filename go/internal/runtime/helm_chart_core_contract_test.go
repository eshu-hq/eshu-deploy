// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"testing"
)

func TestHelmNornicDBNoSecretPathKeepsBoltCredentials(t *testing.T) {
	t.Parallel()

	manifests := renderHelmChart(
		t,
		"--set", "nornicdb.enabled=true",
		"--set", "env.ESHU_GRAPH_BACKEND=nornicdb",
		"--set", "nornicdb.capabilities.relationshipMergePropertyIdentity=true",
		"--set", "schemaBootstrap.useHelmHooks=false",
		"--set-string", "neo4j.auth.secretName=",
	)
	checked := 0
	for _, manifest := range manifests {
		kind, _ := manifest["kind"].(string)
		if kind != "Deployment" && kind != "StatefulSet" {
			continue
		}

		podSpec := helmPodSpec(t, manifest)
		for _, containerGroup := range []string{"initContainers", "containers"} {
			for _, container := range helmMapSlice(podSpec[containerGroup]) {
				env := helmEnvByName(container)
				if _, ok := env["NEO4J_URI"]; !ok {
					continue
				}
				checked++
				assertHelmLiteralEnv(t, env, "NEO4J_USERNAME", "neo4j")
				assertHelmLiteralEnv(t, env, "NEO4J_PASSWORD", defaultHelmNeo4jPassword)
			}
		}
	}
	if checked == 0 {
		t.Fatal("bundled NornicDB render included no Bolt client containers")
	}
}

func TestHelmMCPDeploymentStartsHTTPTransport(t *testing.T) {
	t.Parallel()

	deployment := requireHelmManifest(t, renderHelmChart(t), "Deployment", "eshu-mcp-server")
	container := requireHelmContainer(t, deployment, "mcp-server")

	command := helmStringSlice(container["command"])
	want := []string{"eshu", "mcp", "start", "--transport", "http"}
	if !stringSlicesEqual(command, want) {
		t.Fatalf("mcp command = %#v, want %#v", command, want)
	}
}

// TestHelmMCPDeploymentDisablesUnauthEscapeHatch is the issue #5168 review P1
// regression: the mcp-server container runs `eshu mcp start --transport http`,
// the same CLI subcommand that defaults ESHU_MCP_ALLOW_UNAUTHENTICATED on for a
// loopback bind. The chart must pin that env to "false" so a Helm pod can never
// silently inherit the dev/loopback escape hatch and defeat the no-silent-open
// startup gate on a publicly reachable Service.
func TestHelmMCPDeploymentDisablesUnauthEscapeHatch(t *testing.T) {
	t.Parallel()

	deployment := requireHelmManifest(t, renderHelmChart(t), "Deployment", "eshu-mcp-server")
	container := requireHelmContainer(t, deployment, "mcp-server")
	env := helmEnvByName(container)
	assertHelmLiteralEnv(t, env, "ESHU_MCP_ALLOW_UNAUTHENTICATED", "false")
}

func TestHelmHTTPRuntimesScrapeMetricsOnHTTPPort(t *testing.T) {
	t.Parallel()

	manifests := renderHelmChart(t, "--set", "observability.prometheus.enabled=true")
	for _, serviceName := range []string{"eshu-api-metrics", "eshu-mcp-server-metrics"} {
		service := requireHelmManifest(t, manifests, "Service", serviceName)
		ports := helmMapSlice(helmMap(service["spec"])["ports"])
		if len(ports) != 1 {
			t.Fatalf("%s ports = %d, want 1", serviceName, len(ports))
		}
		if got, want := ports[0]["targetPort"], "http"; got != want {
			t.Fatalf("%s targetPort = %#v, want %q", serviceName, got, want)
		}
	}
}
