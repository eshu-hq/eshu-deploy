// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHelmClaimDrivenCollectorsRequireWorkflowCoordinator(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		values string
	}{
		{
			name: "loki",
			values: `
componentExtensionCollector:
  allowIds: dev.eshu.collector.loki
lokiCollector:
  enabled: true
  instanceId: loki-primary
  componentId: dev.eshu.collector.loki
  componentVersion: "0.2.0"
  seed:
    image: ghcr.io/eshu-hq/eshu-collector-loki@sha256:9c2c6712d6aa3e368feaf5137c5d82b16c3d02fbfe7f71148a32d2d23b649c6e
  host:
    sourceSystem: loki
    scope:
      id: "loki:prod"
      kind: log_source
  collectorInstances:
    - instance_id: loki-primary
      collector_kind: loki
      mode: continuous
      enabled: true
      claims_enabled: true
      configuration:
        targets:
          - scope_id: loki:prod
            instance_id: prod
            base_url: https://loki.example.test
            enabled: true
`,
		},
		{
			name: "tempo",
			values: `
componentExtensionCollector:
  allowIds: dev.eshu.collector.tempo
tempoCollector:
  enabled: true
  instanceId: tempo-primary
  componentId: dev.eshu.collector.tempo
  componentVersion: "0.2.0"
  seed:
    image: ghcr.io/eshu-hq/eshu-collector-tempo@sha256:3cd533ba373f1c10cd4d78642c424f4fec56e4f9f92a9febab8934bcb3e0d8b1
  host:
    sourceSystem: tempo
    scope:
      id: "tempo:prod"
      kind: trace_source
  collectorInstances:
    - instance_id: tempo-primary
      collector_kind: tempo
      mode: continuous
      enabled: true
      claims_enabled: true
      configuration:
        targets:
          - scope_id: tempo:prod
            instance_id: prod
            base_url: https://tempo.example.test
            enabled: true
`,
		},
		{
			name: "vulnerability_intelligence",
			values: `
vulnerabilityIntelligenceCollector:
  enabled: true
  instanceId: vulnerability-intelligence-primary
  collectorInstances:
    - instance_id: vulnerability-intelligence-primary
      collector_kind: vulnerability_intelligence
      mode: continuous
      enabled: true
      claims_enabled: true
      configuration:
        targets:
          - source: cisa_kev
            scope_id: vuln-intel://cisa/kev
`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			valuesPath := filepath.Join(t.TempDir(), "claim-values.yaml")
			if err := os.WriteFile(valuesPath, []byte(tt.values), 0o600); err != nil {
				t.Fatalf("write claim collector values: %v", err)
			}

			output := renderHelmChartFailure(t, "-f", valuesPath)
			if !strings.Contains(output, "workflowCoordinator.enabled=true is required when claim-driven collectors are enabled") {
				t.Fatalf("helm template error = %q, want workflow coordinator requirement", output)
			}
		})
	}
}

func TestHelmWorkflowCoordinatorActiveModeForClaimDrivenCollectors(t *testing.T) {
	t.Parallel()

	valuesPath := filepath.Join(t.TempDir(), "active-values.yaml")
	values := []byte(`
workflowCoordinator:
  enabled: true
  claimPlaneURL: http://eshu-workflow-claim-plane:8080
  deploymentMode: active
  claimsEnabled: true
  collectorInstances:
    - instance_id: vulnerability-intelligence-primary
      collector_kind: vulnerability_intelligence
      mode: continuous
      enabled: true
      claims_enabled: true
      configuration:
        targets:
          - source: cisa_kev
            scope_id: vuln-intel://cisa/kev
componentExtensionCollector:
  trustMode: allowlist
  allowIds: dev.eshu.collector.vulnerability_intelligence
  allowPublishers: eshu-hq
vulnerabilityIntelligenceCollector:
  enabled: true
  instanceId: vulnerability-intelligence-primary
  collectorInstances:
    - instance_id: vulnerability-intelligence-primary
      collector_kind: vulnerability_intelligence
      mode: continuous
      enabled: true
      claims_enabled: true
      configuration:
        targets:
          - source: cisa_kev
            scope_id: vuln-intel://cisa/kev
`)
	if err := os.WriteFile(valuesPath, values, 0o600); err != nil {
		t.Fatalf("write active coordinator values: %v", err)
	}

	manifests := renderHelmChart(t, "-f", valuesPath)
	coordinator := requireHelmManifest(t, manifests, "Deployment", "eshu-workflow-coordinator")
	coordContainer := requireHelmContainer(t, coordinator, "workflow-coordinator")
	args := helmStringSlice(coordContainer["args"])
	for _, wantArg := range []string{"--deployment-mode=active", "--claims-enabled=true", "--instances-file=/config/instances.json"} {
		if !stringSliceContains(args, wantArg) {
			t.Fatalf("workflow-coordinator args = %#v, want %q", args, wantArg)
		}
	}
	env := helmEnvByName(coordContainer)
	assertHelmLiteralEnv(t, env, "WORKFLOW_COORDINATOR_CLAIM_PLANE_URL", "http://eshu-workflow-claim-plane:8080")
	instancesCM := requireHelmManifest(t, manifests, "ConfigMap", "eshu-workflow-coordinator-instances")
	instancesJSON := helmString(helmMap(instancesCM["data"])["instances.json"])
	if !strings.Contains(instancesJSON, `"collector_kind":"vulnerability_intelligence"`) {
		t.Fatalf("instances.json = %q, want vulnerability_intelligence instance", instancesJSON)
	}
	vulnCollector := requireHelmManifest(t, manifests, "Deployment", "eshu-vulnerability-intelligence-collector")
	assertHelmLiteralEnv(t, helmEnvByName(requireHelmContainer(t, vulnCollector, "vulnerability-intelligence-collector")), "ESHU_WORKFLOW_CLAIM_PLANE_URL", "http://eshu-workflow-claim-plane:8080")
}

