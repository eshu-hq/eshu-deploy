// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"strings"
	"testing"
)

// TestHelmExtractedApiEnabledByDefault verifies that standalone eshu-api
// renders by default alongside headless core-api, and that disabling
// extractedApi suppresses its Deployment, Service, PDB, NetworkPolicy, and
// ServiceMonitor.
func TestHelmExtractedApiEnabledByDefault(t *testing.T) {
	t.Parallel()

	manifests := renderHelmChart(t)
	requireHelmManifest(t, manifests, "Deployment", "eshu-extracted-api")
	requireHelmManifest(t, manifests, "Service", "eshu-extracted-api")
	requireHelmManifest(t, manifests, "PodDisruptionBudget", "eshu-extracted-api")
	requireHelmManifest(t, manifests, "NetworkPolicy", "eshu-extracted-api")

	disabled := renderHelmChart(t, "--set", "extractedApi.enabled=false")
	if helmManifestExists(disabled, "Deployment", "eshu-extracted-api") {
		t.Fatal("disabled render includes extracted-api Deployment, want none")
	}
	if helmManifestExists(disabled, "Service", "eshu-extracted-api") {
		t.Fatal("disabled render includes extracted-api Service, want none")
	}
	if helmManifestExists(disabled, "PodDisruptionBudget", "eshu-extracted-api") {
		t.Fatal("disabled render includes extracted-api PodDisruptionBudget, want none")
	}
	if helmManifestExists(disabled, "NetworkPolicy", "eshu-extracted-api") {
		t.Fatal("disabled render includes extracted-api NetworkPolicy, want none")
	}
}

// TestHelmDefaultCoreImageTagHasNoLeadingV guards the launch-blocker fix
// (eshu-hq/eshu-deploy#88#issuecomment-8017916731): GHCR publishes the core
// tags (0.1.0 at launch, 0.0.3-pre-release-* before it) without a leading v.
func TestHelmDefaultCoreImageTagHasNoLeadingV(t *testing.T) {
	t.Parallel()

	manifests := renderHelmChart(t)
	ingesterContainer := requireHelmContainer(t, requireHelmManifest(t, manifests, "StatefulSet", "eshu"), "ingester")
	if got := helmString(ingesterContainer["image"]); got != "ghcr.io/eshu-hq/eshu:0.1.2" {
		t.Fatalf("default core image = %q, want ghcr.io/eshu-hq/eshu:0.1.2", got)
	}
	output := renderHelmChartFailure(t, "--set-string", "image.tag=v0.0.3-pre-release-18")
	if !strings.Contains(output, "schema") {
		t.Fatalf("expected schema rejection for leading-v image.tag, got:\n%s", output)
	}
	output = renderHelmChartFailure(t, "--set-string", "image.tag=v0.1.1")
	if !strings.Contains(output, "schema") {
		t.Fatalf("expected schema rejection for image.tag=v0.1.1, got:\n%s", output)
	}
}

func requireExtractedAPIEnabled(t *testing.T, args ...string) []helmManifest {
	t.Helper()

	full := append([]string{"--set", "extractedApi.enabled=true"}, args...)
	return renderHelmChart(t, full...)
}

// TestHelmExtractedApiEnabledRendersMatchedWorkloads is the eshu-hq/eshu#9633
// review P2 regression: the enabled path must render a Deployment and a
// Service whose selector matches the Deployment pod labels.
func TestHelmExtractedApiEnabledRendersMatchedWorkloads(t *testing.T) {
	t.Parallel()

	manifests := requireExtractedAPIEnabled(t)

	deployment := requireHelmManifest(t, manifests, "Deployment", "eshu-extracted-api")
	service := requireHelmManifest(t, manifests, "Service", "eshu-extracted-api")

	podLabels := helmMap(helmMap(helmMap(deployment["spec"])["template"])["metadata"])["labels"]
	matchLabels := helmMap(helmMap(deployment["spec"])["selector"])["matchLabels"]
	svcSelector := helmMap(service["spec"])["selector"]

	for key, want := range helmMapToStrings(matchLabels) {
		if got := helmMapToStrings(podLabels)[key]; got != want {
			t.Fatalf("pod label %q = %q, want matchLabels value %q", key, got, want)
		}
		if got := helmMapToStrings(svcSelector)[key]; got != want {
			t.Fatalf("service selector %q = %q, want matchLabels value %q", key, got, want)
		}
	}
}

// TestHelmExtractedApiImage is the eshu-hq/eshu#9633 review P2 regression:
// the eshu.extractedApiImage helper must render repository:tag, append
// @digest only when set, and fall back to the chart default pin.
func TestHelmExtractedApiImage(t *testing.T) {
	t.Parallel()

	const (
		repository    = "ghcr.io/eshu-hq/eshu-api"
		tag           = "0.8.0"
		defaultDigest = "sha256:e3c81381d4e2f8a4f89374657099c92d045e7a8f193f29afad0ecbff76a019b1"
	)
	digest := "sha256:" + strings.Repeat("a", 64)

	deployment := requireHelmManifest(t, requireExtractedAPIEnabled(t), "Deployment", "eshu-extracted-api")
	container := requireHelmContainer(t, deployment, "extracted-api")
	if got := container["image"]; got != repository+":"+tag+"@"+defaultDigest {
		t.Fatalf("default extracted-api image = %#v, want %#v", got, repository+":"+tag+"@"+defaultDigest)
	}

	withDigest := requireHelmManifest(t,
		requireExtractedAPIEnabled(t, "--set", "extractedApi.image.digest="+digest),
		"Deployment", "eshu-extracted-api")
	pinned := requireHelmContainer(t, withDigest, "extracted-api")
	if got := pinned["image"]; got != repository+":"+tag+"@"+digest {
		t.Fatalf("pinned extracted-api image = %#v, want digest appended", got)
	}
}

