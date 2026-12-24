// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"strings"
	"testing"
)

func requireSecretKeyRef(t *testing.T, env map[string]map[string]any, name, wantSecret, wantKey string) {
	t.Helper()

	entry, ok := env[name]
	if !ok {
		t.Fatalf("env %s missing", name)
	}
	if _, hasLit := entry["value"]; hasLit {
		t.Fatalf("env %s uses literal value; must use secretKeyRef", name)
	}
	sk := helmMap(helmMap(entry["valueFrom"])["secretKeyRef"])
	if got := helmString(sk["name"]); got != wantSecret {
		t.Fatalf("env %s secretKeyRef.name = %q, want %q", name, got, wantSecret)
	}
	if got := helmString(sk["key"]); got != wantKey {
		t.Fatalf("env %s secretKeyRef.key = %q, want %q", name, got, wantKey)
	}
	if opt, exists := sk["optional"]; exists && opt == true {
		t.Fatalf("env %s secretKeyRef.optional = true, want unset/false", name)
	}
}

func TestHelmExtractedApiZeroDSNsEmitZeroMaxConns(t *testing.T) {
	t.Parallel()

	manifests := renderHelmChart(t)
	container := requireHelmContainer(t, requireHelmManifest(t, manifests, "Deployment", "eshu-extracted-api"), "extracted-api")
	env := helmEnvByName(container)

	for _, name := range []string{
		"ESHU_API_READ_DSN", "ESHU_API_READ_MAX_CONNS",
		"ESHU_API_AUTH_WRITE_DSN", "ESHU_API_AUTH_WRITE_MAX_CONNS",
		"ESHU_API_ADMIN_WRITE_DSN", "ESHU_API_ADMIN_WRITE_MAX_CONNS",
		"ESHU_API_AUDIT_WRITE_DSN", "ESHU_API_AUDIT_WRITE_MAX_CONNS",
		"ESHU_API_GRAPH_READ_URI", "ESHU_API_GRAPH_READ_MAX_CONNS",
		"ESHU_API_UNIFIED_AUTH",
	} {
		if _, ok := env[name]; ok {
			t.Fatalf("default zero-DSN render unexpectedly emitted %s", name)
		}
	}
}

