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

	t.Run("default render mounts identical secretKeyRef on headless api, extractedApi, and mcpServer", func(t *testing.T) {
		t.Parallel()

		manifests := renderDefaultHelmChart(t)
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
			assertSingleAuthDEKSecretEnv(t, c, "eshu-auth-secret-enc-key", "key")
		}
	})

	t.Run("legacy non-headless api also mounts identical auth.secretEncKey", func(t *testing.T) {
		t.Parallel()

		manifests := renderHelmChart(t, "--set", "api.headless=false")
		dep := requireHelmManifest(t, manifests, "Deployment", "eshu-api")
		c := requireHelmContainer(t, dep, "eshu")
		assertSingleAuthDEKSecretEnv(t, c, "eshu-auth-secret-enc-key", "key")
	})

	t.Run("custom auth.secretEncKey propagates identically to api, extractedApi, and mcpServer", func(t *testing.T) {
		t.Parallel()

		manifests := renderHelmChart(
			t,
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
		wantAPIExtraDEK   bool
		wantExtraSecret   string
		wantExtraKey      string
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
			name: "bootstrap mode sso-only via api.env",
			args: []string{
				"--set", "auth.secretEncKey.secretName=",
				"--set", "api.env.ESHU_AUTH_BOOTSTRAP_MODE=sso-only",
			},
		},
		{
			name: "bootstrap mode sso-only via api.extraEnv",
			args: []string{
				"--set", "auth.secretEncKey.secretName=",
				"--set", "api.extraEnv[0].name=ESHU_AUTH_BOOTSTRAP_MODE",
				"--set", "api.extraEnv[0].value=sso-only",
			},
		},
		{
			name: "key file via api.env satisfies generated bootstrap mode",
			args: []string{
				"--set", "auth.secretEncKey.secretName=",
				"--set", "api.env.ESHU_AUTH_SECRET_ENC_KEY_FILE=/etc/eshu/auth-enc-key/key",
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
			name: "api.extraEnv secretKeyRef satisfies generated bootstrap mode",
			args: []string{
				"--set", "auth.secretEncKey.secretName=",
				"--set", "api.extraEnv[0].name=ESHU_AUTH_SECRET_ENC_KEY",
				"--set", "api.extraEnv[0].valueFrom.secretKeyRef.name=manual-dek",
				"--set", "api.extraEnv[0].valueFrom.secretKeyRef.key=dek",
			},
			wantAPIExtraDEK: true,
			wantExtraSecret: "manual-dek",
			wantExtraKey:    "dek",
		},
		{
			name: "extractedApi explicit generated mode satisfied by extractedApi.extraEnv secretKeyRef",
			args: []string{
				"--set", "auth.secretEncKey.secretName=",
				"--set", "api.env.ESHU_AUTH_BOOTSTRAP_MODE=disabled",
				"--set", "extractedApi.env.ESHU_AUTH_BOOTSTRAP_MODE=generated",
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
				"--set", "api.env.ESHU_ADMIN_USERNAME=bootstrap-admin",
				"--set", "api.env.ESHU_ADMIN_PASSWORD_FILE=/etc/eshu/admin/password",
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
			apiContainer := requireHelmContainer(t, requireHelmManifest(t, manifests, "Deployment", "eshu-api"), "eshu")
			eaContainer := requireHelmContainer(t, requireHelmManifest(t, manifests, "Deployment", "eshu-extracted-api"), "extracted-api")
			mcpContainer := requireHelmContainer(t, requireHelmManifest(t, manifests, "Deployment", "eshu-mcp-server"), "mcp-server")

			if tc.wantAPIExtraDEK {
				assertSingleAuthDEKSecretEnv(t, apiContainer, tc.wantExtraSecret, tc.wantExtraKey)
			} else {
				assertAuthDEKEnvAbsent(t, apiContainer)
			}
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
			want: "ESHU_AUTH_BOOTSTRAP_MODE=generated on api requires a data-encryption key",
		},
		{
			name: "api.env generated overrides global disabled and fails fast without DEK",
			args: []string{
				"--set", "auth.secretEncKey.secretName=",
				"--set", "env.ESHU_AUTH_BOOTSTRAP_MODE=disabled",
				"--set", "api.env.ESHU_AUTH_BOOTSTRAP_MODE=generated",
			},
			want: "ESHU_AUTH_BOOTSTRAP_MODE=generated on api requires a data-encryption key",
		},
		{
			name: "api.extraEnv generated overrides api.env disabled and fails fast without DEK",
			args: []string{
				"--set", "auth.secretEncKey.secretName=",
				"--set", "api.env.ESHU_AUTH_BOOTSTRAP_MODE=disabled",
				"--set", "api.extraEnv[0].name=ESHU_AUTH_BOOTSTRAP_MODE",
				"--set", "api.extraEnv[0].value=generated",
			},
			want: "ESHU_AUTH_BOOTSTRAP_MODE=generated on api requires a data-encryption key",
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
			name: "duplicate ESHU_AUTH_SECRET_ENC_KEY in api.extraEnv with auth.secretEncKey set rejected",
			args: []string{
				"--set", "api.extraEnv[0].name=ESHU_AUTH_SECRET_ENC_KEY",
				"--set", "api.extraEnv[0].valueFrom.secretKeyRef.name=other-dek",
				"--set", "api.extraEnv[0].valueFrom.secretKeyRef.key=key",
			},
			want: "api.extraEnv ESHU_AUTH_SECRET_ENC_KEY duplicates auth.secretEncKey",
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
				"--set", "api.extraEnv[0].name=ESHU_AUTH_SECRET_ENC_KEY",
				"--set", "api.extraEnv[0].value=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
			},
			want: "must use valueFrom.secretKeyRef, never a literal value",
		},
		{
			name: "extraEnv optional secretKeyRef rejected",
			args: []string{
				"--set", "auth.secretEncKey.secretName=",
				"--set", "api.extraEnv[0].name=ESHU_AUTH_SECRET_ENC_KEY",
				"--set", "api.extraEnv[0].valueFrom.secretKeyRef.name=manual-dek",
				"--set", "api.extraEnv[0].valueFrom.secretKeyRef.key=key",
				"--set", "api.extraEnv[0].valueFrom.secretKeyRef.optional=true",
			},
			want: "secretKeyRef.optional=true is not allowed",
		},
		{
			name: "extraEnv non-secret valueFrom rejected",
			args: []string{
				"--set", "auth.secretEncKey.secretName=",
				"--set", "api.extraEnv[0].name=ESHU_AUTH_SECRET_ENC_KEY",
				"--set", "api.extraEnv[0].valueFrom.configMapKeyRef.name=cm",
				"--set", "api.extraEnv[0].valueFrom.configMapKeyRef.key=key",
			},
			want: "must set valueFrom.secretKeyRef",
		},
		{
			name: "extractedApi explicit generated mode fails fast without DEK",
			args: []string{
				"--set", "auth.secretEncKey.secretName=",
				"--set", "api.env.ESHU_AUTH_BOOTSTRAP_MODE=disabled",
				"--set", "extractedApi.env.ESHU_AUTH_BOOTSTRAP_MODE=generated",
			},
			want: "extractedApi explicitly sets ESHU_AUTH_BOOTSTRAP_MODE=generated",
		},
		{
			name: "extractedApi explicit generated mode via extraEnv fails fast without DEK",
			args: []string{
				"--set", "auth.secretEncKey.secretName=",
				"--set", "api.env.ESHU_AUTH_BOOTSTRAP_MODE=disabled",
				"--set", "extractedApi.extraEnv[0].name=ESHU_AUTH_BOOTSTRAP_MODE",
				"--set", "extractedApi.extraEnv[0].value=generated",
			},
			want: "extractedApi explicitly sets ESHU_AUTH_BOOTSTRAP_MODE=generated",
		},
		{
			name: "global env generated mode fails fast on extractedApi even when api disables it",
			args: []string{
				"--set", "auth.secretEncKey.secretName=",
				"--set", "env.ESHU_AUTH_BOOTSTRAP_MODE=generated",
				"--set", "api.env.ESHU_AUTH_BOOTSTRAP_MODE=disabled",
			},
			want: "extractedApi explicitly sets ESHU_AUTH_BOOTSTRAP_MODE=generated",
		},
		{
			name: "dual DEK sources (auth.secretEncKey + ESHU_AUTH_SECRET_ENC_KEY_FILE) rejected",
			args: []string{
				"--set", "api.env.ESHU_AUTH_SECRET_ENC_KEY_FILE=/etc/eshu/auth-enc-key/key",
			},
			want: "ESHU_AUTH_SECRET_ENC_KEY_FILE in api.env conflicts with auth.secretEncKey",
		},
		{
			name: "incomplete env-seeded admin (username without password) still requires DEK",
			args: []string{
				"--set", "auth.secretEncKey.secretName=",
				"--set", "api.env.ESHU_ADMIN_USERNAME=bootstrap-admin",
			},
			want: "ESHU_AUTH_BOOTSTRAP_MODE=generated on api requires a data-encryption key",
		},
		{
			name: "non-literal valueFrom bootstrap mode conservatively requires DEK",
			args: []string{
				"--set", "auth.secretEncKey.secretName=",
				"--set", "api.extraEnv[0].name=ESHU_AUTH_BOOTSTRAP_MODE",
				"--set", "api.extraEnv[0].valueFrom.configMapKeyRef.name=auth-cfg",
				"--set", "api.extraEnv[0].valueFrom.configMapKeyRef.key=mode",
			},
			want: "ESHU_AUTH_BOOTSTRAP_MODE=generated on api requires a data-encryption key",
		},
		{
			name: "non-literal valueFrom ESHU_AUTH_SECRET_ENC_KEY_FILE does not satisfy DEK check",
			args: []string{
				"--set", "auth.secretEncKey.secretName=",
				"--set", "api.extraEnv[0].name=ESHU_AUTH_SECRET_ENC_KEY_FILE",
				"--set", "api.extraEnv[0].valueFrom.configMapKeyRef.name=auth-cfg",
				"--set", "api.extraEnv[0].valueFrom.configMapKeyRef.key=dek-file",
			},
			want: "ESHU_AUTH_BOOTSTRAP_MODE=generated on api requires a data-encryption key",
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