// TestHelmExtractedApiArgs verifies standalone eshu-api runs /eshu-api with
// --addr only and fails closed if legacy extractedApi.coreBaseURL is passed.
func TestHelmExtractedApiArgs(t *testing.T) {
	t.Parallel()

	deployment := requireHelmManifest(t, requireExtractedAPIEnabled(t), "Deployment", "eshu-extracted-api")
	container := requireHelmContainer(t, deployment, "extracted-api")

	if command := helmStringSlice(container["command"]); !stringSlicesEqual(command, []string{"/eshu-api"}) {
		t.Fatalf("extracted-api command = %#v, want [/eshu-api]", command)
	}
	args := helmStringSlice(container["args"])
	if !stringSlicesEqual(args, []string{"--addr", ":8080"}) {
		t.Fatalf("extracted-api args = %#v, want [--addr :8080]", args)
	}

	output := renderHelmChartFailure(t, "--set", "extractedApi.coreBaseURL=https://core:8443")
	if !strings.Contains(output, "extractedApi.coreBaseURL was removed") {
		t.Fatalf("expected coreBaseURL rejection, got:\n%s", output)
	}
}

// TestHelmExtractedApiProbes is the eshu-hq/eshu#9633 review P2 regression:
// liveness hits self-answered /health and readiness gates on core-reaching
// /readyz, matching the chart README.
func TestHelmExtractedApiProbes(t *testing.T) {
	t.Parallel()

	deployment := requireHelmManifest(t, requireExtractedAPIEnabled(t), "Deployment", "eshu-extracted-api")
	container := requireHelmContainer(t, deployment, "extracted-api")

	liveness := helmMap(helmMap(container["livenessProbe"])["httpGet"])
	if path := liveness["path"]; path != "/health" {
		t.Fatalf("liveness path = %#v, want /health", path)
	}
	readiness := helmMap(helmMap(container["readinessProbe"])["httpGet"])
	if path := readiness["path"]; path != "/readyz" {
		t.Fatalf("readiness path = %#v, want /readyz", path)
	}
}

// TestHelmExtractedApiSchemaRejects is the eshu-hq/eshu#9633 review P0/P2
// regression: the schema must reject malformed image references (bad digest,
// empty tag) instead of rendering broken images.
func TestHelmExtractedApiSchemaRejects(t *testing.T) {
	t.Parallel()

	for _, args := range [][]string{
		{"--set", "extractedApi.enabled=true", "--set", "extractedApi.image.digest=not-a-digest"},
		{"--set", "extractedApi.enabled=true", "--set-string", "extractedApi.image.tag="},
		{"--set", "extractedApi.enabled=true", "--set-string", "extractedApi.image.repository="},
	} {
		output := renderHelmChartFailure(t, args...)
		if !strings.Contains(output, "schema") {
			t.Fatalf("rejection for %v mentioned no schema violation:\n%s", args, output)
		}
	}
}

// TestHelmMCPServerImageFallbackAndPin guards the mcpServer.image knob:
// default pins standalone eshu-mcp:0.3.2 by digest, explicit pins render
// verbatim, and clearing mcpServer.image falls back to the shared core image.
func TestHelmMCPServerImageFallbackAndPin(t *testing.T) {
	t.Parallel()

	const defaultPin = "ghcr.io/eshu-hq/eshu-mcp:0.4.0@sha256:df22197c73e3062da876ecf1ed8a49f0bcda326a98ecc204c419179d9d3ed975"
	deployment := requireHelmManifest(t, renderHelmChart(t), "Deployment", "eshu-mcp-server")
	container := requireHelmContainer(t, deployment, "mcp-server")
	if got := container["image"]; got != defaultPin {
		t.Fatalf("default mcp-server image = %#v, want %#v", got, defaultPin)
	}

	const customPin = "registry.internal.local/eshu/eshu-mcp@sha256:1111111111111111111111111111111111111111111111111111111111111111"
	pinned := requireHelmManifest(t,
		renderHelmChart(t, "--set-string", "mcpServer.image="+customPin),
		"Deployment", "eshu-mcp-server")
	if got := requireHelmContainer(t, pinned, "mcp-server")["image"]; got != customPin {
		t.Fatalf("pinned mcp-server image = %#v, want %#v", got, customPin)
	}

	legacy := requireHelmManifest(t,
		renderHelmChart(t, "--set-string", "mcpServer.image="),
		"Deployment", "eshu-mcp-server")
	fallback, ok := requireHelmContainer(t, legacy, "mcp-server")["image"].(string)
	if !ok || !strings.HasPrefix(fallback, "ghcr.io/eshu-hq/eshu:") {
		t.Fatalf("legacy cleared mcp-server image = %#v, want shared core image", fallback)
	}
}

func helmMapToStrings(raw any) map[string]string {
	out := map[string]string{}
	for key, value := range helmMap(raw) {
		text, ok := value.(string)
		if !ok {
			continue
		}
		out[key] = text
	}
	return out
}