func TestHelmPodSecurityContextUsesOnRootMismatch(t *testing.T) {
	t.Parallel()

	valuesPath := filepath.Join(t.TempDir(), "repo-sync-values.yaml")
	values := []byte(`
repoSync:
  enabled: true
  auth:
    method: none
  source:
    mode: filesystem
`)
	if err := os.WriteFile(valuesPath, values, 0o600); err != nil {
		t.Fatalf("write repo sync values: %v", err)
	}

	manifests := renderHelmChart(t, "-f", valuesPath)
	ingester := requireHelmManifest(t, manifests, "StatefulSet", "eshu")
	securityContext := helmMap(helmPodSpec(t, ingester)["securityContext"])
	if got, want := helmString(securityContext["fsGroupChangePolicy"]), "OnRootMismatch"; got != want {
		t.Fatalf("fsGroupChangePolicy = %q, want %q", got, want)
	}
}

func TestHelmRendersShardEnvForHorizontalIngester(t *testing.T) {
	t.Parallel()

	manifests := renderHelmChart(t, "--kube-version", "1.32.0", "--set", "ingester.replicas=3")
	ingester := requireHelmManifest(t, manifests, "StatefulSet", "eshu")
	spec := helmMap(ingester["spec"])
	if got, want := spec["replicas"], 3; got != want {
		t.Fatalf("ingester replicas = %#v, want %d", got, want)
	}
	templates := helmMapSlice(spec["volumeClaimTemplates"])
	if len(templates) != 1 {
		t.Fatalf("volumeClaimTemplates length = %d, want 1", len(templates))
	}
	metadata := helmMap(templates[0]["metadata"])
	if got, want := metadata["name"], "data"; got != want {
		t.Fatalf("volumeClaimTemplates[0].metadata.name = %#v, want %q", got, want)
	}

	env := helmEnvByName(requireHelmContainer(t, ingester, "ingester"))
	assertHelmLiteralEnv(t, env, "ESHU_REPO_SHARD_COUNT", "3")
	shardIndex := env["ESHU_REPO_SHARD_INDEX"]
	if shardIndex == nil {
		t.Fatal("ESHU_REPO_SHARD_INDEX env missing")
	}
	valueFrom := helmMap(shardIndex["valueFrom"])
	fieldRef := helmMap(valueFrom["fieldRef"])
	if got, want := fieldRef["fieldPath"], "metadata.labels['apps.kubernetes.io/pod-index']"; got != want {
		t.Fatalf("ESHU_REPO_SHARD_INDEX fieldPath = %#v, want %q", got, want)
	}
}

