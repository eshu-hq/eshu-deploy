// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"strings"
	"testing"
)

func extractGrantStatements(sql string) []string {
	var out []string
	for _, raw := range strings.Split(sql, "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "GRANT ") {
			out = append(out, line)
		}
	}
	return out
}

func countGrantsForRole(stmts []string, role string) int {
	suffix := ` TO "` + role + `";`
	count := 0
	for _, s := range stmts {
		if strings.HasSuffix(s, suffix) {
			count++
		}
	}
	return count
}

func TestHelmApiRoleGrantsDisabledByDefault(t *testing.T) {
	t.Parallel()

	manifests := renderHelmChart(t)
	if helmManifestExists(manifests, "ConfigMap", "eshu-api-role-grants") {
		t.Fatal("default render includes ConfigMap/eshu-api-role-grants, want none")
	}
	if helmManifestExists(manifests, "Job", "eshu-api-role-grants") {
		t.Fatal("default render includes Job/eshu-api-role-grants, want none")
	}
}

func TestHelmApiRoleGrantsThreeRoleAndFourRoleParity(t *testing.T) {
	t.Parallel()

	t.Run("3-role default renders 359 statements with folded audit grants", func(t *testing.T) {
		t.Parallel()

		manifests := renderHelmChart(t, "--set", "extractedApi.roleGrants.enabled=true")
		cm := requireHelmManifest(t, manifests, "ConfigMap", "eshu-api-role-grants")
		job := requireHelmManifest(t, manifests, "Job", "eshu-api-role-grants")

		jobAnnotations := helmMapToStrings(helmMap(job["metadata"])["annotations"])
		if jobAnnotations["helm.sh/hook-weight"] != "-5" {
			t.Fatalf("Job hook-weight = %q, want -5 (after schemaBootstrap -10)", jobAnnotations["helm.sh/hook-weight"])
		}
		cmAnnotations := helmMapToStrings(helmMap(cm["metadata"])["annotations"])
		if cmAnnotations["helm.sh/hook-weight"] != "-6" {
			t.Fatalf("ConfigMap hook-weight = %q, want -6 (before Job -5)", cmAnnotations["helm.sh/hook-weight"])
		}

		sql := helmString(helmMap(cm["data"])["grants.sql"])
		stmts := extractGrantStatements(sql)
		if len(stmts) != 359 {
			t.Fatalf("3-role GRANT count = %d, want 359", len(stmts))
		}
		if got := countGrantsForRole(stmts, "eshu_api_read"); got != 136 {
			t.Fatalf("eshu_api_read GRANT count = %d, want 136", got)
		}
		if strings.Contains(sql, `"aws_freshness_triggers"`) {
			t.Fatal("rendered grants still reference retired table aws_freshness_triggers dropped in core migration 559")
		}
		if got := countGrantsForRole(stmts, "eshu_api_auth_write"); got != 78 {
			t.Fatalf("eshu_api_auth_write GRANT count = %d, want 78", got)
		}
		if got := countGrantsForRole(stmts, "eshu_api_admin_write"); got != 145 {
			t.Fatalf("eshu_api_admin_write GRANT count = %d, want 145", got)
		}
		if got := countGrantsForRole(stmts, "eshu_api_audit_write"); got != 0 {
			t.Fatalf("eshu_api_audit_write GRANT count in 3-role mode = %d, want 0", got)
		}
		assertRoleGrantLeastPrivilegeInvariants(t, stmts)
	})

	t.Run("4-role audit isolation renders 360 statements with zero excess writer grants", func(t *testing.T) {
		t.Parallel()

		manifests := renderHelmChart(
			t,
			"--set", "extractedApi.postgres.secretName=eshu-api-pg",
			"--set", "extractedApi.postgres.auditWrite.enabled=true",
			"--set", "extractedApi.drain.budgetSeconds=390",
			"--set", "extractedApi.roleGrants.enabled=true",
		)
		cm := requireHelmManifest(t, manifests, "ConfigMap", "eshu-api-role-grants")
		sql := helmString(helmMap(cm["data"])["grants.sql"])
		stmts := extractGrantStatements(sql)
		if len(stmts) != 360 {
			t.Fatalf("4-role GRANT count = %d, want 360", len(stmts))
		}
		if got := countGrantsForRole(stmts, "eshu_api_read"); got != 136 {
			t.Fatalf("eshu_api_read GRANT count = %d, want 136", got)
		}
		if got := countGrantsForRole(stmts, "eshu_api_auth_write"); got != 77 {
			t.Fatalf("eshu_api_auth_write GRANT count = %d, want 77", got)
		}
		if got := countGrantsForRole(stmts, "eshu_api_admin_write"); got != 143 {
			t.Fatalf("eshu_api_admin_write GRANT count = %d, want 143", got)
		}
		if got := countGrantsForRole(stmts, "eshu_api_audit_write"); got != 4 {
			t.Fatalf("eshu_api_audit_write GRANT count = %d, want 4", got)
		}
		for _, s := range stmts {
			if strings.Contains(s, `"public"."governance_audit_events"`) {
				if strings.HasSuffix(s, ` TO "eshu_api_admin_write";`) {
					t.Fatalf("audit isolation leaked governance_audit_events grant to admin_write: %s", s)
				}
				if strings.HasPrefix(s, "GRANT INSERT ") && strings.HasSuffix(s, ` TO "eshu_api_auth_write";`) {
					t.Fatalf("audit isolation leaked governance_audit_events INSERT to auth_write: %s", s)
				}
			}
		}
		assertRoleGrantLeastPrivilegeInvariants(t, stmts)
	})
}

