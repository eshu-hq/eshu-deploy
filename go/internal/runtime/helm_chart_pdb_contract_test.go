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

func assertHelmPDBDrainSpec(t *testing.T, pdb helmManifest, wantMaxUnavailable int) {
	t.Helper()

	name := helmString(helmMap(pdb["metadata"])["name"])
	spec := helmMap(pdb["spec"])
	if _, ok := spec["minAvailable"]; ok {
		t.Fatalf("PodDisruptionBudget/%s sets minAvailable, want maxUnavailable only (minAvailable blocks node drains at one replica)", name)
	}
	gotMax := spec["maxUnavailable"]
	if gotMax != wantMaxUnavailable && gotMax != int64(wantMaxUnavailable) && gotMax != float64(wantMaxUnavailable) {
		t.Fatalf("PodDisruptionBudget/%s maxUnavailable = %#v, want %d", name, gotMax, wantMaxUnavailable)
	}
	if got := spec["unhealthyPodEvictionPolicy"]; got != "AlwaysAllow" {
		t.Fatalf("PodDisruptionBudget/%s unhealthyPodEvictionPolicy = %#v, want AlwaysAllow", name, got)
	}
	selector := helmMapToStrings(helmMap(spec["selector"])["matchLabels"])
	if len(selector) == 0 {
		t.Fatalf("PodDisruptionBudget/%s selector.matchLabels is empty", name)
	}
}

func writeComponentExtensionCollectorPDBValues(t *testing.T, coordinatorExtraYAML, rootExtraYAML string) string {
	t.Helper()

	valuesPath := filepath.Join(t.TempDir(), "component-extension-pdb.yaml")
	values := `
contentStore:
  dsn: postgresql://eshu:secret@postgres:5432/eshu
neo4j:
  auth:
    secretName: ""
workflowCoordinator:
  enabled: true
  claimPlaneURL: http://eshu-workflow-claim-plane:8080
  deploymentMode: active
  claimsEnabled: true
  extraVolumes:
    - name: component-registry
      persistentVolumeClaim:
        claimName: eshu-component-registry
  extraVolumeMounts:
    - name: component-registry
      mountPath: /data/.eshu/components
` + coordinatorExtraYAML + `
componentExtensionCollector:
  enabled: true
  instanceId: pagerduty-reference
  componentHome: /data/.eshu/components
  trustMode: allowlist
  allowIds: dev.eshu.examples.pagerduty
  allowPublishers: eshu-hq
  extensionEgressPolicyJSON: '{"mode":"restricted","extensions":[{"component_id":"dev.eshu.examples.pagerduty","decision":"allow"}]}'
  cutover:
    enabled: true
    producerId: dev.eshu.examples.pagerduty
    producerVersion: 0.1.0
  extraVolumes:
    - name: component-registry
      persistentVolumeClaim:
        claimName: eshu-component-registry
  extraVolumeMounts:
    - name: component-registry
      mountPath: /data/.eshu/components
` + rootExtraYAML
	if err := os.WriteFile(valuesPath, []byte(values), 0o600); err != nil {
		t.Fatalf("write values: %v", err)
	}
	return valuesPath
}

func isExpectedPDBMaxUnavailableExpr(fileName, val string) bool {
	if !strings.HasPrefix(val, "{{") || !strings.HasSuffix(val, "}}") {
		return false
	}
	inner := strings.TrimPrefix(val, "{{")
	inner = strings.TrimPrefix(inner, "-")
	inner = strings.TrimSuffix(inner, "}}")
	inner = strings.TrimSuffix(inner, "-")
	inner = strings.TrimSpace(inner)
	if fileName == "pdb-extracted-api.yaml" {
		return inner == ".Values.extractedApi.podDisruptionBudget.maxUnavailable" ||
			inner == "$.Values.extractedApi.podDisruptionBudget.maxUnavailable"
	}
	return inner == ".Values.podDisruptionBudget.maxUnavailable" ||
		inner == "$.Values.podDisruptionBudget.maxUnavailable"
}

func expectedPDBMaxUnavailablePath(fileName string) string {
	if fileName == "pdb-extracted-api.yaml" {
		return "extractedApi.podDisruptionBudget.maxUnavailable"
	}
	return "podDisruptionBudget.maxUnavailable"
}

func collectHelmPDBs(manifests []helmManifest) []helmManifest {
	var pdbs []helmManifest
	for _, manifest := range manifests {
		if manifest["kind"] == "PodDisruptionBudget" {
			pdbs = append(pdbs, manifest)
		}
	}
	return pdbs
}

