// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

type renderedComposeOverlayDoc struct {
	Services map[string]renderedComposeOverlayService `yaml:"services"`
}

type renderedComposeOverlayService struct {
	Build struct {
		Context    string `yaml:"context"`
		Dockerfile string `yaml:"dockerfile"`
	} `yaml:"build"`
	Volumes []renderedComposeVolume `yaml:"volumes"`
}

type renderedComposeVolume struct {
	Type     string `yaml:"type"`
	Source   string `yaml:"source"`
	Target   string `yaml:"target"`
	ReadOnly bool   `yaml:"read_only"`
}

func renderComposeOverlayConfig(t *testing.T, extraEnv map[string]string, args ...string) renderedComposeOverlayDoc {
	t.Helper()

	if _, err := exec.LookPath("docker"); err != nil {
		t.Fatalf("docker is required on PATH: %v", err)
	}

	root := deployRepositoryRoot(t)
	cmdArgs := append([]string{"compose"}, args...)
	cmdArgs = append(cmdArgs, "config")
	cmd := exec.Command("docker", cmdArgs...)
	cmd.Dir = root

	stripKeys := map[string]bool{
		"ESHU_DEPLOY_CHECKOUT":                    true,
		"ESHU_REPO_ROOT":                          true,
		"ESHU_FILESYSTEM_HOST_ROOT":               true,
		"ESHU_E2E_OIDC_STATIC_CONFIG_PATH":        true,
		"ESHU_E2E_OIDC_STATIC_CLIENT_SECRET_PATH": true,
	}
	env := make([]string, 0, len(os.Environ())+len(extraEnv))
	for _, entry := range os.Environ() {
		key, _, ok := strings.Cut(entry, "=")
		if ok && stripKeys[key] {
			continue
		}
		env = append(env, entry)
	}
	for k, v := range extraEnv {
		env = append(env, k+"="+v)
	}
	cmd.Env = env

	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("docker %s failed: %v\n%s", strings.Join(cmdArgs, " "), err, string(out))
	}

	var doc renderedComposeOverlayDoc
	if err := yaml.Unmarshal(out, &doc); err != nil {
		t.Fatalf("unmarshal compose config: %v", err)
	}
	return doc
}

func canonicalHostPath(p string) string {
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		return filepath.Clean(resolved)
	}
	return filepath.Clean(p)
}

func requireBindMount(t *testing.T, svcName string, svc renderedComposeOverlayService, target string) renderedComposeVolume {
	t.Helper()

	for _, vol := range svc.Volumes {
		if vol.Target != target {
			continue
		}
		if vol.Type != "bind" {
			t.Fatalf("%s volume %s type = %q, want %q", svcName, target, vol.Type, "bind")
		}
		return vol
	}
	t.Fatalf("%s missing bind mount for target %s in %#v", svcName, target, svc.Volumes)
	return renderedComposeVolume{}
}

func assertOtelCollectorConfigMount(t *testing.T, doc renderedComposeOverlayDoc, deployRoot string) {
	t.Helper()

	svc, ok := doc.Services["otel-collector"]
	if !ok {
		t.Fatal("missing otel-collector service")
	}
	vol := requireBindMount(t, "otel-collector", svc, "/etc/otelcol-contrib/config.yaml")
	want := filepath.Join(deployRoot, "observability", "otel-collector-config.yaml")
	if got := canonicalHostPath(vol.Source); got != want {
		t.Fatalf("otel-collector config mount source = %q, want %q", got, want)
	}
	if !vol.ReadOnly {
		t.Fatal("otel-collector config mount must be read-only")
	}
	info, err := os.Stat(vol.Source)
	if err != nil {
		t.Fatalf("otel-collector config mount source %q does not exist: %v", vol.Source, err)
	}
	if info.IsDir() {
		t.Fatalf("otel-collector config mount source %q is a directory, want regular file", vol.Source)
	}
}

func assertDBAPIRolesMount(t *testing.T, doc renderedComposeOverlayDoc, deployRoot string) {
	t.Helper()

	svc, ok := doc.Services["db-api-roles"]
	if !ok {
		t.Fatal("missing db-api-roles service")
	}
	vol := requireBindMount(t, "db-api-roles", svc, "/sql")
	want := filepath.Join(deployRoot, "helm", "eshu", "files", "api-role-grants")
	if got := canonicalHostPath(vol.Source); got != want {
		t.Fatalf("db-api-roles /sql mount source = %q, want %q", got, want)
	}
	if !vol.ReadOnly {
		t.Fatal("db-api-roles /sql mount must be read-only")
	}
	info, err := os.Stat(vol.Source)
	if err != nil {
		t.Fatalf("db-api-roles /sql mount source %q does not exist: %v", vol.Source, err)
	}
	if !info.IsDir() {
		t.Fatalf("db-api-roles /sql mount source %q is not a directory", vol.Source)
	}
}

