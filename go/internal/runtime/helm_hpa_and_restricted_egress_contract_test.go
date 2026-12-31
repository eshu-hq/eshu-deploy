// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestHelmAutoscalingDisabledByDefault(t *testing.T) {
	t.Parallel()

	manifests := renderDefaultHelmChart(t)
	for _, m := range manifests {
		if helmString(m["kind"]) == "HorizontalPodAutoscaler" {
			t.Fatalf("default render unexpectedly emitted HorizontalPodAutoscaler/%s",
				helmString(helmMap(m["metadata"])["name"]))
		}
	}

	for _, name := range []string{"eshu-extracted-api", "eshu-mcp-server", "eshu-resolution-engine"} {
		dep := requireHelmManifest(t, manifests, "Deployment", name)
		spec := helmMap(dep["spec"])
		if _, hasReplicas := spec["replicas"]; !hasReplicas {
			t.Errorf("Deployment/%s missing spec.replicas when autoscaling is disabled", name)
		}
	}
}

func TestHelmAutoscalingEnabledForAPIMCPAndReducer(t *testing.T) {
	t.Parallel()

	manifests := renderHelmChart(
		t,
		"--set", "extractedApi.autoscaling.enabled=true",
		"--set", "extractedApi.autoscaling.minReplicas=3",
		"--set", "extractedApi.autoscaling.maxReplicas=12",
		"--set", "extractedApi.autoscaling.targetCPUUtilizationPercentage=65",
		"--set", "extractedApi.autoscaling.targetMemoryUtilizationPercentage=80",
		"--set", "extractedApi.autoscaling.annotations.example\\.com/owner=platform",
		"--set", "extractedApi.autoscaling.behavior.scaleDown.stabilizationWindowSeconds=300",
		"--set", "mcpServer.autoscaling.enabled=true",
		"--set", "mcpServer.autoscaling.minReplicas=2",
		"--set", "mcpServer.autoscaling.maxReplicas=8",
		"--set", "resolutionEngine.autoscaling.enabled=true",
		"--set", "resolutionEngine.autoscaling.minReplicas=2",
		"--set", "resolutionEngine.autoscaling.maxReplicas=6",
	)

	cases := []struct {
		name      string
		component string
		minRep    int
		maxRep    int
		wantCPU   int
		wantMem   int
	}{
		{
			name:      "eshu-extracted-api",
			component: "extracted-api",
			minRep:    3,
			maxRep:    12,
			wantCPU:   65,
			wantMem:   80,
		},
		{
			name:      "eshu-mcp-server",
			component: "mcp-server",
			minRep:    2,
			maxRep:    8,
			wantCPU:   70,
			wantMem:   0,
		},
		{
			name:      "eshu-resolution-engine",
			component: "resolution-engine",
			minRep:    2,
			maxRep:    6,
			wantCPU:   75,
			wantMem:   0,
		},
	}

	for _, tc := range cases {
		hpa := requireHelmManifest(t, manifests, "HorizontalPodAutoscaler", tc.name)
		if got := helmString(hpa["apiVersion"]); got != "autoscaling/v2" {
			t.Errorf("HPA/%s apiVersion = %q, want autoscaling/v2", tc.name, got)
		}
		meta := helmMap(hpa["metadata"])
		labels := helmMap(meta["labels"])
		if got := helmString(labels["app.kubernetes.io/component"]); got != tc.component {
			t.Errorf("HPA/%s component label = %q, want %q", tc.name, got, tc.component)
		}

		spec := helmMap(hpa["spec"])
		target := helmMap(spec["scaleTargetRef"])
		if helmString(target["apiVersion"]) != "apps/v1" ||
			helmString(target["kind"]) != "Deployment" ||
			helmString(target["name"]) != tc.name {
			t.Errorf("HPA/%s scaleTargetRef = %#v, want apps/v1 Deployment %s", tc.name, target, tc.name)
		}
		if got := helmInt(t, spec["minReplicas"], tc.name+".minReplicas"); got != tc.minRep {
			t.Errorf("HPA/%s minReplicas = %d, want %d", tc.name, got, tc.minRep)
		}
		if got := helmInt(t, spec["maxReplicas"], tc.name+".maxReplicas"); got != tc.maxRep {
			t.Errorf("HPA/%s maxReplicas = %d, want %d", tc.name, got, tc.maxRep)
		}
		assertHPAMetrics(t, tc.name, spec["metrics"], tc.wantCPU, tc.wantMem)

		dep := requireHelmManifest(t, manifests, "Deployment", tc.name)
		if _, hasReplicas := helmMap(dep["spec"])["replicas"]; hasReplicas {
			t.Errorf("Deployment/%s unexpectedly rendered spec.replicas while HPA is enabled", tc.name)
		}
	}

	apiHPA := requireHelmManifest(t, manifests, "HorizontalPodAutoscaler", "eshu-extracted-api")
	annotations := helmMap(helmMap(apiHPA["metadata"])["annotations"])
	if got := helmString(annotations["example.com/owner"]); got != "platform" {
		t.Errorf("HPA/eshu-extracted-api annotations = %#v, want example.com/owner=platform", annotations)
	}
	scaleDown := helmMap(helmMap(helmMap(apiHPA["spec"])["behavior"])["scaleDown"])
	if got := helmInt(t, scaleDown["stabilizationWindowSeconds"], "scaleDown.stabilizationWindowSeconds"); got != 300 {
		t.Errorf("HPA/eshu-extracted-api scaleDown.stabilizationWindowSeconds = %d, want 300", got)
	}
}