// TestHelmDefaultPDBsAllowSingleReplicaDrain pins the eshu-hq/eshu-deploy#59
// contract: default chart renders emit zero PDBs with minAvailable, and every
// rendered PDB uses maxUnavailable: 1 with unhealthyPodEvictionPolicy: AlwaysAllow
// so single-replica workloads do not block voluntary node drains.
func TestHelmDefaultPDBsAllowSingleReplicaDrain(t *testing.T) {
	t.Parallel()

	manifests := renderHelmChart(t)
	pdbs := collectHelmPDBs(manifests)
	if len(pdbs) == 0 {
		t.Fatal("default chart render emitted zero PodDisruptionBudgets")
	}

	var names []string
	for _, pdb := range pdbs {
		assertHelmPDBDrainSpec(t, pdb, 1)
		names = append(names, helmString(helmMap(pdb["metadata"])["name"]))
	}
	slices.Sort(names)
	want := []string{
		"eshu-api",
		"eshu-extracted-api",
		"eshu-ingester",
		"eshu-mcp-server",
		"eshu-resolution-engine",
	}
	if !slices.Equal(names, want) {
		t.Fatalf("default PodDisruptionBudgets = %v, want %v", names, want)
	}
}

// TestHelmComponentAndOptionalPDBsAllowSingleReplicaDrain exercises all four
// PDB template files (pdb.yaml optional workloads, pdb-component-extension-collector.yaml,
// pdb-component-activation.yaml, and pdb-extracted-api.yaml) and verifies none
// block single-replica evictions.
func TestHelmComponentAndOptionalPDBsAllowSingleReplicaDrain(t *testing.T) {
	t.Parallel()

	t.Run("optional core and extracted-api workloads", func(t *testing.T) {
		t.Parallel()

		manifests := renderHelmChart(
			t,
			"--set", "workflowCoordinator.enabled=true",
			"--set", "workflowCoordinator.claimPlaneURL=http://eshu-workflow-claim-plane:8080",
			"--set", "webhookSatellite.enabled=true",
			"--set", "webhookSatellite.intake.url=http://eshu-webhook-intake:8080",
			"--set", "webhookSatellite.intake.secretName=eshu-webhook-intake",
			"--set", "extractedApi.enabled=true",
		)
		for _, name := range []string{
			"eshu-api",
			"eshu-mcp-server",
			"eshu-resolution-engine",
			"eshu-workflow-coordinator",
			"eshu-webhook-satellite",
			"eshu-ingester",
			"eshu-extracted-api",
		} {
			pdb := requireHelmManifest(t, manifests, "PodDisruptionBudget", name)
			assertHelmPDBDrainSpec(t, pdb, 1)
		}
	})

	t.Run("component-extension-collector single worker", func(t *testing.T) {
		t.Parallel()

		valuesPath := writeComponentExtensionCollectorPDBValues(t, "", "")
		manifests := renderHelmChart(t, "-f", valuesPath)
		pdb := requireHelmManifest(t, manifests, "PodDisruptionBudget", "eshu-component-extension-collector")
		assertHelmPDBDrainSpec(t, pdb, 1)
		for _, each := range collectHelmPDBs(manifests) {
			assertHelmPDBDrainSpec(t, each, 1)
		}
	})

	t.Run("component activations", func(t *testing.T) {
		t.Parallel()

		manifests := renderComponentActivations(t, componentActivationsValues(pagerDutyActivationValues, jiraActivationValues))
		for _, name := range []string{"eshu-cx-pagerduty-a", "eshu-cx-jira-b"} {
			pdb := requireHelmManifest(t, manifests, "PodDisruptionBudget", name)
			assertHelmPDBDrainSpec(t, pdb, 1)
		}
		for _, each := range collectHelmPDBs(manifests) {
			assertHelmPDBDrainSpec(t, each, 1)
		}
	})
}