func assertRoleGrantLeastPrivilegeInvariants(t *testing.T, stmts []string) {
	t.Helper()

	for _, s := range stmts {
		if strings.HasSuffix(s, ` TO "eshu_api_read";`) {
			if strings.HasPrefix(s, "GRANT INSERT ") || strings.HasPrefix(s, "GRANT UPDATE ") || strings.HasPrefix(s, "GRANT DELETE ") {
				t.Fatalf("read role received write grant: %s", s)
			}
		}
		if strings.HasSuffix(s, ` TO "eshu_api_auth_write";`) {
			for _, coreTable := range []string{`"fact_records"`, `"fact_work_items"`, `"ingestion_scopes"`, `"content_files"`} {
				if strings.Contains(s, coreTable) {
					t.Fatalf("auth_write role received core pipeline grant: %s", s)
				}
			}
		}
		if strings.HasSuffix(s, ` TO "eshu_api_admin_write";`) {
			for _, authTable := range []string{`"identity_users"`, `"browser_sessions"`, `"identity_local_credentials"`} {
				if strings.Contains(s, authTable) {
					t.Fatalf("admin_write role received auth table grant: %s", s)
				}
			}
		}
		if strings.Contains(s, `"public"."governance_audit_events"`) {
			if strings.HasPrefix(s, "GRANT UPDATE ") || strings.HasPrefix(s, "GRANT DELETE ") {
				t.Fatalf("governance_audit_events must be append-only, found: %s", s)
			}
		}
	}
}

func TestHelmApiRoleGrantsCustomRolesCreateRolesAndArgoCD(t *testing.T) {
	t.Parallel()

	t.Run("custom role names and createRoles", func(t *testing.T) {
		t.Parallel()

		manifests := renderHelmChart(
			t,
			"--set", "extractedApi.roleGrants.enabled=true",
			"--set", "extractedApi.roleGrants.createRoles=true",
			"--set", "extractedApi.roleGrants.useHelmHooks=false",
			"--set", "extractedApi.roleGrants.argocdPreSync.enabled=true",
			"--set", "extractedApi.roleGrants.roles.read=custom_read",
			"--set", "extractedApi.roleGrants.roles.authWrite=eshu_api_read",
		)
		cm := requireHelmManifest(t, manifests, "ConfigMap", "eshu-api-role-grants")
		job := requireHelmManifest(t, manifests, "Job", "eshu-api-role-grants")

		jobAnnotations := helmMapToStrings(helmMap(job["metadata"])["annotations"])
		if jobAnnotations["argocd.argoproj.io/hook"] != "PreSync" || jobAnnotations["argocd.argoproj.io/sync-wave"] != "-5" {
			t.Fatalf("ArgoCD PreSync annotations = %#v, want PreSync wave -5", jobAnnotations)
		}
		if _, hasHelmHook := jobAnnotations["helm.sh/hook"]; hasHelmHook {
			t.Fatal("ArgoCD PreSync Job unexpectedly kept helm.sh/hook annotation")
		}

		sql := helmString(helmMap(cm["data"])["grants.sql"])
		if !strings.Contains(sql, `CREATE ROLE "custom_read" LOGIN`) {
			t.Fatal("createRoles=true missing CREATE ROLE for custom_read")
		}
		if !strings.Contains(sql, "END $$;\n\n-- Verbatim role-grant SQL") {
			t.Fatalf("createRoles=true did not separate END $$; from SQL header with a blank line:\n%s", sql[:min(len(sql), 600)])
		}
		for _, line := range strings.Split(sql, "\n") {
			if strings.Contains(line, "END $$;") && !strings.HasSuffix(line, "END $$;") {
				t.Fatalf("END $$; must terminate its own line, got: %q", line)
			}
		}
		if !strings.Contains(sql, "-- Role: custom_read (136 statements)") {
			t.Fatal("rendered SQL header comment did not substitute custom read role name")
		}
		if !strings.Contains(sql, "-- Role: eshu_api_read base without folded audit append (77 statements)") {
			t.Fatal("rendered SQL header comment did not substitute swapped authWrite role name")
		}
		stmts := extractGrantStatements(sql)
		if got := countGrantsForRole(stmts, "custom_read"); got != 136 {
			t.Fatalf("custom_read GRANT count = %d, want 136", got)
		}
		if got := countGrantsForRole(stmts, "eshu_api_read"); got != 78 {
			t.Fatalf("swapped authWrite role (eshu_api_read) GRANT count = %d, want 78", got)
		}
	})

	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{
			name: "Helm hooks and ArgoCD PreSync mutually exclusive",
			args: []string{
				"--set", "extractedApi.roleGrants.enabled=true",
				"--set", "extractedApi.roleGrants.useHelmHooks=true",
				"--set", "extractedApi.roleGrants.argocdPreSync.enabled=true",
			},
			want: "mutually exclusive",
		},
		{
			name: "argocdPreSync requires roleGrants enabled",
			args: []string{"--set", "extractedApi.roleGrants.argocdPreSync.enabled=true"},
			want: "requires extractedApi.roleGrants.enabled=true",
		},
		{
			name: "invalid role name rejected",
			args: []string{
				"--set", "extractedApi.roleGrants.enabled=true",
				"--set", "extractedApi.roleGrants.roles.read=BAD-ROLE",
			},
			want: "schema",
		},
		{
			name: "duplicate role names rejected",
			args: []string{
				"--set", "extractedApi.roleGrants.enabled=true",
				"--set", "extractedApi.roleGrants.roles.read=same_role",
				"--set", "extractedApi.roleGrants.roles.authWrite=same_role",
			},
			want: "duplicates role name",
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
