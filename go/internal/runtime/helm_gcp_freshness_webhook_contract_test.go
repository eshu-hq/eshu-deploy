// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// TestHelmGCPFreshnessWebhookDefaultOff proves the GCP freshness route stays
// unmounted by chart default: no env var or secret reference renders unless an
// operator explicitly enables webhookSatellite.gcpFreshness, even when
// webhookSatellite itself is enabled with another provider (AWS freshness).
func TestHelmGCPFreshnessWebhookDefaultOff(t *testing.T) {
	t.Parallel()

	valuesPath := filepath.Join(t.TempDir(), "webhook-satellite-default-values.yaml")
	values := []byte(`
webhookSatellite:
  enabled: true
  intake:
    url: http://eshu-webhook-intake:8080
    secretName: eshu-webhook-intake
  awsFreshness:
    enabled: true
    path: /webhooks/aws/eventbridge
    secretName: eshu-aws-freshness-webhook
    tokenKey: token
`)
	if err := os.WriteFile(valuesPath, values, 0o600); err != nil {
		t.Fatalf("write webhook satellite values: %v", err)
	}

	manifests := renderHelmChart(t, "-f", valuesPath)
	deployment := requireHelmManifest(t, manifests, "Deployment", "eshu-webhook-satellite")
	container := requireHelmContainer(t, deployment, "webhook-satellite")
	env := helmEnvByName(container)
	for _, name := range []string{
		"ESHU_GCP_FRESHNESS_PATH",
		"ESHU_GCP_FRESHNESS_TOKEN",
		"ESHU_GCP_FRESHNESS_OIDC_AUDIENCE",
		"ESHU_GCP_FRESHNESS_OIDC_ALLOWED_SA",
	} {
		if _, ok := env[name]; ok {
			t.Fatalf("env %s present with GCP freshness disabled, want absent", name)
		}
	}
}

// TestHelmGCPFreshnessWebhookEnabledMountsReadOnlySecret proves that enabling
// webhookSatellite.gcpFreshness renders the route and a read-only secretKeyRef
// env for the shared token — never a literal secret value in the rendered
// manifest.
func TestHelmGCPFreshnessWebhookEnabledMountsReadOnlySecret(t *testing.T) {
	t.Parallel()

	valuesPath := filepath.Join(t.TempDir(), "webhook-satellite-gcp-freshness-values.yaml")
	values := []byte(`
observability:
  prometheus:
    enabled: true
    serviceMonitor:
      enabled: true
webhookSatellite:
  enabled: true
  intake:
    url: http://eshu-webhook-intake:8080
    secretName: eshu-webhook-intake
  gcpFreshness:
    enabled: true
    path: /webhook/gcp-freshness
    secretName: eshu-gcp-freshness-webhook
    tokenKey: token
`)
	if err := os.WriteFile(valuesPath, values, 0o600); err != nil {
		t.Fatalf("write GCP freshness webhook values: %v", err)
	}

	manifests := renderHelmChart(t, "-f", valuesPath)
	deployment := requireHelmManifest(t, manifests, "Deployment", "eshu-webhook-satellite")
	container := requireHelmContainer(t, deployment, "webhook-satellite")
	env := helmEnvByName(container)

	assertHelmLiteralEnv(t, env, "ESHU_GCP_FRESHNESS_PATH", "/webhook/gcp-freshness")
	assertHelmSecretEnv(t, env, "ESHU_GCP_FRESHNESS_TOKEN", "eshu-gcp-freshness-webhook", "token")

	serviceMonitor := requireHelmManifest(t, manifests, "ServiceMonitor", "eshu-webhook-satellite-metrics")
	spec := helmMap(serviceMonitor["spec"])
	endpoints := helmMapSlice(spec["endpoints"])
	if len(endpoints) == 0 {
		t.Fatal("webhook-satellite ServiceMonitor has no endpoints")
	}

	// The real security property: ESHU_GCP_FRESHNESS_TOKEN is sourced only via
	// secretKeyRef, never as a literal `value` field, so the token never
	// appears as plaintext in the rendered manifest.
	tokenEnv, ok := env["ESHU_GCP_FRESHNESS_TOKEN"]
	if !ok {
		t.Fatal("env ESHU_GCP_FRESHNESS_TOKEN missing")
	}
	if _, hasLiteral := tokenEnv["value"]; hasLiteral {
		t.Fatalf("env ESHU_GCP_FRESHNESS_TOKEN has a literal value field %#v, want valueFrom.secretKeyRef only", tokenEnv["value"])
	}
}

