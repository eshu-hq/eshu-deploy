// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	collectorHTTPImage  = "ghcr.io/eshu-hq/eshu-collector-http@sha256:a93ca0d1043a0033d811e68a3b709bdd30877f4e41f6ce13cd283dec0ad52f7f"
	collectorPackDigest = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	collectorPackPath   = "/var/lib/eshu/collector-packs/pack.yaml"
)

func collectorPackValuesPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(deployRepositoryRoot(t), "helm", "eshu", "ci", "collector-pack.values.yaml")
}

func collectorPackValues(t *testing.T) string {
	t.Helper()
	return readRepositoryFile(t, deployRepositoryRoot(t), "helm/eshu/ci/collector-pack.values.yaml")
}

func writeCollectorPackValues(t *testing.T, values string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "collector-pack.values.yaml")
	if err := os.WriteFile(path, []byte(values), 0o600); err != nil {
		t.Fatalf("write collector-pack values: %v", err)
	}
	return path
}

func mutateCollectorPackValues(t *testing.T, old, new string) string {
	t.Helper()
	base := collectorPackValues(t)
	if !strings.Contains(base, old) {
		t.Fatalf("fragment %q not found in collector-pack values", old)
	}
	mutated := strings.Replace(base, old, new, 1)
	if mutated == base {
		t.Fatalf("mutation %q -> %q did not change values", old, new)
	}
	return writeCollectorPackValues(t, mutated)
}

// assertHelmCollectorPackRejected requires both schema-on and template-only
// renders to fail with want, matching the activations validation contract.
func assertHelmCollectorPackRejected(t *testing.T, valuesPath, want string) {
	t.Helper()
	for _, extra := range [][]string{nil, {"--skip-schema-validation"}} {
		args := append(append([]string{}, extra...), "-f", valuesPath)
		output := renderHelmChartFailure(t, args...)
		if !strings.Contains(output, want) {
			t.Fatalf("helm template %v error = %q, want it to contain %q", extra, output, want)
		}
	}
}

func TestHelmCollectorPackFixtureRendersBothStagingModes(t *testing.T) {
	t.Parallel()

	manifests := renderHelmChart(t, "-f", collectorPackValuesPath(t))
	packDep := requireHelmManifest(t, manifests, "Deployment", "eshu-cx-http-pack")
	bundleDep := requireHelmManifest(t, manifests, "Deployment", "eshu-cx-http-bundle")

	packContainer := requireHelmContainer(t, packDep, "component-extension-collector")
	packEnv := helmEnvByName(packContainer)
	assertHelmLiteralEnv(t, packEnv, "ESHU_COLLECTOR_PACK_PATH", collectorPackPath)
	assertHelmLiteralEnv(t, packEnv, "ESHU_COLLECTOR_PACK_DIGEST", collectorPackDigest)
	assertHelmLiteralEnv(t, packEnv, "ESHU_COMPONENT_COLLECTOR_CLAIM_LEASE_TTL", "5m")
	assertHelmSecretEnv(t, packEnv, "HTTP_API_TOKEN", "collector-http-credentials", "api-token")
	assertHelmReadOnlyVolumeMount(t, packContainer, "collector-http-pack", collectorPackPath)

	var packMount map[string]any
	for _, mount := range helmMapSlice(packContainer["volumeMounts"]) {
		if helmString(mount["name"]) == "collector-http-pack" {
			packMount = mount
		}
	}
	if packMount == nil {
		t.Fatal("http-pack missing collector-http-pack volume mount")
	}
	if helmString(packMount["subPath"]) != "pack.yaml" {
		t.Fatalf("http-pack subPath = %#v, want pack.yaml", packMount["subPath"])
	}

	packPod := helmPodSpec(t, packDep)
	packVol := requireHelmNamedVolume(t, packPod, "collector-http-pack")
	if helmString(helmMap(packVol["configMap"])["name"]) != "eshu-collector-http-pack" {
		t.Fatalf("http-pack volume = %#v, want ConfigMap eshu-collector-http-pack", packVol)
	}
	assertCollectorHTTPSeedCommand(t, packDep, "http-pack")

	bundleContainer := requireHelmContainer(t, bundleDep, "component-extension-collector")
	bundleEnv := helmEnvByName(bundleContainer)
	assertHelmLiteralEnv(t, bundleEnv, "ESHU_COMPONENT_COLLECTOR_CLAIM_LEASE_TTL", "5m")
	assertHelmSecretEnv(t, bundleEnv, "HTTP_BUNDLE_API_TOKEN", "collector-http-bundle-credentials", "api-token")
	for _, mount := range helmMapSlice(bundleContainer["volumeMounts"]) {
		if helmString(mount["name"]) == "collector-http-pack" {
			t.Fatal("http-bundle unexpectedly mounted a ConfigMap pack volume")
		}
	}
	assertCollectorHTTPSeedCommand(t, bundleDep, "http-bundle")
	assertCollectorHTTPComponentID(t, bundleDep, "http-bundle")
	assertCollectorHTTPComponentID(t, packDep, "http-pack")
	assertCollectorHTTPReconcileGrants(t, packDep, "http-pack")
	assertCollectorHTTPReconcileGrants(t, bundleDep, "http-bundle")

	config := helmMap(requireHelmManifest(t, manifests, "ConfigMap", "eshu-component-activations")["data"])
	for _, key := range []string{"http-pack.yaml", "http-bundle.yaml"} {
		body := helmString(config[key])
		for _, leak := range []string{"collector-http-credentials", "api-token", "HTTP_API_TOKEN=", "ghp_"} {
			if strings.Contains(body, leak) {
				t.Fatalf("%s holds credential material %q:\n%s", key, leak, body)
			}
		}
	}
	if !strings.Contains(helmString(config["http-pack.yaml"]), "pack_digest: "+collectorPackDigest) {
		t.Fatalf("http-pack activation config missing pack_digest:\n%s", config["http-pack.yaml"])
	}
}

