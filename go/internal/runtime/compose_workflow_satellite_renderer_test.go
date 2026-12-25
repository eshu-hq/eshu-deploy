// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestComposeWorkflowCoordinatorConfigRenderer executes the actual Python
// snippets embedded in workflow-coordinator-config across default, remote-e2e,
// and observability overlays to prove stringified configuration output,
// observability merge parity, and fail-closed error messages naming the
// offending env var on malformed input.
func TestComposeWorkflowCoordinatorConfigRenderer(t *testing.T) {
	t.Parallel()

	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not installed on PATH")
	}

	t.Run("single-env renderers validate shape and stringify configuration", func(t *testing.T) {
		t.Parallel()

		for _, file := range []string{"docker-compose.yaml", "docker-compose.neo4j.yml", "docker-compose.remote-e2e.runtime.yaml"} {
			doc := readComposeDocument(t, file)
			script := extractPythonEntrypointScript(t, requireComposeService(t, doc, "workflow-coordinator-config"))

			outPath := filepath.Join(t.TempDir(), "instances.json")
			input := `[{"instance_id":"a","configuration":{"k":"v"}},{"instance_id":"b","configuration":"already-str"}]`
			out, err := runWorkflowConfigSnippet(script, outPath, map[string]string{
				"ESHU_COLLECTOR_INSTANCES_JSON": input,
			})
			if err != nil {
				t.Fatalf("%s renderer failed on valid input: %v\n%s", file, err, out)
			}
			raw, err := os.ReadFile(outPath)
			if err != nil {
				t.Fatalf("read rendered instances.json: %v", err)
			}
			var decoded []struct {
				InstanceID    string `json:"instance_id"`
				Configuration string `json:"configuration"`
			}
			if err := json.Unmarshal(raw, &decoded); err != nil {
				t.Fatalf("%s rendered invalid JSON: %v\n%s", file, err, string(raw))
			}
			if len(decoded) != 2 || decoded[0].Configuration != `{"k":"v"}` || decoded[1].Configuration != "already-str" {
				t.Fatalf("%s rendered unexpected items: %+v", file, decoded)
			}

			for _, bad := range []string{"{not-json", `{"not":"a-list"}`, `["not-an-object"]`} {
				badOut, badErr := runWorkflowConfigSnippet(script, filepath.Join(t.TempDir(), "bad.json"), map[string]string{
					"ESHU_COLLECTOR_INSTANCES_JSON": bad,
				})
				if badErr == nil {
					t.Fatalf("%s renderer unexpectedly accepted %q", file, bad)
				}
				if !strings.Contains(badOut, "ESHU_COLLECTOR_INSTANCES_JSON") {
					t.Fatalf("%s renderer error %q does not name ESHU_COLLECTOR_INSTANCES_JSON", file, badOut)
				}
			}
		}
	})

	t.Run("observability overlay merge produces valid JSON with stringified configuration", func(t *testing.T) {
		t.Parallel()

		obsRawDoc := readComposeDocument(t, "docker-compose.remote-e2e.observability.yaml")
		script := extractPythonEntrypointScript(t, requireComposeService(t, obsRawDoc, "workflow-coordinator-config"))

		rendered := renderComposeConfig(t,
			"--env-file", ".env.remote-e2e.example",
			"-f", filepath.Join("compose", "docker-compose.remote-e2e.yaml"),
			"-f", filepath.Join("compose", "docker-compose.remote-e2e.observability.yaml"),
		)
		cfgEnv := rendered.Services["workflow-coordinator-config"].Environment

		outPath := filepath.Join(t.TempDir(), "instances.json")
		out, err := runWorkflowConfigSnippet(script, outPath, map[string]string{
			"ESHU_COLLECTOR_INSTANCES_JSON":               cfgEnv["ESHU_COLLECTOR_INSTANCES_JSON"],
			"ESHU_OBSERVABILITY_COLLECTOR_INSTANCES_JSON": cfgEnv["ESHU_OBSERVABILITY_COLLECTOR_INSTANCES_JSON"],
		})
		if err != nil {
			t.Fatalf("observability merge renderer failed: %v\n%s", err, out)
		}
		raw, err := os.ReadFile(outPath)
		if err != nil {
			t.Fatalf("read merged instances.json: %v", err)
		}
		var merged []struct {
			InstanceID    string `json:"instance_id"`
			Configuration string `json:"configuration"`
		}
		if err := json.Unmarshal(raw, &merged); err != nil {
			t.Fatalf("merged observability instances.json is invalid JSON: %v\n%s", err, string(raw))
		}
		seen := make(map[string]bool, len(merged))
		for _, item := range merged {
			seen[item.InstanceID] = true
			if !json.Valid([]byte(item.Configuration)) {
				t.Fatalf("instance %q has non-JSON stringified configuration: %q", item.InstanceID, item.Configuration)
			}
		}
		for _, wantID := range []string{
			"remote-e2e-git",
			"remote-e2e-vulnerability-intelligence",
			"remote-e2e-grafana",
			"remote-e2e-prometheus-mimir",
			"remote-e2e-loki",
			"remote-e2e-tempo",
		} {
			if !seen[wantID] {
				t.Fatalf("merged observability instances.json missing %q (got %d items)", wantID, len(merged))
			}
		}

		badOut, badErr := runWorkflowConfigSnippet(script, filepath.Join(t.TempDir(), "bad.json"), map[string]string{
			"ESHU_COLLECTOR_INSTANCES_JSON":               "[]",
			"ESHU_OBSERVABILITY_COLLECTOR_INSTANCES_JSON": "not-json",
		})
		if badErr == nil || !strings.Contains(badOut, "ESHU_OBSERVABILITY_COLLECTOR_INSTANCES_JSON") {
			t.Fatalf("observability renderer bad-input result: err=%v out=%q, want error naming ESHU_OBSERVABILITY_COLLECTOR_INSTANCES_JSON", badErr, badOut)
		}
	})
}

func extractPythonEntrypointScript(t *testing.T, svc composeService) string {
	t.Helper()

	parts, ok := svc.Entrypoint.([]any)
	if !ok || len(parts) < 3 {
		t.Fatalf("workflow-coordinator-config entrypoint = %#v, want [python3 -c <script>]", svc.Entrypoint)
	}
	return fmt.Sprint(parts[2])
}

func runWorkflowConfigSnippet(script, outPath string, envVars map[string]string) (string, error) {
	patched := strings.ReplaceAll(script, "/config/instances.json", outPath)
	cmd := exec.Command("python3", "-c", patched)
	env := []string{"PATH=" + os.Getenv("PATH")}
	for k, v := range envVars {
		env = append(env, k+"="+v)
	}
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	return string(out), err
}