// TestHelmGCPFreshnessWebhookHasOIDCConfigSurface proves that
// webhookSatellite.gcpFreshness.oidc is a real, schema-declared, functional
// values block: setting it renders ESHU_GCP_FRESHNESS_OIDC_* environment
// variables consumed by eshu-webhook's Pub/Sub push OIDC verification path.
func TestHelmGCPFreshnessWebhookHasOIDCConfigSurface(t *testing.T) {
	t.Parallel()

	valuesYAML := readRepositoryFile(t, deployRepositoryRoot(t), "helm/eshu/values.yaml")
	var values map[string]any
	if err := yaml.Unmarshal([]byte(valuesYAML), &values); err != nil {
		t.Fatalf("parse helm/eshu/values.yaml: %v", err)
	}
	gcpFreshnessDefaults := helmMap(helmMap(values["webhookSatellite"])["gcpFreshness"])
	oidcDefaults := helmMap(gcpFreshnessDefaults["oidc"])
	if enabled, _ := oidcDefaults["enabled"].(bool); enabled {
		t.Fatalf("webhookSatellite.gcpFreshness.oidc.enabled default = %#v, want false (default-off)", oidcDefaults["enabled"])
	}

	schemaJSON := readRepositoryFile(t, deployRepositoryRoot(t), "helm/eshu/values.schema.json")
	var schema map[string]any
	if err := json.Unmarshal([]byte(schemaJSON), &schema); err != nil {
		t.Fatalf("parse helm/eshu/values.schema.json: %v", err)
	}
	webhookSatelliteSchema := helmMap(helmMap(schema["properties"])["webhookSatellite"])
	gcpFreshnessSchema := helmMap(helmMap(webhookSatelliteSchema["properties"])["gcpFreshness"])
	gcpFreshnessSchemaProps := helmMap(gcpFreshnessSchema["properties"])
	oidcSchema := helmMap(gcpFreshnessSchemaProps["oidc"])
	if _, ok := oidcSchema["properties"]; !ok {
		t.Fatalf("webhookSatellite.gcpFreshness.oidc missing from helm/eshu/values.schema.json properties")
	}

	valuesPath := filepath.Join(t.TempDir(), "webhook-satellite-gcp-freshness-oidc-values.yaml")
	oidcValues := []byte(`
webhookSatellite:
  enabled: true
  intake:
    url: http://eshu-webhook-intake:8080
    secretName: eshu-webhook-intake
  gcpFreshness:
    enabled: true
    path: /webhook/gcp-freshness
    secretName: eshu-gcp-freshness-webhook
    tokenKey: token
    oidc:
      enabled: true
      audience: https://eshu.example.test/webhook/gcp-freshness
      allowedServiceAccountEmail: push-invoker@example-project.iam.gserviceaccount.com
`)
	if err := os.WriteFile(valuesPath, oidcValues, 0o600); err != nil {
		t.Fatalf("write GCP freshness oidc values: %v", err)
	}

	manifests := renderHelmChart(t, "-f", valuesPath)
	deployment := requireHelmManifest(t, manifests, "Deployment", "eshu-webhook-satellite")
	container := requireHelmContainer(t, deployment, "webhook-satellite")
	env := helmEnvByName(container)

	assertHelmLiteralEnv(t, env, "ESHU_GCP_FRESHNESS_OIDC_AUDIENCE", "https://eshu.example.test/webhook/gcp-freshness")
	assertHelmLiteralEnv(t, env, "ESHU_GCP_FRESHNESS_OIDC_ALLOWED_SA", "push-invoker@example-project.iam.gserviceaccount.com")
}

// TestHelmGCPFreshnessWebhookOIDCDisabledRendersNoOIDCEnv proves that leaving
// webhookSatellite.gcpFreshness.oidc at its default-off value renders none of
// the ESHU_GCP_FRESHNESS_OIDC_* environment variables, even when the GCP
// freshness route itself is enabled via the shared token.
func TestHelmGCPFreshnessWebhookOIDCDisabledRendersNoOIDCEnv(t *testing.T) {
	t.Parallel()

	valuesPath := filepath.Join(t.TempDir(), "webhook-satellite-gcp-freshness-oidc-disabled-values.yaml")
	values := []byte(`
webhookSatellite:
  enabled: true
  intake:
    url: http://eshu-webhook-intake:8080
    secretName: eshu-webhook-intake
  gcpFreshness:
    enabled: true
    path: /webhook/gcp-freshness
    secretName: eshu-gcp-freshness-webhook
    tokenKey: token
`)
	if err := os.WriteFile(valuesPath, values, 0o600); err != nil {
		t.Fatalf("write GCP freshness oidc-disabled values: %v", err)
	}

	manifests := renderHelmChart(t, "-f", valuesPath)
	deployment := requireHelmManifest(t, manifests, "Deployment", "eshu-webhook-satellite")
	container := requireHelmContainer(t, deployment, "webhook-satellite")
	env := helmEnvByName(container)
	for name := range env {
		if strings.Contains(strings.ToUpper(name), "OIDC") {
			t.Fatalf("env %s rendered with oidc.enabled unset (default-off), want absent", name)
		}
	}
}

