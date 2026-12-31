// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

type composeConfigDoc struct {
	Services map[string]struct {
		Command any    `yaml:"command"`
		Image   string `yaml:"image"`
		Build   struct {
			Context    string `yaml:"context"`
			Dockerfile string `yaml:"dockerfile"`
		} `yaml:"build"`
		Environment map[string]string `yaml:"environment"`
		DependsOn   map[string]any    `yaml:"depends_on"`
		Healthcheck struct {
			Test any `yaml:"test"`
		} `yaml:"healthcheck"`
	} `yaml:"services"`
}

func requireDockerOnPATH(t *testing.T) {
	t.Helper()

	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker not installed on PATH")
	}
}

func renderComposeConfig(t *testing.T, args ...string) composeConfigDoc {
	t.Helper()

	requireDockerOnPATH(t)

	root := deployRepositoryRoot(t)
	cmdArgs := append([]string{"compose"}, args...)
	cmdArgs = append(cmdArgs, "config")
	cmd := exec.Command("docker", cmdArgs...)
	cmd.Dir = root
	cmd.Env = append(cmd.Environ(), "ESHU_DEPLOY_CHECKOUT="+root)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("docker %s failed: %v\n%s", strings.Join(cmdArgs, " "), err, string(out))
	}
	var doc composeConfigDoc
	if err := yaml.Unmarshal(out, &doc); err != nil {
		t.Fatalf("unmarshal compose config: %v", err)
	}
	return doc
}

func TestComposeStacksWireThreeCohesivePoolsAndRespectGraphReadGuard(t *testing.T) {
	t.Parallel()

	legacyComputeRE := regexp.MustCompile(`^ESHU_API_[A-Z0-9_]+_COMPUTE$`)
	legacyPoolRE := regexp.MustCompile(`^ESHU_API_[A-Z0-9_]+_(DSN|MAX_CONNS)$`)
	allowedPoolKeys := map[string]bool{
		"ESHU_API_READ_DSN":              true,
		"ESHU_API_READ_MAX_CONNS":        true,
		"ESHU_API_AUTH_WRITE_DSN":        true,
		"ESHU_API_AUTH_WRITE_MAX_CONNS":  true,
		"ESHU_API_ADMIN_WRITE_DSN":       true,
		"ESHU_API_ADMIN_WRITE_MAX_CONNS": true,
		"ESHU_API_AUDIT_WRITE_DSN":       true,
		"ESHU_API_AUDIT_WRITE_MAX_CONNS": true,
		"ESHU_API_GRAPH_READ_MAX_CONNS":  true,
	}

	cases := []struct {
		name            string
		args            []string
		wantGraphRead   bool
		wantCoreAPI     bool
		wantUnifiedAuth bool
	}{
		{
			name:          "default Neo4j compose",
			args:          []string{"-f", filepath.Join("compose", "docker-compose.yaml")},
			wantGraphRead: true,
			wantCoreAPI:   false,
		},
		{
			name:          "Neo4j compose",
			args:          []string{"-f", filepath.Join("compose", "docker-compose.neo4j.yml")},
			wantGraphRead: true,
			wantCoreAPI:   true,
		},
		{
			name:            "auth E2E Neo4j compose",
			args:            []string{"-f", filepath.Join("compose", "docker-compose.e2e.yaml")},
			wantGraphRead:   true,
			wantUnifiedAuth: true,
		},
		{
			name:          "demo NornicDB compose",
			args:          []string{"-f", filepath.Join("compose", "docker-compose.demo.yaml")},
			wantGraphRead: false,
		},
		{
			name: "remote-e2e NornicDB compose",
			args: []string{
				"--env-file", ".env.remote-e2e.example",
				"-f", filepath.Join("compose", "docker-compose.remote-e2e.yaml"),
			},
			wantGraphRead: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			doc := renderComposeConfig(t, tc.args...)
			if _, ok := doc.Services["db-api-roles"]; !ok {
				t.Fatal("missing db-api-roles one-shot service")
			}
			rolesEnv := doc.Services["db-api-roles"].Environment
			if _, ok := rolesEnv["ESHU_POSTGRES_DSN"]; ok {
				t.Fatal("db-api-roles must use PGHOST/PGUSER/PGPASSWORD instead of ESHU_POSTGRES_DSN")
			}

			apiSvc, ok := doc.Services["eshu"]
			if !ok {
				t.Fatal("missing eshu service")
			}
			if _, ok := apiSvc.DependsOn["db-api-roles"]; !ok {
				t.Fatal("eshu service must depend on db-api-roles")
			}
			for _, dsnKey := range []string{"ESHU_API_READ_DSN", "ESHU_API_AUTH_WRITE_DSN", "ESHU_API_ADMIN_WRITE_DSN"} {
				if strings.TrimSpace(apiSvc.Environment[dsnKey]) == "" {
					t.Fatalf("eshu service missing %s", dsnKey)
				}
			}
			if got := apiSvc.Environment["ESHU_API_DRAIN_BUDGET"]; got != "390s" {
				t.Fatalf("ESHU_API_DRAIN_BUDGET = %q, want 390s (adminWrite floor is 387s)", got)
			}
			if tc.wantUnifiedAuth && apiSvc.Environment["ESHU_API_UNIFIED_AUTH"] != "true" {
				t.Fatalf("ESHU_API_UNIFIED_AUTH = %q, want true", apiSvc.Environment["ESHU_API_UNIFIED_AUTH"])
			}

			_, hasGraphRead := apiSvc.Environment["ESHU_API_GRAPH_READ_URI"]
			if tc.wantGraphRead && !hasGraphRead {
				t.Fatal("Neo4j stack missing ESHU_API_GRAPH_READ_URI on eshu service")
			}
			if !tc.wantGraphRead && hasGraphRead {
				t.Fatal("NornicDB stack must NOT set ESHU_API_GRAPH_READ_URI (graphread refuses non-neo4j)")
			}

			for k := range apiSvc.Environment {
				if legacyComputeRE.MatchString(k) {
					t.Fatalf("legacy compute flag %s found on eshu service", k)
				}
				if legacyPoolRE.MatchString(k) && !allowedPoolKeys[k] {
					t.Fatalf("legacy per-lane Postgres variable %s found on eshu service", k)
				}
			}

			if tc.wantCoreAPI {
				coreSvc, ok := doc.Services["core-api"]
				if !ok {
					t.Fatal("missing headless core-api service")
				}
				for _, forbidden := range []string{"NEO4J_URI", "NEO4J_USERNAME", "NEO4J_PASSWORD"} {
					if _, present := coreSvc.Environment[forbidden]; present {
						t.Fatalf("headless core-api service unexpectedly sets %s", forbidden)
					}
				}
			}
		})
	}
}
