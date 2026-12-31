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

func TestHelmDefaultsRenderWithSafeGraphBackend(t *testing.T) {
	t.Parallel()

	manifests := renderDefaultHelmChart(t)
	deployment := requireHelmManifest(t, manifests, "Deployment", "eshu-extracted-api")
	container := requireHelmContainer(t, deployment, "extracted-api")
	env := helmEnvByName(container)
	for key, want := range map[string]string{
		"ESHU_GRAPH_BACKEND": "neo4j",
		"DEFAULT_DATABASE":   "neo4j",
		"NEO4J_DATABASE":     "neo4j",
	} {
		assertHelmLiteralEnv(t, env, key, want)
	}
}

func TestHelmNornicDBTemplatesAndValuesRemoved(t *testing.T) {
	t.Parallel()

	root := deployRepositoryRoot(t)
	for _, removed := range []string{
		"helm/eshu/templates/deployment-nornicdb.yaml",
		"helm/eshu/templates/service-nornicdb.yaml",
		"helm/eshu/templates/pvc-nornicdb.yaml",
	} {
		if _, err := os.Stat(filepath.Join(root, removed)); !os.IsNotExist(err) {
			t.Errorf("removed NornicDB template still exists: %s", removed)
		}
	}

	var values map[string]any
	if err := yaml.Unmarshal([]byte(readRepositoryFile(t, root, "helm/eshu/values.yaml")), &values); err != nil {
		t.Fatalf("parse helm/eshu/values.yaml: %v", err)
	}
	if _, exists := values["nornicdb"]; exists {
		t.Error("helm/eshu/values.yaml still defines unsupported nornicdb block")
	}

	var schema map[string]any
	if err := json.Unmarshal([]byte(readRepositoryFile(t, root, "helm/eshu/values.schema.json")), &schema); err != nil {
		t.Fatalf("parse helm/eshu/values.schema.json: %v", err)
	}
	props, ok := schema["properties"].(map[string]any)
	if !ok {
		t.Fatalf("values.schema.json properties type = %T, want object", schema["properties"])
	}
	if _, exists := props["nornicdb"]; exists {
		t.Error("helm/eshu/values.schema.json still declares unsupported nornicdb property")
	}
}

func TestHelmTemplatesStayUnderAgentLineCap(t *testing.T) {
	t.Parallel()

	for _, path := range []string{
		"helm/eshu/templates/_data_plane_helpers.tpl",
		"helm/eshu/templates/_helpers.tpl",
		"helm/eshu/templates/_validation_core.tpl",
		"helm/eshu/templates/validate.yaml",
	} {
		lines := countRepositoryFileLines(t, path)
		if lines > 500 {
			t.Fatalf("%s has %d lines, want <= 500", path, lines)
		}
	}
}

func TestHelmNornicDBRejectedFailClosed(t *testing.T) {
	t.Parallel()

	laneValuesPath := filepath.Join(t.TempDir(), "resolution-lane-nornicdb.yaml")
	laneValues := []byte(`
env:
  ESHU_GRAPH_BACKEND: neo4j
resolutionEngine:
  enabled: true
  env:
    ESHU_GRAPH_BACKEND: neo4j
  lanes:
    - name: provenance
      domains:
        - provenance_materialization
      env:
        ESHU_GRAPH_BACKEND: nornicdb
`)
	if err := os.WriteFile(laneValuesPath, laneValues, 0o600); err != nil {
		t.Fatalf("write resolution lane values: %v", err)
	}

	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{
			name: "nornicdb.enabled=true rejected",
			args: []string{"--set", "nornicdb.enabled=true"},
			want: "nornicdb.enabled=true is not supported for deployment",
		},
		{
			name: "non-map nornicdb rejected",
			args: []string{"--set", "nornicdb=true"},
			want: "nornicdb is not supported for deployment",
		},
		{
			name: "global ESHU_GRAPH_BACKEND=nornicdb rejected",
			args: []string{"--set", "env.ESHU_GRAPH_BACKEND=nornicdb"},
			want: "ESHU_GRAPH_BACKEND=nornicdb is not supported for deployment",
		},
		{
			name: "resolutionEngine ESHU_GRAPH_BACKEND=nornicdb rejected",
			args: []string{"--set", "resolutionEngine.env.ESHU_GRAPH_BACKEND=nornicdb"},
			want: "ESHU_GRAPH_BACKEND=nornicdb is not supported for deployment",
		},
		{
			name: "resolutionEngine lane ESHU_GRAPH_BACKEND=nornicdb rejected",
			args: []string{"-f", laneValuesPath},
			want: "ESHU_GRAPH_BACKEND=nornicdb is not supported for deployment",
		},
		{
			name: "extractedApi ESHU_GRAPH_BACKEND=nornicdb rejected",
			args: []string{"--set", "extractedApi.env.ESHU_GRAPH_BACKEND=nornicdb"},
			want: "ESHU_GRAPH_BACKEND=nornicdb is not supported for deployment",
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

func TestHelmLegacyDisabledNornicDBValuesRenderCleanlyWithNeo4j(t *testing.T) {
	t.Parallel()

	manifests := renderHelmChart(
		t,
		"--set", "nornicdb.enabled=false",
		"--set", "env.ESHU_GRAPH_BACKEND=neo4j",
	)
	for _, m := range manifests {
		name := helmString(helmMap(m["metadata"])["name"])
		if strings.Contains(name, "nornicdb") {
			t.Fatalf("unexpected NornicDB manifest rendered: %s/%s", m["kind"], name)
		}
	}
}
