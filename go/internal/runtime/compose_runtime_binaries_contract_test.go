// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

type composeBinaryCheckDoc struct {
	Services map[string]composeBinaryCheckService `yaml:"services"`
}

type composeBinaryCheckService struct {
	Image      string `yaml:"image"`
	Build      any    `yaml:"build"`
	Command    any    `yaml:"command"`
	Entrypoint any    `yaml:"entrypoint"`
}

var composeUsrLocalBinEshuRE = regexp.MustCompile(`/usr/local/bin/(eshu(?:-[a-z0-9-]+)?)`)

// TestComposeRuntimeBinariesAllowlist guards eshu-hq/eshu-deploy#111: every
// Compose service targeting ghcr.io/eshu-hq/eshu (via image or root Dockerfile
// build) across all maintained stacks and fragments must invoke only binaries
// in the 14-binary Dockerfile allowlist.
func TestComposeRuntimeBinariesAllowlist(t *testing.T) {
	t.Parallel()

	root := deployRepositoryRoot(t)

	renderedStacks := []struct {
		name string
		args []string
	}{
		{
			name: "default",
			args: []string{"--profile", "*", "-f", "compose/docker-compose.yaml"},
		},
		{
			name: "neo4j",
			args: []string{"--profile", "*", "-f", "compose/docker-compose.neo4j.yml"},
		},
		{
			name: "e2e",
			args: []string{"--profile", "*", "-f", "compose/docker-compose.e2e.yaml"},
		},
		{
			name: "remote-e2e-full",
			args: []string{
				"--env-file", ".env.remote-e2e.example",
				"--profile", "*",
				"-f", "compose/docker-compose.remote-e2e.yaml",
				"-f", "compose/docker-compose.remote-e2e.observability.yaml",
				"-f", "compose/docker-compose.remote-e2e.pprof.yaml",
				"-f", "compose/docker-compose.remote-e2e.observability.pprof.yaml",
			},
		},
		{
			name: "tier2-tfstate",
			args: []string{
				"--profile", "*",
				"-f", "compose/docker-compose.yaml",
				"-f", "compose/docker-compose.tier2-tfstate.yaml",
			},
		},
		{
			name: "tier2-tfstate-v25",
			args: []string{
				"--profile", "*",
				"-f", "compose/docker-compose.yaml",
				"-f", "compose/docker-compose.tier2-tfstate-v25.yaml",
			},
		},
	}

	for _, tc := range renderedStacks {
		t.Run("rendered/"+tc.name, func(t *testing.T) {
			t.Parallel()

			doc := renderComposeBinaryDoc(t, root, tc.args...)
			assertComposeDocUsesAllowlistedEshuBinaries(t, tc.name, doc)
		})
	}

	rawFiles := []string{
		"compose/docker-compose.demo.runtime.yaml",
	}
	fragments, err := filepath.Glob(filepath.Join(root, "compose", "fragments", "*.yaml"))
	if err != nil {
		t.Fatalf("glob compose fragments: %v", err)
	}
	sort.Strings(fragments)
	for _, abs := range fragments {
		rel, err := filepath.Rel(root, abs)
		if err != nil {
			t.Fatalf("rel path for %s: %v", abs, err)
		}
		rawFiles = append(rawFiles, rel)
	}

	for _, relPath := range rawFiles {
		t.Run("raw/"+relPath, func(t *testing.T) {
			t.Parallel()

			doc := parseRawComposeBinaryDoc(t, filepath.Join(root, relPath))
			assertComposeDocUsesAllowlistedEshuBinaries(t, relPath, doc)
		})
	}
}

