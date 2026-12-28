// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestComposeE2EMcpServerSetsAuthorizationServers pins that the E2E
// mcp-server service configures ESHU_AUTH_AUTHORIZATION_SERVERS (issue
// #9731, stack gap). Without it satellite discovery is 404 forever because
// DiscoveryConfigFromEnv needs both ESHU_AUTH_RESOURCE_URI and at least one
// issuer. The value defaults to the in-network mock IdP issuer so the E2E
// ShapeB discovery doc lists exactly that issuer.
func TestComposeE2EMcpServerSetsAuthorizationServers(t *testing.T) {
	t.Parallel()

	doc := readComposeDocument(t, "docker-compose.e2e.yaml")
	service := requireComposeService(t, doc, "mcp-server")
	raw, ok := service.Environment["ESHU_AUTH_AUTHORIZATION_SERVERS"]
	if !ok {
		t.Fatal("compose env ESHU_AUTH_AUTHORIZATION_SERVERS missing on mcp-server (issue #9731)")
	}
	value, ok := raw.(string)
	if !ok || strings.TrimSpace(value) == "" {
		t.Fatalf("compose env ESHU_AUTH_AUTHORIZATION_SERVERS = %#v, want non-empty issuer list", raw)
	}
	if !strings.Contains(value, "mock-oidc-idp:8080") {
		t.Fatalf("compose env ESHU_AUTH_AUTHORIZATION_SERVERS = %q, want it to name the mock IdP issuer (mock-oidc-idp:8080)", value)
	}
	// Pin the ESHU_E2E_MOCK_OIDC_ISSUER_URL override indirection, not just
	// its default: a hardcoded literal would still name the mock issuer
	// while silently breaking the stay-in-sync contract with mock-oidc-idp's
	// MOCK_OIDC_ISSUER_URL above.
	if !strings.Contains(value, "ESHU_E2E_MOCK_OIDC_ISSUER_URL") {
		t.Fatalf("compose env ESHU_AUTH_AUTHORIZATION_SERVERS = %q, want the ESHU_E2E_MOCK_OIDC_ISSUER_URL override indirection, not a hardcoded literal", value)
	}
}

// TestComposeE2ECoreCarriesSameAuthResourceURI pins that the E2E core API
// service (`eshu`) carries the same ESHU_AUTH_RESOURCE_URI as `mcp-server`
// (eshu-hq/eshu#9760). The satellite verifies a caller's JWT at the edge and
// then forwards the verbatim Authorization header to core on tools/call; core
// builds its OIDC bearer resolver only when ESHU_AUTH_RESOURCE_URI is set, and
// otherwise answers `unauthenticated`. The value must be the same expression
// on both services so the two cannot drift.
func TestComposeE2ECoreCarriesSameAuthResourceURI(t *testing.T) {
	t.Parallel()

	doc := readComposeDocument(t, "docker-compose.e2e.yaml")
	core := requireComposeService(t, doc, "eshu")
	mcp := requireComposeService(t, doc, "mcp-server")

	mcpRaw, ok := mcp.Environment["ESHU_AUTH_RESOURCE_URI"]
	if !ok {
		t.Fatal("compose env ESHU_AUTH_RESOURCE_URI missing on mcp-server")
	}
	mcpValue, ok := mcpRaw.(string)
	if !ok || strings.TrimSpace(mcpValue) == "" {
		t.Fatalf("mcp-server ESHU_AUTH_RESOURCE_URI = %#v, want a non-empty resource URI", mcpRaw)
	}

	// Pin the ESHU_E2E_MCP_PORT indirection, not just equality: a hardcoded
	// literal on both services would still match while drifting from the
	// published mcp-server port the scripted OAuth client requests.
	if !strings.Contains(mcpValue, "ESHU_E2E_MCP_PORT") {
		t.Fatalf("mcp-server ESHU_AUTH_RESOURCE_URI = %q, want the ESHU_E2E_MCP_PORT indirection", mcpValue)
	}

	coreRaw, ok := core.Environment["ESHU_AUTH_RESOURCE_URI"]
	if !ok {
		t.Fatal("compose env ESHU_AUTH_RESOURCE_URI missing on eshu (core API): " +
			"core cannot verify satellite-forwarded JWTs and answers unauthenticated (eshu#9760)")
	}
	coreValue, ok := coreRaw.(string)
	if !ok {
		t.Fatalf("eshu ESHU_AUTH_RESOURCE_URI = %#v, want a string", coreRaw)
	}
	if coreValue != mcpValue {
		t.Fatalf("eshu ESHU_AUTH_RESOURCE_URI = %q, want the same expression as mcp-server %q", coreValue, mcpValue)
	}
}

