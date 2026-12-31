// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// TestDefaultComposeUsesNeo4jAndPrebuiltGAImages pins the zero-clone
// quickstart contract (eshu-deploy#100): the default stack runs Neo4j (the
// sole supported graph backend) and the published GA images, so
// `docker compose -f compose/docker-compose.yaml up -d` works from an
// eshu-deploy checkout alone with no eshu source tree and no --build.
func TestDefaultComposeUsesNeo4jAndPrebuiltGAImages(t *testing.T) {
	t.Parallel()

	raw := readRepositoryFile(t, deployRepositoryRoot(t), "compose/docker-compose.yaml")
	lower := strings.ToLower(raw)
	for _, forbidden := range []string{"nornicdb", "nornic", "eshu_repo_root", "/app-src"} {
		if strings.Contains(lower, forbidden) {
			t.Fatalf("default compose must not reference %q (issue #100 zero-clone quickstart)", forbidden)
		}
	}
	if strings.Contains(raw, "build:") {
		t.Fatal("default compose must not require a source build (no build: blocks)")
	}

	doc := readComposeDocument(t, "docker-compose.yaml")
	if _, ok := doc.Services["nornicdb"]; ok {
		t.Fatal("default compose still declares a nornicdb service")
	}
	neo4j := requireComposeService(t, doc, "neo4j")
	if want := "${NEO4J_IMAGE:-" + neo4jCompatibilityImage + "}"; neo4j.Image != want {
		t.Fatalf("neo4j image = %q, want %q", neo4j.Image, want)
	}

	api := requireComposeService(t, doc, "eshu")
	wantAPIImage := "${ESHU_API_IMAGE:-ghcr.io/eshu-hq/eshu-api:0.7.0@sha256:0c4961d840b6b0ecb55ab9213d42633df11024d66fb71c53ce705ee7b55237b1}"
	if api.Image != wantAPIImage {
		t.Fatalf("eshu image = %q, want %q", api.Image, wantAPIImage)
	}
	if got, want := fmt.Sprint(api.Command), "[-addr=:8080]"; got != want {
		t.Fatalf("eshu command = %s, want %s (distroless /eshu-api entrypoint)", got, want)
	}
	assertComposeEnv(t, api, "ESHU_GRAPH_BACKEND", "neo4j")
	assertComposeEnv(t, api, "ESHU_API_GRAPH_READ_URI", "bolt://neo4j:7687")
	assertComposeEnv(t, api, "ESHU_API_GRAPH_READ_USERNAME", "neo4j")
	assertComposeEnv(t, api, "ESHU_API_GRAPH_READ_PASSWORD", "${ESHU_NEO4J_PASSWORD:-change-me}")
	assertComposeEnv(t, api, "ESHU_API_GRAPH_READ_DATABASE", "neo4j")
	if len(api.Healthcheck) != 0 {
		t.Fatalf("eshu healthcheck = %#v, want none (distroless image has no curl)", api.Healthcheck)
	}

	mcp := requireComposeService(t, doc, "mcp-server")
	wantMCPImage := "${ESHU_MCP_IMAGE:-ghcr.io/eshu-hq/eshu-mcp:0.3.2@sha256:e1583b1239748e86e6d983e26b0bca1feb9f04e6100c55e6569d1eec9b500d04}"
	if mcp.Image != wantMCPImage {
		t.Fatalf("mcp-server image = %q, want %q", mcp.Image, wantMCPImage)
	}
	if got, want := fmt.Sprint(mcp.Command), "[-addr=:8080 -core-base-url=http://eshu:8080]"; got != want {
		t.Fatalf("mcp-server command = %s, want %s (distroless /eshu-mcp entrypoint)", got, want)
	}
	if len(mcp.Healthcheck) != 0 {
		t.Fatalf("mcp-server healthcheck = %#v, want none (distroless image has no curl)", mcp.Healthcheck)
	}
	assertComposeDependencyCondition(t, mcp, "eshu", "service_started")

	if _, ok := doc.Services["core-api"]; ok {
		t.Fatal("default compose still declares retired core-api service (removed in core v0.1.1)")
	}

	wantCoreImage := "${ESHU_IMAGE:-ghcr.io/eshu-hq/eshu:0.1.1@sha256:772ab9250e23e80616be43cc3d9dd94493cee527f420f7d61e523225ec4fa7a5}"
	// workflow-coordinator runs the prebuilt eshu-workflow satellite image
	// (verified in compose_workflow_satellite_test.go), not the core image.
	for _, name := range []string{
		"db-migrate", "workspace-setup", "bootstrap-index",
		"ingester", "resolution-engine", "projector",
		"component-extension-collector", "webhook-intake",
	} {
		service := requireComposeService(t, doc, name)
		if service.Image != wantCoreImage {
			t.Fatalf("%s image = %q, want %q", name, service.Image, wantCoreImage)
		}
	}

	wantPostgresImage := "${POSTGRES_IMAGE:-postgres:18-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5}"
	for _, name := range []string{"postgres", "db-api-roles", "workflow-db-init"} {
		service := requireComposeService(t, doc, name)
		if service.Image != wantPostgresImage {
			t.Fatalf("%s image = %q, want %q", name, service.Image, wantPostgresImage)
		}
	}

	wantPythonImage := "${PYTHON_IMAGE:-python:3.13-alpine@sha256:2dafa4c95926379dcc636436837cce19e084c7c42cf65f141e011529febca06e}"
	if got := requireComposeService(t, doc, "workflow-coordinator-config").Image; got != wantPythonImage {
		t.Fatalf("workflow-coordinator-config image = %q, want %q", got, wantPythonImage)
	}

	// Every service in the default Compose stack must default to an immutable
	// digest-pinned reference so no floating tag slips in.
	for name, service := range doc.Services {
		defaultRef := service.Image
		if strings.HasPrefix(defaultRef, "${") && strings.HasSuffix(defaultRef, "}") {
			if _, after, ok := strings.Cut(defaultRef, ":-"); ok {
				defaultRef = strings.TrimSuffix(after, "}")
			}
		}
		if !digestedImageRef.MatchString(defaultRef) {
			t.Fatalf("default compose service %q image %q (default %q) is not digest-pinned", name, service.Image, defaultRef)
		}
	}

	projector := requireComposeService(t, doc, "projector")
	if got, want := fmt.Sprint(projector.Command), "[/usr/local/bin/eshu-ingester --role=project]"; got != want {
		t.Fatalf("projector command = %s, want %s", got, want)
	}
	webhookIntake := requireComposeService(t, doc, "webhook-intake")
	if got, want := fmt.Sprint(webhookIntake.Command), "[/usr/local/bin/eshu-ingester --role=project]"; got != want {
		t.Fatalf("webhook-intake command = %s, want %s", got, want)
	}
	assertComposeEnv(t, webhookIntake, "ESHU_WEBHOOK_INTAKE_LISTEN", ":8088")
	webhookSat := requireComposeService(t, doc, "webhook-satellite")
	assertComposeEnv(t, webhookSat, "ESHU_WEBHOOK_INTAKE_URL", "http://webhook-intake:8088")

	for _, name := range []string{"db-migrate", "bootstrap-index", "ingester", "resolution-engine", "projector"} {
		service := requireComposeService(t, doc, name)
		assertComposeEnv(t, service, "ESHU_GRAPH_BACKEND", "neo4j")
		assertComposeEnv(t, service, "DEFAULT_DATABASE", "neo4j")
		assertComposeEnv(t, service, "NEO4J_URI", "bolt://neo4j:7687")
	}
	assertComposeDependencyCondition(t, requireComposeService(t, doc, "db-migrate"), "neo4j", "service_healthy")

	// No service may gate on the API being healthy: the distroless API
	// image cannot run a curl healthcheck.
	for name, service := range doc.Services {
		deps, ok := service.DependsOn.(map[string]any)
		if !ok {
			continue
		}
		rawDep, ok := deps["eshu"]
		if !ok {
			continue
		}
		if fields, ok := rawDep.(map[string]any); ok && fields["condition"] == "service_healthy" {
			t.Fatalf("service %s depends on eshu with service_healthy; the distroless API has no healthcheck", name)
		}
	}
}

