// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"testing"
)

func TestHelmNeo4jNoSecretPathKeepsBoltCredentials(t *testing.T) {
	t.Parallel()

	manifests := renderHelmChart(
		t,
		"--set", "env.ESHU_GRAPH_BACKEND=neo4j",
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
		t.Fatal("literal-credential Neo4j render included no Bolt client containers")
	}
}

func TestHelmMCPDeploymentStartsHTTPTransport(t *testing.T) {
	t.Parallel()

	t.Run("default renders standalone /eshu-mcp with auto-wired extracted-api coreBaseURL", func(t *testing.T) {
		t.Parallel()

		deployment := requireHelmManifest(t, renderHelmChart(t), "Deployment", "eshu-mcp-server")
		container := requireHelmContainer(t, deployment, "mcp-server")

		command := helmStringSlice(container["command"])
		if !stringSlicesEqual(command, []string{"/eshu-mcp"}) {
			t.Fatalf("mcp command = %#v, want [/eshu-mcp]", command)
		}
		args := helmStringSlice(container["args"])
		wantArgs := []string{"--core-base-url", "http://eshu-extracted-api:8080"}
		if !stringSlicesEqual(args, wantArgs) {
			t.Fatalf("mcp args = %#v, want %#v", args, wantArgs)
		}
	})

	t.Run("explicit mcpServer.coreBaseURL overrides auto-wired extracted-api origin", func(t *testing.T) {
		t.Parallel()

		deployment := requireHelmManifest(t,
			renderHelmChart(t, "--set", "mcpServer.coreBaseURL=https://api.internal:8443"),
			"Deployment", "eshu-mcp-server")
		container := requireHelmContainer(t, deployment, "mcp-server")
		args := helmStringSlice(container["args"])
		wantArgs := []string{"--core-base-url", "https://api.internal:8443"}
		if !stringSlicesEqual(args, wantArgs) {
			t.Fatalf("mcp override args = %#v, want %#v", args, wantArgs)
		}
	})

	t.Run("extractedApi disabled with empty coreBaseURL omits --core-base-url (fail-closed)", func(t *testing.T) {
		t.Parallel()

		deployment := requireHelmManifest(t,
			renderHelmChart(t, "--set", "extractedApi.enabled=false"),
			"Deployment", "eshu-mcp-server")
		container := requireHelmContainer(t, deployment, "mcp-server")
		if args := helmStringSlice(container["args"]); len(args) != 0 {
			t.Fatalf("mcp args with extractedApi.enabled=false = %#v, want omitted (fail-closed)", args)
		}
	})

	t.Run("clearing mcpServer.image restores legacy monolith command", func(t *testing.T) {
		t.Parallel()

		deployment := requireHelmManifest(t,
			renderHelmChart(t, "--set-string", "mcpServer.image="),
			"Deployment", "eshu-mcp-server")
		container := requireHelmContainer(t, deployment, "mcp-server")
		command := helmStringSlice(container["command"])
		want := []string{"eshu", "mcp", "start", "--transport", "http"}
		if !stringSlicesEqual(command, want) {
			t.Fatalf("legacy mcp command = %#v, want %#v", command, want)
		}
	})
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
	service := requireHelmManifest(t, manifests, "Service", "eshu-mcp-server-metrics")
	ports := helmMapSlice(helmMap(service["spec"])["ports"])
	if len(ports) != 1 {
		t.Fatalf("eshu-mcp-server-metrics ports = %d, want 1", len(ports))
	}
	if got, want := ports[0]["targetPort"], "http"; got != want {
		t.Fatalf("eshu-mcp-server-metrics targetPort = %#v, want %q", got, want)
	}
	if helmManifestExists(manifests, "Service", "eshu-api-metrics") {
		t.Fatal("default render unexpectedly included legacy Service/eshu-api-metrics while api.enabled=false")
	}

	legacyManifests := renderHelmChart(
		t,
		"--set", "api.enabled=true",
		"--set", "observability.prometheus.enabled=true",
	)
	legacySvc := requireHelmManifest(t, legacyManifests, "Service", "eshu-api-metrics")
	legacyPorts := helmMapSlice(helmMap(legacySvc["spec"])["ports"])
	if len(legacyPorts) != 1 || legacyPorts[0]["targetPort"] != "http" {
		t.Fatalf("legacy eshu-api-metrics ports = %#v, want single targetPort http", legacyPorts)
	}
}