func TestHelmAutoscalingDisabledWorkloadRendersNoHPA(t *testing.T) {
	t.Parallel()

	manifests := renderHelmChart(
		t,
		"--set", "mcpServer.enabled=false",
		"--set", "mcpServer.autoscaling.enabled=true",
		"--set", "resolutionEngine.enabled=false",
		"--set", "resolutionEngine.autoscaling.enabled=true",
	)
	for _, name := range []string{"eshu-mcp-server", "eshu-resolution-engine"} {
		if helmManifestExists(manifests, "HorizontalPodAutoscaler", name) {
			t.Errorf("disabled workload %s unexpectedly rendered an HPA", name)
		}
	}
}

func TestHelmAutoscalingFourPlusOneReducerLanesAndMaintenanceInvariant(t *testing.T) {
	t.Parallel()

	root := deployRepositoryRoot(t)
	fourPlusOne := filepath.Join(root, "helm", "eshu", "ci", "reducer-four-plus-one-lanes.values.yaml")

	t.Run("global resolutionEngine.autoscaling scales worker lanes and never maintenance", func(t *testing.T) {
		t.Parallel()

		manifests := renderHelmChart(
			t,
			"-f", fourPlusOne,
			"--set", "resolutionEngine.autoscaling.enabled=true",
			"--set", "resolutionEngine.autoscaling.minReplicas=2",
			"--set", "resolutionEngine.autoscaling.maxReplicas=5",
		)

		if helmManifestExists(manifests, "HorizontalPodAutoscaler", "eshu-resolution-engine-maintenance") {
			t.Fatal("singleton maintenance Deployment must never render a HorizontalPodAutoscaler")
		}
		if helmManifestExists(manifests, "HorizontalPodAutoscaler", "eshu-resolution-engine") {
			t.Fatal("4+1 lane mode must not render a single-deployment resolution-engine HPA")
		}

		maintDep := requireHelmManifest(t, manifests, "Deployment", "eshu-resolution-engine-maintenance")
		if got := helmInt(t, helmMap(maintDep["spec"])["replicas"], "maintenance.replicas"); got != 1 {
			t.Fatalf("maintenance Deployment replicas = %d, want 1", got)
		}

		for _, lane := range []string{
			"reducer-vuln-impact",
			"reducer-code-search",
			"reducer-cloud-infra",
			"reducer-correlation",
		} {
			name := "eshu-resolution-engine-" + lane
			hpa := requireHelmManifest(t, manifests, "HorizontalPodAutoscaler", name)
			labels := helmMap(helmMap(hpa["metadata"])["labels"])
			if got := helmString(labels["eshu.io/reducer-lane"]); got != lane {
				t.Errorf("HPA/%s eshu.io/reducer-lane = %q, want %q", name, got, lane)
			}
			dep := requireHelmManifest(t, manifests, "Deployment", name)
			if _, hasReplicas := helmMap(dep["spec"])["replicas"]; hasReplicas {
				t.Errorf("lane Deployment/%s unexpectedly rendered spec.replicas while HPA enabled", name)
			}
		}
	})

	t.Run("per-lane autoscaling opt-out and memory-only override work accurately", func(t *testing.T) {
		t.Parallel()

		manifests := renderHelmChart(
			t,
			"--set", "resolutionEngine.autoscaling.enabled=true",
			"--set", "resolutionEngine.autoscaling.minReplicas=2",
			"--set", "resolutionEngine.autoscaling.maxReplicas=6",
			"--set", "resolutionEngine.lanes[0].name=lane-a",
			"--set", "resolutionEngine.lanes[0].domains[0]=governance",
			"--set", "resolutionEngine.lanes[0].autoscaling.enabled=false",
			"--set", "resolutionEngine.lanes[1].name=lane-b",
			"--set", "resolutionEngine.lanes[1].domains[0]=ownership",
			"--set", "resolutionEngine.lanes[1].autoscaling.targetCPUUtilizationPercentage=null",
			"--set", "resolutionEngine.lanes[1].autoscaling.targetMemoryUtilizationPercentage=85",
			"--set", "resolutionEngine.lanes[1].autoscaling.maxReplicas=4",
		)

		if helmManifestExists(manifests, "HorizontalPodAutoscaler", "eshu-resolution-engine-lane-a") {
			t.Fatal("lane-a explicitly set autoscaling.enabled=false but still rendered an HPA")
		}
		depA := requireHelmManifest(t, manifests, "Deployment", "eshu-resolution-engine-lane-a")
		if _, hasReplicas := helmMap(depA["spec"])["replicas"]; !hasReplicas {
			t.Fatal("lane-a with autoscaling.enabled=false must retain spec.replicas")
		}

		hpaB := requireHelmManifest(t, manifests, "HorizontalPodAutoscaler", "eshu-resolution-engine-lane-b")
		specB := helmMap(hpaB["spec"])
		if got := helmInt(t, specB["maxReplicas"], "lane-b.maxReplicas"); got != 4 {
			t.Fatalf("lane-b maxReplicas = %d, want 4", got)
		}
		assertHPAMetrics(t, "eshu-resolution-engine-lane-b", specB["metrics"], 0, 85)
	})
}

