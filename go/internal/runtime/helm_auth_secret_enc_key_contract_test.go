// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"path/filepath"
	"strings"
	"testing"
)

func assertSingleAuthDEKSecretEnv(t *testing.T, container map[string]any, secretName, secretKey string) {
	t.Helper()

	count := 0
	for _, entry := range helmMapSlice(container["env"]) {
		if helmString(entry["name"]) == "ESHU_AUTH_SECRET_ENC_KEY" {
			count++
			if _, hasLiteral := entry["value"]; hasLiteral {
				t.Fatalf("ESHU_AUTH_SECRET_ENC_KEY unexpectedly carries a literal value: %#v", entry)
			}
		}
	}
	if count != 1 {
		t.Fatalf("ESHU_AUTH_SECRET_ENC_KEY env count = %d, want 1", count)
	}
	assertHelmSecretEnv(t, helmEnvByName(container), "ESHU_AUTH_SECRET_ENC_KEY", secretName, secretKey)
}

func assertAuthDEKEnvAbsent(t *testing.T, container map[string]any) {
	t.Helper()

	if entry, present := helmEnvByName(container)["ESHU_AUTH_SECRET_ENC_KEY"]; present {
		t.Fatalf("ESHU_AUTH_SECRET_ENC_KEY unexpectedly present: %#v", entry)
	}
}

func TestHelmAuthSecretEncKeyDefaultAndCustomMounts(t *testing.T) {
	t.Parallel()

	t.Run("default render mounts identical secretKeyRef on extractedApi and mcpServer", func(t *testing.T) {
		t.Parallel()

		manifests := renderDefaultHelmChart(t)
		for _, target := range []struct {
			deployment string
			container  string
		}{
			{deployment: "eshu-extracted-api", container: "extracted-api"},
			{deployment: "eshu-mcp-server", container: "mcp-server"},
		} {
			dep := requireHelmManifest(t, manifests, "Deployment", target.deployment)
			c := requireHelmContainer(t, dep, target.container)
			assertSingleAuthDEKSecretEnv(t, c, "eshu-auth-secret-enc-key", "key")
		}
	})

	t.Run("legacy api opt-in mounts identical auth.secretEncKey", func(t *testing.T) {
		t.Parallel()

		manifests := renderHelmChart(t, "--set", "api.enabled=true", "--set", "api.headless=false")
		dep := requireHelmManifest(t, manifests, "Deployment", "eshu-api")
		c := requireHelmContainer(t, dep, "eshu")
		assertSingleAuthDEKSecretEnv(t, c, "eshu-auth-secret-enc-key", "key")
	})

	t.Run("custom auth.secretEncKey propagates identically to extractedApi, mcpServer, and legacy api", func(t *testing.T) {
		t.Parallel()

		manifests := renderHelmChart(
			t,
			"--set", "api.enabled=true",
			"--set", "auth.secretEncKey.secretName=custom-dek-secret",
			"--set", "auth.secretEncKey.key=dek-b64",
		)
		for _, target := range []struct {
			deployment string
			container  string
		}{
			{deployment: "eshu-api", container: "eshu"},
			{deployment: "eshu-extracted-api", container: "extracted-api"},
			{deployment: "eshu-mcp-server", container: "mcp-server"},
		} {
			dep := requireHelmManifest(t, manifests, "Deployment", target.deployment)
			c := requireHelmContainer(t, dep, target.container)
			assertSingleAuthDEKSecretEnv(t, c, "custom-dek-secret", "dek-b64")
		}
	})
}