func assertNeo4jEshuRepoPaths(t *testing.T, doc renderedComposeOverlayDoc, sentinel string) {
	t.Helper()

	expectedBuildServices := []string{
		"db-migrate",
		"workspace-setup",
		"bootstrap-index",
		"eshu",
		"core-api",
		"mcp-server",
		"ingester",
		"resolution-engine",
		"projector",
	}
	for _, name := range expectedBuildServices {
		svc, ok := doc.Services[name]
		if !ok {
			t.Fatalf("missing expected build service %q", name)
		}
		if got := canonicalHostPath(svc.Build.Context); got != sentinel {
			t.Fatalf("%s build.context = %q, want %q", name, got, sentinel)
		}
	}

	expectedSourceMountServices := []string{
		"bootstrap-index",
		"eshu",
		"mcp-server",
		"ingester",
		"resolution-engine",
	}
	wantFixtures := filepath.Join(sentinel, "tests", "fixtures", "ecosystems")
	for _, name := range expectedSourceMountServices {
		svc, ok := doc.Services[name]
		if !ok {
			t.Fatalf("missing expected source-mount service %q", name)
		}
		appSrc := requireBindMount(t, name, svc, "/app-src")
		if got := canonicalHostPath(appSrc.Source); got != sentinel {
			t.Fatalf("%s /app-src source = %q, want %q", name, got, sentinel)
		}
		fixtures := requireBindMount(t, name, svc, "/fixtures")
		if got := canonicalHostPath(fixtures.Source); got != wantFixtures {
			t.Fatalf("%s /fixtures source = %q, want %q", name, got, wantFixtures)
		}
		if !fixtures.ReadOnly {
			t.Fatalf("%s /fixtures mount must be read-only", name)
		}
	}

	for name, svc := range doc.Services {
		if svc.Build.Context != "" {
			if got := canonicalHostPath(svc.Build.Context); got != sentinel {
				t.Fatalf("%s build.context = %q, want %q", name, got, sentinel)
			}
		}
		for _, vol := range svc.Volumes {
			switch vol.Target {
			case "/app-src":
				if got := canonicalHostPath(vol.Source); got != sentinel {
					t.Fatalf("%s /app-src source = %q, want %q", name, got, sentinel)
				}
			case "/fixtures":
				if got := canonicalHostPath(vol.Source); got != wantFixtures {
					t.Fatalf("%s /fixtures source = %q, want %q", name, got, wantFixtures)
				}
			}
		}
	}
}

func TestComposeOverlayMountsResolveAcrossInvocationModes(t *testing.T) {
	t.Parallel()

	deployRoot := canonicalHostPath(deployRepositoryRoot(t))
	sentinel := canonicalHostPath(t.TempDir())

	t.Run("default+telemetry from deploy root with ESHU_DEPLOY_CHECKOUT unset", func(t *testing.T) {
		t.Parallel()

		doc := renderComposeOverlayConfig(
			t,
			map[string]string{"ESHU_REPO_ROOT": sentinel},
			"-f", filepath.Join("compose", "docker-compose.yaml"),
			"-f", filepath.Join("compose", "docker-compose.telemetry.yml"),
		)
		assertOtelCollectorConfigMount(t, doc, deployRoot)
		assertDBAPIRolesMount(t, doc, deployRoot)
	})

	t.Run("default+telemetry with --project-directory and ESHU_DEPLOY_CHECKOUT", func(t *testing.T) {
		t.Parallel()

		doc := renderComposeOverlayConfig(
			t,
			map[string]string{"ESHU_DEPLOY_CHECKOUT": deployRoot},
			"--project-directory", sentinel,
			"-f", filepath.Join("compose", "docker-compose.yaml"),
			"-f", filepath.Join("compose", "docker-compose.telemetry.yml"),
		)
		assertOtelCollectorConfigMount(t, doc, deployRoot)
		assertDBAPIRolesMount(t, doc, deployRoot)
	})

	t.Run("neo4j+telemetry from deploy root with ESHU_DEPLOY_CHECKOUT unset and ESHU_REPO_ROOT set", func(t *testing.T) {
		t.Parallel()

		doc := renderComposeOverlayConfig(
			t,
			map[string]string{"ESHU_REPO_ROOT": sentinel},
			"-f", filepath.Join("compose", "docker-compose.neo4j.yml"),
			"-f", filepath.Join("compose", "docker-compose.telemetry.yml"),
		)
		assertOtelCollectorConfigMount(t, doc, deployRoot)
		assertDBAPIRolesMount(t, doc, deployRoot)
		assertNeo4jEshuRepoPaths(t, doc, sentinel)
	})

	t.Run("neo4j+telemetry with --project-directory and ESHU_DEPLOY_CHECKOUT and ESHU_REPO_ROOT unset", func(t *testing.T) {
		t.Parallel()

		doc := renderComposeOverlayConfig(
			t,
			map[string]string{"ESHU_DEPLOY_CHECKOUT": deployRoot},
			"--project-directory", sentinel,
			"-f", filepath.Join("compose", "docker-compose.neo4j.yml"),
			"-f", filepath.Join("compose", "docker-compose.telemetry.yml"),
		)
		assertOtelCollectorConfigMount(t, doc, deployRoot)
		assertDBAPIRolesMount(t, doc, deployRoot)
		assertNeo4jEshuRepoPaths(t, doc, sentinel)
	})

	t.Run("standalone neo4j from deploy root with ESHU_DEPLOY_CHECKOUT unset and ESHU_REPO_ROOT set", func(t *testing.T) {
		t.Parallel()

		doc := renderComposeOverlayConfig(
			t,
			map[string]string{"ESHU_REPO_ROOT": sentinel},
			"-f", filepath.Join("compose", "docker-compose.neo4j.yml"),
		)
		assertDBAPIRolesMount(t, doc, deployRoot)
		assertNeo4jEshuRepoPaths(t, doc, sentinel)
	})

	t.Run("standalone neo4j with --project-directory and ESHU_DEPLOY_CHECKOUT and ESHU_REPO_ROOT unset", func(t *testing.T) {
		t.Parallel()

		doc := renderComposeOverlayConfig(
			t,
			map[string]string{"ESHU_DEPLOY_CHECKOUT": deployRoot},
			"--project-directory", sentinel,
			"-f", filepath.Join("compose", "docker-compose.neo4j.yml"),
		)
		assertDBAPIRolesMount(t, doc, deployRoot)
		assertNeo4jEshuRepoPaths(t, doc, sentinel)
	})
}
