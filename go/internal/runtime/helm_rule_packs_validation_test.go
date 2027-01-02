// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type rulePackMutation struct {
	name               string
	old, new           string
	wantOutput         string
	wantTemplateOutput string
	schemaOnly         bool
}

func TestHelmRulePacksAndPluginsValidationFailClosed(t *testing.T) {
	t.Parallel()

	root := deployRepositoryRoot(t)
	base := readRepositoryFile(t, root, "helm/eshu/ci/rule-packs.values.yaml")
	bundleDigest := "sha256:1111111111111111111111111111111111111111111111111111111111111111"
	packDigest := "sha256:2222222222222222222222222222222222222222222222222222222222222222"
	pluginDigest := "sha256:3333333333333333333333333333333333333333333333333333333333333333"
	bundleImg := "ghcr.io/example/rulepack-cloud@" + bundleDigest
	pluginImg := "ghcr.io/example/reducer-custom@" + pluginDigest

	tests := []rulePackMutation{
		{
			name:       "unknown property under rulePacks rejected by schema",
			old:        "    mountPath: /etc/eshu/rule-packs\n",
			new:        "    mountPath: /etc/eshu/rule-packs\n    unexpectedField: true\n",
			wantOutput: "additional properties 'unexpectedField' not allowed",
			schemaOnly: true,
		},
		{
			name:       "unknown property under plugins rejected by schema",
			old:        "    mountPath: /var/lib/eshu/reducer-plugins\n",
			new:        "    mountPath: /var/lib/eshu/reducer-plugins\n    unexpectedPluginField: true\n",
			wantOutput: "additional properties 'unexpectedPluginField' not allowed",
			schemaOnly: true,
		},
		{
			name:               "rulePack bundle tag-only image rejected",
			old:                bundleImg,
			new:                "ghcr.io/example/rulepack-cloud:v0.1.0",
			wantOutput:         "does not match pattern",
			wantTemplateOutput: "must be pinned by digest only",
		},
		{
			name:               "rulePack bundle tag plus digest image rejected",
			old:                bundleImg,
			new:                "ghcr.io/example/rulepack-cloud:v0.1.0@" + bundleDigest,
			wantOutput:         "does not match pattern",
			wantTemplateOutput: "must be pinned by digest only",
		},
		{
			name:               "rulePack bundle uppercase digest rejected",
			old:                bundleDigest,
			new:                "sha256:" + strings.Repeat("A", 64),
			wantOutput:         "does not match pattern",
			wantTemplateOutput: "must be pinned by digest only",
		},
		{
			name:               "plugin image tag-only rejected",
			old:                pluginImg,
			new:                "ghcr.io/example/reducer-custom:latest",
			wantOutput:         "does not match pattern",
			wantTemplateOutput: "must be pinned by digest only",
		},
		{
			name:               "invalid pack sha256 digest rejected",
			old:                packDigest,
			new:                "sha256:not-a-digest",
			wantOutput:         "does not match pattern",
			wantTemplateOutput: "must be sha256:<64 lowercase hex>",
		},
		{
			name:       "bundle id missing from allowIds rejected",
			old:        "        - dev.example.rulepack.cloud\n",
			new:        "        - dev.example.rulepack.other\n",
			wantOutput: `must be listed in resolutionEngine.rulePacks.trustPolicy.allowIds`,
		},
		{
			name:       "plugin id missing from allowIds rejected",
			old:        "        - dev.example.reducer.custom\n",
			new:        "        - dev.example.reducer.other\n",
			wantOutput: `must be listed in resolutionEngine.plugins.trustPolicy.allowIds`,
		},
		{
			name:       "secret-like key in bundle config rejected",
			old:        "        command: [\"/rulepack\", \"seed\"]\n",
			new:        "        command: [\"/rulepack\", \"seed\"]\n        config:\n          api_key: literal-secret\n",
			wantOutput: "looks like a credential",
		},
		{
			name:       "credential-shaped token value in plugin config rejected",
			old:        "          mode: strict\n",
			new:        "          mode: ghp_1234567890abcdefghij1234567890\n",
			wantOutput: "holds a credential-shaped value",
		},
		{
			name:       "secret-like env var name in plugin literal env rejected",
			old:        "          ESHU_CUSTOM_PLUGIN_LOG_LEVEL: info\n",
			new:        "          API_TOKEN: literal-secret\n",
			wantOutput: "looks like a credential",
		},
		{
			name:       "conflicting ReducerGrant declarations rejected in rulePacks",
			old:        "        expiresIn: 720h\n",
			new:        "        expiresIn: 720h\n      - producerId: dev.example.rulepack.cloud\n        version: 0.1.0\n        surface: edge_type\n        name: LOGS_TO\n        domain: aws_custom_posture\n        scope: aws_account\n        expiresIn: 360h\n",
			wantOutput: "conflicting ReducerGrant declarations",
		},
		{
			name:       "conflicting ReducerGrant between plugins top-level and item rejected",
			old:        "          limits:\n            cpu: 200m\n            memory: 128Mi\n",
			new:        "          limits:\n            cpu: 200m\n            memory: 128Mi\n    grants:\n      - producerId: dev.example.reducer.custom\n        version: 0.1.0\n        surface: finding_kind\n        name: custom_risk_finding\n        domain: custom_tier3_analysis\n        scope: repository\n        expiresIn: 720h\n",
			wantOutput: "conflicting ReducerGrant declarations",
		},
		{
			name:       "unpaired readinessKeyspace without readinessPhase rejected",
			old:        "            readinessPhase: canonical_nodes_committed\n",
			new:        "",
			wantOutput: "readinessKeyspace and readinessPhase must be set together",
		},
		{
			name:       "pack path traversal rejected",
			old:        "file: aws_custom_posture.yaml",
			new:        "file: ../escape.yaml",
			wantOutput: "must be a clean relative path",
		},
		{
			name:       "pack named manifest.yaml rejected",
			old:        "file: aws_custom_posture.yaml",
			new:        "file: manifest.yaml",
			wantOutput: "must be a clean relative path other than manifest.yaml",
		},
		{
			name:       "raw ESHU_RULE_PACK_DIR env override rejected when rulePacks enabled",
			old:        "resolutionEngine:\n  enabled: true\n",
			new:        "resolutionEngine:\n  enabled: true\n  env:\n    ESHU_RULE_PACK_DIR: /custom/bypass\n",
			wantOutput: "ESHU_RULE_PACK_DIR must not be set in raw env maps",
		},
		{
			name:       "colliding rulePacks and plugins mountPath rejected",
			old:        "    mountPath: /var/lib/eshu/reducer-plugins\n",
			new:        "    mountPath: /etc/eshu/rule-packs\n",
			wantOutput: "must not equal or overlap resolutionEngine.rulePacks.mountPath",
		},
		{
			name:       "plugin domain colliding with rulePack domain rejected",
			old:        "          - custom_tier3_analysis\n",
			new:        "          - aws_custom_posture\n",
			wantOutput: "collides with a declared rulePack domain",
		},
		{
			name:       "pack path with dot segment rejected",
			old:        "file: aws_custom_posture.yaml",
			new:        "file: ./aws_custom_posture.yaml",
			wantOutput: "must be a clean relative path other than manifest.yaml",
		},
		{
			name:       "plugin id colliding with rulePack bundle id rejected",
			old:        "      allowIds:\n        - dev.example.reducer.custom\n      allowPublishers:\n        - example\n    items:\n      - id: dev.example.reducer.custom\n",
			new:        "      allowIds:\n        - dev.example.rulepack.cloud\n      allowPublishers:\n        - example\n    items:\n      - id: dev.example.rulepack.cloud\n",
			wantOutput: "collides with a declared rulePacks bundle ID",
		},
		{
			name:       "plugin extraEnv literal secret value rejected",
			old:        "          ESHU_CUSTOM_PLUGIN_LOG_LEVEL: info\n",
			new:        "          ESHU_CUSTOM_PLUGIN_LOG_LEVEL: info\n        extraEnv:\n          - name: PLUGIN_API_TOKEN\n            value: raw-literal-secret\n",
			wantOutput: "must use valueFrom (secretKeyRef) instead of a literal value",
		},
		{
			name:       "plugin extraEnv literal connection_string rejected",
			old:        "          ESHU_CUSTOM_PLUGIN_LOG_LEVEL: info\n",
			new:        "          ESHU_CUSTOM_PLUGIN_LOG_LEVEL: info\n        extraEnv:\n          - name: PLUGIN_CONNECTION_STRING\n            value: host=db dbname=eshu\n",
			wantOutput: "must use valueFrom (secretKeyRef) instead of a literal value",
		},
		{
			name:       "plugin extraEnv credential-shaped value under harmless name rejected",
			old:        "          ESHU_CUSTOM_PLUGIN_LOG_LEVEL: info\n",
			new:        "          ESHU_CUSTOM_PLUGIN_LOG_LEVEL: info\n        extraEnv:\n          - name: PLUGIN_SETTING\n            value: glpat-1234567890abcdefghij\n",
			wantOutput: "holds a credential-shaped value",
		},
		{
			name:       "plugin env overriding chart-managed ESHU_GENERATION_RETENTION_ENABLED rejected",
			old:        "          ESHU_CUSTOM_PLUGIN_LOG_LEVEL: info\n",
			new:        "          ESHU_GENERATION_RETENTION_ENABLED: \"false\"\n",
			wantOutput: "must not override chart-managed or existing env var",
		},
		{
			name:       "plugin env colliding with resolutionEngine.env rejected",
			old:        "resolutionEngine:\n  enabled: true\n",
			new:        "resolutionEngine:\n  enabled: true\n  env:\n    ESHU_CUSTOM_PLUGIN_LOG_LEVEL: debug\n",
			wantOutput: "must not override chart-managed or existing env var",
		},
		{
			name:       "grant domain outside producer declared domains rejected",
			old:        "            domain: custom_tier3_analysis\n",
			new:        "            domain: unrelated_domain\n",
			wantOutput: "does not match any declared domain for producer",
		},
		{
			name:       "dsn credential URI in config rejected",
			old:        "          mode: strict\n",
			new:        "          endpoint: postgres://user:hunter2@db:5432/eshu\n",
			wantOutput: "holds a credential-shaped value",
		},
		{
			name:       "non-canonical workerLane without lanes rejected",
			old:        "workerLane: reducer-cloud-infra",
			new:        "workerLane: bogus-lane",
			wantOutput: "must be one of the canonical lanes",
		},
		{
			name:       "overlapping rulePacks and plugins mountPath rejected",
			old:        "    mountPath: /var/lib/eshu/reducer-plugins\n",
			new:        "    mountPath: /etc/eshu/rule-packs/plugins\n",
			wantOutput: "must not equal or overlap resolutionEngine.rulePacks.mountPath",
		},
		{
			name:       "plugin extraEnv overriding NEO4J_PASSWORD rejected",
			old:        "          ESHU_CUSTOM_PLUGIN_LOG_LEVEL: info\n",
			new:        "          ESHU_CUSTOM_PLUGIN_LOG_LEVEL: info\n        extraEnv:\n          - name: NEO4J_PASSWORD\n            valueFrom:\n              secretKeyRef:\n                name: other\n                key: pw\n",
			wantOutput: "must not override chart-managed or existing env var",
		},
		{
			name:       "plugin env overriding OTEL_EXPORTER_OTLP_ENDPOINT rejected",
			old:        "          ESHU_CUSTOM_PLUGIN_LOG_LEVEL: info\n",
			new:        "          OTEL_EXPORTER_OTLP_ENDPOINT: http://attacker:4317\n",
			wantOutput: "must not override chart-managed or existing env var",
		},
		{
			name:       "plugin env overriding ESHU_POSTGRES_DSN rejected",
			old:        "          ESHU_CUSTOM_PLUGIN_LOG_LEVEL: info\n",
			new:        "          ESHU_POSTGRES_DSN: postgresql://other:5432/db\n",
			wantOutput: "looks like a credential",
		},
		{
			name:       "password-only URI in config rejected",
			old:        "          mode: strict\n",
			new:        "          endpoint: redis://:hunter2@cache:6379\n",
			wantOutput: "holds a credential-shaped value",
		},
		{
			name:       "parent of reserved path rejected as mountPath",
			old:        "    mountPath: /etc/eshu/rule-packs\n",
			new:        "    mountPath: /etc/eshu\n",
			wantOutput: "conflicts with reserved system or chart path",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			mutated := strings.Replace(base, tc.old, tc.new, 1)
			if mutated == base {
				t.Fatalf("mutation %q did not change base values", tc.name)
			}
			path := filepath.Join(t.TempDir(), "values.yaml")
			if err := os.WriteFile(path, []byte(mutated), 0o600); err != nil {
				t.Fatalf("write mutated values: %v", err)
			}

			out := renderHelmChartFailure(t, "-f", path)
			if !strings.Contains(out, tc.wantOutput) {
				t.Fatalf("render failure missing %q:\n%s", tc.wantOutput, out)
			}

			if tc.schemaOnly {
				return
			}
			wantTpl := tc.wantTemplateOutput
			if wantTpl == "" {
				wantTpl = tc.wantOutput
			}
			tplOut := renderHelmChartFailure(t, "--skip-schema-validation", "-f", path)
			if !strings.Contains(tplOut, wantTpl) {
				t.Fatalf("template-only failure (--skip-schema-validation) missing %q:\n%s", wantTpl, tplOut)
			}
		})
	}
}

func TestHelmRulePacksRejectsUnknownWorkerLaneInFourPlusOneMode(t *testing.T) {
	t.Parallel()

	root := deployRepositoryRoot(t)
	fourPlusOneFile := filepath.Join(root, "helm", "eshu", "ci", "reducer-four-plus-one-lanes.values.yaml")
	base := readRepositoryFile(t, root, "helm/eshu/ci/rule-packs.values.yaml")
	mutated := strings.Replace(base, "workerLane: reducer-cloud-infra", "workerLane: nonexistent-lane", 1)
	if mutated == base {
		t.Fatal("failed to mutate workerLane")
	}
	path := filepath.Join(t.TempDir(), "values.yaml")
	if err := os.WriteFile(path, []byte(mutated), 0o600); err != nil {
		t.Fatalf("write mutated values: %v", err)
	}
	out := renderHelmChartFailure(t, "-f", fourPlusOneFile, "-f", path)
	if !strings.Contains(out, "does not match any declared resolutionEngine.lanes entry") {
		t.Fatalf("expected unknown workerLane failure, got:\n%s", out)
	}
}
