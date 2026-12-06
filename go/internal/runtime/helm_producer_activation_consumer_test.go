// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHelmProducerActivationConsumerDisabledByDefault(t *testing.T) {
	t.Parallel()

	t.Run("single deployment", func(t *testing.T) {
		t.Parallel()

		manifests := renderHelmChart(t)
		dep := requireHelmManifest(t, manifests, "Deployment", "eshu-resolution-engine")
		container := requireHelmContainer(t, dep, "resolution-engine")
		assertUniqueHelmLiteralEnv(t, container, "ESHU_PRODUCER_ACTIVATION_CONSUMER_ENABLED", "false")
	})

	t.Run("legacy custom lanes", func(t *testing.T) {
		t.Parallel()

		valuesPath := writeLegacyReducerLaneValues(t, false)
		manifests := renderHelmChart(t, "-f", valuesPath)
		for _, deployName := range []string{
			"eshu-resolution-engine-code-graph",
			"eshu-resolution-engine-cloud-drift",
		} {
			dep := requireHelmManifest(t, manifests, "Deployment", deployName)
			container := requireHelmContainer(t, dep, "resolution-engine")
			assertUniqueHelmLiteralEnv(t, container, "ESHU_PRODUCER_ACTIVATION_CONSUMER_ENABLED", "false")
		}
	})

	t.Run("four plus one lanes", func(t *testing.T) {
		t.Parallel()

		manifests := renderHelmChart(t, "-f", fourPlusOneValuesPath(t))
		for _, deployName := range []string{
			"eshu-resolution-engine-reducer-vuln-impact",
			"eshu-resolution-engine-reducer-code-search",
			"eshu-resolution-engine-reducer-cloud-infra",
			"eshu-resolution-engine-reducer-correlation",
			"eshu-resolution-engine-maintenance",
		} {
			dep := requireHelmManifest(t, manifests, "Deployment", deployName)
			container := requireHelmContainer(t, dep, "resolution-engine")
			assertUniqueHelmLiteralEnv(t, container, "ESHU_PRODUCER_ACTIVATION_CONSUMER_ENABLED", "false")
		}
	})
}

func TestHelmProducerActivationConsumerEnabled(t *testing.T) {
	t.Parallel()

	t.Run("single deployment", func(t *testing.T) {
		t.Parallel()

		manifests := renderHelmChart(
			t,
			"--set", "resolutionEngine.producerActivationConsumerEnabled=true",
		)
		dep := requireHelmManifest(t, manifests, "Deployment", "eshu-resolution-engine")
		container := requireHelmContainer(t, dep, "resolution-engine")
		assertUniqueHelmLiteralEnv(t, container, "ESHU_PRODUCER_ACTIVATION_CONSUMER_ENABLED", "true")
	})

	t.Run("legacy custom lanes", func(t *testing.T) {
		t.Parallel()

		valuesPath := writeLegacyReducerLaneValues(t, true)
		manifests := renderHelmChart(t, "-f", valuesPath)
		for _, deployName := range []string{
			"eshu-resolution-engine-code-graph",
			"eshu-resolution-engine-cloud-drift",
		} {
			dep := requireHelmManifest(t, manifests, "Deployment", deployName)
			container := requireHelmContainer(t, dep, "resolution-engine")
			assertUniqueHelmLiteralEnv(t, container, "ESHU_PRODUCER_ACTIVATION_CONSUMER_ENABLED", "true")
		}
	})

	t.Run("four plus one lanes isolates consumer to maintenance deployment", func(t *testing.T) {
		t.Parallel()

		manifests := renderHelmChart(
			t,
			"-f", fourPlusOneValuesPath(t),
			"--set", "resolutionEngine.producerActivationConsumerEnabled=true",
		)
		for _, workerDeploy := range []string{
			"eshu-resolution-engine-reducer-vuln-impact",
			"eshu-resolution-engine-reducer-code-search",
			"eshu-resolution-engine-reducer-cloud-infra",
			"eshu-resolution-engine-reducer-correlation",
		} {
			dep := requireHelmManifest(t, manifests, "Deployment", workerDeploy)
			container := requireHelmContainer(t, dep, "resolution-engine")
			assertUniqueHelmLiteralEnv(t, container, "ESHU_PRODUCER_ACTIVATION_CONSUMER_ENABLED", "false")
		}

		maintDep := requireHelmManifest(t, manifests, "Deployment", "eshu-resolution-engine-maintenance")
		maintContainer := requireHelmContainer(t, maintDep, "resolution-engine")
		assertUniqueHelmLiteralEnv(t, maintContainer, "ESHU_PRODUCER_ACTIVATION_CONSUMER_ENABLED", "true")
	})
}

func TestHelmProducerActivationConsumerRejectsInvalidConfigs(t *testing.T) {
	t.Parallel()

	fourPlusOne := fourPlusOneValuesPath(t)

	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{
			name: "non-boolean value rejected by schema",
			args: []string{"--set-string", "resolutionEngine.producerActivationConsumerEnabled=yes"},
			want: "boolean",
		},
		{
			name: "global env override rejected",
			args: []string{"--set-string", "env.ESHU_PRODUCER_ACTIVATION_CONSUMER_ENABLED=true"},
			want: "env.ESHU_PRODUCER_ACTIVATION_CONSUMER_ENABLED cannot be set",
		},
		{
			name: "resolutionEngine env override rejected",
			args: []string{"--set-string", "resolutionEngine.env.ESHU_PRODUCER_ACTIVATION_CONSUMER_ENABLED=true"},
			want: "resolutionEngine.env.ESHU_PRODUCER_ACTIVATION_CONSUMER_ENABLED cannot be set",
		},
		{
			name: "worker lane env override rejected",
			args: []string{
				"-f", fourPlusOne,
				"--set-string", "resolutionEngine.lanes[0].env.ESHU_PRODUCER_ACTIVATION_CONSUMER_ENABLED=true",
			},
			want: "ESHU_PRODUCER_ACTIVATION_CONSUMER_ENABLED cannot be set",
		},
		{
			name: "maintenance env override rejected",
			args: []string{
				"-f", fourPlusOne,
				"--set-string", "resolutionEngine.maintenance.env.ESHU_PRODUCER_ACTIVATION_CONSUMER_ENABLED=true",
			},
			want: "resolutionEngine.maintenance.env.ESHU_PRODUCER_ACTIVATION_CONSUMER_ENABLED cannot be set",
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

func writeLegacyReducerLaneValues(t *testing.T, enabled bool) string {
	t.Helper()

	flag := "false"
	if enabled {
		flag = "true"
	}
	valuesPath := filepath.Join(t.TempDir(), "legacy-reducer-lanes.yaml")
	values := []byte(`
contentStore:
  dsn: postgresql://eshu:secret@postgres:5432/eshu
neo4j:
  auth:
    secretName: ""
resolutionEngine:
  enabled: true
  producerActivationConsumerEnabled: ` + flag + `
  lanes:
    - name: code-graph
      domains:
        - sql_relationship_materialization
    - name: cloud-drift
      domains:
        - aws_cloud_runtime_drift
`)
	if err := os.WriteFile(valuesPath, values, 0o600); err != nil {
		t.Fatalf("write legacy reducer lane values: %v", err)
	}
	return valuesPath
}