// TestHelmPDBMaxUnavailableOverrideAndValidation proves that the shared
// podDisruptionBudget.maxUnavailable value drives all non-extractedApi PDBs,
// leaves extractedApi.podDisruptionBudget independent, and fails closed on
// invalid schema inputs.
func TestHelmPDBMaxUnavailableOverrideAndValidation(t *testing.T) {
	t.Parallel()

	t.Run("override propagates to shared PDBs without altering extractedApi", func(t *testing.T) {
		t.Parallel()

		manifests := renderHelmChart(
			t,
			"--set", "podDisruptionBudget.maxUnavailable=2",
			"--set", "extractedApi.enabled=true",
		)
		for _, name := range []string{
			"eshu-api",
			"eshu-mcp-server",
			"eshu-resolution-engine",
			"eshu-ingester",
		} {
			pdb := requireHelmManifest(t, manifests, "PodDisruptionBudget", name)
			assertHelmPDBDrainSpec(t, pdb, 2)
		}
		extractedPDB := requireHelmManifest(t, manifests, "PodDisruptionBudget", "eshu-extracted-api")
		assertHelmPDBDrainSpec(t, extractedPDB, 1)
	})

	t.Run("override propagates to component activations", func(t *testing.T) {
		t.Parallel()

		valuesPath := writeComponentActivationValues(t, componentActivationsValues(pagerDutyActivationValues))
		manifests := renderHelmChart(
			t,
			"-f", valuesPath,
			"--set", "podDisruptionBudget.maxUnavailable=2",
		)
		pdb := requireHelmManifest(t, manifests, "PodDisruptionBudget", "eshu-cx-pagerduty-a")
		assertHelmPDBDrainSpec(t, pdb, 2)
	})

	t.Run("override propagates to optional collectors", func(t *testing.T) {
		t.Parallel()

		const lokiInstanceYAML = `  collectorInstances:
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
`
		valuesPath := writeComponentExtensionCollectorPDBValues(
			t,
			lokiInstanceYAML,
			`lokiCollector:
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
`+lokiInstanceYAML,
		)
		manifests := renderHelmChart(
			t,
			"-f", valuesPath,
			"--set", "podDisruptionBudget.maxUnavailable=2",
		)
		for _, name := range []string{
			"eshu-loki-collector",
			"eshu-component-extension-collector",
		} {
			pdb := requireHelmManifest(t, manifests, "PodDisruptionBudget", name)
			assertHelmPDBDrainSpec(t, pdb, 2)
		}
		for _, each := range collectHelmPDBs(manifests) {
			name := helmString(helmMap(each["metadata"])["name"])
			if name == "eshu-extracted-api" {
				assertHelmPDBDrainSpec(t, each, 1)
				continue
			}
			assertHelmPDBDrainSpec(t, each, 2)
		}
	})

	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"maxUnavailable zero", []string{"--set", "podDisruptionBudget.maxUnavailable=0"}, "schema"},
		{"maxUnavailable null", []string{"--set", "podDisruptionBudget.maxUnavailable=null"}, "schema"},
		{"podDisruptionBudget null", []string{"--set", "podDisruptionBudget=null"}, "schema"},
		{"minAvailable rejected", []string{"--set", "podDisruptionBudget.minAvailable=1"}, "schema"},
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

// TestHelmPDBTemplatesNeverEmitMinAvailable guards every PodDisruptionBudget
// block across helm/eshu/templates/ (including optional collector templates
// not enabled in default renders) so no PDB template can regress to
// minAvailable or omit unhealthyPodEvictionPolicy: AlwaysAllow.
func TestHelmPDBTemplatesNeverEmitMinAvailable(t *testing.T) {
	t.Parallel()

	templatesDir := filepath.Join(deployRepositoryRoot(t), "helm", "eshu", "templates")
	entries, err := os.ReadDir(templatesDir)
	if err != nil {
		t.Fatalf("read templates dir: %v", err)
	}

	totalPDBBlocks := 0
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".yaml") {
			continue
		}
		path := filepath.Join(templatesDir, entry.Name())
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", entry.Name(), err)
		}
		content := string(raw)
		if !strings.Contains(content, "kind: PodDisruptionBudget") {
			continue
		}

		// Split on YAML document separators so each PDB block in pdb.yaml is
		// checked individually using non-comment lines only.
		for idx, block := range strings.Split(content, "\n---") {
			var codeLines []string
			hasKindPDB := false
			for _, line := range strings.Split(block, "\n") {
				trimmed := strings.TrimSpace(line)
				if strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "{{/*") {
					continue
				}
				codeLine := trimmed
				if hashIdx := strings.Index(codeLine, "#"); hashIdx >= 0 {
					codeLine = strings.TrimSpace(codeLine[:hashIdx])
				}
				if codeLine == "" {
					continue
				}
				if codeLine == "kind: PodDisruptionBudget" {
					hasKindPDB = true
				}
				codeLines = append(codeLines, codeLine)
			}
			if !hasKindPDB {
				continue
			}
			totalPDBBlocks++
			var sawMaxUnavailable, hasEvictionPolicy bool
			for _, codeLine := range codeLines {
				if strings.HasPrefix(codeLine, "minAvailable:") {
					t.Errorf("%s block %d sets %q; use maxUnavailable instead", entry.Name(), idx, codeLine)
				}
				if val, ok := strings.CutPrefix(codeLine, "maxUnavailable:"); ok {
					sawMaxUnavailable = true
					val = strings.TrimSpace(val)
					if !isExpectedPDBMaxUnavailableExpr(entry.Name(), val) {
						t.Errorf("%s block %d sets maxUnavailable to %q; want template action referencing %s", entry.Name(), idx, val, expectedPDBMaxUnavailablePath(entry.Name()))
					}
				}
				if codeLine == "unhealthyPodEvictionPolicy: AlwaysAllow" {
					hasEvictionPolicy = true
				}
			}
			if !sawMaxUnavailable {
				t.Errorf("%s block %d missing non-comment maxUnavailable template action referencing %s", entry.Name(), idx, expectedPDBMaxUnavailablePath(entry.Name()))
			}
			if !hasEvictionPolicy {
				t.Errorf("%s block %d missing non-comment unhealthyPodEvictionPolicy: AlwaysAllow", entry.Name(), idx)
			}
		}
	}

	if totalPDBBlocks < 14 {
		t.Fatalf("checked %d PodDisruptionBudget template blocks, want at least 14", totalPDBBlocks)
	}
}
