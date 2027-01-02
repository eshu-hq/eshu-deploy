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

func TestComposeBaseResolutionEngineSupportsOptInRulePackDir(t *testing.T) {
	t.Parallel()

	doc := readComposeDocument(t, "docker-compose.yaml")
	re := requireComposeService(t, doc, "resolution-engine")
	assertComposeEnv(t, re, "ESHU_RULE_PACK_DIR", "${ESHU_RULE_PACK_DIR:-}")
}

func TestComposeRulePacksFragmentStagesNonSymlinkFilesReadOnly(t *testing.T) {
	t.Parallel()

	root := deployRepositoryRoot(t)
	raw := readRepositoryFile(t, root, "compose/fragments/docker-compose.rule-packs.yaml")
	var doc composeDocument
	if err := yaml.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatalf("parse compose/fragments/docker-compose.rule-packs.yaml: %v", err)
	}

	stage := requireComposeService(t, doc, "rule-packs-stage")
	if !strings.Contains(stage.Image, "@sha256:") {
		t.Fatalf("rule-packs-stage image %q must be digest-pinned", stage.Image)
	}
	if stage.User != "0:0" {
		t.Fatalf("rule-packs-stage user = %q, want 0:0 so it can initialize root-owned named volume", stage.User)
	}
	assertComposeScriptContains(t, stage, "refusing symlink")
	assertComposeScriptContains(t, stage, "manifest.yaml")

	re := requireComposeService(t, doc, "resolution-engine")
	assertComposeEnv(t, re, "ESHU_RULE_PACK_DIR", "${ESHU_RULE_PACK_DIR:-/etc/eshu/rule-packs}")
	assertComposeDependency(t, re, "rule-packs-stage")

	foundRO := false
	for _, rawVol := range re.Volumes {
		m, ok := rawVol.(map[string]any)
		if !ok {
			continue
		}
		if m["source"] == "eshu_rule_packs" && m["read_only"] == true {
			foundRO = true
		}
	}
	if !foundRO {
		t.Fatalf("resolution-engine rule-packs fragment must mount eshu_rule_packs read_only=true, got %#v", re.Volumes)
	}

	// Extract and execute the Compose entrypoint script directly to prove
	// nested subdirectories, os.OpenRoot regular-file semantics, symlink
	// rejection (including dotfiles), and atomic preservation on failure.
	entrypoint, ok := stage.Entrypoint.([]any)
	if !ok || len(entrypoint) < 4 {
		t.Fatalf("rule-packs-stage entrypoint = %#v, want [/bin/sh -eu -c <script>]", stage.Entrypoint)
	}
	script := strings.ReplaceAll(fmt.Sprint(entrypoint[3]), "$$", "$")

	work := t.TempDir()
	srcDir := filepath.Join(work, "src")
	dstDir := filepath.Join(work, "dst")
	if err := os.MkdirAll(filepath.Join(srcDir, "aaa"), 0o755); err != nil {
		t.Fatalf("mkdir src/aaa: %v", err)
	}
	wantFiles := map[string]string{
		"manifest.yaml":   "api_version: rule-pack-manifest/v1\npacks: []\n",
		"aaa/nested.yaml": "api_version: correlation-pack/v1\nname: nested\n",
		"zzz.yaml":        "api_version: correlation-pack/v1\nname: root_sibling\n",
	}
	for rel, content := range wantFiles {
		if err := os.WriteFile(filepath.Join(srcDir, rel), []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}

	runStage := func(src, dst string) ([]byte, error) {
		cmd := exec.Command("/bin/sh", "-eu", "-c", script)
		cmd.Env = append(os.Environ(),
			"RULE_PACKS_SOURCE_DIR="+src,
			"RULE_PACKS_TARGET_DIR="+dst,
		)
		return cmd.CombinedOutput()
	}

	if out, err := runStage(srcDir, dstDir); err != nil {
		t.Fatalf("rule-packs-stage failed on valid nested tree: %v\n%s", err, out)
	}
	openRoot, err := os.OpenRoot(dstDir)
	if err != nil {
		t.Fatalf("os.OpenRoot(%s): %v", dstDir, err)
	}
	defer func() { _ = openRoot.Close() }()
	for rel, want := range wantFiles {
		info, statErr := openRoot.Lstat(rel)
		if statErr != nil {
			t.Fatalf("openRoot.Lstat(%s): %v", rel, statErr)
		}
		if !info.Mode().IsRegular() {
			t.Fatalf("staged %s mode = %v, want regular file", rel, info.Mode())
		}
		got, readErr := os.ReadFile(filepath.Join(dstDir, rel))
		if readErr != nil || string(got) != want {
			t.Fatalf("staged %s = %q (err=%v), want %q", rel, got, readErr, want)
		}
	}

	// Negative case 1: hidden dotfile symlink must fail closed AND leave the
	// previously staged target directory untouched (validated before wipe).
	badDotSrc := filepath.Join(work, "bad-dot-src")
	if err := os.MkdirAll(badDotSrc, 0o755); err != nil {
		t.Fatalf("mkdir bad-dot-src: %v", err)
	}
	if err := os.WriteFile(filepath.Join(badDotSrc, "manifest.yaml"), []byte(wantFiles["manifest.yaml"]), 0o644); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	if err := os.Symlink("/etc/hosts", filepath.Join(badDotSrc, ".hidden-link")); err != nil {
		t.Fatalf("symlink .hidden-link: %v", err)
	}
	if out, err := runStage(badDotSrc, dstDir); err == nil {
		t.Fatalf("rule-packs-stage accepted hidden dotfile symlink:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(dstDir, "zzz.yaml")); err != nil {
		t.Fatalf("failed stage wiped previously staged zzz.yaml: %v", err)
	}

	// Negative case 2: missing manifest.yaml fails closed.
	noManifestSrc := filepath.Join(work, "no-manifest")
	if err := os.MkdirAll(noManifestSrc, 0o755); err != nil {
		t.Fatalf("mkdir no-manifest: %v", err)
	}
	if out, err := runStage(noManifestSrc, dstDir); err == nil {
		t.Fatalf("rule-packs-stage accepted missing manifest.yaml:\n%s", out)
	}
}

func TestComposeLiveNornicDBOverlaysRetiredAndRemoved(t *testing.T) {
	t.Parallel()

	root := deployRepositoryRoot(t)
	removedFile := filepath.Join(root, "compose", "docker-compose.live-backend-nornicdb.yml")
	if _, err := os.Stat(removedFile); !os.IsNotExist(err) {
		t.Fatalf("retired NornicDB compose overlay still exists: %s", removedFile)
	}

	checkedFiles := []string{
		"compose/docker-compose.demo.corpus.yaml",
		"compose/docker-compose.demo.runtime.yaml",
		"compose/docker-compose.remote-e2e.foundation.yaml",
		"compose/docker-compose.remote-e2e.observability.yaml",
		"compose/docker-compose.remote-e2e.runtime.yaml",
		"compose/docker-compose.neo4j.yml",
		"helm/eshu/values.yaml",
	}
	for _, rel := range checkedFiles {
		body := strings.ToLower(readRepositoryFile(t, root, rel))
		if strings.Contains(body, "nornic") {
			t.Errorf("%s still contains retired NornicDB reference", rel)
		}
	}

	// Verify demo and remote-e2e stacks now wire Neo4j as their graph backend,
	// and that demo's Neo4j healthcheck uses the same ESHU_DEMO_NEO4J_PASSWORD
	// variable as NEO4J_AUTH.
	for _, rel := range []string{
		"docker-compose.demo.corpus.yaml",
		"docker-compose.remote-e2e.foundation.yaml",
	} {
		doc := readComposeDocument(t, rel)
		if _, ok := doc.Services["nornicdb"]; ok {
			t.Errorf("%s still declares nornicdb service", rel)
		}
		neo4jSvc, ok := doc.Services["neo4j"]
		if !ok {
			t.Errorf("%s missing neo4j service after NornicDB retirement", rel)
			continue
		}
		if rel == "docker-compose.demo.corpus.yaml" {
			assertComposeEnv(t, neo4jSvc, "NEO4J_AUTH", "neo4j/${ESHU_DEMO_NEO4J_PASSWORD:-change-me}")
			hcText := fmt.Sprint(neo4jSvc.Healthcheck["test"])
			if !strings.Contains(hcText, "${ESHU_DEMO_NEO4J_PASSWORD:-change-me}") {
				t.Errorf("demo neo4j healthcheck %q must use ESHU_DEMO_NEO4J_PASSWORD matching NEO4J_AUTH", hcText)
			}
		}
	}
}