func TestHelmExtractedApiThreePoolAndFourPoolWiring(t *testing.T) {
	t.Parallel()

	t.Run("shared secret 3-pool default", func(t *testing.T) {
		t.Parallel()

		manifests := renderHelmChart(
			t,
			"--set", "extractedApi.postgres.secretName=eshu-api-pg",
			"--set", "extractedApi.drain.budgetSeconds=390",
		)
		dep := requireHelmManifest(t, manifests, "Deployment", "eshu-extracted-api")
		if got := extractedAPIGracePeriod(t, dep); got != 420 {
			t.Fatalf("terminationGracePeriodSeconds = %d, want 420", got)
		}
		env := helmEnvByName(requireHelmContainer(t, dep, "extracted-api"))
		requireSecretKeyRef(t, env, "ESHU_API_READ_DSN", "eshu-api-pg", "read-dsn")
		requireSecretKeyRef(t, env, "ESHU_API_AUTH_WRITE_DSN", "eshu-api-pg", "auth-write-dsn")
		requireSecretKeyRef(t, env, "ESHU_API_ADMIN_WRITE_DSN", "eshu-api-pg", "admin-write-dsn")
		assertHelmLiteralEnv(t, env, "ESHU_API_READ_MAX_CONNS", "12")
		assertHelmLiteralEnv(t, env, "ESHU_API_AUTH_WRITE_MAX_CONNS", "6")
		assertHelmLiteralEnv(t, env, "ESHU_API_ADMIN_WRITE_MAX_CONNS", "4")
		if _, ok := env["ESHU_API_AUDIT_WRITE_DSN"]; ok {
			t.Fatal("3-pool mode unexpectedly emitted ESHU_API_AUDIT_WRITE_DSN")
		}
		if _, ok := env["ESHU_API_AUDIT_WRITE_MAX_CONNS"]; ok {
			t.Fatal("3-pool mode unexpectedly emitted ESHU_API_AUDIT_WRITE_MAX_CONNS")
		}
	})

	t.Run("split secrets with optional 4th auditWrite pool", func(t *testing.T) {
		t.Parallel()

		manifests := renderHelmChart(
			t,
			"--set", "extractedApi.postgres.read.secretName=pg-read",
			"--set", "extractedApi.postgres.read.key=dsn",
			"--set", "extractedApi.postgres.read.maxConns=20",
			"--set", "extractedApi.postgres.authWrite.secretName=pg-auth",
			"--set", "extractedApi.postgres.authWrite.key=dsn",
			"--set", "extractedApi.postgres.adminWrite.secretName=pg-admin",
			"--set", "extractedApi.postgres.adminWrite.key=dsn",
			"--set", "extractedApi.postgres.auditWrite.enabled=true",
			"--set", "extractedApi.postgres.auditWrite.secretName=pg-audit",
			"--set", "extractedApi.postgres.auditWrite.key=dsn",
			"--set", "extractedApi.postgres.auditWrite.maxConns=3",
			"--set", "extractedApi.drain.budgetSeconds=387",
		)
		env := helmEnvByName(requireHelmContainer(t, requireHelmManifest(t, manifests, "Deployment", "eshu-extracted-api"), "extracted-api"))
		requireSecretKeyRef(t, env, "ESHU_API_READ_DSN", "pg-read", "dsn")
		requireSecretKeyRef(t, env, "ESHU_API_AUTH_WRITE_DSN", "pg-auth", "dsn")
		requireSecretKeyRef(t, env, "ESHU_API_ADMIN_WRITE_DSN", "pg-admin", "dsn")
		requireSecretKeyRef(t, env, "ESHU_API_AUDIT_WRITE_DSN", "pg-audit", "dsn")
		assertHelmLiteralEnv(t, env, "ESHU_API_READ_MAX_CONNS", "20")
		assertHelmLiteralEnv(t, env, "ESHU_API_AUDIT_WRITE_MAX_CONNS", "3")
	})

	t.Run("read-only pool leaves drain floor at 57s", func(t *testing.T) {
		t.Parallel()

		manifests := renderHelmChart(
			t,
			"--set", "extractedApi.postgres.read.secretName=pg-read",
			"--set", "extractedApi.drain.budgetSeconds=60",
		)
		env := helmEnvByName(requireHelmContainer(t, requireHelmManifest(t, manifests, "Deployment", "eshu-extracted-api"), "extracted-api"))
		requireSecretKeyRef(t, env, "ESHU_API_READ_DSN", "pg-read", "read-dsn")
		assertHelmLiteralEnv(t, env, "ESHU_API_READ_MAX_CONNS", "12")
		for _, absent := range []string{"ESHU_API_AUTH_WRITE_MAX_CONNS", "ESHU_API_ADMIN_WRITE_MAX_CONNS"} {
			if _, ok := env[absent]; ok {
				t.Fatalf("read-only config unexpectedly emitted %s", absent)
			}
		}
	})
}

