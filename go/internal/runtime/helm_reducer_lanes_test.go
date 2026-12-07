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

func TestHelmResolutionEngineCanRenderDomainSpecificLanes(t *testing.T) {
	t.Parallel()

	valuesPath := filepath.Join(t.TempDir(), "reducer-lanes.yaml")
	values := []byte(`
contentStore:
  dsn: postgresql://eshu:secret@postgres:5432/eshu
neo4j:
  auth:
    secretName: ""
observability:
  prometheus:
    enabled: true
    serviceMonitor:
      enabled: true
resolutionEngine:
  enabled: true
  replicas: 1
  env:
    ESHU_REDUCER_SECRETS_IAM_GRAPH_PROJECTION_ENABLED: "true"
    ESHU_REDUCER_WORKERS: "3"
  lanes:
    - name: code-graph
      domains:
        - sql_relationship_materialization
        - inheritance_materialization
      replicas: 3
      env:
        ESHU_REDUCER_WORKERS: "5"
      resources:
        requests:
          cpu: 750m
          memory: 1Gi
    - name: cloud-drift
      domains:
        - aws_cloud_runtime_drift
      replicas: 2
`)
	if err := os.WriteFile(valuesPath, values, 0o600); err != nil {
		t.Fatalf("write reducer lane values: %v", err)
	}

	manifests := renderHelmChart(t, "-f", valuesPath)
	if helmManifestExists(manifests, "Deployment", "eshu-resolution-engine") {
		t.Fatal("lane render included the undifferentiated resolution-engine deployment")
	}
	if helmManifestExists(manifests, "Deployment", "eshu-resolution-engine-maintenance") {
		t.Fatal("legacy lane render without maintenance.enabled included the maintenance deployment")
	}

	codeDeployment := requireHelmManifest(t, manifests, "Deployment", "eshu-resolution-engine-code-graph")
	codeSpec := helmMap(codeDeployment["spec"])
	if got, want := codeSpec["replicas"], 3; got != want {
		t.Fatalf("code lane replicas = %#v, want %d", got, want)
	}
	codeContainer := requireHelmContainer(t, codeDeployment, "resolution-engine")
	codeEnv := helmEnvByName(codeContainer)
	assertHelmLiteralEnv(
		t,
		codeEnv,
		"ESHU_REDUCER_CLAIM_DOMAINS",
		"sql_relationship_materialization,inheritance_materialization",
	)
	assertHelmLiteralEnv(t, codeEnv, "ESHU_REDUCER_SECRETS_IAM_GRAPH_PROJECTION_ENABLED", "true")
	assertHelmLiteralEnv(t, codeEnv, "ESHU_REDUCER_WORKERS", "5")
	if _, ok := codeEnv["ESHU_REDUCER_MAINTENANCE_ENABLED"]; ok {
		t.Fatal("legacy lane render unexpectedly injected ESHU_REDUCER_MAINTENANCE_ENABLED")
	}
	codeResources := helmMap(codeContainer["resources"])
	codeRequests := helmMap(codeResources["requests"])
	if got, want := helmString(codeRequests["cpu"]), "750m"; got != want {
		t.Fatalf("code lane cpu request = %q, want %q", got, want)
	}

	cloudDeployment := requireHelmManifest(t, manifests, "Deployment", "eshu-resolution-engine-cloud-drift")
	cloudSpec := helmMap(cloudDeployment["spec"])
	if got, want := cloudSpec["replicas"], 2; got != want {
		t.Fatalf("cloud lane replicas = %#v, want %d", got, want)
	}
	cloudContainer := requireHelmContainer(t, cloudDeployment, "resolution-engine")
	cloudEnv := helmEnvByName(cloudContainer)
	assertHelmLiteralEnv(t, cloudEnv, "ESHU_REDUCER_CLAIM_DOMAINS", "aws_cloud_runtime_drift")
	assertHelmLiteralEnv(t, cloudEnv, "ESHU_REDUCER_SECRETS_IAM_GRAPH_PROJECTION_ENABLED", "true")
	assertHelmLiteralEnv(t, cloudEnv, "ESHU_REDUCER_WORKERS", "3")

	requireHelmManifest(t, manifests, "Service", "eshu-resolution-engine-code-graph-metrics")
	requireHelmManifest(t, manifests, "Service", "eshu-resolution-engine-cloud-drift-metrics")
	requireHelmManifest(t, manifests, "ServiceMonitor", "eshu-resolution-engine-metrics")
}