// TestSourceBuiltStacksRestoreBuildContractOverPrebuiltDefault pins the
// source-build contract of every source-built stack that extends
// docker-compose.yaml (demo and remote-e2e; docker-compose.e2e.yaml consumes
// prebuilt digest-pinned images and is verified in compose_e2e_mcp_auth_test.go).
// The default stack is prebuilt (published images, distroless entrypoint
// commands, no curl healthchecks on eshu/mcp-server), so each extending
// source-built service must reset the inherited image, restore
// build.context=${ESHU_REPO_ROOT:-.}, and (for eshu/mcp-server) restore the
// /usr/local/bin command and curl healthcheck the source image provides.
// Not parallel: it sets ESHU_REPO_ROOT to a sentinel via t.Setenv.
func TestSourceBuiltStacksRestoreBuildContractOverPrebuiltDefault(t *testing.T) {
	sentinel := filepath.Join(t.TempDir(), "sentinel-eshu")
	if resolved, err := filepath.EvalSymlinks(filepath.Dir(sentinel)); err == nil {
		sentinel = filepath.Join(resolved, filepath.Base(sentinel))
	}
	t.Setenv("ESHU_REPO_ROOT", sentinel)

	cases := []struct {
		name     string
		args     []string
		services []string
	}{
		{
			name:     "demo",
			args:     []string{"-f", filepath.Join("compose", "docker-compose.demo.yaml")},
			services: []string{"db-migrate", "workspace-setup", "eshu", "mcp-server"},
		},
		{
			name: "remote-e2e",
			args: []string{
				"--env-file", ".env.remote-e2e.example",
				"-f", filepath.Join("compose", "docker-compose.remote-e2e.yaml"),
			},
			services: []string{
				"db-migrate", "workspace-setup", "resolution-engine",
				"bootstrap-index", "eshu", "mcp-server", "ingester",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			doc := renderComposeConfig(t, tc.args...)
			for _, name := range tc.services {
				service, ok := doc.Services[name]
				if !ok {
					t.Fatalf("missing service %q", name)
				}
				if service.Image != "" {
					t.Fatalf("%s image = %q, want empty (source build must not tag the prebuilt default image)", name, service.Image)
				}
				if service.Build.Context != sentinel {
					t.Fatalf("%s build.context = %q, want ESHU_REPO_ROOT sentinel %q", name, service.Build.Context, sentinel)
				}
				if service.Build.Dockerfile != "Dockerfile" {
					t.Fatalf("%s build.dockerfile = %q, want Dockerfile", name, service.Build.Dockerfile)
				}
			}

			api := doc.Services["eshu"]
			if got := fmt.Sprint(api.Command); !strings.HasPrefix(got, "[/usr/local/bin/eshu-api") {
				t.Fatalf("eshu command = %s, want /usr/local/bin/eshu-api (source image), not the distroless default", got)
			}
			if api.Healthcheck.Test == nil {
				t.Fatal("eshu healthcheck missing, want the source image curl /health check")
			}

			mcp := doc.Services["mcp-server"]
			if got := fmt.Sprint(mcp.Command); !strings.HasPrefix(got, "[/usr/local/bin/eshu-mcp-server") {
				t.Fatalf("mcp-server command = %s, want /usr/local/bin/eshu-mcp-server (source image), not the distroless default", got)
			}
			if mcp.Healthcheck.Test == nil {
				t.Fatal("mcp-server healthcheck missing, want the source image curl /healthz check")
			}
		})
	}
}
