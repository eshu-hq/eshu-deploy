// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// eshuImageBinaryAllowlist is the exact set of binaries built into the root
// ghcr.io/eshu-hq/eshu Dockerfile. Any Helm workload or Compose service
// targeting that image must invoke only binaries in this allowlist.
var eshuImageBinaryAllowlist = map[string]struct{}{
	"eshu":                               {},
	"eshu-ingester":                      {},
	"eshu-bootstrap-index":               {},
	"eshu-reducer":                       {},
	"eshu-projector":                     {},
	"eshu-collector-git":                 {},
	"eshu-collector-component-extension": {},
	"eshu-webhook-intake":                {},
	"eshu-derived-planner":               {},
	"eshu-bootstrap-data-plane":          {},
	"eshu-admin-status":                  {},
	"eshu-core-api":                      {},
	"eshu-mcp-server":                    {},
	"eshu-api":                           {},
}

type retiredMonolithCollector struct {
	valuesKey  string
	binary     string
	component  string
	nameSuffix string
}

var retiredMonolithCollectors = []retiredMonolithCollector{
	{valuesKey: "awsCloudCollector", binary: "eshu-collector-aws-cloud", component: "aws-cloud-collector", nameSuffix: "aws-cloud-collector"},
	{valuesKey: "cicdRunCollector", binary: "eshu-collector-cicd-run", component: "cicd-run-collector", nameSuffix: "cicd-run-collector"},
	{valuesKey: "confluenceCollector", binary: "eshu-collector-confluence", component: "confluence-collector", nameSuffix: "confluence-collector"},
	{valuesKey: "gcpCloudCollector", binary: "eshu-collector-gcp-cloud", component: "gcp-cloud-collector", nameSuffix: "gcp-cloud-collector"},
	{valuesKey: "grafanaCollector", binary: "eshu-collector-grafana", component: "grafana-collector", nameSuffix: "grafana-collector"},
	{valuesKey: "jiraCollector", binary: "eshu-collector-jira", component: "jira-collector", nameSuffix: "jira-collector"},
	{valuesKey: "kubernetesLiveCollector", binary: "eshu-collector-kubernetes-live", component: "kubernetes-live-collector", nameSuffix: "kubernetes-live-collector"},
	{valuesKey: "ociRegistryCollector", binary: "eshu-collector-oci-registry", component: "oci-registry-collector", nameSuffix: "oci-registry-collector"},
	{valuesKey: "packageRegistryCollector", binary: "eshu-collector-package-registry", component: "package-registry-collector", nameSuffix: "package-registry-collector"},
	{valuesKey: "pagerDutyCollector", binary: "eshu-collector-pagerduty", component: "pagerduty-collector", nameSuffix: "pagerduty-collector"},
	{valuesKey: "prometheusMimirCollector", binary: "eshu-collector-prometheus-mimir", component: "prometheus-mimir-collector", nameSuffix: "prometheus-mimir-collector"},
	{valuesKey: "sbomAttestationCollector", binary: "eshu-collector-sbom-attestation", component: "sbom-attestation-collector", nameSuffix: "sbom-attestation-collector"},
	{valuesKey: "scannerWorker", binary: "eshu-scanner-worker", component: "scanner-worker", nameSuffix: "scanner-worker"},
	{valuesKey: "securityAlertCollector", binary: "eshu-collector-security-alerts", component: "security-alert-collector", nameSuffix: "security-alert-collector"},
	{valuesKey: "terraformStateCollector", binary: "eshu-collector-terraform-state", component: "terraform-state-collector", nameSuffix: "terraform-state-collector"},
	{valuesKey: "vaultLiveCollector", binary: "eshu-collector-vault-live", component: "vault-live-collector", nameSuffix: "vault-live-collector"},
}

var deletedRetiredExtraTemplates = []string{
	"rbac-kubernetes-live-collector.yaml",
	"servicemonitor-gcp-cloud-collector.yaml",
	"validate-gcp-cloud-collector.yaml",
	"_cicd_run_helpers.tpl",
	"_gcp_cloud_collector_helpers.tpl",
	"_jira_helpers.tpl",
	"_pagerduty_helpers.tpl",
	"_sbom_attestation_helpers.tpl",
	"_security_alert_helpers.tpl",
}

func retiredCollectorTemplateSet() map[string]struct{} {
	set := make(map[string]struct{}, len(retiredMonolithCollectors)*2+len(deletedRetiredExtraTemplates))
	for _, r := range retiredMonolithCollectors {
		set["deployment-"+r.nameSuffix+".yaml"] = struct{}{}
		set["service-"+r.nameSuffix+"-metrics.yaml"] = struct{}{}
	}
	for _, extra := range deletedRetiredExtraTemplates {
		set[extra] = struct{}{}
	}
	return set
}

