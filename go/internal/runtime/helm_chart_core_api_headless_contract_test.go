// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"strings"
	"testing"
)

func TestHelmCoreApiHeadlessDefaults(t *testing.T) {
	t.Parallel()

	manifests := renderHelmChart(t)

	dep := requireHelmManifest(t, manifests, "Deployment", "eshu-api")
	container := requireHelmContainer(t, dep, "eshu")

	if cmd := helmStringSlice(container["command"]); !stringSlicesEqual(cmd, []string{"/usr/local/bin/eshu-core-api"}) {
		t.Fatalf("headless core-api command = %#v, want [/usr/local/bin/eshu-core-api]", cmd)
	}
	if args := helmStringSlice(container["args"]); !stringSlicesEqual(args, []string{"--addr", ":8080"}) {
		t.Fatalf("headless core-api args = %#v, want [--addr :8080]", args)
	}

	liveness := helmMap(helmMap(container["livenessProbe"])["httpGet"])
	if got := liveness["path"]; got != "/health" {
		t.Fatalf("headless core-api liveness path = %#v, want /health (core-api returns 404 on /healthz)", got)
	}
	readiness := helmMap(helmMap(container["readinessProbe"])["httpGet"])
	if got := readiness["path"]; got != "/readyz" {
		t.Fatalf("headless core-api readiness path = %#v, want /readyz", got)
	}

	env := helmEnvByName(container)
	for _, forbidden := range []string{
		"NEO4J_URI",
		"NEO4J_USERNAME",
		"NEO4J_PASSWORD",
		"ESHU_NEO4J_MAX_CONNECTION_POOL_SIZE",
		"ESHU_API_KEY",
		"PYTHONUNBUFFERED",
		"ESHU_SSM_HOST_MAX_CAPTURE_AGE",
		"ESHU_COMMIT_LISTEN",
	} {
		if _, present := env[forbidden]; present {
			t.Fatalf("headless core-api unexpectedly rendered %s", forbidden)
		}
	}

	if helmManifestExists(manifests, "Service", "eshu") {
		t.Fatal("headless core-api unexpectedly rendered :8080 API Service/eshu")
	}
	if helmManifestExists(manifests, "Service", "eshu-api-commit") {
		t.Fatal("default render unexpectedly rendered Service/eshu-api-commit while commitListener disabled")
	}
	requireHelmManifest(t, manifests, "Service", "eshu-extracted-api")
}

func TestHelmCoreApiHeadlessExposureAndServiceMonitor(t *testing.T) {
	t.Parallel()

	t.Run("ingress routes backend=api to extracted-api", func(t *testing.T) {
		t.Parallel()

		manifests := renderHelmChart(
			t,
			"--set", "exposure.ingress.enabled=true",
			"--set", "exposure.ingress.backend=api",
			"--set", "exposure.ingress.hosts[0].host=eshu.example.com",
			"--set", "exposure.ingress.hosts[0].paths[0].path=/",
			"--set", "extractedApi.port=8085",
		)
		ing := requireHelmManifest(t, manifests, "Ingress", "eshu")
		rules := helmMapSlice(helmMap(ing["spec"])["rules"])
		paths := helmMapSlice(helmMap(rules[0]["http"])["paths"])
		svc := helmMap(helmMap(paths[0]["backend"])["service"])
		if got := helmString(svc["name"]); got != "eshu-extracted-api" {
			t.Fatalf("Ingress backend service = %q, want eshu-extracted-api", got)
		}
		if got := helmMap(svc["port"])["number"]; got != 8085 && got != int64(8085) && got != float64(8085) {
			t.Fatalf("Ingress backend port = %#v, want 8085", got)
		}
	})

	t.Run("gateway HTTPRoute routes backend=api to extracted-api", func(t *testing.T) {
		t.Parallel()

		manifests := renderHelmChart(
			t,
			"--set", "exposure.gateway.enabled=true",
			"--set", "exposure.gateway.backend=api",
			"--set", "extractedApi.port=8086",
		)
		route := requireHelmManifest(t, manifests, "HTTPRoute", "eshu")
		rules := helmMapSlice(helmMap(route["spec"])["rules"])
		refs := helmMapSlice(rules[0]["backendRefs"])
		if got := helmString(refs[0]["name"]); got != "eshu-extracted-api" {
			t.Fatalf("HTTPRoute backendRef = %q, want eshu-extracted-api", got)
		}
		if got := refs[0]["port"]; got != 8086 && got != int64(8086) && got != float64(8086) {
			t.Fatalf("HTTPRoute backendRef port = %#v, want 8086", got)
		}
	})

	t.Run("exposure backend=api fails closed when headless and extractedApi disabled", func(t *testing.T) {
		t.Parallel()

		output := renderHelmChartFailure(
			t,
			"--set", "exposure.ingress.enabled=true",
			"--set", "exposure.ingress.backend=api",
			"--set", "extractedApi.enabled=false",
		)
		if !strings.Contains(output, "requires extractedApi.enabled=true") {
			t.Fatalf("expected fail-closed exposure error, got:\n%s", output)
		}
	})

	t.Run("serviceMonitor renders for both core-api and extracted-api", func(t *testing.T) {
		t.Parallel()

		manifests := renderHelmChart(
			t,
			"--set", "observability.prometheus.enabled=true",
			"--set", "observability.prometheus.serviceMonitor.enabled=true",
		)
		requireHelmManifest(t, manifests, "Service", "eshu-api-metrics")
		requireHelmManifest(t, manifests, "ServiceMonitor", "eshu-api-metrics")
		sm := requireHelmManifest(t, manifests, "ServiceMonitor", "eshu-extracted-api")
		endpoints := helmMapSlice(helmMap(sm["spec"])["endpoints"])
		if helmString(endpoints[0]["port"]) != "http" || helmString(endpoints[0]["path"]) != "/metrics" {
			t.Fatalf("extracted-api ServiceMonitor endpoint = %#v, want port=http path=/metrics", endpoints[0])
		}
	})
}