func TestHelmAuthSecretEncKeyClearAndAlternativeOverrides(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name              string
		args              []string
		wantEAExtraDEK    bool
		wantEAExtraSecret string
		wantEAExtraKey    string
	}{
		{
			name: "bootstrap mode disabled via global env",
			args: []string{
				"--set", "auth.secretEncKey.secretName=",
				"--set", "env.ESHU_AUTH_BOOTSTRAP_MODE=disabled",
			},
		},
		{
			name: "bootstrap mode sso-only via extractedApi.env",
			args: []string{
				"--set", "auth.secretEncKey.secretName=",
				"--set", "extractedApi.env.ESHU_AUTH_BOOTSTRAP_MODE=sso-only",
			},
		},
		{
			name: "bootstrap mode sso-only via extractedApi.extraEnv",
			args: []string{
				"--set", "auth.secretEncKey.secretName=",
				"--set", "extractedApi.extraEnv[0].name=ESHU_AUTH_BOOTSTRAP_MODE",
				"--set", "extractedApi.extraEnv[0].value=sso-only",
			},
		},
		{
			name: "key file via extractedApi.env satisfies generated bootstrap mode",
			args: []string{
				"--set", "auth.secretEncKey.secretName=",
				"--set", "extractedApi.env.ESHU_AUTH_SECRET_ENC_KEY_FILE=/etc/eshu/auth-enc-key/key",
			},
		},
		{
			name: "key file via global env satisfies generated bootstrap mode",
			args: []string{
				"--set", "auth.secretEncKey.secretName=",
				"--set", "env.ESHU_AUTH_SECRET_ENC_KEY_FILE=/etc/eshu/auth-enc-key/key",
			},
		},
		{
			name: "extractedApi.extraEnv secretKeyRef satisfies generated bootstrap mode",
			args: []string{
				"--set", "auth.secretEncKey.secretName=",
				"--set", "extractedApi.extraEnv[0].name=ESHU_AUTH_SECRET_ENC_KEY",
				"--set", "extractedApi.extraEnv[0].valueFrom.secretKeyRef.name=ea-dek",
				"--set", "extractedApi.extraEnv[0].valueFrom.secretKeyRef.key=ea-key",
			},
			wantEAExtraDEK:    true,
			wantEAExtraSecret: "ea-dek",
			wantEAExtraKey:    "ea-key",
		},
		{
			name: "env-seeded admin credentials satisfy bootstrap without DEK",
			args: []string{
				"--set", "auth.secretEncKey.secretName=",
				"--set", "extractedApi.env.ESHU_ADMIN_USERNAME=bootstrap-admin",
				"--set", "extractedApi.env.ESHU_ADMIN_PASSWORD_FILE=/etc/eshu/admin/password",
			},
		},
		{
			name: "governance two-team CI values clear auth.secretEncKey cleanly",
			args: []string{
				"-f", filepath.Join(deployRepositoryRoot(t), "helm", "eshu", "ci", "governance-two-team-k8s.values.yaml"),
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			manifests := renderHelmChart(t, tc.args...)
			eaContainer := requireHelmContainer(t, requireHelmManifest(t, manifests, "Deployment", "eshu-extracted-api"), "extracted-api")
			mcpContainer := requireHelmContainer(t, requireHelmManifest(t, manifests, "Deployment", "eshu-mcp-server"), "mcp-server")

			if tc.wantEAExtraDEK {
				assertSingleAuthDEKSecretEnv(t, eaContainer, tc.wantEAExtraSecret, tc.wantEAExtraKey)
			} else {
				assertAuthDEKEnvAbsent(t, eaContainer)
			}
			assertAuthDEKEnvAbsent(t, mcpContainer)
		})
	}
}

