// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func fourPlusOneValuesPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(
		deployRepositoryRoot(t),
		"helm", "eshu", "ci", "reducer-four-plus-one-lanes.values.yaml",
	)
}

func TestHelmResolutionEngineFourPlusOneLanesContract(t *testing.T) {
	t.Parallel()

	manifests := renderHelmChart(
		t,
		"-f", fourPlusOneValuesPath(t),
		"--set", "observability.prometheus.serviceMonitor.enabled=true",
	)
	if helmManifestExists(manifests, "Deployment", "eshu-resolution-engine") {
		t.Fatal("4+1 render included the monolithic eshu-resolution-engine deployment")
	}
	assertEshuReadyzProbes(t, manifests)

	wantLaneCounts := map[string]int{
		"reducer-vuln-impact": 2,
		"reducer-code-search": 16,
		"reducer-cloud-infra": 44,
		"reducer-correlation": 21,
	}
	seenDomains := make(map[string]string, 83)
	workerDisableEnvs := []string{
		"ESHU_REDUCER_MAINTENANCE_ENABLED",
		"ESHU_SUPPLY_CHAIN_IMPACT_WINNERS_ENABLED",
		"ESHU_ADVISORY_CATALOG_ROLLUP_ENABLED",
		"ESHU_SECRET_LINES_REPAIR_ENABLED",
	}

	for laneName, wantCount := range wantLaneCounts {
		deployName := "eshu-resolution-engine-" + laneName
		dep := requireHelmManifest(t, manifests, "Deployment", deployName)
		metaLabels := helmMapToStrings(helmMap(dep["metadata"])["labels"])
		if got := metaLabels["eshu.io/reducer-lane"]; got != laneName {
			t.Fatalf("%s metadata label eshu.io/reducer-lane = %q, want %q", deployName, got, laneName)
		}
		if got := metaLabels["app.kubernetes.io/component"]; got != "resolution-engine" {
			t.Fatalf("%s metadata component = %q, want resolution-engine", deployName, got)
		}

		container := requireHelmContainer(t, dep, "resolution-engine")
		for _, envName := range workerDisableEnvs {
			assertUniqueHelmLiteralEnv(t, container, envName, "false")
		}
		rawDomains := helmString(helmEnvByName(container)["ESHU_REDUCER_CLAIM_DOMAINS"]["value"])
		domains := strings.Split(rawDomains, ",")
		if len(domains) != wantCount {
			t.Fatalf("lane %s domain count = %d, want %d", laneName, len(domains), wantCount)
		}
		if !slices.IsSorted(domains) {
			t.Fatalf("lane %s domains are not sorted alphabetically", laneName)
		}
		for _, d := range domains {
			if prev, dup := seenDomains[d]; dup {
				t.Fatalf("domain %q duplicated in lanes %q and %q", d, prev, laneName)
			}
			seenDomains[d] = laneName
		}

		svc := requireHelmManifest(t, manifests, "Service", deployName+"-metrics")
		svcSelector := helmMapToStrings(helmMap(svc["spec"])["selector"])
		if got := svcSelector["eshu.io/reducer-lane"]; got != laneName {
			t.Fatalf("%s-metrics selector eshu.io/reducer-lane = %q, want %q", deployName, got, laneName)
		}
	}
	if len(seenDomains) != 83 {
		t.Fatalf("total unique domains across 4 worker lanes = %d, want 83", len(seenDomains))
	}
	for _, want := range [][2]string{
		{"cloud_resource_ownership_correlation", "reducer-cloud-infra"},
		{"cloud_security_finding_materialization", "reducer-cloud-infra"},
		{"cloudflare_resource_materialization", "reducer-cloud-infra"},
		{"dns_record_materialization", "reducer-cloud-infra"},
		{"gcp_iam_binding_read_model", "reducer-cloud-infra"},
		{"kubernetes_topology_materialization", "reducer-cloud-infra"},
		{"terraform_catalog_projection", "reducer-correlation"},
		{"terraform_state_cloud_materialization", "reducer-cloud-infra"},
		{"work_item_read_model", "reducer-correlation"},
	} {
		if gotLane, ok := seenDomains[want[0]]; !ok || gotLane != want[1] {
			t.Fatalf("%s assigned to lane %q (present=%v), want %s", want[0], gotLane, ok, want[1])
		}
	}

	maintDep := requireHelmManifest(t, manifests, "Deployment", "eshu-resolution-engine-maintenance")
	maintSpec := helmMap(maintDep["spec"])
	if got := maintSpec["replicas"]; got != 1 {
		t.Fatalf("maintenance replicas = %#v, want 1", got)
	}
	maintLabels := helmMapToStrings(helmMap(maintDep["metadata"])["labels"])
	if got := maintLabels["app.kubernetes.io/component"]; got != "resolution-engine" {
		t.Fatalf("maintenance metadata component = %q, want resolution-engine", got)
	}
	if got := maintLabels["eshu.io/reducer-lane"]; got != "maintenance" {
		t.Fatalf("maintenance metadata eshu.io/reducer-lane = %q, want maintenance", got)
	}
	maintContainer := requireHelmContainer(t, maintDep, "resolution-engine")
	for _, kv := range [][2]string{
		{"ESHU_REDUCER_WORKERS", "0"},
		{"ESHU_REDUCER_MAINTENANCE_ENABLED", "true"},
		{"ESHU_SUPPLY_CHAIN_IMPACT_WINNERS_ENABLED", "true"},
		{"ESHU_ADVISORY_CATALOG_ROLLUP_ENABLED", "true"},
		{"ESHU_SECRET_LINES_REPAIR_ENABLED", "true"},
	} {
		assertUniqueHelmLiteralEnv(t, maintContainer, kv[0], kv[1])
	}
	maintEnv := helmEnvByName(maintContainer)
	for _, forbidden := range []string{"ESHU_REDUCER_CLAIM_DOMAINS", "ESHU_REDUCER_CLAIM_DOMAIN"} {
		if _, ok := maintEnv[forbidden]; ok {
			t.Fatalf("maintenance Deployment must not set %s", forbidden)
		}
	}
	maintRequests := helmMap(helmMap(maintContainer["resources"])["requests"])
	if got, want := helmString(maintRequests["cpu"]), "500m"; got != want {
		t.Fatalf("maintenance inherited cpu request = %q, want %q", got, want)
	}

	maintSvc := requireHelmManifest(t, manifests, "Service", "eshu-resolution-engine-maintenance-metrics")
	maintSvcLabels := helmMapToStrings(helmMap(maintSvc["metadata"])["labels"])
	if got := maintSvcLabels["eshu.io/reducer-lane"]; got != "maintenance" {
		t.Fatalf("maintenance metrics Service label eshu.io/reducer-lane = %q, want maintenance", got)
	}
	maintSvcSelector := helmMapToStrings(helmMap(maintSvc["spec"])["selector"])
	if got := maintSvcSelector["eshu.io/reducer-lane"]; got != "maintenance" {
		t.Fatalf("maintenance metrics Service selector eshu.io/reducer-lane = %q, want maintenance", got)
	}
	requireHelmManifest(t, manifests, "ServiceMonitor", "eshu-resolution-engine-metrics")
}

