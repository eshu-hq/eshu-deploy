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

type demoComposeConfigDoc struct {
	Services map[string]demoComposeServiceConfig `yaml:"services"`
}

type demoComposeServiceConfig struct {
	Image string `yaml:"image"`
	Build struct {
		Context    string `yaml:"context"`
		Dockerfile string `yaml:"dockerfile"`
	} `yaml:"build"`
	Volumes []demoComposeVolumeConfig `yaml:"volumes"`
}

type demoComposeVolumeConfig struct {
	Type     string `yaml:"type"`
	Source   string `yaml:"source"`
	Target   string `yaml:"target"`
	ReadOnly bool   `yaml:"read_only"`
}

// TestDemoCorpusComposeWiringFromDeployCheckout pins the eshu#13283 contract:
// docker-compose.demo.yaml must resolve every source-built context and
// eshu-owned bind mount against the eshu checkout (whether supplied via
// ESHU_REPO_ROOT or --project-directory) while resolving db-api-roles's /sql
// mount against the eshu-deploy checkout.
func TestDemoCorpusComposeWiringFromDeployCheckout(t *testing.T) {
	t.Parallel()

	deployRoot := resolveCanonicalPath(t, deployRepositoryRoot(t))
	sentinel := filepath.Join(resolveCanonicalPath(t, t.TempDir()), "sentinel-eshu")
	wantAPIRoleGrants := filepath.Join(deployRoot, "helm", "eshu", "files", "api-role-grants")
	info, err := os.Stat(wantAPIRoleGrants)
	if err != nil {
		t.Fatalf("stat api-role-grants directory %s: %v", wantAPIRoleGrants, err)
	}
	if !info.IsDir() {
		t.Fatalf("api-role-grants path %s is not a directory", wantAPIRoleGrants)
	}

	wantSourceBuiltServices := []string{
		"collector-gcp-cloud",
		"collector-grafana",
		"collector-kubernetes-live",
		"collector-loki",
		"collector-loki-reconcile",
		"collector-oci-registry",
		"collector-package-registry",
		"collector-pagerduty",
		"collector-prometheus-mimir",
		"collector-tempo",
		"collector-tempo-reconcile",
		"db-migrate",
		"demo-corpus-orchestrator",
		"eshu",
		"mcp-server",
		"workspace-setup",
	}

	type expectedBindMount struct {
		service string
		target  string
		relPath string
	}
	wantEshuBindMounts := []expectedBindMount{
		{
			service: "demo-corpus-staging",
			target:  "/src-fixtures",
			relPath: filepath.Join("tests", "fixtures", "ecosystems"),
		},
		{
			service: "demo-corpus-staging",
			target:  "/usr/local/bin/demo-corpus-staging.sh",
			relPath: filepath.Join("scripts", "demo-corpus-staging.sh"),
		},
		{
			service: "collector-loki-reconcile",
			target:  "/usr/local/bin/demo-corpus-loki-reconcile.sh",
			relPath: filepath.Join("scripts", "demo-corpus-loki-reconcile.sh"),
		},
		{
			service: "demo-corpus-orchestrator",
			target:  "/usr/local/bin/demo-corpus-orchestrator.sh",
			relPath: filepath.Join("scripts", "demo-corpus-orchestrator.sh"),
		},
		{
			service: "collector-kubernetes-live",
			target:  "/cassettes",
			relPath: filepath.Join("testdata", "cassettes", "kuberneteslive"),
		},
		{
			service: "collector-oci-registry",
			target:  "/cassettes",
			relPath: filepath.Join("testdata", "cassettes", "ociregistry"),
		},
		{
			service: "collector-gcp-cloud",
			target:  "/cassettes",
			relPath: filepath.Join("testdata", "cassettes", "gcpcloud"),
		},
		{
			service: "collector-package-registry",
			target:  "/cassettes",
			relPath: filepath.Join("testdata", "cassettes", "packageregistry"),
		},
		{
			service: "collector-pagerduty",
			target:  "/cassettes",
			relPath: filepath.Join("testdata", "cassettes", "pagerduty"),
		},
		{
			service: "collector-tempo",
			target:  "/cassettes",
			relPath: filepath.Join("testdata", "cassettes", "tempo"),
		},
		{
			service: "collector-prometheus-mimir",
			target:  "/cassettes",
			relPath: filepath.Join("testdata", "cassettes", "prometheusmimir"),
		},
		{
			service: "collector-grafana",
			target:  "/cassettes",
			relPath: filepath.Join("testdata", "cassettes", "grafana"),
		},
		{
			service: "collector-loki",
			target:  "/cassettes",
			relPath: filepath.Join("testdata", "cassettes", "loki"),
		},
	}

	composeFile := filepath.Join("compose", "docker-compose.demo.yaml")
	cases := []struct {
		name      string
		env       map[string]string
		unsetKeys []string
		args      []string
	}{
		{
			name:      "ESHU_REPO_ROOT_without_ESHU_DEPLOY_CHECKOUT",
			env:       map[string]string{"ESHU_REPO_ROOT": sentinel},
			unsetKeys: []string{"ESHU_DEPLOY_CHECKOUT"},
			args:      []string{"-f", composeFile},
		},
		{
			name:      "project_directory_with_ESHU_DEPLOY_CHECKOUT",
			env:       map[string]string{"ESHU_DEPLOY_CHECKOUT": deployRoot},
			unsetKeys: []string{"ESHU_REPO_ROOT"},
			args:      []string{"--project-directory", sentinel, "-f", composeFile},
		},
	}

	deployComposeDir := filepath.Join(deployRoot, "compose") + string(filepath.Separator)

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			doc := renderDemoComposeConfig(t, deployRoot, tc.env, tc.unsetKeys, tc.args...)

			var gotSourceBuilt []string
			for name, svc := range doc.Services {
				if svc.Build.Context != "" || svc.Build.Dockerfile != "" {
					gotSourceBuilt = append(gotSourceBuilt, name)
				}
			}
			sort.Strings(gotSourceBuilt)
			if !reflect.DeepEqual(gotSourceBuilt, wantSourceBuiltServices) {
				t.Fatalf("source-built services = %v, want %v", gotSourceBuilt, wantSourceBuiltServices)
			}

			for _, name := range wantSourceBuiltServices {
				svc := doc.Services[name]
				if svc.Image != "" {
					t.Fatalf("%s image = %q, want empty for source-built service", name, svc.Image)
				}
				if svc.Build.Context != sentinel {
					t.Fatalf("%s build.context = %q, want %q", name, svc.Build.Context, sentinel)
				}
				if svc.Build.Dockerfile != "Dockerfile" {
					t.Fatalf("%s build.dockerfile = %q, want Dockerfile", name, svc.Build.Dockerfile)
				}
			}

			for _, mount := range wantEshuBindMounts {
				wantSource := filepath.Join(sentinel, mount.relPath)
				assertRenderedReadOnlyBindMount(t, doc, mount.service, mount.target, wantSource)
			}

			assertRenderedReadOnlyBindMount(t, doc, "db-api-roles", "/sql", wantAPIRoleGrants)

			for name, svc := range doc.Services {
				for _, vol := range svc.Volumes {
					if vol.Type == "bind" && strings.HasPrefix(vol.Source, deployComposeDir) {
						t.Fatalf("%s bind mount %s -> %s points inside eshu-deploy/compose/", name, vol.Source, vol.Target)
					}
				}
			}
		})
	}
}