func TestHelmAuthSecretEncKeyValidationFailures(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		args []string
		want string
	}{
		{
			name: "empty secretName under default generated bootstrap mode fails fast",
			args: []string{
				"--set", "auth.secretEncKey.secretName=",
			},
			want: "ESHU_AUTH_BOOTSTRAP_MODE=generated on extractedApi requires a data-encryption key",
		},
		{
			name: "legacy api.enabled=true empty secretName fails fast without DEK",
			args: []string{
				"--set", "api.enabled=true",
				"--set", "auth.secretEncKey.secretName=",
			},
			want: "ESHU_AUTH_BOOTSTRAP_MODE=generated on api requires a data-encryption key",
		},
		{
			name: "extractedApi.env generated overrides global disabled and fails fast without DEK",
			args: []string{
				"--set", "auth.secretEncKey.secretName=",
				"--set", "env.ESHU_AUTH_BOOTSTRAP_MODE=disabled",
				"--set", "extractedApi.env.ESHU_AUTH_BOOTSTRAP_MODE=generated",
			},
			want: "ESHU_AUTH_BOOTSTRAP_MODE=generated on extractedApi requires a data-encryption key",
		},
		{
			name: "extractedApi.extraEnv generated overrides disabled and fails fast without DEK",
			args: []string{
				"--set", "auth.secretEncKey.secretName=",
				"--set", "extractedApi.env.ESHU_AUTH_BOOTSTRAP_MODE=disabled",
				"--set", "extractedApi.extraEnv[0].name=ESHU_AUTH_BOOTSTRAP_MODE",
				"--set", "extractedApi.extraEnv[0].value=generated",
			},
			want: "ESHU_AUTH_BOOTSTRAP_MODE=generated on extractedApi requires a data-encryption key",
		},
		{
			name: "empty key with non-empty secretName fails fast",
			args: []string{
				"--set", "auth.secretEncKey.key=",
			},
			want: "auth.secretEncKey.key must be non-empty",
		},
		{
			name: "literal ESHU_AUTH_SECRET_ENC_KEY in global env rejected",
			args: []string{
				"--set", "env.ESHU_AUTH_SECRET_ENC_KEY=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
			},
			want: "ESHU_AUTH_SECRET_ENC_KEY in env",
		},
		{
			name: "literal ESHU_AUTH_SECRET_ENC_KEY in api.env rejected even when secretName cleared",
			args: []string{
				"--set", "auth.secretEncKey.secretName=",
				"--set", "env.ESHU_AUTH_BOOTSTRAP_MODE=disabled",
				"--set", "api.env.ESHU_AUTH_SECRET_ENC_KEY=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
			},
			want: "never as a literal value in api.env",
		},
		{
			name: "literal ESHU_AUTH_SECRET_ENC_KEY in extractedApi.env rejected",
			args: []string{
				"--set", "auth.secretEncKey.secretName=",
				"--set", "env.ESHU_AUTH_BOOTSTRAP_MODE=disabled",
				"--set", "extractedApi.env.ESHU_AUTH_SECRET_ENC_KEY=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
			},
			want: "never as a literal value in extractedApi.env",
		},
		{
			name: "literal ESHU_AUTH_SECRET_ENC_KEY in mcpServer.env rejected",
			args: []string{
				"--set", "auth.secretEncKey.secretName=",
				"--set", "env.ESHU_AUTH_BOOTSTRAP_MODE=disabled",
				"--set", "mcpServer.env.ESHU_AUTH_SECRET_ENC_KEY=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
			},
			want: "never as a literal value in mcpServer.env",
		},
		{
			name: "duplicate ESHU_AUTH_SECRET_ENC_KEY in extractedApi.extraEnv with auth.secretEncKey set rejected",
			args: []string{
				"--set", "extractedApi.extraEnv[0].name=ESHU_AUTH_SECRET_ENC_KEY",
				"--set", "extractedApi.extraEnv[0].valueFrom.secretKeyRef.name=other-dek",
				"--set", "extractedApi.extraEnv[0].valueFrom.secretKeyRef.key=key",
			},
			want: "extractedApi.extraEnv ESHU_AUTH_SECRET_ENC_KEY duplicates auth.secretEncKey",
		},
		{
			name: "duplicate ESHU_AUTH_SECRET_ENC_KEY in mcpServer.extraEnv with auth.secretEncKey set rejected",
			args: []string{
				"--set", "mcpServer.extraEnv[0].name=ESHU_AUTH_SECRET_ENC_KEY",
				"--set", "mcpServer.extraEnv[0].valueFrom.secretKeyRef.name=other-dek",
				"--set", "mcpServer.extraEnv[0].valueFrom.secretKeyRef.key=key",
			},
			want: "mcpServer.extraEnv ESHU_AUTH_SECRET_ENC_KEY duplicates auth.secretEncKey",
		},
		{
			name: "extraEnv literal value rejected",
			args: []string{
				"--set", "auth.secretEncKey.secretName=",
				"--set", "extractedApi.extraEnv[0].name=ESHU_AUTH_SECRET_ENC_KEY",
				"--set", "extractedApi.extraEnv[0].value=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
			},
			want: "must use valueFrom.secretKeyRef, never a literal value",
		},
		{
			name: "extraEnv optional secretKeyRef rejected",
			args: []string{
				"--set", "auth.secretEncKey.secretName=",
				"--set", "extractedApi.extraEnv[0].name=ESHU_AUTH_SECRET_ENC_KEY",
				"--set", "extractedApi.extraEnv[0].valueFrom.secretKeyRef.name=manual-dek",
				"--set", "extractedApi.extraEnv[0].valueFrom.secretKeyRef.key=key",
				"--set", "extractedApi.extraEnv[0].valueFrom.secretKeyRef.optional=true",
			},
			want: "secretKeyRef.optional=true is not allowed",
		},
		{
			name: "extraEnv non-secret valueFrom rejected",
			args: []string{
				"--set", "auth.secretEncKey.secretName=",
				"--set", "extractedApi.extraEnv[0].name=ESHU_AUTH_SECRET_ENC_KEY",
				"--set", "extractedApi.extraEnv[0].valueFrom.configMapKeyRef.name=cm",
				"--set", "extractedApi.extraEnv[0].valueFrom.configMapKeyRef.key=key",
			},
			want: "must set valueFrom.secretKeyRef",
		},
		{
			name: "dual DEK sources (auth.secretEncKey + ESHU_AUTH_SECRET_ENC_KEY_FILE) rejected",
			args: []string{
				"--set", "extractedApi.env.ESHU_AUTH_SECRET_ENC_KEY_FILE=/etc/eshu/auth-enc-key/key",
			},
			want: "ESHU_AUTH_SECRET_ENC_KEY_FILE in extractedApi.env conflicts with auth.secretEncKey",
		},
		{
			name: "incomplete env-seeded admin (username without password) still requires DEK",
			args: []string{
				"--set", "auth.secretEncKey.secretName=",
				"--set", "extractedApi.env.ESHU_ADMIN_USERNAME=bootstrap-admin",
			},
			want: "ESHU_AUTH_BOOTSTRAP_MODE=generated on extractedApi requires a data-encryption key",
		},
		{
			name: "non-literal valueFrom bootstrap mode conservatively requires DEK",
			args: []string{
				"--set", "auth.secretEncKey.secretName=",
				"--set", "extractedApi.extraEnv[0].name=ESHU_AUTH_BOOTSTRAP_MODE",
				"--set", "extractedApi.extraEnv[0].valueFrom.configMapKeyRef.name=auth-cfg",
				"--set", "extractedApi.extraEnv[0].valueFrom.configMapKeyRef.key=mode",
			},
			want: "ESHU_AUTH_BOOTSTRAP_MODE=generated on extractedApi requires a data-encryption key",
		},
		{
			name: "non-literal valueFrom ESHU_AUTH_SECRET_ENC_KEY_FILE does not satisfy DEK check",
			args: []string{
				"--set", "auth.secretEncKey.secretName=",
				"--set", "extractedApi.extraEnv[0].name=ESHU_AUTH_SECRET_ENC_KEY_FILE",
				"--set", "extractedApi.extraEnv[0].valueFrom.configMapKeyRef.name=auth-cfg",
				"--set", "extractedApi.extraEnv[0].valueFrom.configMapKeyRef.key=dek-file",
			},
			want: "ESHU_AUTH_BOOTSTRAP_MODE=generated on extractedApi requires a data-encryption key",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			output := renderHelmChartFailure(t, tc.args...)
			if !strings.Contains(output, tc.want) {
				t.Fatalf("rejection missing %q:\n%s", tc.want, output)
			}
		})
	}
}