func TestHelmAutoscalingValidationGuards(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		args []string
		want string
	}{
		{
			name: "maxReplicas below minReplicas rejected",
			args: []string{
				"--set", "extractedApi.autoscaling.enabled=true",
				"--set", "extractedApi.autoscaling.minReplicas=5",
				"--set", "extractedApi.autoscaling.maxReplicas=3",
			},
			want: "maxReplicas (3) must be >= extractedApi.autoscaling.minReplicas (5)",
		},
		{
			name: "both CPU and memory targets null rejected",
			args: []string{
				"--set", "mcpServer.autoscaling.enabled=true",
				"--set", "mcpServer.autoscaling.targetCPUUtilizationPercentage=null",
				"--set", "mcpServer.autoscaling.targetMemoryUtilizationPercentage=null",
			},
			want: "requires at least one of targetCPUUtilizationPercentage or targetMemoryUtilizationPercentage",
		},
		{
			name: "minReplicas zero rejected by schema",
			args: []string{
				"--set", "extractedApi.autoscaling.enabled=true",
				"--set", "extractedApi.autoscaling.minReplicas=0",
			},
			want: "schema",
		},
		{
			name: "targetCPUUtilizationPercentage over 100 rejected by schema",
			args: []string{
				"--set", "resolutionEngine.autoscaling.enabled=true",
				"--set", "resolutionEngine.autoscaling.targetCPUUtilizationPercentage=101",
			},
			want: "schema",
		},
		{
			name: "maintenance autoscaling rejected by schema",
			args: []string{
				"--set", "resolutionEngine.maintenance.autoscaling.enabled=true",
			},
			want: "schema",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			out := renderHelmChartFailure(t, tc.args...)
			if !strings.Contains(out, tc.want) {
				t.Fatalf("rejection missing %q:\n%s", tc.want, out)
			}
		})
	}
}