// TestDemoComposeFilesRawGuardrails ensures the demo compose fragments contain
// no unanchored relative build contexts or bind mounts and no compose-level
// required (:?) env vars that would break the credential-free demo contract.
func TestDemoComposeFilesRawGuardrails(t *testing.T) {
	t.Parallel()

	root := deployRepositoryRoot(t)
	unanchoredContextRE := regexp.MustCompile(`(?m)^\s*context:\s*['"]?\.(?:/[^\s'"]*)?['"]?\s*(?:#.*)?$`)
	unanchoredBindMountRE := regexp.MustCompile(`(?m)^\s*(?:-\s*|source:\s*)['"]?\./`)
	requiredEnvVarRE := regexp.MustCompile(`\$\{[^}]*:\?`)

	demoFiles := []string{
		filepath.Join("compose", "docker-compose.demo.yaml"),
		filepath.Join("compose", "docker-compose.demo.corpus.yaml"),
		filepath.Join("compose", "docker-compose.demo.runtime.yaml"),
	}

	for _, relPath := range demoFiles {
		raw := readRepositoryFile(t, root, relPath)
		if match := unanchoredContextRE.FindString(raw); match != "" {
			t.Fatalf("%s contains unanchored build context %q; use ${ESHU_REPO_ROOT:-.}", relPath, strings.TrimSpace(match))
		}
		if match := unanchoredBindMountRE.FindString(raw); match != "" {
			t.Fatalf("%s contains unanchored ./ volume entry %q; anchor with ${ESHU_REPO_ROOT:-.}", relPath, strings.TrimSpace(match))
		}
		// Strip compose-escaped $${...} (internal shell guards evaluated inside
		// container entrypoints) before scanning for compose-level ${...:?...}.
		stripped := strings.ReplaceAll(raw, "$${", "")
		if match := requiredEnvVarRE.FindString(stripped); match != "" {
			t.Fatalf("%s contains required compose env var %q (breaks credential-free demo contract)", relPath, match)
		}
	}
}

