// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func writeWebhookSatelliteValues(t *testing.T, body string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "webhook-satellite-values.yaml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write webhook satellite values: %v", err)
	}
	return path
}

func assertExactBoolField(t *testing.T, obj map[string]any, field string, want bool, resource string) {
	t.Helper()

	raw, ok := obj[field]
	if !ok {
		t.Fatalf("%s missing %s, want exact boolean %t", resource, field, want)
	}
	got, isBool := raw.(bool)
	if !isBool || got != want {
		t.Fatalf("%s %s = %#v (%T), want exact bool %t", resource, field, raw, raw, want)
	}
}

func assertExactIntField(t *testing.T, obj map[string]any, field string, want int, resource string) {
	t.Helper()

	raw, ok := obj[field]
	if !ok {
		t.Fatalf("%s missing %s, want %d", resource, field, want)
	}
	switch v := raw.(type) {
	case int:
		if v == want {
			return
		}
	case int64:
		if v == int64(want) {
			return
		}
	case float64:
		if v == float64(want) {
			return
		}
	}
	t.Fatalf("%s %s = %#v (%T), want %d", resource, field, raw, raw, want)
}

func assertNoPublicMetricsRoutes(t *testing.T, manifests []helmManifest) (int, int) {
	t.Helper()

	var ingressCount, httpRouteCount int
	for _, manifest := range manifests {
		kind := helmString(manifest["kind"])
		if kind != "Ingress" && kind != "HTTPRoute" {
			continue
		}
		name := helmString(helmMap(manifest["metadata"])["name"])
		if kind == "Ingress" {
			ingressCount++
			for _, path := range helmWebhookIngressPaths(t, manifest) {
				if strings.Contains(path, "/metrics") {
					t.Fatalf("Ingress/%s exposes %q; /metrics must stay cluster-internal", name, path)
				}
			}
			for _, rule := range helmMapSlice(helmMap(manifest["spec"])["rules"]) {
				for _, entry := range helmMapSlice(helmMap(rule["http"])["paths"]) {
					svcName := helmString(helmMap(helmMap(entry["backend"])["service"])["name"])
					if svcName == "eshu-webhook-satellite" {
						t.Fatalf("Ingress/%s routes to eshu-webhook-satellite; satellite must not be exposed via chart Ingress", name)
					}
				}
			}
		}
		if kind == "HTTPRoute" {
			httpRouteCount++
			for _, rule := range helmMapSlice(helmMap(manifest["spec"])["rules"]) {
				for _, match := range helmMapSlice(rule["matches"]) {
					pathVal := helmString(helmMap(match["path"])["value"])
					if strings.Contains(pathVal, "/metrics") {
						t.Fatalf("HTTPRoute/%s exposes %q; /metrics must stay cluster-internal", name, pathVal)
					}
				}
				for _, ref := range helmMapSlice(rule["backendRefs"]) {
					if helmString(ref["name"]) == "eshu-webhook-satellite" {
						t.Fatalf("HTTPRoute/%s routes to eshu-webhook-satellite; satellite must not be exposed via chart HTTPRoute", name)
					}
				}
			}
		}
	}
	return ingressCount, httpRouteCount
}

// TestHelmWebhookSatelliteDisabledByDefault guards the opt-in contract: default
// renders and helm upgrade --reuse-values renders where webhookSatellite is
// absent (null) emit zero webhook-satellite workloads, services, service
// accounts, PDBs, or ServiceMonitors even when Prometheus ServiceMonitors are
// enabled.
func TestHelmWebhookSatelliteDisabledByDefault(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		args []string
	}{
		{name: "chart defaults", args: nil},
		{
			name: "prometheus serviceMonitor enabled",
			args: []string{
				"--set", "observability.prometheus.enabled=true",
				"--set", "observability.prometheus.serviceMonitor.enabled=true",
			},
		},
		{
			name: "webhookSatellite null (reuse-values upgrade)",
			args: []string{
				"--set", "webhookSatellite=null",
			},
		},
		{
			name: "webhookSatellite null with prometheus serviceMonitor enabled",
			args: []string{
				"--set", "webhookSatellite=null",
				"--set", "observability.prometheus.enabled=true",
				"--set", "observability.prometheus.serviceMonitor.enabled=true",
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			manifests := renderHelmChart(t, tc.args...)
			for _, forbidden := range []struct {
				kind string
				name string
			}{
				{"Deployment", "eshu-webhook-satellite"},
				{"Service", "eshu-webhook-satellite"},
				{"ServiceAccount", "eshu-webhook-satellite"},
				{"ServiceMonitor", "eshu-webhook-satellite-metrics"},
				{"PodDisruptionBudget", "eshu-webhook-satellite"},
				{"NetworkPolicy", "eshu-webhook-satellite"},
			} {
				if helmManifestExists(manifests, forbidden.kind, forbidden.name) {
					t.Fatalf("disabled webhookSatellite rendered unexpected %s/%s", forbidden.kind, forbidden.name)
				}
			}
		})
	}
}

