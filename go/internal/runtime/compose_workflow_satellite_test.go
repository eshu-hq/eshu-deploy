// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const (
	workflowSatelliteDefaultImage = "ghcr.io/eshu-hq/eshu-workflow:v0.3.0@sha256:b388e05c7e3e9622b86f40897f53f359c2afec0e3bd0166328f51e8568a4bbe8"
	workflowSatelliteImageExpr    = "${ESHU_WORKFLOW_IMAGE:-" + workflowSatelliteDefaultImage + "}"
	claimPlaneDefaultURLExpr      = "${ESHU_WORKFLOW_CLAIM_PLANE_URL:-http://claim-plane:8080}"
	claimPlaneDefaultURL          = "http://claim-plane:8080"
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
// and remote-e2e Compose stacks, including ESHU_WORKFLOW_POSTGRES_DB
// interpolation into CLAIMPLANE_DATABASE_URL.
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
			if !strings.Contains(dbURL, "/${ESHU_WORKFLOW_POSTGRES_DB:-eshu_workflow}") {
				t.Fatalf("claim-plane CLAIMPLANE_DATABASE_URL = %q, want /${ESHU_WORKFLOW_POSTGRES_DB:-eshu_workflow} interpolation (ADR-0001)", dbURL)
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

// TestComposeWorkflowSatelliteCollectorsClaimFromPlane prevents split-brain
// regressions where the satellite coordinator plans into eshu_workflow while
// collectors silently default back to core Postgres. Every claimed collector
// in active stacks must point ESHU_WORKFLOW_CLAIM_PLANE_URL at claim-plane,
// depend on claim-plane, and (for component-extension workers) enable the
// cutover gate with producer id/version matching the installed manifest.
func TestComposeWorkflowSatelliteCollectorsClaimFromPlane(t *testing.T) {
	t.Parallel()

	t.Run("remote-e2e hosted and component-extension collectors", func(t *testing.T) {
		t.Parallel()

		doc := renderComposeConfig(t,
			"--env-file", ".env.remote-e2e.example",
			"-f", filepath.Join("compose", "docker-compose.remote-e2e.yaml"),
			"--profile", "pagerduty",
			"--profile", "jira",
		)
		hostedCollectors := []string{
			"collector-terraform-state",
			"collector-oci-registry",
			"collector-package-registry",
			"collector-sbom-attestation",
			"collector-security-alerts",
			"scanner-worker",
			"collector-aws-cloud",
			"collector-pagerduty",
			"collector-jira",
		}
		for _, name := range hostedCollectors {
			assertRenderedClaimPlaneCollector(t, doc, name)
		}
		assertRenderedComponentExtensionCutover(
			t, doc,
			"collector-vulnerability-intelligence",
			"dev.eshu.collector.vulnerability_intelligence",
			"0.1.4",
		)
	})

	t.Run("remote-e2e observability collectors", func(t *testing.T) {
		t.Parallel()

		doc := renderComposeConfig(t,
			"--env-file", ".env.remote-e2e.example",
			"-f", filepath.Join("compose", "docker-compose.remote-e2e.yaml"),
			"-f", filepath.Join("compose", "docker-compose.remote-e2e.observability.yaml"),
			"--profile", "grafana",
			"--profile", "prometheus-mimir",
			"--profile", "loki",
			"--profile", "tempo",
		)
		for _, name := range []string{"collector-grafana", "collector-prometheus-mimir"} {
			assertRenderedClaimPlaneCollector(t, doc, name)
		}
		assertRenderedComponentExtensionCutover(t, doc, "collector-loki", "dev.eshu.collector.loki", "0.1.2")
		assertRenderedComponentExtensionCutover(t, doc, "collector-tempo", "dev.eshu.collector.tempo", "0.1.3")
	})

	tier2Cases := []struct {
		overlay string
		workers []string
	}{
		{
			overlay: "docker-compose.tier2-tfstate.yaml",
			workers: []string{
				"collector-terraform-state-a",
				"collector-terraform-state-b",
				"collector-terraform-state-d",
				"collector-terraform-state-e",
			},
		},
		{
			overlay: "docker-compose.tier2-tfstate-v25.yaml",
			workers: []string{
				"collector-terraform-state-gen1-c",
				"collector-terraform-state-gen1-f",
				"collector-terraform-state-gen2-c",
				"collector-terraform-state-gen2-f",
			},
		},
	}
	for _, tc := range tier2Cases {
		t.Run(tc.overlay, func(t *testing.T) {
			t.Parallel()

			doc := renderComposeConfig(t,
				"-f", filepath.Join("compose", "docker-compose.yaml"),
				"-f", filepath.Join("compose", tc.overlay),
			)
			for _, worker := range tc.workers {
				assertRenderedComponentExtensionCutover(
					t, doc,
					worker,
					"dev.eshu.collector.terraform-state",
					"0.1.0",
				)
			}
		})
	}

	t.Run("component-extension fragments", func(t *testing.T) {
		t.Parallel()

		fragmentCases := []struct {
			file            string
			service         string
			producerID      string
			producerVersion string
		}{
			{
				file:            "fragments/docker-compose.component-extension.yaml",
				service:         "component-extension-collector",
				producerID:      "dev.eshu.examples.scorecard",
				producerVersion: "0.1.0",
			},
			{
				file:            "fragments/docker-compose.component-extension-oci.yaml",
				service:         "component-extension-collector",
				producerID:      "dev.eshu.examples.scorecard",
				producerVersion: "0.1.0",
			},
			{
				file:            "fragments/docker-compose.component-extension-pagerduty.yaml",
				service:         "component-extension-collector",
				producerID:      "dev.eshu.examples.pagerduty",
				producerVersion: "0.1.0",
			},
			{
				file:            "fragments/docker-compose.scanner-go-reachability.yaml",
				service:         "collector-go-reachability",
				producerID:      "eshu.scanner.go-reachability",
				producerVersion: "0.1.0",
			},
		}
		for _, fc := range fragmentCases {
			doc := readComposeDocument(t, fc.file)
			svc := requireComposeService(t, doc, fc.service)
			assertComposeEnv(t, svc, "ESHU_WORKFLOW_CLAIM_PLANE_URL", claimPlaneDefaultURLExpr)
			assertComposeEnv(t, svc, "ESHU_EXTENSIONHOST_CUTOVER_ENABLED", "true")
			assertComposeEnv(t, svc, "ESHU_EXTENSIONHOST_CUTOVER_PRODUCER_ID", fc.producerID)
			assertComposeEnv(t, svc, "ESHU_EXTENSIONHOST_CUTOVER_PRODUCER_VERSION", fc.producerVersion)
			assertComposeDependencyCondition(t, svc, "claim-plane", "service_started")
		}

		// Guard against stale trust-mirror comment referencing workflow-coordinator.
		scorecardRaw := readRepositoryFile(t, deployRepositoryRoot(t), "compose/fragments/docker-compose.component-extension.yaml")
		if strings.Contains(scorecardRaw, "mirrored from\n  # workflow-coordinator") || strings.Contains(scorecardRaw, "mirrored from workflow-coordinator") {
			t.Fatal("component-extension.yaml still contains stale comment claiming trust-policy vars are mirrored from workflow-coordinator")
		}
	})

	t.Run("default generic component-extension-collector exposes opt-in cutover vars", func(t *testing.T) {
		t.Parallel()

		doc := readComposeDocument(t, "docker-compose.yaml")
		svc := requireComposeService(t, doc, "component-extension-collector")
		assertComposeEnv(t, svc, "ESHU_WORKFLOW_CLAIM_PLANE_URL", "${ESHU_WORKFLOW_CLAIM_PLANE_URL:-}")
		assertComposeEnv(t, svc, "ESHU_EXTENSIONHOST_CUTOVER_ENABLED", "${ESHU_EXTENSIONHOST_CUTOVER_ENABLED:-}")
		assertComposeEnv(t, svc, "ESHU_EXTENSIONHOST_CUTOVER_PRODUCER_ID", "${ESHU_EXTENSIONHOST_CUTOVER_PRODUCER_ID:-}")
		assertComposeEnv(t, svc, "ESHU_EXTENSIONHOST_CUTOVER_PRODUCER_VERSION", "${ESHU_EXTENSIONHOST_CUTOVER_PRODUCER_VERSION:-}")
	})
}

// TestComposeWorkflowSatelliteOverlaysRenderCleanly proves the satellite
// overlays merge cleanly through `docker compose config`, including custom
// ESHU_WORKFLOW_POSTGRES_DB interpolation, active tier-2 overlays,
// observability instance merging, and pprof omission.
func TestComposeWorkflowSatelliteOverlaysRenderCleanly(t *testing.T) {
	t.Parallel()

	t.Run("default stack with workflow-coordinator profile and custom DB name", func(t *testing.T) {
		t.Parallel()

		doc := renderComposeConfigWithEnv(t,
			map[string]string{"ESHU_WORKFLOW_POSTGRES_DB": "custom_workflow_db"},
			"-f", filepath.Join("compose", "docker-compose.yaml"),
			"--profile", "workflow-coordinator",
		)
		for _, name := range []string{"workflow-db-init", "claim-plane", "workflow-coordinator-config", "workflow-coordinator"} {
			if _, ok := doc.Services[name]; !ok {
				t.Fatalf("missing %s in rendered default workflow-coordinator profile", name)
			}
		}
		if got := doc.Services["workflow-db-init"].Environment["ESHU_WORKFLOW_POSTGRES_DB"]; got != "custom_workflow_db" {
			t.Fatalf("workflow-db-init ESHU_WORKFLOW_POSTGRES_DB = %q, want custom_workflow_db", got)
		}
		if got := doc.Services["claim-plane"].Environment["CLAIMPLANE_DATABASE_URL"]; !strings.Contains(got, "/custom_workflow_db?sslmode=disable") {
			t.Fatalf("claim-plane CLAIMPLANE_DATABASE_URL = %q, want /custom_workflow_db?sslmode=disable", got)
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

// TestComposeWorkflowCoordinatorConfigRenderer executes the actual Python
// snippets embedded in workflow-coordinator-config across default, remote-e2e,
// and observability overlays to prove stringified configuration output,
// observability merge parity, and fail-closed error messages naming the
// offending env var on malformed input.
func TestComposeWorkflowCoordinatorConfigRenderer(t *testing.T) {
	t.Parallel()

	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not installed on PATH")
	}

	t.Run("single-env renderers validate shape and stringify configuration", func(t *testing.T) {
		t.Parallel()

		for _, file := range []string{"docker-compose.yaml", "docker-compose.neo4j.yml", "docker-compose.remote-e2e.runtime.yaml"} {
			doc := readComposeDocument(t, file)
			script := extractPythonEntrypointScript(t, requireComposeService(t, doc, "workflow-coordinator-config"))

			outPath := filepath.Join(t.TempDir(), "instances.json")
			input := `[{"instance_id":"a","configuration":{"k":"v"}},{"instance_id":"b","configuration":"already-str"}]`
			out, err := runWorkflowConfigSnippet(script, outPath, map[string]string{
				"ESHU_COLLECTOR_INSTANCES_JSON": input,
			})
			if err != nil {
				t.Fatalf("%s renderer failed on valid input: %v\n%s", file, err, out)
			}
			raw, err := os.ReadFile(outPath)
			if err != nil {
				t.Fatalf("read rendered instances.json: %v", err)
			}
			var decoded []struct {
				InstanceID    string `json:"instance_id"`
				Configuration string `json:"configuration"`
			}
			if err := json.Unmarshal(raw, &decoded); err != nil {
				t.Fatalf("%s rendered invalid JSON: %v\n%s", file, err, string(raw))
			}
			if len(decoded) != 2 || decoded[0].Configuration != `{"k":"v"}` || decoded[1].Configuration != "already-str" {
				t.Fatalf("%s rendered unexpected items: %+v", file, decoded)
			}

			for _, bad := range []string{"{not-json", `{"not":"a-list"}`, `["not-an-object"]`} {
				badOut, badErr := runWorkflowConfigSnippet(script, filepath.Join(t.TempDir(), "bad.json"), map[string]string{
					"ESHU_COLLECTOR_INSTANCES_JSON": bad,
				})
				if badErr == nil {
					t.Fatalf("%s renderer unexpectedly accepted %q", file, bad)
				}
				if !strings.Contains(badOut, "ESHU_COLLECTOR_INSTANCES_JSON") {
					t.Fatalf("%s renderer error %q does not name ESHU_COLLECTOR_INSTANCES_JSON", file, badOut)
				}
			}
		}
	})

	t.Run("observability overlay merge produces valid JSON with stringified configuration", func(t *testing.T) {
		t.Parallel()

		obsRawDoc := readComposeDocument(t, "docker-compose.remote-e2e.observability.yaml")
		script := extractPythonEntrypointScript(t, requireComposeService(t, obsRawDoc, "workflow-coordinator-config"))

		rendered := renderComposeConfig(t,
			"--env-file", ".env.remote-e2e.example",
			"-f", filepath.Join("compose", "docker-compose.remote-e2e.yaml"),
			"-f", filepath.Join("compose", "docker-compose.remote-e2e.observability.yaml"),
		)
		cfgEnv := rendered.Services["workflow-coordinator-config"].Environment

		outPath := filepath.Join(t.TempDir(), "instances.json")
		out, err := runWorkflowConfigSnippet(script, outPath, map[string]string{
			"ESHU_COLLECTOR_INSTANCES_JSON":               cfgEnv["ESHU_COLLECTOR_INSTANCES_JSON"],
			"ESHU_OBSERVABILITY_COLLECTOR_INSTANCES_JSON": cfgEnv["ESHU_OBSERVABILITY_COLLECTOR_INSTANCES_JSON"],
		})
		if err != nil {
			t.Fatalf("observability merge renderer failed: %v\n%s", err, out)
		}
		raw, err := os.ReadFile(outPath)
		if err != nil {
			t.Fatalf("read merged instances.json: %v", err)
		}
		var merged []struct {
			InstanceID    string `json:"instance_id"`
			Configuration string `json:"configuration"`
		}
		if err := json.Unmarshal(raw, &merged); err != nil {
			t.Fatalf("merged observability instances.json is invalid JSON: %v\n%s", err, string(raw))
		}
		seen := make(map[string]bool, len(merged))
		for _, item := range merged {
			seen[item.InstanceID] = true
			if !json.Valid([]byte(item.Configuration)) {
				t.Fatalf("instance %q has non-JSON stringified configuration: %q", item.InstanceID, item.Configuration)
			}
		}
		for _, wantID := range []string{
			"remote-e2e-git",
			"remote-e2e-vulnerability-intelligence",
			"remote-e2e-grafana",
			"remote-e2e-prometheus-mimir",
			"remote-e2e-loki",
			"remote-e2e-tempo",
		} {
			if !seen[wantID] {
				t.Fatalf("merged observability instances.json missing %q (got %d items)", wantID, len(merged))
			}
		}

		badOut, badErr := runWorkflowConfigSnippet(script, filepath.Join(t.TempDir(), "bad.json"), map[string]string{
			"ESHU_COLLECTOR_INSTANCES_JSON":               "[]",
			"ESHU_OBSERVABILITY_COLLECTOR_INSTANCES_JSON": "not-json",
		})
		if badErr == nil || !strings.Contains(badOut, "ESHU_OBSERVABILITY_COLLECTOR_INSTANCES_JSON") {
			t.Fatalf("observability renderer bad-input result: err=%v out=%q, want error naming ESHU_OBSERVABILITY_COLLECTOR_INSTANCES_JSON", badErr, badOut)
		}
	})
}

func assertRenderedClaimPlaneCollector(t *testing.T, doc composeConfigDoc, name string) {
	t.Helper()

	svc, ok := doc.Services[name]
	if !ok {
		t.Fatalf("missing collector service %q", name)
	}
	if got := svc.Environment["ESHU_WORKFLOW_CLAIM_PLANE_URL"]; got != claimPlaneDefaultURL {
		t.Fatalf("%s ESHU_WORKFLOW_CLAIM_PLANE_URL = %q, want %q", name, got, claimPlaneDefaultURL)
	}
	if _, ok := svc.DependsOn["claim-plane"]; !ok {
		t.Fatalf("%s missing depends_on claim-plane", name)
	}
}

func assertRenderedComponentExtensionCutover(t *testing.T, doc composeConfigDoc, name, producerID, producerVersion string) {
	t.Helper()

	assertRenderedClaimPlaneCollector(t, doc, name)
	svc := doc.Services[name]
	if got := svc.Environment["ESHU_EXTENSIONHOST_CUTOVER_ENABLED"]; got != "true" {
		t.Fatalf("%s ESHU_EXTENSIONHOST_CUTOVER_ENABLED = %q, want true", name, got)
	}
	if got := svc.Environment["ESHU_EXTENSIONHOST_CUTOVER_PRODUCER_ID"]; got != producerID {
		t.Fatalf("%s ESHU_EXTENSIONHOST_CUTOVER_PRODUCER_ID = %q, want %q", name, got, producerID)
	}
	if got := svc.Environment["ESHU_EXTENSIONHOST_CUTOVER_PRODUCER_VERSION"]; got != producerVersion {
		t.Fatalf("%s ESHU_EXTENSIONHOST_CUTOVER_PRODUCER_VERSION = %q, want %q", name, got, producerVersion)
	}
}

func renderComposeConfigWithEnv(t *testing.T, extraEnv map[string]string, args ...string) composeConfigDoc {
	t.Helper()

	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker not installed on PATH")
	}
	root := deployRepositoryRoot(t)
	cmdArgs := append([]string{"compose"}, args...)
	cmdArgs = append(cmdArgs, "config")
	cmd := exec.Command("docker", cmdArgs...)
	cmd.Dir = root
	env := append(cmd.Environ(), "ESHU_DEPLOY_CHECKOUT="+root)
	for k, v := range extraEnv {
		env = append(env, k+"="+v)
	}
	cmd.Env = env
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

func extractPythonEntrypointScript(t *testing.T, svc composeService) string {
	t.Helper()

	parts, ok := svc.Entrypoint.([]any)
	if !ok || len(parts) < 3 {
		t.Fatalf("workflow-coordinator-config entrypoint = %#v, want [python3 -c <script>]", svc.Entrypoint)
	}
	return fmt.Sprint(parts[2])
}

func runWorkflowConfigSnippet(script, outPath string, envVars map[string]string) (string, error) {
	patched := strings.ReplaceAll(script, "/config/instances.json", outPath)
	cmd := exec.Command("python3", "-c", patched)
	env := []string{"PATH=" + os.Getenv("PATH")}
	for k, v := range envVars {
		env = append(env, k+"="+v)
	}
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	return string(out), err
}