func TestHelmWorkspaceSetupInitIsPersistentVolumeRetrySafe(t *testing.T) {
	t.Parallel()

	manifests := renderHelmChart(t, "--kube-version", "1.32.0", "--set", "ingester.replicas=2")
	ingester := requireHelmManifest(t, manifests, "StatefulSet", "eshu")
	podSpec := helmPodSpec(t, ingester)
	var workspaceSetup map[string]any
	for _, container := range helmMapSlice(podSpec["initContainers"]) {
		if container["name"] == "workspace-setup" {
			workspaceSetup = container
			break
		}
	}
	if workspaceSetup == nil {
		t.Fatal("workspace-setup init container missing")
	}

	securityContext := helmMap(workspaceSetup["securityContext"])
	if got, want := securityContext["runAsNonRoot"], true; got != want {
		t.Fatalf("workspace-setup runAsNonRoot = %#v, want %v", got, want)
	}
	if got, want := securityContext["runAsUser"], 10001; got != want {
		t.Fatalf("workspace-setup runAsUser = %#v, want %d", got, want)
	}
	if got, want := securityContext["runAsGroup"], 10001; got != want {
		t.Fatalf("workspace-setup runAsGroup = %#v, want %d", got, want)
	}
	capabilities := helmMap(securityContext["capabilities"])
	if got, want := helmStringSlice(capabilities["drop"]), []string{"ALL"}; !stringSlicesEqual(got, want) {
		t.Fatalf("workspace-setup dropped capabilities = %#v, want %#v", got, want)
	}
	if got := helmStringSlice(capabilities["add"]); len(got) != 0 {
		t.Fatalf("workspace-setup added capabilities = %#v, want none", got)
	}

	command := strings.Join(helmStringSlice(workspaceSetup["command"]), "\n")
	for _, want := range []string{
		"mkdir -p /data/.eshu /data/repos",
		`tmp="$(mktemp /data/repos/.eshuignore.XXXXXX)"`,
		`cp /var/run/eshu-config/.eshuignore "$tmp"`,
		`chmod 0644 "$tmp"`,
		`mv -f "$tmp" /data/repos/.eshuignore`,
	} {
		if !strings.Contains(command, want) {
			t.Fatalf("workspace-setup command = %q, want %q", command, want)
		}
	}
	for _, forbidden := range []string{
		"chown ",
		"cp /var/run/eshu-config/.eshuignore /data/repos/.eshuignore",
	} {
		if strings.Contains(command, forbidden) {
			t.Fatalf("workspace-setup command = %q, want no %q", command, forbidden)
		}
	}
}

func TestHelmIngesterDoesNotRenderShardPodIndexEnv(t *testing.T) {
	t.Parallel()

	manifests := renderHelmChart(t)
	ingester := requireHelmManifest(t, manifests, "StatefulSet", "eshu")
	env := helmEnvByName(requireHelmContainer(t, ingester, "ingester"))
	for _, name := range []string{"ESHU_REPO_SHARD_COUNT", "ESHU_REPO_SHARD_INDEX"} {
		if _, ok := env[name]; ok {
			t.Fatalf("%s rendered in Helm ingester env; shard env must stay unset until horizontal ingesters are guarded", name)
		}
	}
}

func TestHelmRejectsHorizontalIngesterStaticShardEnvOverrides(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		args []string
	}{
		{name: "global count", args: []string{"--kube-version", "1.32.0", "--set", "ingester.replicas=2", "--set-string", "env.ESHU_REPO_SHARD_COUNT=9"}},
		{name: "global index", args: []string{"--kube-version", "1.32.0", "--set", "ingester.replicas=2", "--set-string", "env.ESHU_REPO_SHARD_INDEX=1"}},
		{name: "ingester count", args: []string{"--kube-version", "1.32.0", "--set", "ingester.replicas=2", "--set-string", "ingester.env.ESHU_REPO_SHARD_COUNT=9"}},
		{name: "ingester index", args: []string{"--kube-version", "1.32.0", "--set", "ingester.replicas=2", "--set-string", "ingester.env.ESHU_REPO_SHARD_INDEX=1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			output := renderHelmChartFailure(t, tc.args...)
			if !strings.Contains(output, "horizontal ingesters manage ESHU_REPO_SHARD_COUNT and ESHU_REPO_SHARD_INDEX") {
				t.Fatalf("helm template error = %q, want static shard env override guard", output)
			}
		})
	}
}

func TestHelmRejectsHorizontalIngesterWithSharedExistingClaim(t *testing.T) {
	t.Parallel()

	output := renderHelmChartFailure(
		t,
		"--kube-version", "1.32.0",
		"--set", "ingester.replicas=2",
		"--set", "ingester.persistence.existingClaim=shared-data",
	)
	if !strings.Contains(output, "ingester.persistence.existingClaim cannot be used with ingester.replicas greater than 1") {
		t.Fatalf("helm template error = %q, want shared PVC guard", output)
	}
}

func TestHelmRejectsHorizontalIngesterOnOldKubernetes(t *testing.T) {
	t.Parallel()

	output := renderHelmChartFailure(
		t,
		"--kube-version", "1.31.0",
		"--set", "ingester.replicas=2",
	)
	if !strings.Contains(output, "requires Kubernetes 1.32 or newer") {
		t.Fatalf("helm template error = %q, want Kubernetes version guard", output)
	}
}