// TestHelmRetiredMonolithCollectorsStaticAbsence guards eshu-hq/eshu-deploy#111:
// the 16 retired in-tree collector templates, helpers, values, schema
// properties, and /usr/local/bin/eshu-* references must be absent while
// componentExtensionCollector remains intact and root additionalProperties
// stays open for backwards-compatible disabled values.
func TestHelmRetiredMonolithCollectorsStaticAbsence(t *testing.T) {
	t.Parallel()

	root := deployRepositoryRoot(t)

	t.Run("templates omit retired files and removed binaries", func(t *testing.T) {
		t.Parallel()

		templatesDir := filepath.Join(root, "helm", "eshu", "templates")
		entries, err := os.ReadDir(templatesDir)
		if err != nil {
			t.Fatalf("read templates dir: %v", err)
		}
		retiredFiles := retiredCollectorTemplateSet()
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			name := entry.Name()
			if _, retired := retiredFiles[name]; retired {
				t.Errorf("retired collector template still exists: %s", name)
			}
			raw, err := os.ReadFile(filepath.Join(templatesDir, name))
			if err != nil {
				t.Fatalf("read template %s: %v", name, err)
			}
			content := string(raw)
			for _, retired := range retiredMonolithCollectors {
				binPath := "/usr/local/bin/" + retired.binary
				if strings.Contains(content, binPath) {
					t.Errorf("template %s still references removed binary %s", name, binPath)
				}
			}
		}
	})

	t.Run("values and values.schema.json omit retired keys and keep open root", func(t *testing.T) {
		t.Parallel()

		valuesRaw := readRepositoryFile(t, root, "helm/eshu/values.yaml")
		var values map[string]any
		if err := yaml.Unmarshal([]byte(valuesRaw), &values); err != nil {
			t.Fatalf("parse helm/eshu/values.yaml: %v", err)
		}
		if _, exists := values["componentExtensionCollector"]; !exists {
			t.Errorf("helm/eshu/values.yaml missing componentExtensionCollector")
		}
		for _, retired := range retiredMonolithCollectors {
			if _, exists := values[retired.valuesKey]; exists {
				t.Errorf("helm/eshu/values.yaml still defines retired top-level key %s", retired.valuesKey)
			}
		}

		schemaRaw := readRepositoryFile(t, root, "helm/eshu/values.schema.json")
		var schema map[string]any
		if err := json.Unmarshal([]byte(schemaRaw), &schema); err != nil {
			t.Fatalf("parse helm/eshu/values.schema.json: %v", err)
		}
		props, ok := schema["properties"].(map[string]any)
		if !ok {
			t.Fatalf("helm/eshu/values.schema.json properties type = %T, want object", schema["properties"])
		}
		if _, exists := props["componentExtensionCollector"]; !exists {
			t.Errorf("helm/eshu/values.schema.json properties missing componentExtensionCollector")
		}
		if ap, exists := schema["additionalProperties"]; exists {
			if allowed, ok := ap.(bool); !ok || !allowed {
				t.Errorf("helm/eshu/values.schema.json root additionalProperties = %#v, want omitted or true", ap)
			}
		}
		for _, retired := range retiredMonolithCollectors {
			if _, exists := props[retired.valuesKey]; exists {
				t.Errorf("helm/eshu/values.schema.json properties still declares retired key %s", retired.valuesKey)
			}
		}
	})
}

