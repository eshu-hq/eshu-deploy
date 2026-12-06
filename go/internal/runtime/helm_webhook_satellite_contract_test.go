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

func assertNoPublicMetricsRoutes(t *testing.T, manifests []helmManifest) {
	t.Helper()

	for _, manifest := range manifests {
		kind := helmString(manifest["kind"])
		if kind != "Ingress" && kind != "HTTPRoute" {
			continue
		}
		name := helmString(helmMap(manifest["metadata"])["name"])
		if kind == "Ingress" {
			for _, path := range helmWebhookIngressPaths(t, manifest) {
				if strings.Contains(path, "/metrics") {
					t.Fatalf("Ingress/%s exposes %q; /metrics must stay cluster-internal", name, path)
				}
			}
			for _, rule := range helmMapSlice(helmMap(manifest["spec"])["rules"]) {
				for _, entry := range helmMapSlice(helmMap(rule["http"])["paths"]) {
					svcName := helmString(helmMap(helmMap(entry["backend"])["service"])["name"])
					if svcName == "eshu-webhook-satellite" && strings.Contains(helmString(entry["path"]), "/metrics") {
						t.Fatalf("Ingress/%s routes /metrics to eshu-webhook-satellite", name)
					}
				}
			}
		}
		if kind == "HTTPRoute" {
			for _, rule := range helmMapSlice(helmMap(manifest["spec"])["rules"]) {
				for _, match := range helmMapSlice(rule["matches"]) {
					pathVal := helmString(helmMap(match["path"])["value"])
					if strings.Contains(pathVal, "/metrics") {
						t.Fatalf("HTTPRoute/%s exposes %q; /metrics must stay cluster-internal", name, pathVal)
					}
				}
			}
		}
	}
}

// TestHelmWebhookSatelliteDisabledByDefault guards the opt-in contract: default
// renders emit zero webhook-satellite workloads, services, service accounts,
// PDBs, or ServiceMonitors even when Prometheus ServiceMonitors are enabled.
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

	// /metrics must never appear on any public Ingress or HTTPRoute.
	assertNoPublicMetricsRoutes(t, manifests)
}

// TestHelmWebhookSatelliteCustomServiceAccountAndImagePin covers pre-created
// ServiceAccount binding (create=false + explicit name), SA annotations, and
// image digest pin toggling.
func TestHelmWebhookSatelliteCustomServiceAccountAndImagePin(t *testing.T) {
	t.Parallel()

	t.Run("pre-created serviceAccount omits ServiceAccount manifest and keeps automount false", func(t *testing.T) {
		t.Parallel()

		manifests := renderHelmChart(
			t,
			"--set", "webhookSatellite.enabled=true",
			"--set", "webhookSatellite.intake.url=http://eshu-webhook-intake:8080",
			"--set", "webhookSatellite.intake.secretName=eshu-webhook-intake",
			"--set", "webhookSatellite.serviceAccount.create=false",
			"--set", "webhookSatellite.serviceAccount.name=precreated-webhook-sa",
			"--set-string", "webhookSatellite.image.digest=",
		)
		if helmManifestExists(manifests, "ServiceAccount", "eshu-webhook-satellite") {
			t.Fatal("ServiceAccount/eshu-webhook-satellite rendered when create=false")
		}
		deployment := requireHelmManifest(t, manifests, "Deployment", "eshu-webhook-satellite")
		podSpec := helmPodSpec(t, deployment)
		if got := helmString(podSpec["serviceAccountName"]); got != "precreated-webhook-sa" {
			t.Fatalf("serviceAccountName = %q, want precreated-webhook-sa", got)
		}
		assertExactBoolField(t, podSpec, "automountServiceAccountToken", false, "Deployment/eshu-webhook-satellite podSpec")
		container := requireHelmContainer(t, deployment, "webhook-satellite")
		if got := helmString(container["image"]); strings.Contains(got, "@") {
			t.Fatalf("image = %q, want tag-only without @digest when digest is empty", got)
		}
	})

	t.Run("serviceAccount annotations propagate", func(t *testing.T) {
		t.Parallel()

		manifests := renderHelmChart(
			t,
			"--set", "webhookSatellite.enabled=true",
			"--set", "webhookSatellite.intake.url=http://eshu-webhook-intake:8080",
			"--set", "webhookSatellite.intake.secretName=eshu-webhook-intake",
			"--set", "webhookSatellite.serviceAccount.annotations.eks\\.amazonaws\\.com/role-arn=arn:aws:iam::123456789012:role/webhook",
		)
		sa := requireHelmManifest(t, manifests, "ServiceAccount", "eshu-webhook-satellite")
		annotations := helmMapToStrings(helmMap(sa["metadata"])["annotations"])
		if got := annotations["eks.amazonaws.com/role-arn"]; got != "arn:aws:iam::123456789012:role/webhook" {
			t.Fatalf("ServiceAccount annotations = %#v, missing role-arn", annotations)
		}
		assertExactBoolField(t, sa, "automountServiceAccountToken", false, "ServiceAccount/eshu-webhook-satellite")
	})
}