func TestHelmExtractedApiPoolAndFlagGuards(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		args []string
		want string
	}{
		{
			name: "adminWrite via postgres rejects default 60s drain budget",
			args: []string{"--set", "extractedApi.postgres.secretName=eshu-api-pg"},
			want: "below the 387s floor",
		},
		{
			name: "adminWrite via postgres rejects 386s drain budget",
			args: []string{
				"--set", "extractedApi.postgres.secretName=eshu-api-pg",
				"--set", "extractedApi.drain.budgetSeconds=386",
			},
			want: "below the 387s floor",
		},
		{
			name: "adminWrite via extraEnv rejects 60s drain budget",
			args: []string{
				"--set", "extractedApi.extraEnv[0].name=ESHU_API_ADMIN_WRITE_DSN",
				"--set", "extractedApi.extraEnv[0].valueFrom.secretKeyRef.name=pg-admin",
				"--set", "extractedApi.extraEnv[0].valueFrom.secretKeyRef.key=dsn",
			},
			want: "below the 387s floor",
		},
		{
			name: "duplicate secret and key across pools rejected",
			args: []string{
				"--set", "extractedApi.postgres.secretName=eshu-api-pg",
				"--set", "extractedApi.postgres.authWrite.key=read-dsn",
				"--set", "extractedApi.drain.budgetSeconds=390",
			},
			want: "same Secret key",
		},
		{
			name: "summed maxConns over 124 rejected",
			args: []string{
				"--set", "extractedApi.postgres.secretName=eshu-api-pg",
				"--set", "extractedApi.postgres.read.maxConns=100",
				"--set", "extractedApi.postgres.authWrite.maxConns=20",
				"--set", "extractedApi.postgres.adminWrite.maxConns=5",
				"--set", "extractedApi.drain.budgetSeconds=390",
			},
			want: "124-connection",
		},
		{
			name: "read maxConns below 4 rejected by schema",
			args: []string{"--set", "extractedApi.postgres.read.maxConns=3"},
			want: "schema",
		},
		{
			name: "authWrite maxConns below 2 rejected by schema",
			args: []string{"--set", "extractedApi.postgres.authWrite.maxConns=1"},
			want: "schema",
		},
		{
			name: "auditWrite enabled without secretName rejected",
			args: []string{"--set", "extractedApi.postgres.auditWrite.enabled=true"},
			want: "auditWrite.enabled=true requires",
		},
		{
			name: "legacy compute flag in extractedApi.env rejected",
			args: []string{"--set-string", "extractedApi.env.ESHU_API_STATUS_COMPUTE=1"},
			want: "legacy per-lane compute flag",
		},
		{
			name: "legacy compute flag in global env rejected",
			args: []string{"--set-string", "env.ESHU_API_FINDINGS_COMPUTE=true"},
			want: "legacy per-lane compute flag",
		},
		{
			name: "legacy compute flag in extraEnv rejected",
			args: []string{
				"--set", "extractedApi.extraEnv[0].name=ESHU_API_REPOS_COMPUTE",
				"--set-string", "extractedApi.extraEnv[0].value=1",
			},
			want: "legacy per-lane compute flag",
		},
		{
			name: "legacy per-lane DSN in extractedApi.env rejected",
			args: []string{"--set-string", "extractedApi.env.ESHU_API_STATUS_POSTGRES_DSN=postgres://x"},
			want: "legacy per-lane Postgres variable",
		},
		{
			name: "legacy per-lane MAX_CONNS in extraEnv rejected",
			args: []string{
				"--set", "extractedApi.extraEnv[0].name=ESHU_API_FINDINGS_MAX_CONNS",
				"--set-string", "extractedApi.extraEnv[0].value=4",
			},
			want: "legacy per-lane Postgres variable",
		},
		{
			name: "cohesive MAX_CONNS without DSN rejected",
			args: []string{"--set-string", "extractedApi.env.ESHU_API_READ_MAX_CONNS=8"},
			want: "refuses *_MAX_CONNS without *_DSN",
		},
		{
			name: "literal cohesive DSN in extractedApi.env rejected",
			args: []string{"--set-string", "extractedApi.env.ESHU_API_READ_DSN=postgres://plain"},
			want: "never as a literal value",
		},
		{
			name: "optional secretKeyRef on cohesive DSN in extraEnv rejected",
			args: []string{
				"--set", "extractedApi.extraEnv[0].name=ESHU_API_READ_DSN",
				"--set", "extractedApi.extraEnv[0].valueFrom.secretKeyRef.name=pg-read",
				"--set", "extractedApi.extraEnv[0].valueFrom.secretKeyRef.key=dsn",
				"--set", "extractedApi.extraEnv[0].valueFrom.secretKeyRef.optional=true",
			},
			want: "optional=true is not allowed",
		},
		{
			name: "unifiedAuth without authWrite pool rejected",
			args: []string{"--set", "extractedApi.unifiedAuth=true"},
			want: "requires the authWrite Postgres pool",
		},
		{
			name: "unifiedAuth with read pool only rejected",
			args: []string{
				"--set", "extractedApi.postgres.read.secretName=pg-read",
				"--set", "extractedApi.unifiedAuth=true",
			},
			want: "requires the authWrite Postgres pool",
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

func TestHelmExtractedApiUnifiedAuthAndGraphRead(t *testing.T) {
	t.Parallel()

	t.Run("unifiedAuth wires with authWrite pool alone and graphRead wires on neo4j", func(t *testing.T) {
		t.Parallel()

		manifests := renderHelmChart(
			t,
			"--set", "extractedApi.postgres.authWrite.secretName=pg-auth",
			"--set", "extractedApi.unifiedAuth=true",
			"--set", "extractedApi.graphRead.enabled=true",
			"--set", "extractedApi.graphRead.uri=bolt://neo4j.eshu.svc:7687",
			"--set", "extractedApi.graphRead.database=neo4j",
			"--set", "extractedApi.graphRead.maxConns=3",
			"--set", "extractedApi.graphRead.auth.secretName=eshu-graph-ro",
		)
		env := helmEnvByName(requireHelmContainer(t, requireHelmManifest(t, manifests, "Deployment", "eshu-extracted-api"), "extracted-api"))
		assertHelmLiteralEnv(t, env, "ESHU_API_UNIFIED_AUTH", "true")
		assertHelmLiteralEnv(t, env, "ESHU_API_GRAPH_READ_URI", "bolt://neo4j.eshu.svc:7687")
		assertHelmLiteralEnv(t, env, "ESHU_API_GRAPH_READ_DATABASE", "neo4j")
		assertHelmLiteralEnv(t, env, "ESHU_API_GRAPH_READ_MAX_CONNS", "3")
		requireSecretKeyRef(t, env, "ESHU_API_GRAPH_READ_USERNAME", "eshu-graph-ro", "username")
		requireSecretKeyRef(t, env, "ESHU_API_GRAPH_READ_PASSWORD", "eshu-graph-ro", "password")
	})

	t.Run("raw ESHU_API_UNIFIED_AUTH is not rejected as a compute flag", func(t *testing.T) {
		t.Parallel()

		manifests := renderHelmChart(t, "--set-string", "extractedApi.env.ESHU_API_UNIFIED_AUTH=true")
		env := helmEnvByName(requireHelmContainer(t, requireHelmManifest(t, manifests, "Deployment", "eshu-extracted-api"), "extracted-api"))
		assertHelmLiteralEnv(t, env, "ESHU_API_UNIFIED_AUTH", "true")
	})

	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{
			name: "graphRead refused under mixed-case Neo4j backend",
			args: []string{
				"--set", "env.ESHU_GRAPH_BACKEND=Neo4j",
				"--set", "extractedApi.graphRead.enabled=true",
				"--set", "extractedApi.graphRead.uri=bolt://neo4j:7687",
				"--set", "extractedApi.graphRead.auth.secretName=eshu-graph-ro",
			},
			want: "requires effective ESHU_GRAPH_BACKEND=neo4j",
		},
		{
			name: "graphRead refused under nornicdb",
			args: []string{
				"--set", "env.ESHU_GRAPH_BACKEND=nornicdb",
				"--set", "nornicdb.capabilities.relationshipMergePropertyIdentity=true",
				"--set", "extractedApi.graphRead.enabled=true",
				"--set", "extractedApi.graphRead.uri=bolt://nornicdb:7687",
				"--set", "extractedApi.graphRead.auth.secretName=eshu-graph-ro",
			},
			want: "requires effective ESHU_GRAPH_BACKEND=neo4j",
		},
		{
			name: "graphRead refuses system database",
			args: []string{
				"--set", "extractedApi.graphRead.enabled=true",
				"--set", "extractedApi.graphRead.uri=bolt://neo4j:7687",
				"--set", "extractedApi.graphRead.database=system",
				"--set", "extractedApi.graphRead.auth.secretName=eshu-graph-ro",
			},
			want: "system database",
		},
		{
			name: "graphRead refuses embedded URI credentials",
			args: []string{
				"--set", "extractedApi.graphRead.enabled=true",
				"--set", "extractedApi.graphRead.uri=bolt://neo4j:secret@neo4j:7687",
				"--set", "extractedApi.graphRead.auth.secretName=eshu-graph-ro",
			},
			want: "no embedded credentials",
		},
		{
			name: "graphRead maxConns over 4 rejected by schema",
			args: []string{
				"--set", "extractedApi.graphRead.enabled=true",
				"--set", "extractedApi.graphRead.uri=bolt://neo4j:7687",
				"--set", "extractedApi.graphRead.maxConns=5",
				"--set", "extractedApi.graphRead.auth.secretName=eshu-graph-ro",
			},
			want: "schema",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			output := renderHelmChartFailure(t, tc.args...)
			if !strings.Contains(output, tc.want) {
				t.Fatalf("rejection missing %q:\n%s", tc.want, output)
			}
		})
	}
}