// TestHelmRetiredMonolithCollectorsFailClosedAndDisabledCompat verifies that
// enabling any of the 16 retired collector keys fails closed with migration
// guidance, while keeping legacy disabled blocks (enabled: false plus legacy
// subfields) continues to render cleanly with zero retired workloads.
func TestHelmRetiredMonolithCollectorsFailClosedAndDisabledCompat(t *testing.T) {
	t.Parallel()

	t.Run("enabled=true and non-map shapes fail closed for every retired key", func(t *testing.T) {
		t.Parallel()

		for _, retired := range retiredMonolithCollectors {
			for _, setArg := range []string{retired.valuesKey + ".enabled=true", retired.valuesKey + "=true"} {
				t.Run(setArg, func(t *testing.T) {
					t.Parallel()

					out := renderHelmChartFailure(t, "--set", setArg)
					if !strings.Contains(out, retired.valuesKey) {
						t.Errorf("failure output for %s missing key name:\n%s", setArg, out)
					}
					if !strings.Contains(out, "componentExtensionCollector.activations") {
						t.Errorf("failure output for %s missing migration target componentExtensionCollector.activations:\n%s", setArg, out)
					}
					if retired.valuesKey == "scannerWorker" && !strings.Contains(out, "scanner-activations.values.yaml") {
						t.Errorf("failure output for %s missing scanner-activations.values.yaml hint:\n%s", setArg, out)
					}
				})
			}
		}
	})

	t.Run("all 16 legacy keys with enabled=false render cleanly with zero retired resources", func(t *testing.T) {
		t.Parallel()

		var b strings.Builder
		b.WriteString("observability:\n  prometheus:\n    enabled: true\n    serviceMonitor:\n      enabled: true\n")
		for _, retired := range retiredMonolithCollectors {
			fmt.Fprintf(&b, "%s:\n  enabled: false\n  replicas: 1\n  instanceId: legacy-%s\n  pollInterval: 10s\n  claimLeaseTTL: 60s\n  heartbeatInterval: 15s\n  secretName: legacy-credentials\n  targets: []\n", retired.valuesKey, retired.nameSuffix)
		}
		valuesFile := filepath.Join(t.TempDir(), "legacy-disabled-collectors.values.yaml")
		if err := os.WriteFile(valuesFile, []byte(b.String()), 0o600); err != nil {
			t.Fatalf("write legacy disabled values: %v", err)
		}

		manifests := renderHelmChart(t, "-f", valuesFile)
		for _, m := range manifests {
			kind := helmString(m["kind"])
			meta := helmMap(m["metadata"])
			name := helmString(meta["name"])
			component := helmMapToStrings(meta["labels"])["app.kubernetes.io/component"]
			for _, retired := range retiredMonolithCollectors {
				if component == retired.component || strings.Contains(name, retired.nameSuffix) {
					t.Errorf("rendered retired resource %s/%s (component=%q) when %s.enabled=false", kind, name, component, retired.valuesKey)
				}
			}
		}
	})
}

// TestHelmRenderedWorkloadsUseAllowlistedEshuBinaries enforces a positive
// allowlist across default and every CI/feature render: every container and
// initContainer targeting ghcr.io/eshu-hq/eshu that invokes an eshu binary must
// only run one of the 14 binaries shipped in Dockerfile.
func TestHelmRenderedWorkloadsUseAllowlistedEshuBinaries(t *testing.T) {
	t.Parallel()

	root := deployRepositoryRoot(t)

	satellitesValues := `
workflowCoordinator:
  enabled: true
  claimPlaneURL: http://eshu-workflow-claim-plane:8080
  deploymentMode: active
  claimsEnabled: true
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
  allowIds: dev.eshu.collector.loki,dev.eshu.collector.tempo,dev.eshu.collector.vulnerability_intelligence
  allowPublishers: eshu-hq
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
`
	satellitesFile := filepath.Join(t.TempDir(), "satellites.values.yaml")
	if err := os.WriteFile(satellitesFile, []byte(satellitesValues), 0o600); err != nil {
		t.Fatalf("write satellites values: %v", err)
	}

	cases := []struct {
		name string
		args []string
	}{
		{name: "default", args: nil},
		{name: "governance-two-team", args: []string{"-f", filepath.Join(root, "helm", "eshu", "ci", "governance-two-team-k8s.values.yaml")}},
		{name: "reducer-four-plus-one", args: []string{"-f", filepath.Join(root, "helm", "eshu", "ci", "reducer-four-plus-one-lanes.values.yaml")}},
		{name: "scanner-activations", args: []string{"-f", filepath.Join(root, "helm", "eshu", "ci", "scanner-activations.values.yaml")}},
		{
			name: "extracted-api-and-commit-listener",
			args: []string{
				"--set", "extractedApi.enabled=true",
				"--set", "extractedApi.postgres.secretName=eshu-api-postgres",
				"--set", "extractedApi.drain.budgetSeconds=390",
				"--set", "extractedApi.unifiedAuth=true",
				"--set", "extractedApi.graphRead.enabled=true",
				"--set", "extractedApi.graphRead.uri=bolt://neo4j.eshu.svc:7687",
				"--set", "extractedApi.graphRead.auth.secretName=eshu-graph-read",
				"--set", "extractedApi.roleGrants.enabled=true",
				"--set", "api.commitListener.enabled=true",
				"--set", "api.commitListener.manifestPath=/etc/eshu/manifest.json",
				"--set", "api.commitListener.claimPlaneURL=http://eshu-workflow-coordinator:8080",
				"--set", "api.commitListener.sourceSystem=github",
				"--set", "api.commitListener.scopeKind=repository",
				"--set", "api.commitListener.instanceID=gh-primary",
			},
		},
		{
			name: "webhook-satellite",
			args: []string{
				"--set", "webhookSatellite.enabled=true",
				"--set", "webhookSatellite.intake.url=http://eshu-webhook-intake:8080",
				"--set", "webhookSatellite.intake.secretName=eshu-webhook-intake",
			},
		},
		{
			name: "kept-satellites-loki-tempo-vuln",
			args: []string{"-f", satellitesFile},
		},
		{
			name: "workflow-and-derived-planner",
			args: []string{
				"--set", "workflowClaimPlane.enabled=true",
				"--set", "workflowClaimPlane.secretName=eshu-workflow-postgres",
				"--set", "workflowCoordinator.enabled=true",
				"--set", "derivedPlanner.enabled=true",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			manifests := renderHelmChart(t, tc.args...)
			checkedEshuContainers := 0
			for _, m := range manifests {
				podSpec := helmWorkloadPodSpec(m)
				if podSpec == nil {
					continue
				}
				kind, name := helmString(m["kind"]), helmString(helmMap(m["metadata"])["name"])
				containers := slices.Concat(helmMapSlice(podSpec["initContainers"]), helmMapSlice(podSpec["containers"]))
				for _, c := range containers {
					image := helmString(c["image"])
					if !isEshuCoreImage(image) {
						continue
					}
					checkedEshuContainers++
					cmd := helmStringSlice(c["command"])
					if len(cmd) > 0 {
						if bin, ok := extractEshuBinaryName(cmd[0]); ok {
							if _, allowed := eshuImageBinaryAllowlist[bin]; !allowed {
								t.Errorf("%s/%s container %s runs non-allowlisted binary %q (command[0]=%q, image=%q)", kind, name, helmString(c["name"]), bin, cmd[0], image)
							}
						}
					}
					for _, tok := range slices.Concat(cmd, helmStringSlice(c["args"])) {
						for _, match := range composeUsrLocalBinEshuRE.FindAllStringSubmatch(tok, -1) {
							if _, allowed := eshuImageBinaryAllowlist[match[1]]; !allowed {
								t.Errorf("%s/%s container %s references non-allowlisted binary %q in %q (image=%q)", kind, name, helmString(c["name"]), match[1], tok, image)
							}
						}
					}
				}
			}
			if checkedEshuContainers == 0 {
				t.Fatalf("render %s inspected 0 ghcr.io/eshu-hq/eshu containers", tc.name)
			}
		})
	}
}

