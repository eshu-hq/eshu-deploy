// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	workflowSatelliteDefaultImage = "ghcr.io/eshu-hq/eshu-workflow:v0.3.0@sha256:b388e05c7e3e9622b86f40897f53f359c2afec0e3bd0166328f51e8568a4bbe8"
	workflowSatelliteImageExpr    = "${ESHU_WORKFLOW_IMAGE:-" + workflowSatelliteDefaultImage + "}"
)

// TestComposeWorkflowSatelliteZeroRetiredCoreBinaryReferences ensures no
// Compose file or fragment launches the deleted in-tree
// /usr/local/bin/eshu-workflow-coordinator binary (eshu-hq/eshu-deploy#98).
func TestComposeWorkflowSatelliteZeroRetiredCoreBinaryReferences(t *testing.T) {
	t.Parallel()

	composeRoot := filepath.Join(deployRepositoryRoot(t), "compose")
	err := filepath.WalkDir(composeRoot, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		ext := filepath.Ext(path)
		if ext != ".yaml" && ext != ".yml" {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(raw), "/usr/local/bin/eshu-workflow-coordinator") {
			rel, _ := filepath.Rel(composeRoot, path)
			t.Errorf("compose/%s still references retired /usr/local/bin/eshu-workflow-coordinator", rel)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk compose tree: %v", err)
	}
}

// TestComposeWorkflowSatelliteWiring pins the extracted eshu-workflow
// satellite topology (workflow-db-init + claim-plane +
// workflow-coordinator-config + workflow-coordinator) across default, Neo4j,
// and remote-e2e Compose stacks.
func TestComposeWorkflowSatelliteWiring(t *testing.T) {
	t.Parallel()

	if !digestedImageRef.MatchString(workflowSatelliteDefaultImage) {
		t.Fatalf("workflow satellite default image %q must carry a full sha256 digest", workflowSatelliteDefaultImage)
	}

	cases := []struct {
		name        string
		file        string
		wantProfile string
		wantActive  bool
	}{
		{
			name:        "default NornicDB compose",
			file:        "docker-compose.yaml",
			wantProfile: "workflow-coordinator",
			wantActive:  false,
		},
		{
			name:        "Neo4j compose",
			file:        "docker-compose.neo4j.yml",
			wantProfile: "workflow-coordinator",
			wantActive:  false,
		},
		{
			name:        "remote-e2e compose",
			file:        "docker-compose.remote-e2e.yaml",
			wantProfile: "",
			wantActive:  true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			doc := readComposeDocument(t, tc.file)

			dbInit := requireComposeService(t, doc, "workflow-db-init")
			assertComposeEnv(t, dbInit, "ESHU_WORKFLOW_POSTGRES_DB", "${ESHU_WORKFLOW_POSTGRES_DB:-eshu_workflow}")
			assertComposeDependencyCondition(t, dbInit, "postgres", "service_healthy")

			claimPlane := requireComposeService(t, doc, "claim-plane")
			if claimPlane.Image != workflowSatelliteImageExpr {
				t.Fatalf("claim-plane image = %q, want %q", claimPlane.Image, workflowSatelliteImageExpr)
			}
			if len(claimPlane.Healthcheck) != 0 {
				t.Fatalf("claim-plane is distroless and must not define a shell/curl healthcheck, got %#v", claimPlane.Healthcheck)
			}
			dbURL := fmt.Sprint(claimPlane.Environment["CLAIMPLANE_DATABASE_URL"])
			if !strings.Contains(dbURL, "/eshu_workflow") {
				t.Fatalf("claim-plane CLAIMPLANE_DATABASE_URL = %q, want dedicated eshu_workflow DB (ADR-0001)", dbURL)
			}
			if _, ok := claimPlane.Environment["ESHU_POSTGRES_DSN"]; ok {
				t.Fatal("claim-plane must not set core ESHU_POSTGRES_DSN")
			}
			assertComposeDependencyCondition(t, claimPlane, "workflow-db-init", "service_completed_successfully")

			cfgSvc := requireComposeService(t, doc, "workflow-coordinator-config")
			assertComposeVolumeContains(t, cfgSvc, "workflow_coordinator_config:/config")
			assertComposeScriptContains(t, cfgSvc, "/config/instances.json")

			coord := requireComposeService(t, doc, "workflow-coordinator")
			if coord.Image != workflowSatelliteImageExpr {
				t.Fatalf("workflow-coordinator image = %q, want %q", coord.Image, workflowSatelliteImageExpr)
			}
			if got, want := fmt.Sprint(coord.Entrypoint), "[/workflow-coordinator]"; got != want {
				t.Fatalf("workflow-coordinator entrypoint = %s, want %s", got, want)
			}
			if len(coord.Healthcheck) != 0 {
				t.Fatalf("workflow-coordinator is distroless and must not define a shell/curl healthcheck, got %#v", coord.Healthcheck)
			}
			assertComposeEnv(t, coord, "WORKFLOW_COORDINATOR_CLAIM_PLANE_URL", "${WORKFLOW_COORDINATOR_CLAIM_PLANE_URL:-http://claim-plane:8080}")
			for _, forbidden := range []string{"ESHU_POSTGRES_DSN", "ESHU_CONTENT_STORE_DSN", "CLAIMPLANE_DATABASE_URL"} {
				if _, ok := coord.Environment[forbidden]; ok {
					t.Fatalf("workflow-coordinator must hold no database handle, found env %s", forbidden)
				}
			}
			assertComposeVolumeContains(t, coord, "workflow_coordinator_config:/config:ro")
			assertComposeDependencyCondition(t, coord, "claim-plane", "service_started")
			assertComposeDependencyCondition(t, coord, "workflow-coordinator-config", "service_completed_successfully")

			cmd := fmt.Sprint(coord.Command)
			for _, wantFlag := range []string{"--admin-listen", ":8082", "--instances-file", "/config/instances.json"} {
				if !strings.Contains(cmd, wantFlag) {
					t.Fatalf("workflow-coordinator command %s missing %q", cmd, wantFlag)
				}
			}
			if tc.wantActive {
				if !strings.Contains(cmd, "--deployment-mode active") || !strings.Contains(cmd, "--claims-enabled=true") {
					t.Fatalf("remote workflow-coordinator command %s must run active with claims enabled", cmd)
				}
			} else {
				if !strings.Contains(cmd, "${ESHU_WORKFLOW_COORDINATOR_DEPLOYMENT_MODE:-dark}") ||
					!strings.Contains(cmd, "--claims-enabled=${ESHU_WORKFLOW_COORDINATOR_CLAIMS_ENABLED:-false}") {
					t.Fatalf("local workflow-coordinator command %s must default to dark/claims-disabled", cmd)
				}
			}

			if tc.wantProfile != "" {
				for _, name := range []string{"workflow-db-init", "claim-plane", "workflow-coordinator-config", "workflow-coordinator"} {
					svc := requireComposeService(t, doc, name)
					if !slices.Contains(svc.Profiles, tc.wantProfile) {
						t.Fatalf("%s profiles = %v, want %q", name, svc.Profiles, tc.wantProfile)
					}
				}
			}
		})
	}
}

