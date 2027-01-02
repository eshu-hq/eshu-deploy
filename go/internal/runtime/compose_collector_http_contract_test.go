// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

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

	reconcile := requireComposeService(t, doc, "collector-http-reconcile")
	if !strings.Contains(reconcile.Image, "@sha256:") {
		t.Fatalf("collector-http-reconcile image %q must be digest-pinned", reconcile.Image)
	}
	assertComposeEnv(t, reconcile, "COMPONENT_ID", "dev.eshu.collector.http")
	assertComposeEnv(t, reconcile, "COMPONENT_VERSION", "${ESHU_COLLECTOR_HTTP_COMPONENT_VERSION:-0.1.0}")
	assertComposeEnv(t, reconcile, "INSTANCE_ID", "${ESHU_COMPONENT_COLLECTOR_INSTANCE_ID:-collector-http}")
	assertComposeEnv(t, reconcile, "ESHU_COMPONENT_COLLECTOR_CLAIM_LEASE_TTL", "${ESHU_COMPONENT_COLLECTOR_CLAIM_LEASE_TTL:-5m}")
	assertComposeDependency(t, reconcile, "collector-http-seed")
	assertComposeDependency(t, reconcile, "collector-http-stage")
	assertComposeDependencyCondition(t, reconcile, "collector-http-seed", "service_completed_successfully")
	assertComposeDependencyCondition(t, reconcile, "collector-http-stage", "service_completed_successfully")
	reconcileEntrypoint, ok := reconcile.Entrypoint.([]any)
	if !ok || len(reconcileEntrypoint) < 4 {
		t.Fatalf("collector-http-reconcile entrypoint = %#v, want [/bin/sh -eu -c <script>]", reconcile.Entrypoint)
	}
	reconcileScript := fmt.Sprint(reconcileEntrypoint[3])
	for _, want := range []string{
		`eshu_cli="eshu-admin"`,
		`if ! command -v "$${eshu_cli}" >/dev/null 2>&1; then`,
		`eshu_cli="eshu"`,
		`"$${eshu_cli}" component grant "$${COMPONENT_ID}"`,
		`"$${eshu_cli}" component install "$${runtime}/manifest.yaml"`,
		`"$${eshu_cli}" component enable "$${COMPONENT_ID}"`,
		`--component-home "$${home}"`,
		`--version "$${COMPONENT_VERSION}"`,
		`--kind "$${kind}"`,
		`--schema-version 1.0.0`,
		`--scope http`,
		`--expires-in 720h`,
		"for kind in incident_routing.observed_pagerduty_service incident_routing.observed_pagerduty_integration; do",
	} {
		if !strings.Contains(reconcileScript, want) {
			t.Fatalf("collector-http-reconcile script missing %q:\n%s", want, reconcileScript)
		}
	}
	if strings.Index(reconcileScript, `"$${eshu_cli}" component grant`) > strings.Index(reconcileScript, `"$${eshu_cli}" component install`) {
		t.Fatal(`collector-http-reconcile must record grants before "${eshu_cli}" component install`)
	}
	assertComposeScriptContains(t, reconcile, "--claims")
	assertComposeScriptContains(t, reconcile, "api_token_env")
	if strings.Contains(fmt.Sprintf("%#v %#v", reconcile.Entrypoint, reconcile.Command), "ESHU_COLLECTOR_HTTP_API_TOKEN:-") {
		t.Fatal("collector-http-reconcile must write the api_token_env NAME, never interpolate the secret value")
	}

	worker := requireComposeService(t, doc, "component-extension-collector")
	assertComposeEnv(t, worker, "ESHU_COLLECTOR_PACK_PATH", "${ESHU_COLLECTOR_PACK_PATH:-/etc/eshu/collector-packs/pack.yaml}")
	assertComposeEnv(t, worker, "ESHU_COLLECTOR_PACK_DIGEST", "${ESHU_COLLECTOR_PACK_DIGEST:-}")
	assertComposeEnv(t, worker, "ESHU_COMPONENT_COLLECTOR_CLAIM_LEASE_TTL", "${ESHU_COMPONENT_COLLECTOR_CLAIM_LEASE_TTL:-5m}")
	assertComposeEnv(t, worker, "ESHU_COMPONENT_COLLECTOR_SCOPE_KIND", "${ESHU_COMPONENT_COLLECTOR_SCOPE_KIND:-http_api}")
	assertComposeEnv(t, worker, "ESHU_COLLECTOR_HTTP_API_TOKEN", "${ESHU_COLLECTOR_HTTP_API_TOKEN:-}")
	assertComposeDependency(t, worker, "collector-http-stage")
	assertComposeDependency(t, worker, "collector-http-reconcile")
	assertComposeDependencyCondition(t, worker, "collector-http-reconcile", "service_completed_successfully")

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

	runStage := func(src, dst, digest, cwd string) ([]byte, error) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "/bin/sh", "-eu", "-c", script)
		cmd.Dir = cwd
		cmd.Env = append(os.Environ(),
			"COLLECTOR_PACK_SOURCE="+src,
			"COLLECTOR_PACK_TARGET_DIR="+dst,
			"ESHU_COLLECTOR_PACK_DIGEST="+digest,
		)
		out, err := cmd.CombinedOutput()
		if ctx.Err() == context.DeadlineExceeded {
			t.Fatalf("collector-http-stage hung on src=%q dst=%q digest=%q:\n%s", src, dst, digest, out)
		}
		return out, err
	}

	if out, err := runStage(srcFile, dstDir, "", work); err != nil {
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
	if out, err := runStage(link, dstDir, "", work); err == nil {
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
	if out, err := runStage(filepath.Join(ancestor, "pack.yaml"), dstDir, "", work); err == nil {
		t.Fatalf("collector-http-stage accepted pack under ancestor symlink:\n%s", out)
	}

	if out, err := runStage("src/pack.yaml", dstDir, "", work); err == nil {
		t.Fatalf("collector-http-stage accepted relative pack path:\n%s", out)
	}

	realDst := filepath.Join(work, "real-dst")
	if err := os.MkdirAll(realDst, 0o755); err != nil {
		t.Fatalf("mkdir real-dst: %v", err)
	}
	dstLink := filepath.Join(work, "dst-link")
	if err := os.Symlink(realDst, dstLink); err != nil {
		t.Fatalf("symlink dst_dir: %v", err)
	}
	if out, err := runStage(srcFile, dstLink, "", work); err == nil {
		t.Fatalf("collector-http-stage accepted symlink dst_dir:\n%s", out)
	}

	validPin := "sha256:" + strings.Repeat("c", 64)
	if out, err := runStage(srcFile, dstDir, validPin, work); err != nil {
		t.Fatalf("collector-http-stage rejected canonical digest pin: %v\n%s", err, out)
	}
	for _, malformed := range []string{
		"sha256:NOTHEX",
		"sha256:" + strings.Repeat("a", 63),
		"sha256:" + strings.Repeat("A", 64),
		"sha256:" + strings.Repeat("a", 63) + "\n",
		"sha256:" + strings.Repeat("a", 31) + "\n" + strings.Repeat("a", 32),
	} {
		if out, err := runStage(srcFile, dstDir, malformed, work); err == nil {
			t.Fatalf("collector-http-stage accepted malformed digest %q:\n%s", malformed, out)
		}
	}
}

func TestComposeCollectorHTTPReconcileValidatesConfigInputs(t *testing.T) {
	t.Parallel()

	root := deployRepositoryRoot(t)
	raw := readRepositoryFile(t, root, "compose/fragments/docker-compose.collector-http.yaml")
	var doc composeDocument
	if err := yaml.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatalf("parse compose/fragments/docker-compose.collector-http.yaml: %v", err)
	}
	reconcile := requireComposeService(t, doc, "collector-http-reconcile")
	entrypoint, ok := reconcile.Entrypoint.([]any)
	if !ok || len(entrypoint) < 4 {
		t.Fatalf("collector-http-reconcile entrypoint = %#v, want [/bin/sh -eu -c <script>]", reconcile.Entrypoint)
	}
	script := strings.ReplaceAll(fmt.Sprint(entrypoint[3]), "$$", "$")

	work := t.TempDir()
	home := filepath.Join(work, "components")
	runtime := filepath.Join(home, "runtime", "collector-http")
	if err := os.MkdirAll(runtime, 0o755); err != nil {
		t.Fatalf("mkdir runtime: %v", err)
	}
	if err := os.WriteFile(filepath.Join(runtime, "collector"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("write collector stub: %v", err)
	}
	if err := os.WriteFile(filepath.Join(runtime, "manifest.yaml"), []byte("name: collector-http\n"), 0o644); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	binDir := filepath.Join(work, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatalf("mkdir bin: %v", err)
	}
	for _, name := range []string{"eshu-admin", "chown"} {
		stub := filepath.Join(binDir, name)
		if err := os.WriteFile(stub, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatalf("write %s stub: %v", name, err)
		}
	}

	runReconcile := func(t *testing.T, retry, ttl, digest string) (string, error) {
		t.Helper()
		configPath := filepath.Join(t.TempDir(), "collector-http.yaml")
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "/bin/sh", "-eu", "-c", script)
		cmd.Dir = work
		cmd.Env = append(os.Environ(),
			"PATH="+binDir+":"+os.Getenv("PATH"),
			"ESHU_COMPONENT_HOME="+home,
			"COMPONENT_ID=dev.eshu.collector.http",
			"COMPONENT_VERSION=0.1.0",
			"INSTANCE_ID=collector-http",
			"MODE=scheduled",
			"CONFIG_PATH="+configPath,
			"ALLOW_IDS=dev.eshu.collector.http",
			"ALLOW_PUBLISHERS=eshu-hq",
			"ESHU_COLLECTOR_PACK_DIGEST="+digest,
			"ESHU_COLLECTOR_HTTP_MAX_RETRY_AFTER_SECONDS="+retry,
			"ESHU_COMPONENT_COLLECTOR_CLAIM_LEASE_TTL="+ttl,
		)
		out, err := cmd.CombinedOutput()
		if ctx.Err() == context.DeadlineExceeded {
			t.Fatalf("collector-http-reconcile hung on retry=%q ttl=%q digest=%q:\n%s", retry, ttl, digest, out)
		}
		if err != nil {
			if _, statErr := os.Stat(configPath); statErr == nil {
				t.Fatalf("collector-http-reconcile wrote CONFIG_PATH on failure for retry=%q ttl=%q digest=%q:\n%s", retry, ttl, digest, out)
			} else if !os.IsNotExist(statErr) {
				t.Fatalf("stat reconcile config after failure: %v", statErr)
			}
			return string(out), err
		}
		body, readErr := os.ReadFile(configPath)
		if readErr != nil {
			t.Fatalf("read reconcile config: %v", readErr)
		}
		return string(body), nil
	}

	validDigest := "sha256:" + strings.Repeat("c", 64)
	body, err := runReconcile(t, "120", "5m", validDigest)
	if err != nil {
		t.Fatalf("collector-http-reconcile rejected valid retry/ttl/digest: %v\n%s", err, body)
	}
	if !strings.Contains(body, "max_retry_after_seconds: 120\n") {
		t.Fatalf("reconcile config missing max_retry_after_seconds: 120:\n%s", body)
	}
	if !strings.Contains(body, "pack_digest: "+validDigest+"\n") {
		t.Fatalf("reconcile config missing pack_digest:\n%s", body)
	}

	for _, tt := range []struct {
		name, retry, ttl, digest string
	}{
		{name: "newline injection in retry", retry: "120\n  injected_key: evil", ttl: "5m", digest: validDigest},
		{name: "zero retry", retry: "0", ttl: "5m", digest: validDigest},
		{name: "int64 overflow retry", retry: "9223372036854775808", ttl: "5m", digest: validDigest},
		{name: "21-digit retry overflow", retry: "999999999999999999999", ttl: "5m", digest: validDigest},
		{name: "retry equal to lease ttl", retry: "300", ttl: "5m", digest: validDigest},
		{name: "retry above lease ttl", retry: "400", ttl: "5m", digest: validDigest},
		{name: "invalid lease ttl", retry: "120", ttl: "5x", digest: validDigest},
		{name: "newline injection in pack digest", retry: "120", ttl: "5m", digest: validDigest + "\n  injected_key: evil"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if out, err := runReconcile(t, tt.retry, tt.ttl, tt.digest); err == nil {
				t.Fatalf("collector-http-reconcile accepted invalid input %s:\n%s", tt.name, out)
			}
		})
	}
}