func TestHelmResolutionEngineFourPlusOneScalingAndTuning(t *testing.T) {
	t.Parallel()

	overlayPath := filepath.Join(t.TempDir(), "four-plus-one-scale.yaml")
	overlay := []byte(`
resolutionEngine:
  maintenance:
    enabled: true
    replicas: 0
    connectionTuning:
      postgres:
        maxOpenConns: "6"
    resources:
      requests:
        cpu: 250m
        memory: 512Mi
  lanes:
    - name: reducer-vuln-impact
      replicas: 2
      domains:
        - advisory_group_projection
        - supply_chain_impact
      env:
        ESHU_REDUCER_WORKERS: "4"
      connectionTuning:
        postgres:
          maxOpenConns: "12"
        neo4j:
          maxConnectionPoolSize: "24"
    - name: reducer-code-search
      replicas: 3
      domains:
        - code_call_materialization
      env:
        ESHU_REDUCER_WORKERS: "6"
      connectionTuning:
        postgres:
          maxOpenConns: "20"
`)
	if err := os.WriteFile(overlayPath, overlay, 0o600); err != nil {
		t.Fatalf("write scaling overlay: %v", err)
	}

	manifests := renderHelmChart(t, "-f", overlayPath)
	vulnDep := requireHelmManifest(t, manifests, "Deployment", "eshu-resolution-engine-reducer-vuln-impact")
	if got := helmMap(vulnDep["spec"])["replicas"]; got != 2 {
		t.Fatalf("vuln lane replicas = %#v, want 2", got)
	}
	vulnContainer := requireHelmContainer(t, vulnDep, "resolution-engine")
	assertUniqueHelmLiteralEnv(t, vulnContainer, "ESHU_REDUCER_WORKERS", "4")
	assertUniqueHelmLiteralEnv(t, vulnContainer, "ESHU_POSTGRES_MAX_OPEN_CONNS", "12")
	assertUniqueHelmLiteralEnv(t, vulnContainer, "ESHU_NEO4J_MAX_CONNECTION_POOL_SIZE", "24")
	assertUniqueHelmLiteralEnv(t, vulnContainer, "ESHU_REDUCER_MAINTENANCE_ENABLED", "false")

	codeDep := requireHelmManifest(t, manifests, "Deployment", "eshu-resolution-engine-reducer-code-search")
	if got := helmMap(codeDep["spec"])["replicas"]; got != 3 {
		t.Fatalf("code lane replicas = %#v, want 3", got)
	}
	codeContainer := requireHelmContainer(t, codeDep, "resolution-engine")
	assertUniqueHelmLiteralEnv(t, codeContainer, "ESHU_REDUCER_WORKERS", "6")
	assertUniqueHelmLiteralEnv(t, codeContainer, "ESHU_POSTGRES_MAX_OPEN_CONNS", "20")

	maintDep := requireHelmManifest(t, manifests, "Deployment", "eshu-resolution-engine-maintenance")
	if got := helmMap(maintDep["spec"])["replicas"]; got != 0 {
		t.Fatalf("maintenance replicas = %#v, want 0", got)
	}
	maintContainer := requireHelmContainer(t, maintDep, "resolution-engine")
	assertUniqueHelmLiteralEnv(t, maintContainer, "ESHU_REDUCER_WORKERS", "0")
	assertUniqueHelmLiteralEnv(t, maintContainer, "ESHU_POSTGRES_MAX_OPEN_CONNS", "6")
	maintRequests := helmMap(helmMap(maintContainer["resources"])["requests"])
	if got, want := helmString(maintRequests["cpu"]), "250m"; got != want {
		t.Fatalf("maintenance overridden cpu request = %q, want %q", got, want)
	}

	inherited := renderHelmChart(t, "-f", fourPlusOneValuesPath(t), "--set", "resolutionEngine.revisionHistoryLimit=7")
	inheritedMaint := requireHelmManifest(t, inherited, "Deployment", "eshu-resolution-engine-maintenance")
	if got := helmMap(inheritedMaint["spec"])["revisionHistoryLimit"]; got != 7 {
		t.Fatalf("maintenance inherited revisionHistoryLimit = %#v, want 7", got)
	}

	overridden := renderHelmChart(t,
		"-f", fourPlusOneValuesPath(t),
		"--set", "resolutionEngine.revisionHistoryLimit=7",
		"--set", "resolutionEngine.maintenance.revisionHistoryLimit=0",
	)
	overriddenMaint := requireHelmManifest(t, overridden, "Deployment", "eshu-resolution-engine-maintenance")
	if got := helmMap(overriddenMaint["spec"])["revisionHistoryLimit"]; got != 0 {
		t.Fatalf("maintenance explicit revisionHistoryLimit = %#v, want 0", got)
	}
}