// TestHelmGCPFreshnessWebhookOIDCOnlyRendersWithoutSecret proves an OIDC-only
// deployment renders cleanly without any shared token secret.
func TestHelmGCPFreshnessWebhookOIDCOnlyRendersWithoutSecret(t *testing.T) {
	t.Parallel()

	valuesPath := filepath.Join(t.TempDir(), "webhook-satellite-gcp-freshness-oidc-only-values.yaml")
	values := []byte(`
webhookSatellite:
  enabled: true
  intake:
    url: http://eshu-webhook-intake:8080
    secretName: eshu-webhook-intake
  gcpFreshness:
    enabled: true
    path: /webhook/gcp-freshness
    oidc:
      enabled: true
      audience: https://eshu.example.test/webhook/gcp-freshness
      allowedServiceAccountEmail: push-invoker@example-project.iam.gserviceaccount.com
`)
	if err := os.WriteFile(valuesPath, values, 0o600); err != nil {
		t.Fatalf("write GCP freshness oidc-only values: %v", err)
	}

	manifests := renderHelmChart(t, "-f", valuesPath)
	deployment := requireHelmManifest(t, manifests, "Deployment", "eshu-webhook-satellite")
	container := requireHelmContainer(t, deployment, "webhook-satellite")
	env := helmEnvByName(container)

	assertHelmLiteralEnv(t, env, "ESHU_GCP_FRESHNESS_PATH", "/webhook/gcp-freshness")
	assertHelmLiteralEnv(t, env, "ESHU_GCP_FRESHNESS_OIDC_AUDIENCE", "https://eshu.example.test/webhook/gcp-freshness")
	assertHelmLiteralEnv(t, env, "ESHU_GCP_FRESHNESS_OIDC_ALLOWED_SA", "push-invoker@example-project.iam.gserviceaccount.com")

	if _, ok := env["ESHU_GCP_FRESHNESS_TOKEN"]; ok {
		t.Fatalf("env ESHU_GCP_FRESHNESS_TOKEN rendered with no secretName configured, want absent for an OIDC-only deployment")
	}
}

// TestHelmGCPFreshnessWebhookRequiresSecretOrOIDC proves that
// webhookSatellite.gcpFreshness.enabled=true with neither secretName nor
// oidc.enabled=true fails to render.
func TestHelmGCPFreshnessWebhookRequiresSecretOrOIDC(t *testing.T) {
	t.Parallel()

	valuesPath := filepath.Join(t.TempDir(), "webhook-satellite-gcp-freshness-neither-values.yaml")
	values := []byte(`
webhookSatellite:
  enabled: true
  intake:
    url: http://eshu-webhook-intake:8080
    secretName: eshu-webhook-intake
  gcpFreshness:
    enabled: true
    path: /webhook/gcp-freshness
`)
	if err := os.WriteFile(valuesPath, values, 0o600); err != nil {
		t.Fatalf("write GCP freshness neither-secret-nor-oidc values: %v", err)
	}

	output := renderHelmChartFailure(t, "-f", valuesPath)
	wantSubstring := "webhookSatellite.gcpFreshness requires either secretName"
	if !strings.Contains(output, wantSubstring) {
		t.Fatalf("helm template error = %q, want substring %q", output, wantSubstring)
	}
}

func TestGCPFreshnessWebhookValuesAreDocumented(t *testing.T) {
	t.Parallel()

	for file, want := range map[string]string{
		"helm/eshu/values.yaml":        "gcpFreshness:",
		"helm/eshu/values.schema.json": "gcpFreshness",
	} {
		content := readRepositoryFile(t, deployRepositoryRoot(t), file)
		if !strings.Contains(content, want) {
			t.Fatalf("%s missing %q", file, want)
		}
	}
}
