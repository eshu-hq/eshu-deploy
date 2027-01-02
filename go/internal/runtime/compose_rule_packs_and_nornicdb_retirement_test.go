// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"os"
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

	// Verify demo and remote-e2e stacks now wire Neo4j as their graph backend.
	for _, rel := range []string{
		"docker-compose.demo.corpus.yaml",
		"docker-compose.remote-e2e.foundation.yaml",
	} {
		doc := readComposeDocument(t, rel)
		if _, ok := doc.Services["nornicdb"]; ok {
			t.Errorf("%s still declares nornicdb service", rel)
		}
		if _, ok := doc.Services["neo4j"]; !ok {
			t.Errorf("%s missing neo4j service after NornicDB retirement", rel)
		}
	}
}
