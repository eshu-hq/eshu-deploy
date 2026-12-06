// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// TestHelmWebhookListenerRetired guards eshu-hq/eshu-deploy#36: the retired
// in-tree webhook-listener templates, helpers, values, schema properties, and
// rendered workloads must be absent from the chart while webhookSatellite
// remains intact.
func TestHelmWebhookListenerRetired(t *testing.T) {
	t.Parallel()

	root := deployRepositoryRoot(t)

	t.Run("templates contain zero webhook-listener files or references", func(t *testing.T) {
		t.Parallel()

		templatesDir := filepath.Join(root, "helm", "eshu", "templates")
		entries, err := os.ReadDir(templatesDir)
		if err != nil {
			t.Fatalf("read templates dir: %v", err)
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			name := entry.Name()
			lowerName := strings.ToLower(name)
			if strings.Contains(lowerName, "webhook-listener") ||
				strings.Contains(lowerName, "webhook_listener") ||
				strings.Contains(lowerName, "webhooklistener") {
				t.Errorf("retired webhook-listener template still exists: %s", name)
			}
			raw, err := os.ReadFile(filepath.Join(templatesDir, name))
			if err != nil {
				t.Fatalf("read template %s: %v", name, err)
			}
			content := string(raw)
			for _, token := range []string{"webhook-listener", "webhookListener", "webhook_listener"} {
				if strings.Contains(content, token) {
					t.Errorf("template %s still references retired %q", name, token)
				}
			}
		}
	})

	t.Run("values and values.schema.json omit webhookListener and keep webhookSatellite", func(t *testing.T) {
		t.Parallel()

		valuesRaw := readRepositoryFile(t, root, "helm/eshu/values.yaml")
		var values map[string]any
		if err := yaml.Unmarshal([]byte(valuesRaw), &values); err != nil {
			t.Fatalf("parse helm/eshu/values.yaml: %v", err)
		}
		if _, exists := values["webhookListener"]; exists {
			t.Errorf("helm/eshu/values.yaml still defines retired top-level key webhookListener")
		}
		if _, exists := values["webhookSatellite"]; !exists {
			t.Errorf("helm/eshu/values.yaml missing webhookSatellite")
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
		if _, exists := props["webhookListener"]; exists {
			t.Errorf("helm/eshu/values.schema.json properties still declares retired webhookListener")
		}
		if _, exists := props["webhookSatellite"]; !exists {
			t.Errorf("helm/eshu/values.schema.json properties missing webhookSatellite")
		}
		// Root values.schema.json intentionally keeps additionalProperties open
		// for undocumented chart roots (image, env, serviceAccount, nameOverride)
		// and --reuse-values upgrades; if additionalProperties: false is ever
		// adopted at root, passing webhookListener must also fail schema check.
		if additionalProps, hasAdditional := schema["additionalProperties"].(bool); hasAdditional && !additionalProps {
			output := renderHelmChartFailure(t, "--set", "webhookListener.enabled=true")
			if !strings.Contains(output, "schema") {
				t.Errorf("expected schema validation failure when webhookListener passed, got:\n%s", output)
			}
		}
	})

	t.Run("rendered manifests contain zero webhook-listener workloads", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name string
			args []string
		}{
			{name: "defaults", args: nil},
			{
				name: "prometheus enabled",
				args: []string{
					"--set", "observability.prometheus.enabled=true",
					"--set", "observability.prometheus.serviceMonitor.enabled=true",
				},
			},
			{
				name: "legacy webhookListener values supplied",
				args: []string{
					"--set", "webhookListener.enabled=true",
					"--set", "webhookListener.github.enabled=true",
					"--set", "webhookListener.github.secretName=eshu-github-webhook",
					"--set", "observability.prometheus.enabled=true",
					"--set", "observability.prometheus.serviceMonitor.enabled=true",
				},
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				manifests := renderHelmChart(t, tc.args...)
				for _, m := range manifests {
					kind := helmString(m["kind"])
					meta := helmMap(m["metadata"])
					name := helmString(meta["name"])
					if strings.Contains(name, "webhook-listener") {
						t.Errorf("rendered retired %s/%s", kind, name)
					}
					labels := helmMapToStrings(meta["labels"])
					if labels["app.kubernetes.io/component"] == "webhook-listener" {
						t.Errorf("rendered %s/%s with retired component label webhook-listener", kind, name)
					}
					if kind == "Deployment" {
						for _, c := range helmMapSlice(helmPodSpec(t, m)["containers"]) {
							if helmString(c["name"]) == "webhook-listener" {
								t.Errorf("Deployment/%s still has webhook-listener container", name)
							}
							if slices.Contains(helmStringSlice(c["command"]), "/usr/local/bin/eshu-webhook-listener") {
								t.Errorf("Deployment/%s still runs /usr/local/bin/eshu-webhook-listener", name)
							}
						}
					}
				}
			})
		}
	})
}

func TestObservabilityAssetsDoNotReferenceRetiredWebhookListener(t *testing.T) {
	t.Parallel()

	root := deployRepositoryRoot(t)
	for _, rel := range []string{
		"observability/alerts.yaml",
		"observability/prometheus-rule.yaml",
	} {
		content := readRepositoryFile(t, root, rel)
		if strings.Contains(content, "eshu-webhook-listener") {
			t.Errorf("%s still references retired eshu-webhook-listener", rel)
		}
	}
}