func TestHelmResolutionEngineRendersCodeCallProjectionConcurrency(t *testing.T) {
	t.Parallel()

	manifests := renderHelmChart(t)
	deployment := requireHelmManifest(t, manifests, "Deployment", "eshu-resolution-engine")
	if helmManifestExists(manifests, "Deployment", "eshu-resolution-engine-maintenance") {
		t.Fatal("default single-deployment render included maintenance deployment")
	}
	container := requireHelmContainer(t, deployment, "resolution-engine")
	env := helmEnvByName(container)

	assertHelmLiteralEnv(t, env, "ESHU_SHARED_PROJECTION_PARTITION_COUNT", "8")
	assertHelmLiteralEnv(t, env, "ESHU_SHARED_PROJECTION_WORKERS", "8")
	assertHelmLiteralEnv(t, env, "ESHU_CODE_CALL_PROJECTION_PARTITION_COUNT", "8")
	assertHelmLiteralEnv(t, env, "ESHU_CODE_CALL_PROJECTION_WORKERS", "4")
	if _, ok := env["ESHU_REPO_DEPENDENCY_PROJECTION_WORKERS"]; ok {
		t.Fatal("Helm must defer repo-dependency workers to the runtime's backend-aware default")
	}
	if _, ok := env["ESHU_REDUCER_MAINTENANCE_ENABLED"]; ok {
		t.Fatal("default single-deployment render must not inject ESHU_REDUCER_MAINTENANCE_ENABLED")
	}
}

// assertUniqueHelmLiteralEnv verifies that a container env entry appears once
// with the exact expected literal string value.
func assertUniqueHelmLiteralEnv(t *testing.T, container map[string]any, name, want string) {
	t.Helper()

	var (
		found bool
		got   string
	)
	for _, item := range helmMapSlice(container["env"]) {
		if helmString(item["name"]) != name {
			continue
		}
		if found {
			t.Fatalf("env %s rendered more than once", name)
		}
		found = true
		got = helmString(item["value"])
	}
	if !found {
		t.Fatalf("missing env %s", name)
	}
	if got != want {
		t.Fatalf("env %s = %q, want %q", name, got, want)
	}
}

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
		"reducer-cloud-infra": 39,
		"reducer-correlation": 20,
	}
	seenDomains := make(map[string]string, 77)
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
	if len(seenDomains) != 77 {
		t.Fatalf("total unique domains across 4 worker lanes = %d, want 77", len(seenDomains))
	}
	if gotLane, ok := seenDomains["terraform_catalog_projection"]; !ok || gotLane != "reducer-correlation" {
		t.Fatalf("terraform_catalog_projection assigned to lane %q (present=%v), want reducer-correlation", gotLane, ok)
	}
	if gotLane, ok := seenDomains["dns_record_materialization"]; !ok || gotLane != "reducer-cloud-infra" {
		t.Fatalf("dns_record_materialization assigned to lane %q (present=%v), want reducer-cloud-infra", gotLane, ok)
	}
	if gotLane, ok := seenDomains["terraform_state_cloud_materialization"]; !ok || gotLane != "reducer-cloud-infra" {
		t.Fatalf("terraform_state_cloud_materialization assigned to lane %q (present=%v), want reducer-cloud-infra", gotLane, ok)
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
	assertUniqueHelmLiteralEnv(t, maintContainer, "ESHU_REDUCER_WORKERS", "0")
	assertUniqueHelmLiteralEnv(t, maintContainer, "ESHU_REDUCER_MAINTENANCE_ENABLED", "true")
	assertUniqueHelmLiteralEnv(t, maintContainer, "ESHU_SUPPLY_CHAIN_IMPACT_WINNERS_ENABLED", "true")
	assertUniqueHelmLiteralEnv(t, maintContainer, "ESHU_ADVISORY_CATALOG_ROLLUP_ENABLED", "true")
	assertUniqueHelmLiteralEnv(t, maintContainer, "ESHU_SECRET_LINES_REPAIR_ENABLED", "true")
	maintEnv := helmEnvByName(maintContainer)
	if _, ok := maintEnv["ESHU_REDUCER_CLAIM_DOMAINS"]; ok {
		t.Fatal("maintenance Deployment must not set ESHU_REDUCER_CLAIM_DOMAINS")
	}
	if _, ok := maintEnv["ESHU_REDUCER_CLAIM_DOMAIN"]; ok {
		t.Fatal("maintenance Deployment must not set ESHU_REDUCER_CLAIM_DOMAIN")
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