// TestHelmWebhookSatelliteEnabledContract verifies eshu-deploy#35 (dedicated
// ServiceAccount with automountServiceAccountToken: false + dedicated intake
// Secret, never eshu-api-auth) and eshu-webhook#33 (in-cluster ClusterIP
// Service + ServiceMonitor scraping /metrics on port http, with zero public
// Ingress/HTTPRoute exposing /metrics).
func TestHelmWebhookSatelliteEnabledContract(t *testing.T) {
	t.Parallel()

	valuesPath := writeWebhookSatelliteValues(t, `
observability:
  prometheus:
    enabled: true
    serviceMonitor:
      enabled: true
      interval: 15s
      scrapeTimeout: 5s
      labels:
        release: kube-prometheus-stack
webhookSatellite:
  enabled: true
  intake:
    url: http://eshu-webhook-intake:8080
    secretName: eshu-webhook-intake
    secretKey: intake-token
  github:
    enabled: true
    path: /webhooks/github
    secretName: eshu-github-webhook
    secretKey: secret
  gcpFreshness:
    enabled: true
    path: /webhook/gcp-freshness
    oidc:
      enabled: true
      audience: https://webhooks.example.test/webhook/gcp-freshness
      allowedServiceAccountEmail: pubsub-pusher@example.iam.gserviceaccount.com
`)
	manifests := renderHelmChart(t, "-f", valuesPath)

	// Dedicated ServiceAccount with explicit automountServiceAccountToken: false.
	sa := requireHelmManifest(t, manifests, "ServiceAccount", "eshu-webhook-satellite")
	assertExactBoolField(t, sa, "automountServiceAccountToken", false, "ServiceAccount/eshu-webhook-satellite")
	saLabels := helmMapToStrings(helmMap(sa["metadata"])["labels"])
	if got := saLabels["app.kubernetes.io/component"]; got != "webhook-satellite" {
		t.Fatalf("ServiceAccount component label = %q, want webhook-satellite", got)
	}

	// Deployment binds dedicated SA, disables token automount on PodSpec, and
	// applies hardened distroless (65532) securityContext.
	deployment := requireHelmManifest(t, manifests, "Deployment", "eshu-webhook-satellite")
	podSpec := helmPodSpec(t, deployment)
	if got := helmString(podSpec["serviceAccountName"]); got != "eshu-webhook-satellite" {
		t.Fatalf("Deployment serviceAccountName = %q, want eshu-webhook-satellite", got)
	}
	assertExactBoolField(t, podSpec, "automountServiceAccountToken", false, "Deployment/eshu-webhook-satellite podSpec")

	podSec := helmMap(podSpec["securityContext"])
	assertExactBoolField(t, podSec, "runAsNonRoot", true, "pod securityContext")
	assertExactIntField(t, podSec, "runAsUser", 65532, "pod securityContext")
	if got := helmString(helmMap(podSec["seccompProfile"])["type"]); got != "RuntimeDefault" {
		t.Fatalf("pod seccompProfile.type = %q, want RuntimeDefault", got)
	}

	container := requireHelmContainer(t, deployment, "webhook-satellite")
	if img := helmString(container["image"]); !strings.HasPrefix(img, "ghcr.io/eshu-hq/eshu-webhook:") {
		t.Fatalf("container image = %q, want ghcr.io/eshu-hq/eshu-webhook:*", img)
	}
	ctrSec := helmMap(container["securityContext"])
	assertExactBoolField(t, ctrSec, "runAsNonRoot", true, "container securityContext")
	assertExactIntField(t, ctrSec, "runAsUser", 65532, "container securityContext")
	assertExactBoolField(t, ctrSec, "readOnlyRootFilesystem", true, "container securityContext")
	assertExactBoolField(t, ctrSec, "allowPrivilegeEscalation", false, "container securityContext")
	if got := helmString(helmMap(ctrSec["seccompProfile"])["type"]); got != "RuntimeDefault" {
		t.Fatalf("container seccompProfile.type = %q, want RuntimeDefault", got)
	}
	dropped := helmStringSlice(helmMap(ctrSec["capabilities"])["drop"])
	if !slices.Contains(dropped, "ALL") {
		t.Fatalf("container capabilities.drop = %#v, want ALL", dropped)
	}

	// Probes hit /healthz and /readyz on port http.
	liveness := helmMap(helmMap(container["livenessProbe"])["httpGet"])
	if liveness["path"] != "/healthz" || liveness["port"] != "http" {
		t.Fatalf("livenessProbe.httpGet = %#v, want /healthz on port http", liveness)
	}
	readiness := helmMap(helmMap(container["readinessProbe"])["httpGet"])
	if readiness["path"] != "/readyz" || readiness["port"] != "http" {
		t.Fatalf("readinessProbe.httpGet = %#v, want /readyz on port http", readiness)
	}

	// Dedicated intake secret and provider env wiring.
	env := helmEnvByName(container)
	assertHelmLiteralEnv(t, env, "ESHU_WEBHOOK_LISTEN_ADDR", ":8080")
	assertHelmLiteralEnv(t, env, "ESHU_WEBHOOK_INTAKE_URL", "http://eshu-webhook-intake:8080")
	assertHelmSecretEnv(t, env, "ESHU_WEBHOOK_INTAKE_TOKEN", "eshu-webhook-intake", "intake-token")
	if _, hasLiteral := env["ESHU_WEBHOOK_INTAKE_TOKEN"]["value"]; hasLiteral {
		t.Fatal("ESHU_WEBHOOK_INTAKE_TOKEN must not render literal value")
	}
	assertHelmLiteralEnv(t, env, "ESHU_WEBHOOK_GITHUB_PATH", "/webhooks/github")
	assertHelmSecretEnv(t, env, "ESHU_WEBHOOK_GITHUB_SECRET", "eshu-github-webhook", "secret")
	assertHelmLiteralEnv(t, env, "ESHU_GCP_FRESHNESS_PATH", "/webhook/gcp-freshness")
	assertHelmLiteralEnv(t, env, "ESHU_GCP_FRESHNESS_OIDC_AUDIENCE", "https://webhooks.example.test/webhook/gcp-freshness")
	assertHelmLiteralEnv(t, env, "ESHU_GCP_FRESHNESS_OIDC_ALLOWED_SA", "pubsub-pusher@example.iam.gserviceaccount.com")

	// ClusterIP Service on port http (8080) matches Deployment selector.
	service := requireHelmManifest(t, manifests, "Service", "eshu-webhook-satellite")
	svcSpec := helmMap(service["spec"])
	if got := helmString(svcSpec["type"]); got != "ClusterIP" {
		t.Fatalf("Service type = %q, want ClusterIP", got)
	}
	ports := helmMapSlice(svcSpec["ports"])
	if len(ports) != 1 || helmString(ports[0]["name"]) != "http" || helmString(ports[0]["targetPort"]) != "http" {
		t.Fatalf("Service ports = %#v, want single http port targeting http", ports)
	}
	assertExactIntField(t, ports[0], "port", 8080, "Service/eshu-webhook-satellite port")

	podLabels := helmMapToStrings(helmMap(helmMap(helmMap(deployment["spec"])["template"])["metadata"])["labels"])
	svcSelector := helmMapToStrings(svcSpec["selector"])
	if len(svcSelector) == 0 {
		t.Fatal("Service selector is empty")
	}
	for k, want := range svcSelector {
		if got := podLabels[k]; got != want {
			t.Fatalf("Deployment pod label %q = %q, want Service selector %q", k, got, want)
		}
	}

	// ServiceMonitor scrapes /metrics on port http and selects Service labels.
	sm := requireHelmManifest(t, manifests, "ServiceMonitor", "eshu-webhook-satellite-metrics")
	smLabels := helmMapToStrings(helmMap(sm["metadata"])["labels"])
	if got := smLabels["release"]; got != "kube-prometheus-stack" {
		t.Fatalf("ServiceMonitor extra label release = %q, want kube-prometheus-stack", got)
	}
	svcLabels := helmMapToStrings(helmMap(service["metadata"])["labels"])
	smMatch := helmMapToStrings(helmMap(helmMap(sm["spec"])["selector"])["matchLabels"])
	if len(smMatch) == 0 {
		t.Fatal("ServiceMonitor selector.matchLabels is empty")
	}
	for k, want := range smMatch {
		if got := svcLabels[k]; got != want {
			t.Fatalf("Service label %q = %q, want ServiceMonitor matchLabel %q", k, got, want)
		}
	}
	endpoints := helmMapSlice(helmMap(sm["spec"])["endpoints"])
	if len(endpoints) != 1 {
		t.Fatalf("ServiceMonitor endpoints len = %d, want 1", len(endpoints))
	}
	if got := helmString(endpoints[0]["port"]); got != "http" {
		t.Fatalf("ServiceMonitor endpoint port = %q, want http", got)
	}
	if got := helmString(endpoints[0]["path"]); got != "/metrics" {
		t.Fatalf("ServiceMonitor endpoint path = %q, want /metrics", got)
	}
	if got := helmString(endpoints[0]["interval"]); got != "15s" {
		t.Fatalf("ServiceMonitor endpoint interval = %q, want 15s", got)
	}
	if got := helmString(endpoints[0]["scrapeTimeout"]); got != "5s" {
		t.Fatalf("ServiceMonitor endpoint scrapeTimeout = %q, want 5s", got)
	}

	// PDB uses maxUnavailable + AlwaysAllow (eshu-deploy#59).
	pdb := requireHelmManifest(t, manifests, "PodDisruptionBudget", "eshu-webhook-satellite")
	assertHelmPDBDrainSpec(t, pdb, 1)

	// NetworkPolicy selects webhook-satellite pods and exposes only port 8080
	// (serving both provider routes and /metrics — never port 9464).
	np := requireHelmManifest(t, manifests, "NetworkPolicy", "eshu-webhook-satellite")
	npSpec := helmMap(np["spec"])
	npSelector := helmMapToStrings(helmMap(npSpec["podSelector"])["matchLabels"])
	if len(npSelector) == 0 {
		t.Fatal("NetworkPolicy podSelector.matchLabels is empty")
	}
	for k, want := range npSelector {
		if got := podLabels[k]; got != want {
			t.Fatalf("Deployment pod label %q = %q, want NetworkPolicy selector %q", k, got, want)
		}
	}
	npIngress := helmMapSlice(npSpec["ingress"])
	if len(npIngress) != 1 {
		t.Fatalf("NetworkPolicy ingress len = %d, want 1", len(npIngress))
	}
	npIngressPorts := helmMapSlice(npIngress[0]["ports"])
	if len(npIngressPorts) != 1 {
		t.Fatalf("NetworkPolicy ingress ports = %#v, want single port 8080 without 9464", npIngressPorts)
	}
	assertExactIntField(t, npIngressPorts[0], "port", 8080, "NetworkPolicy/eshu-webhook-satellite ingress port")
	if got := helmString(npIngressPorts[0]["protocol"]); got != "TCP" {
		t.Fatalf("NetworkPolicy ingress protocol = %q, want TCP", got)
	}

	// Enabling webhookSatellite alone must render zero Ingress/HTTPRoute
	// resources, and no route may target eshu-webhook-satellite or /metrics.
	ingressCount, httpRouteCount := assertNoPublicMetricsRoutes(t, manifests)
	if ingressCount != 0 || httpRouteCount != 0 {
		t.Fatalf("enabling webhookSatellite alone rendered Ingress=%d HTTPRoute=%d, want 0/0", ingressCount, httpRouteCount)
	}

	// Non-vacuous public-route checks: enable Ingress and Gateway exposure in
	// separate renders (mutually exclusive in _validation_core.tpl) and prove
	// assertNoPublicMetricsRoutes inspects non-empty route manifests without
	// exposing /metrics or targeting eshu-webhook-satellite.
	t.Run("exposure ingress enabled keeps satellite and metrics private", func(t *testing.T) {
		t.Parallel()

		ingressValuesPath := writeWebhookSatelliteValues(t, `
exposure:
  ingress:
    enabled: true
    hosts:
      - host: api.example.test
        paths:
          - path: /
            pathType: Prefix
webhookSatellite:
  enabled: true
  intake:
    url: http://eshu-webhook-intake:8080
    secretName: eshu-webhook-intake
    secretKey: intake-token
`)
		ingressManifests := renderHelmChart(t, "-f", ingressValuesPath)
		gotIngress, gotHTTPRoute := assertNoPublicMetricsRoutes(t, ingressManifests)
		if gotIngress == 0 {
			t.Fatal("expected ingressCount > 0 when exposure.ingress.enabled=true")
		}
		if gotHTTPRoute != 0 {
			t.Fatalf("expected httpRouteCount == 0 when exposure.gateway.enabled=false, got %d", gotHTTPRoute)
		}
	})

	t.Run("exposure gateway enabled keeps satellite and metrics private", func(t *testing.T) {
		t.Parallel()

		gatewayValuesPath := writeWebhookSatelliteValues(t, `
exposure:
  gateway:
    enabled: true
    hostnames:
      - api.example.test
    parentRefs:
      - name: public-gateway
        namespace: gateway-system
webhookSatellite:
  enabled: true
  intake:
    url: http://eshu-webhook-intake:8080
    secretName: eshu-webhook-intake
    secretKey: intake-token
`)
		gatewayManifests := renderHelmChart(t, "-f", gatewayValuesPath)
		gotIngress, gotHTTPRoute := assertNoPublicMetricsRoutes(t, gatewayManifests)
		if gotHTTPRoute == 0 {
			t.Fatal("expected httpRouteCount > 0 when exposure.gateway.enabled=true")
		}
		if gotIngress != 0 {
			t.Fatalf("expected ingressCount == 0 when exposure.ingress.enabled=false, got %d", gotIngress)
		}
	})
}