func TestHelmCoreApiHeadlessNetworkPolicyIsolation(t *testing.T) {
	t.Parallel()

	manifests := renderHelmChart(
		t,
		"--set", "networkPolicy.egress.mode=restricted",
		"--set", "networkPolicy.egress.datastores.to[0].ipBlock.cidr=10.0.1.0/24",
		"--set", "networkPolicy.egress.graph.to[0].ipBlock.cidr=10.0.2.0/24",
		"--set", "networkPolicy.egress.classes.api.to[0].ipBlock.cidr=10.0.3.0/24",
		"--set", "networkPolicy.egress.classes.semanticProviders.to[0].ipBlock.cidr=10.0.4.0/24",
		"--set", "observability.prometheus.enabled=true",
	)

	coreNP := requireHelmManifest(t, manifests, "NetworkPolicy", "eshu-api")
	coreIngress := helmMapSlice(helmMap(coreNP["spec"])["ingress"])
	if len(coreIngress) != 1 {
		t.Fatalf("headless core-api ingress rules = %d, want 1 (metrics only)", len(coreIngress))
	}
	for _, p := range helmMapSlice(coreIngress[0]["ports"]) {
		if port := p["port"]; port == 8080 || port == int64(8080) || port == float64(8080) {
			t.Fatal("headless core-api NetworkPolicy unexpectedly allows :8080 API ingress")
		}
	}
	for _, rule := range helmMapSlice(helmMap(coreNP["spec"])["egress"]) {
		for _, p := range helmMapSlice(rule["ports"]) {
			if port := p["port"]; port == 7687 || port == int64(7687) || port == float64(7687) {
				t.Fatal("headless core-api restricted NetworkPolicy unexpectedly allows Bolt 7687 graph egress")
			}
		}
	}

	eaNP := requireHelmManifest(t, manifests, "NetworkPolicy", "eshu-extracted-api")
	foundGraph := false
	for _, rule := range helmMapSlice(helmMap(eaNP["spec"])["egress"]) {
		for _, p := range helmMapSlice(rule["ports"]) {
			if port := p["port"]; port == 7687 || port == int64(7687) || port == float64(7687) {
				foundGraph = true
			}
		}
	}
	if !foundGraph {
		t.Fatal("extracted-api restricted NetworkPolicy missing Bolt 7687 graph egress")
	}
}

