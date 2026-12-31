// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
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

func renderComposeConfigWithCleanEnv(t *testing.T, extraEnv map[string]string, args ...string) composeConfigDoc {
	t.Helper()

	requireDockerOnPATH(t)

	root := deployRepositoryRoot(t)
	cmdArgs := append([]string{"compose"}, args...)
	cmdArgs = append(cmdArgs, "config")
	cmd := exec.Command("docker", cmdArgs...)
	cmd.Dir = root

	stripKeys := map[string]bool{
		"ESHU_DEPLOY_CHECKOUT":   true,
		"ESHU_REPO_ROOT":         true,
		"ESHU_IMAGE":             true,
		"ESHU_API_IMAGE":         true,
		"ESHU_MCP_IMAGE":         true,
		"ESHU_MOCK_OIDC_IMAGE":   true,
		"ESHU_MOCK_GITHUB_IMAGE": true,
	}
	env := make([]string, 0, len(os.Environ())+len(extraEnv)+1)
	for _, entry := range os.Environ() {
		key, _, ok := strings.Cut(entry, "=")
		if ok && stripKeys[key] {
			continue
		}
		env = append(env, entry)
	}
	env = append(env, "ESHU_DEPLOY_CHECKOUT="+root)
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

// TestComposeE2EUsesPrebuiltDigestPinnedImages pins that the E2E Compose stack
// (and its mutation overlay) runs entirely on overridable digest-pinned GHCR
// images with zero source builds, zero `image: !reset null`, zero
// ESHU_REPO_ROOT dependency, and distroless commands (with no curl healthcheck)
// on `eshu` and `mcp-server`.
func TestComposeE2EUsesPrebuiltDigestPinnedImages(t *testing.T) {
	t.Parallel()

	raw := readRepositoryFile(t, deployRepositoryRoot(t), "compose/docker-compose.e2e.yaml")
	if strings.Contains(raw, "!reset null") {
		t.Fatal("docker-compose.e2e.yaml must not contain image: !reset null")
	}
	if strings.Contains(strings.ToLower(raw), "eshu_repo_root") {
		t.Fatal("docker-compose.e2e.yaml must not reference ESHU_REPO_ROOT")
	}

	const (
		wantCoreDefault       = "ghcr.io/eshu-hq/eshu:sha-aa07379faaf1fb6f157bf87d6299eaa21deefdec@sha256:6d3ef559ea530eb10ec506b10ab24622033b6863a8e4c6772f440c0553359507"
		wantAPIDefault        = "ghcr.io/eshu-hq/eshu-api:0.7.0@sha256:0c4961d840b6b0ecb55ab9213d42633df11024d66fb71c53ce705ee7b55237b1"
		wantMCPDefault        = "ghcr.io/eshu-hq/eshu-mcp:0.3.2@sha256:e1583b1239748e86e6d983e26b0bca1feb9f04e6100c55e6569d1eec9b500d04"
		wantMockOIDCDefault   = "ghcr.io/eshu-hq/mock-oidc-idp:sha-79c42914d444381a195db5fa19c3e68c93ea38ff@sha256:7523dc777e7b15e860e2bef30e5dbd9ae46648ada3ff92ca8bee32ad192c77a7"
		wantMockGitHubDefault = "ghcr.io/eshu-hq/mock-github:sha-79c42914d444381a195db5fa19c3e68c93ea38ff@sha256:886dfe78d4aa96e449c3ec65e83e9c6f99f19fb299c05a4ef1ca8f872f73d057"
	)

	rawDoc := readComposeDocument(t, "docker-compose.e2e.yaml")
	mutationRawDoc := readComposeDocument(t, "docker-compose.e2e.mutation.yaml")
	for _, parsed := range []struct {
		file string
		doc  composeDocument
	}{
		{file: "docker-compose.e2e.yaml", doc: rawDoc},
		{file: "docker-compose.e2e.mutation.yaml", doc: mutationRawDoc},
	} {
		for name, svc := range parsed.doc.Services {
			if svc.Build != nil {
				t.Fatalf("%s service %q must not declare a build: block (got %#v)", parsed.file, name, svc.Build)
			}
		}
	}
	wantRawImages := map[string]string{
		"db-migrate":          "${ESHU_IMAGE:-" + wantCoreDefault + "}",
		"workspace-setup":     "${ESHU_IMAGE:-" + wantCoreDefault + "}",
		"mock-oidc-idp":       "${ESHU_MOCK_OIDC_IMAGE:-" + wantMockOIDCDefault + "}",
		"mock-oidc-idp-admin": "${ESHU_MOCK_OIDC_IMAGE:-" + wantMockOIDCDefault + "}",
		"mock-github":         "${ESHU_MOCK_GITHUB_IMAGE:-" + wantMockGitHubDefault + "}",
	}
	for name, want := range wantRawImages {
		svc := requireComposeService(t, rawDoc, name)
		if svc.Image != want {
			t.Fatalf("raw %s image = %q, want %q", name, svc.Image, want)
		}
	}
	for _, inherited := range []string{"eshu", "mcp-server"} {
		svc := requireComposeService(t, rawDoc, inherited)
		if svc.Image != "" {
			t.Fatalf("raw %s image = %q, want empty (inherit from docker-compose.yaml)", inherited, svc.Image)
		}
		if svc.Command != nil {
			t.Fatalf("raw %s command = %#v, want nil (inherit distroless command from docker-compose.yaml)", inherited, svc.Command)
		}
		if len(svc.Healthcheck) != 0 {
			t.Fatalf("raw %s healthcheck = %#v, want none (distroless image has no curl)", inherited, svc.Healthcheck)
		}
	}

	composeFile := filepath.Join("compose", "docker-compose.e2e.yaml")
	mutationFile := filepath.Join("compose", "docker-compose.e2e.mutation.yaml")

	t.Run("default rendered config without ESHU_REPO_ROOT", func(t *testing.T) {
		t.Parallel()

		doc := renderComposeConfigWithCleanEnv(t, nil, "-f", composeFile)
		for name, svc := range doc.Services {
			if svc.Build.Context != "" || svc.Build.Dockerfile != "" {
				t.Fatalf("rendered %s unexpectedly has build config: %+v", name, svc.Build)
			}
			if rawDep, ok := svc.DependsOn["eshu"]; ok {
				if fields, ok := rawDep.(map[string]any); ok && fields["condition"] == "service_healthy" {
					t.Fatalf("service %s depends on eshu with service_healthy; distroless eshu-api has no healthcheck", name)
				}
			}
		}

		wantRenderedImages := map[string]string{
			"db-migrate":          wantCoreDefault,
			"workspace-setup":     wantCoreDefault,
			"eshu":                wantAPIDefault,
			"mcp-server":          wantMCPDefault,
			"mock-oidc-idp":       wantMockOIDCDefault,
			"mock-oidc-idp-admin": wantMockOIDCDefault,
			"mock-github":         wantMockGitHubDefault,
		}
		for name, want := range wantRenderedImages {
			svc, ok := doc.Services[name]
			if !ok {
				t.Fatalf("missing service %q in rendered e2e config", name)
			}
			if svc.Image != want {
				t.Fatalf("rendered %s image = %q, want %q", name, svc.Image, want)
			}
			if !strings.HasPrefix(svc.Image, "ghcr.io/eshu-hq/") || !digestedImageRef.MatchString(svc.Image) {
				t.Fatalf("rendered %s image %q is not a digest-pinned GHCR reference", name, svc.Image)
			}
		}

		api := doc.Services["eshu"]
		if got, want := fmt.Sprint(api.Command), "[-addr=:8080]"; got != want {
			t.Fatalf("eshu command = %s, want %s (distroless /eshu-api entrypoint)", got, want)
		}
		if api.Healthcheck.Test != nil {
			t.Fatalf("eshu healthcheck = %#v, want none (distroless image has no curl)", api.Healthcheck)
		}

		mcp := doc.Services["mcp-server"]
		if got, want := fmt.Sprint(mcp.Command), "[-addr=:8080 -core-base-url=http://eshu:8080]"; got != want {
			t.Fatalf("mcp-server command = %s, want %s (distroless /eshu-mcp entrypoint)", got, want)
		}
		if mcp.Healthcheck.Test != nil {
			t.Fatalf("mcp-server healthcheck = %#v, want none (distroless image has no curl)", mcp.Healthcheck)
		}
		if dep, ok := mcp.DependsOn["eshu"].(map[string]any); !ok || dep["condition"] != "service_started" {
			t.Fatalf("mcp-server depends_on.eshu = %#v, want condition service_started", mcp.DependsOn["eshu"])
		}
	})

	t.Run("image env overrides apply cleanly", func(t *testing.T) {
		t.Parallel()

		overrides := map[string]string{
			"ESHU_IMAGE":             "ghcr.io/eshu-hq/eshu:custom@sha256:1111111111111111111111111111111111111111111111111111111111111111",
			"ESHU_API_IMAGE":         "ghcr.io/eshu-hq/eshu-api:custom@sha256:2222222222222222222222222222222222222222222222222222222222222222",
			"ESHU_MCP_IMAGE":         "ghcr.io/eshu-hq/eshu-mcp:custom@sha256:3333333333333333333333333333333333333333333333333333333333333333",
			"ESHU_MOCK_OIDC_IMAGE":   "ghcr.io/eshu-hq/mock-oidc-idp:custom@sha256:4444444444444444444444444444444444444444444444444444444444444444",
			"ESHU_MOCK_GITHUB_IMAGE": "ghcr.io/eshu-hq/mock-github:custom@sha256:5555555555555555555555555555555555555555555555555555555555555555",
		}
		doc := renderComposeConfigWithCleanEnv(t, overrides, "-f", composeFile)
		want := map[string]string{
			"db-migrate":          overrides["ESHU_IMAGE"],
			"workspace-setup":     overrides["ESHU_IMAGE"],
			"eshu":                overrides["ESHU_API_IMAGE"],
			"mcp-server":          overrides["ESHU_MCP_IMAGE"],
			"mock-oidc-idp":       overrides["ESHU_MOCK_OIDC_IMAGE"],
			"mock-oidc-idp-admin": overrides["ESHU_MOCK_OIDC_IMAGE"],
			"mock-github":         overrides["ESHU_MOCK_GITHUB_IMAGE"],
		}
		for name, wantImg := range want {
			if got := doc.Services[name].Image; got != wantImg {
				t.Fatalf("overridden %s image = %q, want %q", name, got, wantImg)
			}
		}
	})

	t.Run("mutation overlay renders cleanly over distroless prebuilt mcp-server", func(t *testing.T) {
		t.Parallel()

		doc := renderComposeConfigWithCleanEnv(t, nil, "-f", composeFile, "-f", mutationFile)
		for name, svc := range doc.Services {
			if svc.Build.Context != "" || svc.Build.Dockerfile != "" {
				t.Fatalf("mutated %s unexpectedly has build config: %+v", name, svc.Build)
			}
		}
		mcp, ok := doc.Services["mcp-server"]
		if !ok {
			t.Fatal("missing mcp-server in rendered mutation config")
		}
		if mcp.Image != wantMCPDefault {
			t.Fatalf("mutated mcp-server image = %q, want %q", mcp.Image, wantMCPDefault)
		}
		if got, want := fmt.Sprint(mcp.Command), "[-addr=:8080 -core-base-url=http://eshu:8080]"; got != want {
			t.Fatalf("mutated mcp-server command = %s, want %s", got, want)
		}
		if mcp.Environment["ESHU_AUTH_RESOURCE_URI"] != "" {
			t.Fatalf("mutated ESHU_AUTH_RESOURCE_URI = %q, want empty", mcp.Environment["ESHU_AUTH_RESOURCE_URI"])
		}
		if mcp.Environment["ESHU_MCP_ALLOW_UNAUTHENTICATED"] != "true" {
			t.Fatalf("mutated ESHU_MCP_ALLOW_UNAUTHENTICATED = %q, want true", mcp.Environment["ESHU_MCP_ALLOW_UNAUTHENTICATED"])
		}
		if mcp.Environment["ESHU_HOME"] != "/tmp/eshu-mutation-home/.eshu" {
			t.Fatalf("mutated ESHU_HOME = %q, want /tmp/eshu-mutation-home/.eshu", mcp.Environment["ESHU_HOME"])
		}
	})
}