func TestHelmExtractedApiExtraEnvSecretKeyRefFailClosed(t *testing.T) {
	t.Parallel()

	t.Run("valid secretKeyRef with optional omitted or false passes", func(t *testing.T) {
		t.Parallel()

		manifests := renderHelmChart(
			t,
			"--set", "extractedApi.extraEnv[0].name=ESHU_API_READ_DSN",
			"--set", "extractedApi.extraEnv[0].valueFrom.secretKeyRef.name=pg-read",
			"--set", "extractedApi.extraEnv[0].valueFrom.secretKeyRef.key=read-dsn",
			"--set", "extractedApi.extraEnv[1].name=ESHU_API_GRAPH_READ_PASSWORD",
			"--set", "extractedApi.extraEnv[1].valueFrom.secretKeyRef.name=eshu-graph-ro",
			"--set", "extractedApi.extraEnv[1].valueFrom.secretKeyRef.key=password",
			"--set", "extractedApi.extraEnv[1].valueFrom.secretKeyRef.optional=false",
		)
		env := helmEnvByName(requireHelmContainer(t, requireHelmManifest(t, manifests, "Deployment", "eshu-extracted-api"), "extracted-api"))
		requireSecretKeyRef(t, env, "ESHU_API_READ_DSN", "pg-read", "read-dsn")
		requireSecretKeyRef(t, env, "ESHU_API_GRAPH_READ_PASSWORD", "eshu-graph-ro", "password")
	})

	cases := []struct {
		name string
		args []string
		want string
	}{
		{
			name: "literal ESHU_API_READ_DSN rejected",
			args: []string{
				"--set", "extractedApi.extraEnv[0].name=ESHU_API_READ_DSN",
				"--set-string", "extractedApi.extraEnv[0].value=postgres://plain@pg:5432/eshu",
			},
			want: "never a literal value",
		},
		{
			name: "empty literal ESHU_API_READ_DSN rejected",
			args: []string{
				"--set", "extractedApi.extraEnv[0].name=ESHU_API_READ_DSN",
				"--set-string", "extractedApi.extraEnv[0].value=",
			},
			want: "never a literal value",
		},
		{
			name: "configMapKeyRef ESHU_API_READ_DSN rejected",
			args: []string{
				"--set", "extractedApi.extraEnv[0].name=ESHU_API_READ_DSN",
				"--set", "extractedApi.extraEnv[0].valueFrom.configMapKeyRef.name=pg-cm",
				"--set", "extractedApi.extraEnv[0].valueFrom.configMapKeyRef.key=read-dsn",
			},
			want: "valueFrom.secretKeyRef",
		},
		{
			name: "missing valueFrom on ESHU_API_READ_DSN rejected",
			args: []string{
				"--set", "extractedApi.extraEnv[0].name=ESHU_API_READ_DSN",
			},
			want: "valueFrom.secretKeyRef",
		},
		{
			name: "literal ESHU_API_GRAPH_READ_PASSWORD rejected",
			args: []string{
				"--set", "extractedApi.extraEnv[0].name=ESHU_API_GRAPH_READ_PASSWORD",
				"--set-string", "extractedApi.extraEnv[0].value=super-secret",
			},
			want: "never a literal value",
		},
		{
			name: "secretKeyRef missing name rejected",
			args: []string{
				"--set", "extractedApi.extraEnv[0].name=ESHU_API_READ_DSN",
				"--set", "extractedApi.extraEnv[0].valueFrom.secretKeyRef.key=read-dsn",
			},
			want: "non-empty name and key",
		},
		{
			name: "secretKeyRef missing key rejected",
			args: []string{
				"--set", "extractedApi.extraEnv[0].name=ESHU_API_READ_DSN",
				"--set", "extractedApi.extraEnv[0].valueFrom.secretKeyRef.name=pg-read",
			},
			want: "non-empty name and key",
		},
		{
			name: "secretKeyRef optional=true on graph password rejected",
			args: []string{
				"--set", "extractedApi.extraEnv[0].name=ESHU_API_GRAPH_READ_PASSWORD",
				"--set", "extractedApi.extraEnv[0].valueFrom.secretKeyRef.name=eshu-graph-ro",
				"--set", "extractedApi.extraEnv[0].valueFrom.secretKeyRef.key=password",
				"--set", "extractedApi.extraEnv[0].valueFrom.secretKeyRef.optional=true",
			},
			want: "optional=true is not allowed",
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