func TestHelmResolutionEngineMaintenanceRejectsInvalidConfigs(t *testing.T) {
	t.Parallel()

	fourPlusOne := fourPlusOneValuesPath(t)

	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{
			name: "maintenance replicas over 1 blocked by schema",
			args: []string{"-f", fourPlusOne, "--set", "resolutionEngine.maintenance.replicas=2"},
			want: "maximum",
		},
		{
			name: "maintenance replicas over 1 blocked by template guard",
			args: []string{"--skip-schema-validation", "-f", fourPlusOne, "--set", "resolutionEngine.maintenance.replicas=2"},
			want: "exceeds singleton maximum 1",
		},
		{
			name: "maintenance enabled with empty lanes",
			args: []string{"--set", "resolutionEngine.maintenance.enabled=true"},
			want: "requires at least one worker lane",
		},
		{
			name: "reserved lane name maintenance",
			args: []string{
				"--set", "resolutionEngine.maintenance.enabled=true",
				"--set", "resolutionEngine.lanes[0].name=maintenance",
				"--set", "resolutionEngine.lanes[0].domains[0]=governance",
			},
			want: `reserved name "maintenance"`,
		},
		{
			name: "global env sets ESHU_REDUCER_WORKERS",
			args: []string{"-f", fourPlusOne, "--set-string", "env.ESHU_REDUCER_WORKERS=4"},
			want: "env.ESHU_REDUCER_WORKERS cannot be set",
		},
		{
			name: "resolutionEngine env sets ESHU_REDUCER_WORKERS",
			args: []string{"-f", fourPlusOne, "--set-string", "resolutionEngine.env.ESHU_REDUCER_WORKERS=4"},
			want: "resolutionEngine.env.ESHU_REDUCER_WORKERS cannot be set",
		},
		{
			name: "maintenance env sets ESHU_REDUCER_WORKERS",
			args: []string{"-f", fourPlusOne, "--set-string", "resolutionEngine.maintenance.env.ESHU_REDUCER_WORKERS=1"},
			want: "resolutionEngine.maintenance.env.ESHU_REDUCER_WORKERS cannot be set",
		},
		{
			name: "maintenance env sets ESHU_REDUCER_CLAIM_DOMAINS",
			args: []string{"-f", fourPlusOne, "--set-string", "resolutionEngine.maintenance.env.ESHU_REDUCER_CLAIM_DOMAINS=governance"},
			want: "resolutionEngine.maintenance.env.ESHU_REDUCER_CLAIM_DOMAINS cannot be set",
		},
		{
			name: "maintenance env disables ESHU_REDUCER_MAINTENANCE_ENABLED",
			args: []string{"-f", fourPlusOne, "--set-string", "resolutionEngine.maintenance.env.ESHU_REDUCER_MAINTENANCE_ENABLED=false"},
			want: "ESHU_REDUCER_MAINTENANCE_ENABLED cannot be overridden",
		},
		{
			name: "maintenance env overrides ESHU_SUPPLY_CHAIN_IMPACT_WINNERS_ENABLED",
			args: []string{"-f", fourPlusOne, "--set-string", "resolutionEngine.maintenance.env.ESHU_SUPPLY_CHAIN_IMPACT_WINNERS_ENABLED=false"},
			want: "ESHU_SUPPLY_CHAIN_IMPACT_WINNERS_ENABLED cannot be overridden",
		},
		{
			name: "maintenance env overrides ESHU_ADVISORY_CATALOG_ROLLUP_ENABLED",
			args: []string{"-f", fourPlusOne, "--set-string", "resolutionEngine.maintenance.env.ESHU_ADVISORY_CATALOG_ROLLUP_ENABLED=false"},
			want: "ESHU_ADVISORY_CATALOG_ROLLUP_ENABLED cannot be overridden",
		},
		{
			name: "maintenance env overrides ESHU_SECRET_LINES_REPAIR_ENABLED",
			args: []string{"-f", fourPlusOne, "--set-string", "resolutionEngine.maintenance.env.ESHU_SECRET_LINES_REPAIR_ENABLED=false"},
			want: "ESHU_SECRET_LINES_REPAIR_ENABLED cannot be overridden",
		},
		{
			name: "global env re-enables ESHU_REDUCER_MAINTENANCE_ENABLED",
			args: []string{"-f", fourPlusOne, "--set-string", "env.ESHU_REDUCER_MAINTENANCE_ENABLED=true"},
			want: "env.ESHU_REDUCER_MAINTENANCE_ENABLED cannot be set",
		},
		{
			name: "resolutionEngine env re-enables ESHU_SUPPLY_CHAIN_IMPACT_WINNERS_ENABLED",
			args: []string{"-f", fourPlusOne, "--set-string", "resolutionEngine.env.ESHU_SUPPLY_CHAIN_IMPACT_WINNERS_ENABLED=true"},
			want: "resolutionEngine.env.ESHU_SUPPLY_CHAIN_IMPACT_WINNERS_ENABLED cannot be set",
		},
		{
			name: "worker lane re-enables ESHU_REDUCER_MAINTENANCE_ENABLED",
			args: []string{"-f", fourPlusOne, "--set-string", "resolutionEngine.lanes[0].env.ESHU_REDUCER_MAINTENANCE_ENABLED=true"},
			want: "worker lanes must keep maintenance loops disabled",
		},
		{
			name: "worker lane re-enables ESHU_SUPPLY_CHAIN_IMPACT_WINNERS_ENABLED",
			args: []string{"-f", fourPlusOne, "--set-string", "resolutionEngine.lanes[0].env.ESHU_SUPPLY_CHAIN_IMPACT_WINNERS_ENABLED=true"},
			want: "worker lanes must keep maintenance loops disabled",
		},
		{
			name: "worker lane re-enables ESHU_ADVISORY_CATALOG_ROLLUP_ENABLED",
			args: []string{"-f", fourPlusOne, "--set-string", "resolutionEngine.lanes[0].env.ESHU_ADVISORY_CATALOG_ROLLUP_ENABLED=true"},
			want: "worker lanes must keep maintenance loops disabled",
		},
		{
			name: "worker lane re-enables ESHU_SECRET_LINES_REPAIR_ENABLED",
			args: []string{"-f", fourPlusOne, "--set-string", "resolutionEngine.lanes[0].env.ESHU_SECRET_LINES_REPAIR_ENABLED=true"},
			want: "worker lanes must keep maintenance loops disabled",
		},
		{
			name: "maintenance env disables generation retention",
			args: []string{"-f", fourPlusOne, "--set-string", "resolutionEngine.maintenance.env.ESHU_GENERATION_RETENTION_ENABLED=false"},
			want: "ESHU_GENERATION_RETENTION_ENABLED=false is not allowed",
		},
		{
			name: "maintenance env selects NornicDB without relationship identity capability",
			args: []string{
				"-f", fourPlusOne,
				"--set-string", "resolutionEngine.maintenance.env.ESHU_GRAPH_BACKEND=nornicdb",
				"--set", "nornicdb.capabilities.relationshipMergePropertyIdentity=false",
			},
			want: "nornicdb.capabilities.relationshipMergePropertyIdentity=true",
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