func TestHelmCoreApiCommitListenerWiringAndGuards(t *testing.T) {
	t.Parallel()

	t.Run("enabled commit listener renders env, port, Service, and NetworkPolicy ingress", func(t *testing.T) {
		t.Parallel()

		manifests := renderHelmChart(
			t,
			"--set", "api.commitListener.enabled=true",
			"--set", "api.commitListener.listenAddr=0.0.0.0:8089",
			"--set", "api.commitListener.manifestPath=/etc/eshu/manifest.json",
			"--set", "api.commitListener.grantsPath=/etc/eshu/grants.json",
			"--set", "api.commitListener.claimPlaneURL=http://eshu-workflow-coordinator:8080",
			"--set", "api.commitListener.sourceSystem=github",
			"--set", "api.commitListener.scopeKind=repository",
			"--set", "api.commitListener.instanceID=gh-prod",
		)
		dep := requireHelmManifest(t, manifests, "Deployment", "eshu-api")
		container := requireHelmContainer(t, dep, "eshu")
		env := helmEnvByName(container)
		assertHelmLiteralEnv(t, env, "ESHU_COMMIT_LISTEN", "0.0.0.0:8089")
		assertHelmLiteralEnv(t, env, "ESHU_COMMIT_MANIFEST_PATH", "/etc/eshu/manifest.json")
		assertHelmLiteralEnv(t, env, "ESHU_COMMIT_GRANTS_PATH", "/etc/eshu/grants.json")
		assertHelmLiteralEnv(t, env, "ESHU_COMMIT_CLAIM_PLANE_URL", "http://eshu-workflow-coordinator:8080")
		assertHelmLiteralEnv(t, env, "ESHU_COMMIT_SOURCE_SYSTEM", "github")
		assertHelmLiteralEnv(t, env, "ESHU_COMMIT_SCOPE_KIND", "repository")
		assertHelmLiteralEnv(t, env, "ESHU_COMMIT_INSTANCE_ID", "gh-prod")

		svc := requireHelmManifest(t, manifests, "Service", "eshu-api-commit")
		svcLabels := helmMapToStrings(helmMap(svc["metadata"])["labels"])
		if svcLabels["app.kubernetes.io/component"] != "api-commit" {
			t.Fatalf("commit Service component label = %q, want api-commit (must not join api ServiceMonitor)", svcLabels["app.kubernetes.io/component"])
		}
		svcSelector := helmMapToStrings(helmMap(svc["spec"])["selector"])
		if svcSelector["app.kubernetes.io/component"] != "api" {
			t.Fatalf("commit Service selector component = %q, want api (must route to core-api Deployment)", svcSelector["app.kubernetes.io/component"])
		}
		ports := helmMapSlice(helmMap(svc["spec"])["ports"])
		if helmString(ports[0]["name"]) != "commit" {
			t.Fatalf("commit Service port name = %q, want commit", helmString(ports[0]["name"]))
		}

		np := requireHelmManifest(t, manifests, "NetworkPolicy", "eshu-api")
		found8089 := false
		for _, rule := range helmMapSlice(helmMap(np["spec"])["ingress"]) {
			for _, p := range helmMapSlice(rule["ports"]) {
				if port := p["port"]; port == 8089 || port == int64(8089) || port == float64(8089) {
					found8089 = true
				}
			}
		}
		if !found8089 {
			t.Fatal("NetworkPolicy/eshu-api missing port 8089 ingress when commitListener enabled")
		}
	})

	validBase := []string{
		"--set", "api.commitListener.enabled=true",
		"--set", "api.commitListener.manifestPath=/etc/eshu/manifest.json",
		"--set", "api.commitListener.claimPlaneURL=http://eshu-workflow-coordinator:8080",
		"--set", "api.commitListener.sourceSystem=github",
		"--set", "api.commitListener.scopeKind=repository",
		"--set", "api.commitListener.instanceID=gh-prod",
	}

	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{
			name: "missing required companion rejected",
			args: []string{"--set", "api.commitListener.enabled=true"},
			want: "api.commitListener.manifestPath",
		},
		{
			name: "hostname listenAddr rejected",
			args: append(append([]string{}, validBase...), "--set", "api.commitListener.listenAddr=localhost:8089"),
			want: "hostnames are refused",
		},
		{
			name: "path-bearing claimPlaneURL rejected",
			args: append(append([]string{}, validBase...), "--set", "api.commitListener.claimPlaneURL=http://coord:8080/v1"),
			want: "bare http or https base URL",
		},
		{
			name: "userinfo in claimPlaneURL rejected",
			args: append(append([]string{}, validBase...), "--set", "api.commitListener.claimPlaneURL=http://user:pass@coord:8080"),
			want: "bare http or https base URL",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			output := renderHelmChartFailure(t, tc.args...)
			if !strings.Contains(output, tc.want) {
				t.Fatalf("rejection missing %q:\n%s", tc.want, output)
			}
		})
	}
}
