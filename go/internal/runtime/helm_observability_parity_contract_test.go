// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"os"
	"path/filepath"
	"testing"
)

// TestHelmObservabilityParityEnvWiring pins eshu-hq/eshu-deploy#125: every
// long-running workload that previously missed OTLP/Prometheus wiring now
// renders both helpers, and no render emits the legacy Python OTEL variable.
func TestHelmObservabilityParityEnvWiring(t *testing.T) {
	t.Parallel()

	valuesPath := filepath.Join(t.TempDir(), "observability-parity-values.yaml")
	values := []byte(`
observability:
  environment: test
  otel:
    enabled: true
    endpoint: http://otel-collector:4317
  prometheus:
    enabled: true
    serviceMonitor:
      enabled: true
webhookSatellite:
  enabled: true
  intake:
    url: http://eshu-webhook-intake:8080
    secretName: eshu-webhook-intake
    secretKey: intake-token
workflowClaimPlane:
  enabled: true
  databaseURL: postgresql://eshu:secret@postgres:5432/eshu
workflowCoordinator:
  enabled: true
  claimPlaneURL: http://eshu-workflow-claim-plane:8080
  deploymentMode: dark
  claimsEnabled: false
  collectorInstances: []
extractedApi:
  enabled: true
  drain:
    budgetSeconds: 390
  postgres:
    secretName: eshu-api-postgres
`)
	if err := os.WriteFile(valuesPath, values, 0o600); err != nil {
		t.Fatalf("write observability parity values: %v", err)
	}
	manifests := renderHelmChart(t, "-f", valuesPath)

	for _, tc := range []struct {
		deployment string
		container  string
		component  string
		portName   string
	}{
		{"eshu-webhook-satellite", "webhook-satellite", "webhook-satellite", "http"},
		{"eshu-workflow-claim-plane", "workflow-claim-plane", "workflow-claim-plane", "admin"},
		{"eshu-workflow-coordinator", "workflow-coordinator", "workflow-coordinator", "http"},
		{"eshu-extracted-api", "extracted-api", "extracted-api", "http"},
	} {
		deployment := requireHelmManifest(t, manifests, "Deployment", tc.deployment)
		container := requireHelmContainer(t, deployment, tc.container)
		env := helmEnvByName(container)
		assertHelmLiteralEnv(t, env, "OTEL_SERVICE_NAME", "eshu-"+tc.component)
		assertHelmLiteralEnv(t, env, "OTEL_EXPORTER_OTLP_ENDPOINT", "http://otel-collector:4317")
		assertHelmLiteralEnv(t, env, "ESHU_PROMETHEUS_METRICS_ENABLED", "true")
		assertHelmLiteralEnv(t, env, "ESHU_PROMETHEUS_METRICS_PORT", "9464")
		if _, ok := env["OTEL_PYTHON_FASTAPI_EXCLUDED_URLS"]; ok {
			t.Fatalf("%s still renders legacy OTEL_PYTHON_FASTAPI_EXCLUDED_URLS", tc.deployment)
		}
		foundPort := false
		for _, port := range helmMapSlice(container["ports"]) {
			if helmString(port["name"]) == tc.portName {
				foundPort = true
			}
		}
		if !foundPort {
			t.Fatalf("%s container ports missing %q: %#v", tc.deployment, tc.portName, container["ports"])
		}
	}

	// The legacy variable must not survive on any workload in the render.
	for _, manifest := range manifests {
		if manifest["kind"] != "Deployment" && manifest["kind"] != "StatefulSet" {
			continue
		}
		for _, container := range helmMapSlice(helmPodSpec(t, manifest)["containers"]) {
			if _, ok := helmEnvByName(container)["OTEL_PYTHON_FASTAPI_EXCLUDED_URLS"]; ok {
				t.Fatalf("%s/%s still renders OTEL_PYTHON_FASTAPI_EXCLUDED_URLS",
					manifest["kind"], helmString(helmMap(manifest["metadata"])["name"]))
			}
		}
	}
}

// TestHelmComponentActivationServiceMonitors pins the explicit per-activation
// ServiceMonitor from #125: one ServiceMonitor per activation metrics
// Service, selecting that Service's exact labels (including the instance
// label), while the legacy single-worker ServiceMonitor stays out of
// activations mode so nothing is scraped twice.
func TestHelmComponentActivationServiceMonitors(t *testing.T) {
	t.Parallel()

	manifests := renderComponentActivations(t, componentActivationsValues(pagerDutyActivationValues, jiraActivationValues))

	if helmManifestExists(manifests, "ServiceMonitor", "eshu-component-extension-collector-metrics") {
		t.Fatal("activations mode kept the legacy single-worker ServiceMonitor, which would scrape every activation twice")
	}
	for _, tc := range []struct {
		name     string
		instance string
	}{
		{"eshu-cx-pagerduty-a", "pagerduty-a"},
		{"eshu-cx-jira-b", "jira-b"},
	} {
		service := requireHelmManifest(t, manifests, "Service", tc.name+"-metrics")
		svcLabels := helmMapToStrings(helmMap(service["metadata"])["labels"])
		sm := requireHelmManifest(t, manifests, "ServiceMonitor", tc.name+"-metrics")
		match := helmMapToStrings(helmMap(helmMap(sm["spec"])["selector"])["matchLabels"])
		if got := match["eshu.dev/component-instance"]; got != tc.instance {
			t.Fatalf("ServiceMonitor %s instance matchLabel = %q, want %q", tc.name, got, tc.instance)
		}
		for k, want := range match {
			if got := svcLabels[k]; got != want {
				t.Fatalf("Service %s label %q = %q, want ServiceMonitor matchLabel %q", tc.name, k, got, want)
			}
		}
		endpoints := helmMapSlice(helmMap(sm["spec"])["endpoints"])
		if len(endpoints) != 1 || helmString(endpoints[0]["port"]) != "metrics" {
			t.Fatalf("ServiceMonitor %s endpoints = %#v, want single metrics port", tc.name, endpoints)
		}
	}
}