// TestHelmWebhookSatelliteFailClosedValidation ensures missing intake URL,
// missing intake secret, reuse of apiAuth.secretName, missing SA name when
// create=false, misconfigured provider secrets, and malformed schema inputs
// fail render cleanly.
func TestHelmWebhookSatelliteFailClosedValidation(t *testing.T) {
	t.Parallel()

	base := []string{
		"--set", "webhookSatellite.enabled=true",
		"--set", "webhookSatellite.intake.url=http://eshu-webhook-intake:8080",
		"--set", "webhookSatellite.intake.secretName=eshu-webhook-intake",
	}
	withBase := func(extra ...string) []string {
		return append(slices.Clone(base), extra...)
	}

	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{
			name: "missing intake url",
			args: []string{
				"--set", "webhookSatellite.enabled=true",
				"--set", "webhookSatellite.intake.secretName=eshu-webhook-intake",
			},
			want: "webhookSatellite.intake.url",
		},
		{
			name: "missing intake secretName",
			args: []string{
				"--set", "webhookSatellite.enabled=true",
				"--set", "webhookSatellite.intake.url=http://eshu-webhook-intake:8080",
			},
			want: "webhookSatellite.intake.secretName",
		},
		{
			name: "missing intake secretKey",
			args: withBase("--set-string", "webhookSatellite.intake.secretKey="),
			want: "webhookSatellite.intake.secretKey",
		},
		{
			name: "reusing shared apiAuth secret rejected",
			args: withBase("--set", "webhookSatellite.intake.secretName=eshu-api-auth"),
			want: "apiAuth.secretName",
		},
		{
			name: "serviceAccount create=false without name rejected",
			args: withBase("--set", "webhookSatellite.serviceAccount.create=false"),
			want: "webhookSatellite.serviceAccount.name",
		},
		{
			name: "github enabled without secretName rejected",
			args: withBase("--set", "webhookSatellite.github.enabled=true"),
			want: "webhookSatellite.github.secretName",
		},
		{
			name: "gcpFreshness enabled without token or OIDC rejected",
			args: withBase("--set", "webhookSatellite.gcpFreshness.enabled=true"),
			want: "webhookSatellite.gcpFreshness",
		},
		{
			name: "malformed image digest rejected by schema",
			args: withBase("--set", "webhookSatellite.image.digest=not-a-digest"),
			want: "schema",
		},
		{
			name: "null automountServiceAccountToken rejected by schema",
			args: withBase("--set", "webhookSatellite.serviceAccount.automountServiceAccountToken=null"),
			want: "schema",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			output := renderHelmChartFailure(t, tc.args...)
			if !strings.Contains(output, tc.want) {
				t.Fatalf("failure output missing %q:\n%s", tc.want, output)
			}
		})
	}
}