func TestHelmCollectorPackRejectsUnsafeStagingAndSecrets(t *testing.T) {
	t.Parallel()

	packMount := "        - name: collector-http-pack\n          mountPath: /var/lib/eshu/collector-packs/pack.yaml\n          subPath: pack.yaml\n          readOnly: true"
	tokenEnv := "        - name: HTTP_API_TOKEN\n          valueFrom:\n            secretKeyRef:\n              name: collector-http-credentials\n              key: api-token"
	packPathEnv := "        - name: ESHU_COLLECTOR_PACK_PATH\n          value: /var/lib/eshu/collector-packs/pack.yaml"
	packDigestCfg := "        pack_digest: " + collectorPackDigest
	packDigestEnv := "        - name: ESHU_COLLECTOR_PACK_DIGEST\n          value: " + collectorPackDigest
	directoryMount := "        - name: collector-http-pack\n          mountPath: /var/lib/eshu/collector-packs\n          readOnly: true"

	tests := []struct {
		name, old, new, want string
	}{
		{
			name: "directory ConfigMap mount without subPath",
			old:  packMount,
			new:  directoryMount,
			want: "openat(O_NOFOLLOW)",
		},
		{
			name: "malformed pack digest",
			old:  collectorPackDigest,
			new:  "sha256:NOTAVALIDDIGEST",
			want: "sha256:[a-f0-9]{64}",
		},
		{
			name: "plaintext secret in activation config",
			old:  "        api_token_env: HTTP_API_TOKEN\n",
			new:  "        api_token: abc123\n",
			want: "looks like a credential",
		},
		{
			name: "plaintext secret in process env",
			old:  "        args: [\"--sdk-stdio\"]\n",
			new:  "        args: [\"--sdk-stdio\"]\n        env: [\"HTTP_API_TOKEN=abc123\"]\n",
			want: "process.env entry",
		},
		{
			name: "plaintext credential extraEnv value",
			old:  tokenEnv,
			new:  "        - name: HTTP_API_TOKEN\n          value: abc123",
			want: "secretKeyRef",
		},
		{
			name: "claimLeaseTTL equal to max_retry_after_seconds",
			old:  "      claimLeaseTTL: \"5m\"\n      heartbeatInterval: \"30s\"\n      extraEnv:\n        - name: ESHU_COLLECTOR_PACK_PATH",
			new:  "      claimLeaseTTL: \"120s\"\n      heartbeatInterval: \"30s\"\n      extraEnv:\n        - name: ESHU_COLLECTOR_PACK_PATH",
			want: "max_retry_after_seconds",
		},
		{
			name: "claimLeaseTTL less than max_retry_after_seconds",
			old:  "      claimLeaseTTL: \"5m\"\n      heartbeatInterval: \"30s\"\n      extraEnv:\n        - name: ESHU_COLLECTOR_PACK_PATH",
			new:  "      claimLeaseTTL: \"60s\"\n      heartbeatInterval: \"30s\"\n      extraEnv:\n        - name: ESHU_COLLECTOR_PACK_PATH",
			want: "max_retry_after_seconds",
		},
		{
			name: "non-positive max_retry_after_seconds",
			old:  "        max_retry_after_seconds: 120\n",
			new:  "        max_retry_after_seconds: 0\n",
			want: "max_retry_after_seconds",
		},
		{
			name: "plaintext secret in activation.env",
			old:  "      extraEnv:\n        - name: ESHU_COLLECTOR_PACK_PATH",
			new:  "      env:\n        HTTP_API_TOKEN: abc123\n      extraEnv:\n        - name: ESHU_COLLECTOR_PACK_PATH",
			want: "secretKeyRef",
		},
		{
			name: "token-shaped value in activation.env",
			old:  "      extraEnv:\n        - name: ESHU_COLLECTOR_PACK_PATH",
			new:  "      env:\n        COLLECTOR_NOTE: ghp_abcdefghijklmnopqrstuv\n      extraEnv:\n        - name: ESHU_COLLECTOR_PACK_PATH",
			want: "secretKeyRef",
		},
		{
			name: "plaintext secret in componentExtensionCollector.env",
			old:  "  pollInterval: 13s\n  activations:",
			new:  "  pollInterval: 13s\n  env:\n    HTTP_API_TOKEN: abc123\n  activations:",
			want: "secretKeyRef",
		},
		{
			name: "single-dash -pack with directory ConfigMap mount",
			old:  "        args: [\"--sdk-stdio\"]\n      config:\n        api_token_env: HTTP_API_TOKEN\n        pack_digest:",
			new:  "        args: [\"--sdk-stdio\", \"-pack\", \"/var/lib/eshu/collector-packs/pack.yaml\"]\n      config:\n        api_token_env: HTTP_API_TOKEN\n        pack_digest:",
			want: "openat(O_NOFOLLOW)",
		},
		{
			name: "projected ConfigMap volume without subPath",
			old:  "        - name: collector-http-pack\n          configMap:\n            name: eshu-collector-http-pack",
			new:  "        - name: collector-http-pack\n          projected:\n            sources:\n              - configMap:\n                  name: eshu-collector-http-pack",
			want: "openat(O_NOFOLLOW)",
		},
		{
			name: "leading-space ESHU_COLLECTOR_PACK_PATH",
			old:  packPathEnv,
			new:  "        - name: ESHU_COLLECTOR_PACK_PATH\n          value: \" /var/lib/eshu/collector-packs/pack.yaml\"",
			want: "openat(O_NOFOLLOW)",
		},
		{
			name: "repeated slash in pack mountPath",
			old:  packMount,
			new:  "        - name: collector-http-pack\n          mountPath: /var/lib/eshu/collector-packs//pack.yaml\n          readOnly: true",
			want: "openat(O_NOFOLLOW)",
		},
		{
			name: "whitespace-only secretKeyRef.name",
			old:  tokenEnv,
			new:  "        - name: HTTP_API_TOKEN\n          valueFrom:\n            secretKeyRef:\n              name: \" \"\n              key: api-token",
			want: "secretKeyRef",
		},
		{
			name: "dotdot pack path with directory ConfigMap mount",
			old:  packPathEnv,
			new:  "        - name: ESHU_COLLECTOR_PACK_PATH\n          value: /var/lib/eshu/other/../collector-packs/pack.yaml",
			want: "openat(O_NOFOLLOW)",
		},
		{
			name: "dot mountPath with directory ConfigMap mount",
			old:  packMount,
			new:  "        - name: collector-http-pack\n          mountPath: /var/lib/eshu/collector-packs/.\n          readOnly: true",
			want: "openat(O_NOFOLLOW)",
		},
		{
			name: "valueFrom ESHU_COLLECTOR_PACK_PATH",
			old:  packPathEnv,
			new:  "        - name: ESHU_COLLECTOR_PACK_PATH\n          valueFrom:\n            configMapKeyRef:\n              name: eshu-collector-http-pack\n              key: path",
			want: "must be a literal value",
		},
		{
			name: "valueFrom ESHU_COLLECTOR_PACK_DIGEST",
			old:  packDigestEnv,
			new:  "        - name: ESHU_COLLECTOR_PACK_DIGEST\n          valueFrom:\n            configMapKeyRef:\n              name: eshu-collector-http-pack\n              key: digest",
			want: "must be a literal sha256:<64 hex> value",
		},
	}

	for _, tc := range []struct{ label, raw string }{
		{"leading space", `" ` + collectorPackDigest + `"`},
		{"trailing space", `"` + collectorPackDigest + ` "`},
		{"newline suffix", `"` + collectorPackDigest + `\n"`},
		{"whitespace only", `"   "`},
		{"newline only", `"\n"`},
	} {
		tests = append(tests,
			struct{ name, old, new, want string }{
				name: tc.label + " in config.pack_digest",
				old:  packDigestCfg,
				new:  "        pack_digest: " + tc.raw,
				want: "sha256:[a-f0-9]{64}",
			},
			struct{ name, old, new, want string }{
				name: tc.label + " in ESHU_COLLECTOR_PACK_DIGEST",
				old:  packDigestEnv,
				new:  "        - name: ESHU_COLLECTOR_PACK_DIGEST\n          value: " + tc.raw,
				want: "sha256:[a-f0-9]{64}",
			},
		)
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			valuesPath := mutateCollectorPackValues(t, tt.old, tt.new)
			switch tt.name {
			case "single-dash -pack with directory ConfigMap mount":
				values := collectorPackValues(t)
				values = strings.Replace(values, tt.old, tt.new, 1)
				values = strings.Replace(values, packPathEnv+"\n", "", 1)
				values = strings.Replace(values, packMount, directoryMount, 1)
				valuesPath = writeCollectorPackValues(t, values)
			case "projected ConfigMap volume without subPath",
				"leading-space ESHU_COLLECTOR_PACK_PATH",
				"dotdot pack path with directory ConfigMap mount":
				values := collectorPackValues(t)
				values = strings.Replace(values, tt.old, tt.new, 1)
				values = strings.Replace(values, packMount, directoryMount, 1)
				valuesPath = writeCollectorPackValues(t, values)
			}
			assertHelmCollectorPackRejected(t, valuesPath, tt.want)
		})
	}

	t.Run("subPath pack mount missing digest", func(t *testing.T) {
		t.Parallel()
		values := collectorPackValues(t)
		values = strings.ReplaceAll(values, "        pack_digest: "+collectorPackDigest+"\n", "")
		values = strings.ReplaceAll(values, "        - name: ESHU_COLLECTOR_PACK_DIGEST\n          value: "+collectorPackDigest+"\n", "")
		if strings.Contains(values, collectorPackDigest) {
			t.Fatal("digest pin still present after stripping pack_digest and ESHU_COLLECTOR_PACK_DIGEST")
		}
		assertHelmCollectorPackRejected(t, writeCollectorPackValues(t, values), "pack_digest")
	})

	t.Run("activation.env pack path covers directory ConfigMap mount", func(t *testing.T) {
		t.Parallel()
		values := collectorPackValues(t)
		values = strings.Replace(values, packPathEnv+"\n", "", 1)
		values = strings.Replace(values, "      extraEnv:\n", "      env:\n        ESHU_COLLECTOR_PACK_PATH: "+collectorPackPath+"\n      extraEnv:\n", 1)
		values = strings.Replace(values, packMount, directoryMount, 1)
		assertHelmCollectorPackRejected(t, writeCollectorPackValues(t, values), "openat(O_NOFOLLOW)")
	})

	t.Run("activation.env malformed pack digest", func(t *testing.T) {
		t.Parallel()
		values := collectorPackValues(t)
		values = strings.ReplaceAll(values, "        pack_digest: "+collectorPackDigest+"\n", "")
		values = strings.Replace(values, "        - name: ESHU_COLLECTOR_PACK_DIGEST\n          value: "+collectorPackDigest+"\n", "", 1)
		values = strings.Replace(values, "      extraEnv:\n", "      env:\n        ESHU_COLLECTOR_PACK_DIGEST: sha256:NOTAVALIDDIGEST\n      extraEnv:\n", 1)
		assertHelmCollectorPackRejected(t, writeCollectorPackValues(t, values), "sha256:[a-f0-9]{64}")
	})

	t.Run("componentExtensionCollector.env pack path covers directory ConfigMap mount", func(t *testing.T) {
		t.Parallel()
		values := collectorPackValues(t)
		values = strings.Replace(values, packPathEnv+"\n", "", 1)
		values = strings.Replace(values, "  pollInterval: 13s\n  activations:", "  pollInterval: 13s\n  env:\n    ESHU_COLLECTOR_PACK_PATH: "+collectorPackPath+"\n  activations:", 1)
		values = strings.Replace(values, packMount, directoryMount, 1)
		assertHelmCollectorPackRejected(t, writeCollectorPackValues(t, values), "openat(O_NOFOLLOW)")
	})

	t.Run("componentExtensionCollector.env malformed pack digest", func(t *testing.T) {
		t.Parallel()
		values := collectorPackValues(t)
		values = strings.ReplaceAll(values, "        pack_digest: "+collectorPackDigest+"\n", "")
		values = strings.ReplaceAll(values, "        - name: ESHU_COLLECTOR_PACK_DIGEST\n          value: "+collectorPackDigest+"\n", "")
		values = strings.Replace(values, "  pollInterval: 13s\n  activations:", "  pollInterval: 13s\n  env:\n    ESHU_COLLECTOR_PACK_DIGEST: sha256:NOTAVALIDDIGEST\n  activations:", 1)
		assertHelmCollectorPackRejected(t, writeCollectorPackValues(t, values), "sha256:[a-f0-9]{64}")
	})

	t.Run("componentExtensionCollector.env overridden by extraEnv pack path covers directory ConfigMap mount", func(t *testing.T) {
		t.Parallel()
		values := collectorPackValues(t)
		values = strings.Replace(values, "  pollInterval: 13s\n  activations:", "  pollInterval: 13s\n  env:\n    ESHU_COLLECTOR_PACK_PATH: /safe/bundled/pack.yaml\n  activations:", 1)
		values = strings.Replace(values, packMount, directoryMount, 1)
		assertHelmCollectorPackRejected(t, writeCollectorPackValues(t, values), "openat(O_NOFOLLOW)")
	})

	t.Run("activation.env overridden by extraEnv pack path covers directory ConfigMap mount", func(t *testing.T) {
		t.Parallel()
		values := collectorPackValues(t)
		values = strings.Replace(values, "      extraEnv:\n        - name: ESHU_COLLECTOR_PACK_PATH", "      env:\n        ESHU_COLLECTOR_PACK_PATH: /safe/bundled/pack.yaml\n      extraEnv:\n        - name: ESHU_COLLECTOR_PACK_PATH", 1)
		values = strings.Replace(values, packMount, directoryMount, 1)
		assertHelmCollectorPackRejected(t, writeCollectorPackValues(t, values), "openat(O_NOFOLLOW)")
	})

	t.Run("valueFrom extraEnv pack path shadows literal activation.env", func(t *testing.T) {
		t.Parallel()
		values := collectorPackValues(t)
		values = strings.Replace(values, packPathEnv, "        - name: ESHU_COLLECTOR_PACK_PATH\n          valueFrom:\n            configMapKeyRef:\n              name: eshu-collector-http-pack\n              key: path", 1)
		values = strings.Replace(values, "      extraEnv:\n", "      env:\n        ESHU_COLLECTOR_PACK_PATH: /safe/bundled/pack.yaml\n      extraEnv:\n", 1)
		assertHelmCollectorPackRejected(t, writeCollectorPackValues(t, values), "must be a literal value")
	})

	t.Run("subPath pack mount empty string digest treated as unset", func(t *testing.T) {
		t.Parallel()
		values := collectorPackValues(t)
		values = strings.Replace(values, packDigestCfg, `        pack_digest: ""`, 1)
		values = strings.Replace(values, packDigestEnv, "        - name: ESHU_COLLECTOR_PACK_DIGEST\n          value: \"\"", 1)
		assertHelmCollectorPackRejected(t, writeCollectorPackValues(t, values), "requires a sha256 pack_digest pin")
	})

	t.Run("bundled pack allows empty string digest", func(t *testing.T) {
		t.Parallel()
		values := collectorPackValues(t)
		values = strings.Replace(values, "        api_token_env: HTTP_BUNDLE_API_TOKEN\n", "        api_token_env: HTTP_BUNDLE_API_TOKEN\n        pack_digest: \"\"\n", 1)
		valuesPath := writeCollectorPackValues(t, values)
		renderHelmChart(t, "-f", valuesPath)
		renderHelmChart(t, "--skip-schema-validation", "-f", valuesPath)
	})

	t.Run("top-level env pack path covers directory ConfigMap mount", func(t *testing.T) {
		t.Parallel()
		values := collectorPackValues(t)
		values = strings.Replace(values, packPathEnv+"\n", "", 1)
		values = strings.Replace(values, "contentStore:\n", "env:\n  ESHU_COLLECTOR_PACK_PATH: "+collectorPackPath+"\ncontentStore:\n", 1)
		values = strings.Replace(values, packMount, directoryMount, 1)
		assertHelmCollectorPackRejected(t, writeCollectorPackValues(t, values), "openat(O_NOFOLLOW)")
	})
}

