// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"fmt"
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
	wantMCPImage := "${ESHU_MCP_IMAGE:-ghcr.io/eshu-hq/eshu-mcp:0.3.0@sha256:02f166a064a50a009cf10fb3ea17c4a9b475b24466f26370b246ba6862c1b290}"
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

	wantCoreImage := "${ESHU_IMAGE:-ghcr.io/eshu-hq/eshu:0.1.0}"
	for _, name := range []string{
		"db-migrate", "workspace-setup", "bootstrap-index", "core-api",
		"ingester", "resolution-engine", "projector",
		"component-extension-collector", "workflow-coordinator", "webhook-intake",
	} {
		service := requireComposeService(t, doc, name)
		if service.Image != wantCoreImage {
			t.Fatalf("%s image = %q, want %q", name, service.Image, wantCoreImage)
		}
	}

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