func TestHelmWebhookSatelliteIncidentFreshnessProviders(t *testing.T) {
	t.Parallel()

	valuesPath := writeWebhookSatelliteValues(t, `
webhookSatellite:
  enabled: true
  intake:
    url: http://eshu-webhook-intake:8080
    secretName: eshu-webhook-intake
    secretKey: intake-token
  pagerDuty:
    enabled: true
    path: /webhooks/pagerduty
    secretName: eshu-pagerduty-webhook
    secretKey: secret
    scopeId: pagerduty:account:example
  jira:
    enabled: true
    path: /webhooks/jira
    secretName: eshu-jira-webhook
    secretKey: secret
    scopeId: jira:site:example
`)
	manifests := renderHelmChart(t, "-f", valuesPath)
	deployment := requireHelmManifest(t, manifests, "Deployment", "eshu-webhook-satellite")
	env := helmEnvByName(requireHelmContainer(t, deployment, "webhook-satellite"))
	assertHelmLiteralEnv(t, env, "ESHU_WEBHOOK_PAGERDUTY_PATH", "/webhooks/pagerduty")
	assertHelmLiteralEnv(t, env, "ESHU_WEBHOOK_PAGERDUTY_SCOPE_ID", "pagerduty:account:example")
	assertHelmLiteralEnv(t, env, "ESHU_WEBHOOK_JIRA_PATH", "/webhooks/jira")
	assertHelmLiteralEnv(t, env, "ESHU_WEBHOOK_JIRA_SCOPE_ID", "jira:site:example")
	assertHelmSecretEnv(t, env, "ESHU_WEBHOOK_PAGERDUTY_SECRET", "eshu-pagerduty-webhook", "secret")
	assertHelmSecretEnv(t, env, "ESHU_WEBHOOK_JIRA_SECRET", "eshu-jira-webhook", "secret")
}