func assertCollectorHTTPSeedCommand(t *testing.T, dep helmManifest, instanceID string) {
	t.Helper()
	name := "seed-" + instanceID
	var seed map[string]any
	for _, container := range helmMapSlice(helmPodSpec(t, dep)["initContainers"]) {
		if helmString(container["name"]) == name {
			seed = container
			break
		}
	}
	if seed == nil {
		t.Fatalf("missing initContainer %s", name)
	}
	if helmString(seed["image"]) != collectorHTTPImage {
		t.Fatalf("%s image = %q, want digest-pinned collector-http", name, seed["image"])
	}
	cmd := helmStringSlice(seed["command"])
	want := []string{"/eshu-collector-http", "seed", "--dest"}
	if len(cmd) < len(want) || cmd[0] != want[0] || cmd[1] != want[1] || cmd[2] != want[2] {
		t.Fatalf("%s command = %#v, want prefix %v", name, cmd, want)
	}
}

func assertCollectorHTTPReconcileGrants(t *testing.T, dep helmManifest, instanceID string) {
	t.Helper()
	name := "reconcile-" + instanceID
	for _, container := range helmMapSlice(helmPodSpec(t, dep)["initContainers"]) {
		if helmString(container["name"]) != name {
			continue
		}
		script := strings.Join(helmStringSlice(container["command"]), " ")
		for _, want := range []string{
			`eshu_cli="eshu-admin"`,
			`"${eshu_cli}" component grant "${COMPONENT_ID}"`,
			`"${eshu_cli}" component install "${runtime}/manifest.yaml"`,
			`"${eshu_cli}" component enable "${COMPONENT_ID}"`,
			`--component-home "${ESHU_COMPONENT_HOME}"`,
			`--version "${COMPONENT_VERSION}"`,
			`--kind 'incident_routing.observed_pagerduty_service' --schema-version '1.0.0' --scope 'http' --expires-in '720h'`,
			`--kind 'incident_routing.observed_pagerduty_integration' --schema-version '1.0.0' --scope 'http' --expires-in '720h'`,
		} {
			if !strings.Contains(script, want) {
				t.Fatalf("%s script missing %q:\n%s", name, want, script)
			}
		}
		if strings.Index(script, `"${eshu_cli}" component grant`) > strings.Index(script, `"${eshu_cli}" component install`) {
			t.Fatalf(`%s must record grants before "${eshu_cli}" component install`, name)
		}
		return
	}
	t.Fatalf("missing initContainer %s", name)
}

func assertCollectorHTTPComponentID(t *testing.T, dep helmManifest, instanceID string) {
	t.Helper()
	name := "reconcile-" + instanceID
	for _, container := range helmMapSlice(helmPodSpec(t, dep)["initContainers"]) {
		if helmString(container["name"]) != name {
			continue
		}
		env := helmEnvByName(container)
		assertHelmLiteralEnv(t, env, "COMPONENT_ID", "dev.eshu.collector.http")
		allow := helmString(env["ALLOW_IDS"]["value"])
		if strings.Contains(allow, "dev.eshu.collector.http.example") {
			t.Fatalf("%s ALLOW_IDS = %q, still lists unused example component id", name, allow)
		}
		return
	}
	t.Fatalf("missing initContainer %s", name)
}
