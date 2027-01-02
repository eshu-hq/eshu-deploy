// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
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

	tests := []struct {
		name, old, new, want string
	}{
		{
			name: "directory ConfigMap mount without subPath",
			old:  packMount,
			new:  "        - name: collector-http-pack\n          mountPath: /var/lib/eshu/collector-packs\n          readOnly: true",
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
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			output := renderHelmChartFailure(t, "-f", mutateCollectorPackValues(t, tt.old, tt.new))
			if !strings.Contains(output, tt.want) {
				t.Fatalf("helm template error = %q, want it to contain %q", output, tt.want)
			}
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
		output := renderHelmChartFailure(t, "-f", writeCollectorPackValues(t, values))
		if !strings.Contains(output, "pack_digest") {
			t.Fatalf("helm template error = %q, want it to contain %q", output, "pack_digest")
		}
	})
}

func TestComposeCollectorHTTPFragmentStagesRegularPackFile(t *testing.T) {
	t.Parallel()

	root := deployRepositoryRoot(t)
	raw := readRepositoryFile(t, root, "compose/fragments/docker-compose.collector-http.yaml")
	var doc composeDocument
	if err := yaml.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatalf("parse compose/fragments/docker-compose.collector-http.yaml: %v", err)
	}

	seed := requireComposeService(t, doc, "collector-http-seed")
	if seed.Image != collectorHTTPImage {
		t.Fatalf("collector-http-seed image = %q, want digest-pinned collector-http", seed.Image)
	}

	stage := requireComposeService(t, doc, "collector-http-stage")
	if !strings.Contains(stage.Image, "@sha256:") {
		t.Fatalf("collector-http-stage image %q must be digest-pinned", stage.Image)
	}
	assertComposeScriptContains(t, stage, "openat(O_NOFOLLOW)")
	assertComposeScriptContains(t, stage, "test ! -L")
	assertComposeScriptContains(t, stage, "collectorpack.Pack.Digest()")

	worker := requireComposeService(t, doc, "component-extension-collector")
	assertComposeEnv(t, worker, "ESHU_COLLECTOR_PACK_PATH", "${ESHU_COLLECTOR_PACK_PATH:-/etc/eshu/collector-packs/pack.yaml}")
	assertComposeEnv(t, worker, "ESHU_COLLECTOR_PACK_DIGEST", "${ESHU_COLLECTOR_PACK_DIGEST:-}")
	assertComposeEnv(t, worker, "ESHU_COMPONENT_COLLECTOR_CLAIM_LEASE_TTL", "${ESHU_COMPONENT_COLLECTOR_CLAIM_LEASE_TTL:-5m}")
	assertComposeEnv(t, worker, "ESHU_COLLECTOR_HTTP_API_TOKEN", "${ESHU_COLLECTOR_HTTP_API_TOKEN:-}")
	assertComposeDependency(t, worker, "collector-http-stage")

	foundRO := false
	for _, rawVol := range worker.Volumes {
		m, ok := rawVol.(map[string]any)
		if !ok {
			continue
		}
		if m["source"] == "eshu_collector_http_pack" && m["read_only"] == true {
			foundRO = true
		}
	}
	if !foundRO {
		t.Fatalf("component-extension-collector must mount eshu_collector_http_pack read_only=true, got %#v", worker.Volumes)
	}

	if !strings.Contains(raw, "ESHU_COLLECTOR_HTTP_API_TOKEN: ${ESHU_COLLECTOR_HTTP_API_TOKEN:-}") {
		t.Fatal("compose fragment must take the API token from the environment, never a hardcoded value")
	}
	lower := strings.ToLower(raw)
	for _, leak := range []string{"ghp_", "password:", "bearer "} {
		if strings.Contains(lower, leak) {
			t.Fatalf("compose fragment contains hardcoded secret marker %q", leak)
		}
	}

	entrypoint, ok := stage.Entrypoint.([]any)
	if !ok || len(entrypoint) < 4 {
		t.Fatalf("collector-http-stage entrypoint = %#v, want [/bin/sh -eu -c <script>]", stage.Entrypoint)
	}
	script := strings.ReplaceAll(fmt.Sprint(entrypoint[3]), "$$", "$")

	work := t.TempDir()
	srcDir := filepath.Join(work, "src")
	dstDir := filepath.Join(work, "dst")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatalf("mkdir src: %v", err)
	}
	packBody := "api_version: collector-pack/v1\n"
	srcFile := filepath.Join(srcDir, "pack.yaml")
	if err := os.WriteFile(srcFile, []byte(packBody), 0o644); err != nil {
		t.Fatalf("write pack.yaml: %v", err)
	}

	runStage := func(src, dst, digest string) ([]byte, error) {
		cmd := exec.Command("/bin/sh", "-eu", "-c", script)
		cmd.Env = append(os.Environ(),
			"COLLECTOR_PACK_SOURCE="+src,
			"COLLECTOR_PACK_TARGET_DIR="+dst,
			"ESHU_COLLECTOR_PACK_DIGEST="+digest,
		)
		return cmd.CombinedOutput()
	}

	if out, err := runStage(srcFile, dstDir, ""); err != nil {
		t.Fatalf("collector-http-stage failed on regular pack file: %v\n%s", err, out)
	}
	info, err := os.Lstat(filepath.Join(dstDir, "pack.yaml"))
	if err != nil {
		t.Fatalf("lstat staged pack: %v", err)
	}
	if !info.Mode().IsRegular() {
		t.Fatalf("staged pack mode = %v, want regular file", info.Mode())
	}
	got, err := os.ReadFile(filepath.Join(dstDir, "pack.yaml"))
	if err != nil || string(got) != packBody {
		t.Fatalf("staged pack = %q (err=%v), want %q", got, err, packBody)
	}

	link := filepath.Join(srcDir, "pack-link.yaml")
	if err := os.Symlink(srcFile, link); err != nil {
		t.Fatalf("symlink pack: %v", err)
	}
	if out, err := runStage(link, dstDir, ""); err == nil {
		t.Fatalf("collector-http-stage accepted symlink pack:\n%s", out)
	}

	realDir := filepath.Join(work, "real-src")
	if err := os.MkdirAll(realDir, 0o755); err != nil {
		t.Fatalf("mkdir real-src: %v", err)
	}
	if err := os.WriteFile(filepath.Join(realDir, "pack.yaml"), []byte(packBody), 0o644); err != nil {
		t.Fatalf("write real pack.yaml: %v", err)
	}
	ancestor := filepath.Join(work, "ancestor-link")
	if err := os.Symlink(realDir, ancestor); err != nil {
		t.Fatalf("symlink ancestor: %v", err)
	}
	if out, err := runStage(filepath.Join(ancestor, "pack.yaml"), dstDir, ""); err == nil {
		t.Fatalf("collector-http-stage accepted pack under ancestor symlink:\n%s", out)
	}

	validPin := "sha256:" + strings.Repeat("c", 64)
	if out, err := runStage(srcFile, dstDir, validPin); err != nil {
		t.Fatalf("collector-http-stage rejected canonical digest pin: %v\n%s", err, out)
	}
	for _, malformed := range []string{"sha256:NOTHEX", "sha256:" + strings.Repeat("a", 63), "sha256:" + strings.Repeat("A", 64)} {
		if out, err := runStage(srcFile, dstDir, malformed); err == nil {
			t.Fatalf("collector-http-stage accepted malformed digest %q:\n%s", malformed, out)
		}
	}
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