// TestComposeE2EOidcStaticFixtureMountsParameterizable pins that both
// env/file OIDC provider fixtures mounted on the E2E core API service are
// overridable through an environment variable, not just the config
// (eshu-hq/eshu-deploy#120). A sibling suite that points
// ESHU_E2E_OIDC_STATIC_CONFIG_PATH at a variant config that uses a
// different client secret must also be able to mount that secret; a
// hardcoded secret path silently mounts the original fixture instead.
// Defaults stay byte-identical to the historical paths.
func TestComposeE2EOidcStaticFixtureMountsParameterizable(t *testing.T) {
	t.Parallel()

	doc := readComposeDocument(t, "docker-compose.e2e.yaml")
	core := requireComposeService(t, doc, "eshu")

	assertComposeVolumeContains(t, core,
		"${ESHU_E2E_OIDC_STATIC_CONFIG_PATH:-./apps/console/e2e/fixtures/oidc-static-config.json}:/e2e/oidc-static-config.json:ro")
	assertComposeVolumeContains(t, core,
		"${ESHU_E2E_OIDC_STATIC_CLIENT_SECRET_PATH:-./apps/console/e2e/fixtures/oidc-static-client-secret}:/e2e/oidc-static-client-secret:ro")
}

// TestComposeE2EOidcStaticClientSecretMountRendered verifies the rendered
// bind mount for /e2e/oidc-static-client-secret: with no override it keeps
// the default apps/console fixture path, and with
// ESHU_E2E_OIDC_STATIC_CLIENT_SECRET_PATH set it mounts exactly that host
// path, read-only (eshu-hq/eshu-deploy#120).
func TestComposeE2EOidcStaticClientSecretMountRendered(t *testing.T) {
	t.Parallel()

	deployRoot := canonicalHostPath(deployRepositoryRoot(t))
	composeFile := filepath.Join("compose", "docker-compose.e2e.yaml")

	t.Run("default fixture path", func(t *testing.T) {
		t.Parallel()

		doc := renderComposeOverlayConfig(t,
			map[string]string{"ESHU_DEPLOY_CHECKOUT": deployRoot},
			"-f", composeFile)
		svc, ok := doc.Services["eshu"]
		if !ok {
			t.Fatal("missing eshu service in rendered e2e compose config")
		}
		vol := requireBindMount(t, "eshu", svc, "/e2e/oidc-static-client-secret")
		wantSuffix := filepath.Join("apps", "console", "e2e", "fixtures", "oidc-static-client-secret")
		if got := canonicalHostPath(vol.Source); !strings.HasSuffix(got, wantSuffix) {
			t.Fatalf("default client-secret mount source = %q, want suffix %q", got, wantSuffix)
		}
		if !vol.ReadOnly {
			t.Fatal("client-secret mount must be read-only")
		}
	})

	t.Run("ESHU_E2E_OIDC_STATIC_CLIENT_SECRET_PATH override", func(t *testing.T) {
		t.Parallel()

		override := filepath.Join(t.TempDir(), "oidc-static-client-secret")
		doc := renderComposeOverlayConfig(t,
			map[string]string{
				"ESHU_DEPLOY_CHECKOUT":                    deployRoot,
				"ESHU_E2E_OIDC_STATIC_CLIENT_SECRET_PATH": override,
			},
			"-f", composeFile)
		svc, ok := doc.Services["eshu"]
		if !ok {
			t.Fatal("missing eshu service in rendered e2e compose config")
		}
		vol := requireBindMount(t, "eshu", svc, "/e2e/oidc-static-client-secret")
		if got := canonicalHostPath(vol.Source); got != canonicalHostPath(override) {
			t.Fatalf("overridden client-secret mount source = %q, want %q", got, override)
		}
		if !vol.ReadOnly {
			t.Fatal("client-secret mount must be read-only")
		}
	})
}