func TestHelmRestrictedEgressExampleRendersFailClosedPolicies(t *testing.T) {
	t.Parallel()

	root := deployRepositoryRoot(t)
	examplePath := filepath.Join(root, "helm", "eshu", "examples", "values-restricted-egress.yaml")
	manifests := renderHelmChart(t, "-f", examplePath)

	policiesByComponent := make(map[string]helmManifest)
	for _, m := range manifests {
		if helmString(m["kind"]) != "NetworkPolicy" {
			continue
		}
		meta := helmMap(m["metadata"])
		comp := helmString(helmMap(meta["labels"])["app.kubernetes.io/component"])
		policiesByComponent[comp] = m

		egress := helmMapSlice(helmMap(m["spec"])["egress"])
		if len(egress) == 0 {
			t.Errorf("NetworkPolicy/%s rendered empty egress rules", helmString(meta["name"]))
		}
		for _, rule := range egress {
			if len(rule) == 0 {
				t.Errorf("NetworkPolicy/%s rendered unrestricted {} egress rule", helmString(meta["name"]))
			}
		}
	}

	for _, comp := range []string{"extracted-api", "mcp-server", "ingester", "resolution-engine", "schema-bootstrap"} {
		if _, ok := policiesByComponent[comp]; !ok {
			t.Fatalf("missing NetworkPolicy for component %q", comp)
		}
	}

	// repoSync is enabled with a placeholder CIDR on port 443 for ingester only;
	// disabled classes must not leak port-443 egress onto extracted-api,
	// mcp-server, or resolution-engine.
	if !networkPolicyAllowsCIDRPort(policiesByComponent["ingester"], "198.51.100.0/24", 443) {
		t.Fatal("ingester NetworkPolicy missing repoSync egress to 198.51.100.0/24:443")
	}
	for _, comp := range []string{"extracted-api", "mcp-server", "resolution-engine"} {
		if networkPolicyAllowsPort(policiesByComponent[comp], 443) {
			t.Errorf("%s NetworkPolicy unexpectedly allows port 443 while its external classes are disabled", comp)
		}
		if !networkPolicyAllowsCIDRPort(policiesByComponent[comp], "10.20.0.0/24", 5432) {
			t.Errorf("%s NetworkPolicy missing Postgres datastore egress 10.20.0.0/24:5432", comp)
		}
		if !networkPolicyAllowsCIDRPort(policiesByComponent[comp], "10.20.1.0/24", 7687) {
			t.Errorf("%s NetworkPolicy missing Neo4j graph egress 10.20.1.0/24:7687", comp)
		}
	}
}

func assertHPAMetrics(t *testing.T, name string, raw any, wantCPU, wantMem int) {
	t.Helper()

	metrics := helmMapSlice(raw)
	gotCPU, gotMem := 0, 0
	for _, metric := range metrics {
		if helmString(metric["type"]) != "Resource" {
			t.Errorf("HPA/%s unexpected metric type %q", name, helmString(metric["type"]))
			continue
		}
		res := helmMap(metric["resource"])
		target := helmMap(res["target"])
		if helmString(target["type"]) != "Utilization" {
			t.Errorf("HPA/%s metric %s target.type = %q, want Utilization", name, helmString(res["name"]), helmString(target["type"]))
		}
		val := helmInt(t, target["averageUtilization"], name+".averageUtilization")
		switch helmString(res["name"]) {
		case "cpu":
			gotCPU = val
		case "memory":
			gotMem = val
		default:
			t.Errorf("HPA/%s unexpected resource metric %q", name, helmString(res["name"]))
		}
	}
	if gotCPU != wantCPU {
		t.Errorf("HPA/%s cpu averageUtilization = %d, want %d", name, gotCPU, wantCPU)
	}
	if gotMem != wantMem {
		t.Errorf("HPA/%s memory averageUtilization = %d, want %d", name, gotMem, wantMem)
	}
}

func helmInt(t *testing.T, raw any, label string) int {
	t.Helper()

	switch v := raw.(type) {
	case int:
		return v
	case int64:
		return int(v)
	case uint64:
		return int(v)
	case float64:
		return int(v)
	default:
		t.Fatalf("%s = %#v (%T), want integer", label, raw, raw)
		return 0
	}
}

func networkPolicyAllowsPort(policy helmManifest, wantPort int) bool {
	for _, rule := range helmMapSlice(helmMap(policy["spec"])["egress"]) {
		for _, port := range helmMapSlice(rule["ports"]) {
			if p, ok := port["port"].(int); ok && p == wantPort {
				return true
			}
		}
	}
	return false
}

func networkPolicyAllowsCIDRPort(policy helmManifest, wantCIDR string, wantPort int) bool {
	for _, rule := range helmMapSlice(helmMap(policy["spec"])["egress"]) {
		hasCIDR := false
		for _, peer := range helmMapSlice(rule["to"]) {
			if helmString(helmMap(peer["ipBlock"])["cidr"]) == wantCIDR {
				hasCIDR = true
				break
			}
		}
		if !hasCIDR {
			continue
		}
		for _, port := range helmMapSlice(rule["ports"]) {
			if p, ok := port["port"].(int); ok && p == wantPort {
				return true
			}
		}
	}
	return false
}