func helmWorkloadPodSpec(manifest helmManifest) map[string]any {
	switch helmString(manifest["kind"]) {
	case "Deployment", "StatefulSet", "DaemonSet", "Job":
		spec := helmMap(manifest["spec"])
		template := helmMap(spec["template"])
		return helmMap(template["spec"])
	case "CronJob":
		spec := helmMap(manifest["spec"])
		jobTemplate := helmMap(spec["jobTemplate"])
		jobSpec := helmMap(jobTemplate["spec"])
		template := helmMap(jobSpec["template"])
		return helmMap(template["spec"])
	default:
		return nil
	}
}

// isEshuCoreImage reports whether an image reference targets the root Eshu
// image (ghcr.io/eshu-hq/eshu) rather than a satellite image such as
// ghcr.io/eshu-hq/eshu-workflow or ghcr.io/eshu-hq/eshu-collector-loki.
func isEshuCoreImage(image string) bool {
	trimmed := strings.TrimSpace(image)
	if trimmed == "" {
		return false
	}
	// Strip ${VAR:-default} wrapper if present in raw Compose files.
	if strings.HasPrefix(trimmed, "${") && strings.HasSuffix(trimmed, "}") {
		if idx := strings.Index(trimmed, ":-"); idx != -1 {
			trimmed = trimmed[idx+2 : len(trimmed)-1]
		}
	}
	repo := trimmed
	if idx := strings.Index(repo, "@"); idx != -1 {
		repo = repo[:idx]
	}
	if lastSlash := strings.LastIndex(repo, "/"); lastSlash != -1 {
		if colon := strings.Index(repo[lastSlash:], ":"); colon != -1 {
			repo = repo[:lastSlash+colon]
		}
	}
	return repo == "ghcr.io/eshu-hq/eshu"
}

func extractEshuBinaryName(arg string) (string, bool) {
	trimmed := strings.TrimSpace(arg)
	if strings.HasPrefix(trimmed, "/usr/local/bin/eshu") {
		base := filepath.Base(trimmed)
		if base == "eshu" || strings.HasPrefix(base, "eshu-") {
			return base, true
		}
	}
	if trimmed == "eshu" || strings.HasPrefix(trimmed, "eshu-") {
		return trimmed, true
	}
	return "", false
}