// TestComposeWorkflowSatelliteOverlaysRenderCleanly proves the satellite
// overlays merge cleanly through `docker compose config`, including active
// tier-2 overlays, observability instance merging, and pprof omission.
func TestComposeWorkflowSatelliteOverlaysRenderCleanly(t *testing.T) {
	t.Parallel()

	t.Run("default stack with workflow-coordinator profile", func(t *testing.T) {
		t.Parallel()

		doc := renderComposeConfig(t,
			"-f", filepath.Join("compose", "docker-compose.yaml"),
			"--profile", "workflow-coordinator",
		)
		for _, name := range []string{"workflow-db-init", "claim-plane", "workflow-coordinator-config", "workflow-coordinator"} {
			if _, ok := doc.Services[name]; !ok {
				t.Fatalf("missing %s in rendered default workflow-coordinator profile", name)
			}
		}
	})

	for _, overlay := range []string{"docker-compose.tier2-tfstate.yaml", "docker-compose.tier2-tfstate-v25.yaml"} {
		t.Run(overlay, func(t *testing.T) {
			t.Parallel()

			doc := renderComposeConfig(t,
				"-f", filepath.Join("compose", "docker-compose.yaml"),
				"-f", filepath.Join("compose", overlay),
			)
			for _, name := range []string{"workflow-db-init", "claim-plane", "workflow-coordinator-config", "workflow-coordinator"} {
				if _, ok := doc.Services[name]; !ok {
					t.Fatalf("%s did not activate %s without explicit profile", overlay, name)
				}
			}
			cmd := fmt.Sprint(doc.Services["workflow-coordinator"].Command)
			if !strings.Contains(cmd, "active") || !strings.Contains(cmd, "--claims-enabled=true") {
				t.Fatalf("%s workflow-coordinator command = %s, want active + claims-enabled=true", overlay, cmd)
			}
		})
	}

	t.Run("remote-e2e observability overlay merges instances via config init", func(t *testing.T) {
		t.Parallel()

		doc := renderComposeConfig(t,
			"--env-file", ".env.remote-e2e.example",
			"-f", filepath.Join("compose", "docker-compose.remote-e2e.yaml"),
			"-f", filepath.Join("compose", "docker-compose.remote-e2e.observability.yaml"),
		)
		cfgSvc, ok := doc.Services["workflow-coordinator-config"]
		if !ok {
			t.Fatal("missing workflow-coordinator-config in rendered observability stack")
		}
		if strings.TrimSpace(cfgSvc.Environment["ESHU_OBSERVABILITY_COLLECTOR_INSTANCES_JSON"]) == "" {
			t.Fatal("workflow-coordinator-config missing ESHU_OBSERVABILITY_COLLECTOR_INSTANCES_JSON")
		}
	})

	t.Run("remote-e2e pprof overlay omits ESHU_PPROF_ADDR on satellite coordinator", func(t *testing.T) {
		t.Parallel()

		doc := renderComposeConfig(t,
			"--env-file", ".env.remote-e2e.example",
			"-f", filepath.Join("compose", "docker-compose.remote-e2e.yaml"),
			"-f", filepath.Join("compose", "docker-compose.remote-e2e.pprof.yaml"),
		)
		if _, hasPprof := doc.Services["workflow-coordinator"].Environment["ESHU_PPROF_ADDR"]; hasPprof {
			t.Fatal("satellite workflow-coordinator must not set ESHU_PPROF_ADDR in pprof overlay")
		}
	})
}