// TestDemoCorpusComposeDebtLockedToKnownCassetteServices locks
// compose/docker-compose.demo.corpus.yaml (tracked separately from #111) to
// its exact 7 pre-existing cassette services so zero new removed monolith
// binaries can enter any Compose file.
func TestDemoCorpusComposeDebtLockedToKnownCassetteServices(t *testing.T) {
	t.Parallel()

	root := deployRepositoryRoot(t)
	doc := parseRawComposeBinaryDoc(t, filepath.Join(root, "compose", "docker-compose.demo.corpus.yaml"))

	wantDebt := map[string]string{
		"collector-gcp-cloud":        "eshu-collector-gcp-cloud",
		"collector-grafana":          "eshu-collector-grafana",
		"collector-kubernetes-live":  "eshu-collector-kubernetes-live",
		"collector-oci-registry":     "eshu-collector-oci-registry",
		"collector-package-registry": "eshu-collector-package-registry",
		"collector-pagerduty":        "eshu-collector-pagerduty",
		"collector-prometheus-mimir": "eshu-collector-prometheus-mimir",
	}

	gotDebt := map[string]string{}
	for svcName, svc := range doc.Services {
		// In demo.corpus.yaml services inherit build via YAML anchor (*cassette_collector_base).
		for _, bin := range extractComposeEshuBinaries(svc) {
			if _, allowed := eshuImageBinaryAllowlist[bin]; !allowed {
				gotDebt[svcName] = bin
			}
		}
	}

	if !reflect.DeepEqual(gotDebt, wantDebt) {
		t.Fatalf("demo.corpus.yaml non-allowlisted services = %v, want locked known-debt set %v", gotDebt, wantDebt)
	}
}

func renderComposeBinaryDoc(t *testing.T, root string, args ...string) composeBinaryCheckDoc {
	t.Helper()

	requireDockerOnPATH(t)

	cmdArgs := append([]string{"compose"}, args...)
	cmdArgs = append(cmdArgs, "config")
	cmd := exec.Command("docker", cmdArgs...)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "ESHU_DEPLOY_CHECKOUT="+root)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("docker %s failed: %v\n%s", strings.Join(cmdArgs, " "), err, string(out))
	}

	var doc composeBinaryCheckDoc
	if err := yaml.Unmarshal(out, &doc); err != nil {
		t.Fatalf("unmarshal compose config: %v", err)
	}
	return doc
}

func parseRawComposeBinaryDoc(t *testing.T, absPath string) composeBinaryCheckDoc {
	t.Helper()

	raw, err := os.ReadFile(absPath)
	if err != nil {
		t.Fatalf("read %s: %v", absPath, err)
	}
	var doc composeBinaryCheckDoc
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("parse %s: %v", absPath, err)
	}
	return doc
}

func assertComposeDocUsesAllowlistedEshuBinaries(t *testing.T, label string, doc composeBinaryCheckDoc) {
	t.Helper()

	names := make([]string, 0, len(doc.Services))
	for name := range doc.Services {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		svc := doc.Services[name]
		if !composeServiceTargetsEshuImage(svc) {
			continue
		}
		for _, bin := range extractComposeEshuBinaries(svc) {
			if _, allowed := eshuImageBinaryAllowlist[bin]; !allowed {
				t.Errorf("%s service %q invokes non-allowlisted Eshu binary %q (image=%q)", label, name, bin, svc.Image)
			}
		}
	}
}

func composeServiceTargetsEshuImage(svc composeBinaryCheckService) bool {
	if isEshuCoreImage(svc.Image) {
		return true
	}
	if svc.Build == nil {
		return false
	}
	switch build := svc.Build.(type) {
	case string:
		return build != ""
	case map[string]any:
		target, _ := build["target"].(string)
		if target != "" {
			return false
		}
		dockerfile, _ := build["dockerfile"].(string)
		if dockerfile == "" || dockerfile == "Dockerfile" {
			return true
		}
		if args, ok := build["args"].(map[string]any); ok {
			if _, hasEshuImage := args["ESHU_IMAGE"]; hasEshuImage {
				return true
			}
		}
	}
	return false
}

func extractComposeEshuBinaries(svc composeBinaryCheckService) []string {
	seen := map[string]struct{}{}
	var binaries []string
	record := func(bin string) {
		if _, ok := seen[bin]; ok {
			return
		}
		seen[bin] = struct{}{}
		binaries = append(binaries, bin)
	}

	inspectValue := func(val any) {
		tokens := composeCommandTokens(val)
		if len(tokens) > 0 {
			if bin, ok := extractEshuBinaryName(tokens[0]); ok {
				record(bin)
			}
		}
		for _, tok := range tokens {
			for _, match := range composeUsrLocalBinEshuRE.FindAllStringSubmatch(tok, -1) {
				if len(match) == 2 {
					record(match[1])
				}
			}
		}
	}

	inspectValue(svc.Entrypoint)
	inspectValue(svc.Command)
	return binaries
}

func composeCommandTokens(raw any) []string {
	switch v := raw.(type) {
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			return nil
		}
		return strings.Fields(trimmed)
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	case []string:
		return v
	default:
		return nil
	}
}