func assertRenderedReadOnlyBindMount(t *testing.T, doc demoComposeConfigDoc, serviceName, target, wantSource string) {
	t.Helper()

	svc, ok := doc.Services[serviceName]
	if !ok {
		t.Fatalf("missing service %q in rendered compose config", serviceName)
	}
	for _, vol := range svc.Volumes {
		if vol.Target != target {
			continue
		}
		if vol.Type != "bind" {
			t.Fatalf("%s volume %s type = %q, want bind", serviceName, target, vol.Type)
		}
		if vol.Source != wantSource {
			t.Fatalf("%s volume %s source = %q, want %q", serviceName, target, vol.Source, wantSource)
		}
		if !vol.ReadOnly {
			t.Fatalf("%s volume %s read_only = false, want true", serviceName, target)
		}
		return
	}
	t.Fatalf("%s missing bind mount for target %q (want source %q); volumes = %#v", serviceName, target, wantSource, svc.Volumes)
}

func renderDemoComposeConfig(
	t *testing.T,
	dir string,
	extraEnv map[string]string,
	unsetKeys []string,
	args ...string,
) demoComposeConfigDoc {
	t.Helper()

	if _, err := exec.LookPath("docker"); err != nil {
		t.Fatalf("docker is required on PATH: %v", err)
	}

	drop := make(map[string]bool, len(unsetKeys)+len(extraEnv))
	for _, key := range unsetKeys {
		drop[key] = true
	}
	for key := range extraEnv {
		drop[key] = true
	}

	var env []string
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if drop[key] {
			continue
		}
		env = append(env, entry)
	}
	for key, value := range extraEnv {
		env = append(env, key+"="+value)
	}

	cmdArgs := append([]string{"compose"}, args...)
	cmdArgs = append(cmdArgs, "config")
	cmd := exec.Command("docker", cmdArgs...)
	cmd.Dir = dir
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("docker %s failed: %v\n%s", strings.Join(cmdArgs, " "), err, string(out))
	}

	var doc demoComposeConfigDoc
	if err := yaml.Unmarshal(out, &doc); err != nil {
		t.Fatalf("unmarshal compose config: %v", err)
	}
	return doc
}

func resolveCanonicalPath(t *testing.T, p string) string {
	t.Helper()

	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		return resolved
	}
	return filepath.Clean(p)
}
