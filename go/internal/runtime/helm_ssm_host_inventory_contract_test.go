// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	ssmHostMaxCaptureAgeEnv             = "ESHU_SSM_HOST_MAX_CAPTURE_AGE"
	ssmHostMaxCrossTypeSkewEnv          = "ESHU_SSM_HOST_MAX_CROSS_TYPE_SKEW"
	ssmHostMaxPlatformObservationAgeEnv = "ESHU_SSM_HOST_MAX_PLATFORM_OBSERVATION_AGE"
)

type ssmHostWorkload struct {
	deployment string
	container  string
}

func assertSSMHostEnvExactOnce(
	t *testing.T,
	container map[string]any,
	want map[string]string,
) {
	t.Helper()

	counts := make(map[string]int, len(want))
	values := make(map[string]string, len(want))
	for _, entry := range helmMapSlice(container["env"]) {
		name := helmString(entry["name"])
		if _, tracked := want[name]; !tracked {
			continue
		}
		if _, hasValueFrom := entry["valueFrom"]; hasValueFrom {
			t.Fatalf("env %s uses valueFrom, want literal duration value", name)
		}
		counts[name]++
		values[name] = helmString(entry["value"])
	}
	for name, wantVal := range want {
		if counts[name] != 1 {
			t.Fatalf("env %s rendered %d times, want exactly 1", name, counts[name])
		}
		if values[name] != wantVal {
			t.Fatalf("env %s = %q, want %q", name, values[name], wantVal)
		}
	}
}

func assertSSMHostEnvOnWorkloads(
	t *testing.T,
	manifests []helmManifest,
	workloads []ssmHostWorkload,
	wantCaptureAge, wantCrossTypeSkew, wantPlatformObservationAge string,
) {
	t.Helper()

	want := map[string]string{
		ssmHostMaxCaptureAgeEnv:             wantCaptureAge,
		ssmHostMaxCrossTypeSkewEnv:          wantCrossTypeSkew,
		ssmHostMaxPlatformObservationAgeEnv: wantPlatformObservationAge,
	}
	for _, workload := range workloads {
		deployment := requireHelmManifest(t, manifests, "Deployment", workload.deployment)
		container := requireHelmContainer(t, deployment, workload.container)
		assertSSMHostEnvExactOnce(t, container, want)
	}
}

func assertValidSSMHostBounds(t *testing.T, captureAgeRaw, crossTypeSkewRaw, platformObsAgeRaw string) {
	t.Helper()

	captureAge, err := time.ParseDuration(captureAgeRaw)
	if err != nil || captureAge <= 0 {
		t.Fatalf("maxCaptureAge %q must be a positive Go duration (err=%v)", captureAgeRaw, err)
	}
	crossTypeSkew, err := time.ParseDuration(crossTypeSkewRaw)
	if err != nil || crossTypeSkew <= 0 {
		t.Fatalf("maxCrossTypeSkew %q must be a positive Go duration (err=%v)", crossTypeSkewRaw, err)
	}
	platformObsAge, err := time.ParseDuration(platformObsAgeRaw)
	if err != nil || platformObsAge <= 0 {
		t.Fatalf("maxPlatformObservationAge %q must be a positive Go duration (err=%v)", platformObsAgeRaw, err)
	}
	if crossTypeSkew > captureAge {
		t.Fatalf("maxCrossTypeSkew %v exceeds maxCaptureAge %v", crossTypeSkew, captureAge)
	}
}

func TestHelmSSMHostInventoryDefaultRender(t *testing.T) {
	t.Parallel()

	manifests := renderHelmChart(t)
	assertValidSSMHostBounds(t, "24h", "1h", "72h")
	assertSSMHostEnvOnWorkloads(
		t,
		manifests,
		[]ssmHostWorkload{
			{deployment: "eshu-extracted-api", container: "extracted-api"},
			{deployment: "eshu-mcp-server", container: "mcp-server"},
			{deployment: "eshu-resolution-engine", container: "resolution-engine"},
		},
		"24h", "1h", "72h",
	)

	// Legacy headless core-api (opt-in via api.enabled=true) serves no query routes
	// and must not receive SSM host bounds.
	legacyManifests := renderHelmChart(t, "--set", "api.enabled=true")
	coreAPIDeployment := requireHelmManifest(t, legacyManifests, "Deployment", "eshu-api")
	coreAPIContainer := requireHelmContainer(t, coreAPIDeployment, "eshu")
	coreAPIEnv := helmEnvByName(coreAPIContainer)
	for _, key := range []string{
		ssmHostMaxCaptureAgeEnv,
		ssmHostMaxCrossTypeSkewEnv,
		ssmHostMaxPlatformObservationAgeEnv,
	} {
		if _, ok := coreAPIEnv[key]; ok {
			t.Fatalf("headless core-api container unexpectedly rendered %s", key)
		}
	}
}

func TestHelmSSMHostInventoryFourPlusOneLanesRender(t *testing.T) {
	t.Parallel()

	fourPlusOnePath := filepath.Join(
		deployRepositoryRoot(t), "helm", "eshu", "ci", "reducer-four-plus-one-lanes.values.yaml",
	)
	manifests := renderHelmChart(t, "-f", fourPlusOnePath)
	assertSSMHostEnvOnWorkloads(
		t,
		manifests,
		[]ssmHostWorkload{
			{deployment: "eshu-extracted-api", container: "extracted-api"},
			{deployment: "eshu-mcp-server", container: "mcp-server"},
			{deployment: "eshu-resolution-engine-reducer-vuln-impact", container: "resolution-engine"},
			{deployment: "eshu-resolution-engine-reducer-code-search", container: "resolution-engine"},
			{deployment: "eshu-resolution-engine-reducer-cloud-infra", container: "resolution-engine"},
			{deployment: "eshu-resolution-engine-reducer-correlation", container: "resolution-engine"},
			{deployment: "eshu-resolution-engine-maintenance", container: "resolution-engine"},
		},
		"24h", "1h", "72h",
	)
}

func TestHelmSSMHostInventoryCustomOverridesPropagate(t *testing.T) {
	t.Parallel()

	fourPlusOnePath := filepath.Join(
		deployRepositoryRoot(t), "helm", "eshu", "ci", "reducer-four-plus-one-lanes.values.yaml",
	)

	t.Run("default topology compound durations", func(t *testing.T) {
		t.Parallel()

		manifests := renderHelmChart(
			t,
			"--set-string", "ssmHostInventory.maxCaptureAge=12h",
			"--set-string", "ssmHostInventory.maxCrossTypeSkew=1h30m",
			"--set-string", "ssmHostInventory.maxPlatformObservationAge=48h",
		)
		assertValidSSMHostBounds(t, "12h", "1h30m", "48h")
		assertSSMHostEnvOnWorkloads(
			t,
			manifests,
			[]ssmHostWorkload{
				{deployment: "eshu-extracted-api", container: "extracted-api"},
				{deployment: "eshu-mcp-server", container: "mcp-server"},
				{deployment: "eshu-resolution-engine", container: "resolution-engine"},
			},
			"12h", "1h30m", "48h",
		)
	})

	t.Run("cross-unit equality boundary accepted", func(t *testing.T) {
		t.Parallel()

		manifests := renderHelmChart(
			t,
			"--set-string", "ssmHostInventory.maxCaptureAge=1h",
			"--set-string", "ssmHostInventory.maxCrossTypeSkew=60m",
			"--set-string", "ssmHostInventory.maxPlatformObservationAge=3600s",
		)
		assertValidSSMHostBounds(t, "1h", "60m", "3600s")
		assertSSMHostEnvOnWorkloads(
			t,
			manifests,
			[]ssmHostWorkload{
				{deployment: "eshu-extracted-api", container: "extracted-api"},
				{deployment: "eshu-mcp-server", container: "mcp-server"},
				{deployment: "eshu-resolution-engine", container: "resolution-engine"},
			},
			"1h", "60m", "3600s",
		)
	})

	t.Run("4+1 lanes topology overrides propagate everywhere", func(t *testing.T) {
		t.Parallel()

		manifests := renderHelmChart(
			t,
			"-f", fourPlusOnePath,
			"--set-string", "ssmHostInventory.maxCaptureAge=6h",
			"--set-string", "ssmHostInventory.maxCrossTypeSkew=45m",
			"--set-string", "ssmHostInventory.maxPlatformObservationAge=36h",
		)
		assertValidSSMHostBounds(t, "6h", "45m", "36h")
		assertSSMHostEnvOnWorkloads(
			t,
			manifests,
			[]ssmHostWorkload{
				{deployment: "eshu-extracted-api", container: "extracted-api"},
				{deployment: "eshu-mcp-server", container: "mcp-server"},
				{deployment: "eshu-resolution-engine-reducer-vuln-impact", container: "resolution-engine"},
				{deployment: "eshu-resolution-engine-reducer-code-search", container: "resolution-engine"},
				{deployment: "eshu-resolution-engine-reducer-cloud-infra", container: "resolution-engine"},
				{deployment: "eshu-resolution-engine-reducer-correlation", container: "resolution-engine"},
				{deployment: "eshu-resolution-engine-maintenance", container: "resolution-engine"},
			},
			"6h", "45m", "36h",
		)
	})
}

func TestHelmSSMHostInventoryRejectsInvalidValues(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name           string
		args           []string
		wantWithSchema string
		wantSkipSchema string
	}{
		{
			name:           "empty maxCaptureAge",
			args:           []string{"--set-string", "ssmHostInventory.maxCaptureAge="},
			wantWithSchema: "schema",
			wantSkipSchema: "ssmHostInventory.maxCaptureAge",
		},
		{
			name:           "zero seconds maxCaptureAge",
			args:           []string{"--set-string", "ssmHostInventory.maxCaptureAge=0s"},
			wantWithSchema: "schema",
			wantSkipSchema: "ssmHostInventory.maxCaptureAge",
		},
		{
			name:           "zero minutes maxCrossTypeSkew",
			args:           []string{"--set-string", "ssmHostInventory.maxCrossTypeSkew=0m"},
			wantWithSchema: "schema",
			wantSkipSchema: "ssmHostInventory.maxCrossTypeSkew",
		},
		{
			name:           "compound zero maxPlatformObservationAge",
			args:           []string{"--set-string", "ssmHostInventory.maxPlatformObservationAge=0h0m0s"},
			wantWithSchema: "schema",
			wantSkipSchema: "ssmHostInventory.maxPlatformObservationAge",
		},
		{
			name:           "negative maxCrossTypeSkew",
			args:           []string{"--set-string", "ssmHostInventory.maxCrossTypeSkew=-5m"},
			wantWithSchema: "schema",
			wantSkipSchema: "ssmHostInventory.maxCrossTypeSkew",
		},
		{
			name:           "malformed maxPlatformObservationAge",
			args:           []string{"--set-string", "ssmHostInventory.maxPlatformObservationAge=notaduration"},
			wantWithSchema: "schema",
			wantSkipSchema: "ssmHostInventory.maxPlatformObservationAge",
		},
		{
			name:           "unsupported days unit",
			args:           []string{"--set-string", "ssmHostInventory.maxCaptureAge=1d"},
			wantWithSchema: "schema",
			wantSkipSchema: "ssmHostInventory.maxCaptureAge",
		},
		{
			name: "skew exceeds capture age same unit",
			args: []string{
				"--set-string", "ssmHostInventory.maxCaptureAge=1h",
				"--set-string", "ssmHostInventory.maxCrossTypeSkew=2h",
			},
			wantWithSchema: "maxCrossTypeSkew",
			wantSkipSchema: "maxCrossTypeSkew",
		},
		{
			name: "skew exceeds capture age cross unit",
			args: []string{
				"--set-string", "ssmHostInventory.maxCaptureAge=1h",
				"--set-string", "ssmHostInventory.maxCrossTypeSkew=90m",
			},
			wantWithSchema: "maxCrossTypeSkew",
			wantSkipSchema: "maxCrossTypeSkew",
		},
		{
			name: "skew exceeds capture age fractional cross unit",
			args: []string{
				"--set-string", "ssmHostInventory.maxCaptureAge=1h",
				"--set-string", "ssmHostInventory.maxCrossTypeSkew=1.5h",
			},
			wantWithSchema: "maxCrossTypeSkew",
			wantSkipSchema: "maxCrossTypeSkew",
		},
		{
			name:           "missing ssmHostInventory block (reuse-values)",
			args:           []string{"--set", "ssmHostInventory=null"},
			wantWithSchema: "schema",
			wantSkipSchema: "--reset-then-reuse-values",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name+"/with-schema", func(t *testing.T) {
			t.Parallel()

			output := renderHelmChartFailure(t, tc.args...)
			if !strings.Contains(output, tc.wantWithSchema) {
				t.Fatalf("rejection missing %q:\n%s", tc.wantWithSchema, output)
			}
			if strings.Contains(output, "nil pointer") {
				t.Fatalf("rejection hit nil-pointer panic:\n%s", output)
			}
		})
		t.Run(tc.name+"/skip-schema-validation", func(t *testing.T) {
			t.Parallel()

			args := append([]string{"--skip-schema-validation"}, tc.args...)
			output := renderHelmChartFailure(t, args...)
			if !strings.Contains(output, tc.wantSkipSchema) {
				t.Fatalf("skip-schema rejection missing %q:\n%s", tc.wantSkipSchema, output)
			}
			if strings.Contains(output, "nil pointer") {
				t.Fatalf("skip-schema rejection hit nil-pointer panic:\n%s", output)
			}
		})
	}

	t.Run("unknown property under ssmHostInventory rejected by schema", func(t *testing.T) {
		t.Parallel()

		output := renderHelmChartFailure(t, "--set-string", "ssmHostInventory.unknownKey=1h")
		if !strings.Contains(output, "schema") {
			t.Fatalf("unknown key rejection missing schema error:\n%s", output)
		}
	})
}

func TestHelmSSMHostInventoryRejectsDuplicateRawEnvOverrides(t *testing.T) {
	t.Parallel()

	fourPlusOnePath := filepath.Join(
		deployRepositoryRoot(t), "helm", "eshu", "ci", "reducer-four-plus-one-lanes.values.yaml",
	)

	cases := []struct {
		name string
		args []string
		want string
	}{
		{
			name: "global env maxCaptureAge",
			args: []string{"--set-string", "env.ESHU_SSM_HOST_MAX_CAPTURE_AGE=12h"},
			want: ssmHostMaxCaptureAgeEnv,
		},
		{
			name: "global env maxCrossTypeSkew",
			args: []string{"--set-string", "env.ESHU_SSM_HOST_MAX_CROSS_TYPE_SKEW=30m"},
			want: ssmHostMaxCrossTypeSkewEnv,
		},
		{
			name: "global env maxPlatformObservationAge",
			args: []string{"--set-string", "env.ESHU_SSM_HOST_MAX_PLATFORM_OBSERVATION_AGE=48h"},
			want: ssmHostMaxPlatformObservationAgeEnv,
		},
		{
			name: "api.env override",
			args: []string{"--set-string", "api.env.ESHU_SSM_HOST_MAX_CAPTURE_AGE=12h"},
			want: ssmHostMaxCaptureAgeEnv,
		},
		{
			name: "api.extraEnv override",
			args: []string{
				"--set", "api.extraEnv[0].name=" + ssmHostMaxCrossTypeSkewEnv,
				"--set-string", "api.extraEnv[0].value=30m",
			},
			want: ssmHostMaxCrossTypeSkewEnv,
		},
		{
			name: "extractedApi.env override",
			args: []string{"--set-string", "extractedApi.env.ESHU_SSM_HOST_MAX_CAPTURE_AGE=12h"},
			want: ssmHostMaxCaptureAgeEnv,
		},
		{
			name: "extractedApi.extraEnv override",
			args: []string{
				"--set", "extractedApi.extraEnv[0].name=" + ssmHostMaxCrossTypeSkewEnv,
				"--set-string", "extractedApi.extraEnv[0].value=30m",
			},
			want: ssmHostMaxCrossTypeSkewEnv,
		},
		{
			name: "mcpServer.env override",
			args: []string{"--set-string", "mcpServer.env.ESHU_SSM_HOST_MAX_PLATFORM_OBSERVATION_AGE=48h"},
			want: ssmHostMaxPlatformObservationAgeEnv,
		},
		{
			name: "mcpServer.extraEnv override",
			args: []string{
				"--set", "mcpServer.extraEnv[0].name=" + ssmHostMaxCaptureAgeEnv,
				"--set-string", "mcpServer.extraEnv[0].value=12h",
			},
			want: ssmHostMaxCaptureAgeEnv,
		},
		{
			name: "resolutionEngine.env override",
			args: []string{"--set-string", "resolutionEngine.env.ESHU_SSM_HOST_MAX_CAPTURE_AGE=12h"},
			want: ssmHostMaxCaptureAgeEnv,
		},
		{
			name: "resolutionEngine.lanes[].env override",
			args: []string{
				"-f", fourPlusOnePath,
				"--set-string", "resolutionEngine.lanes[0].env.ESHU_SSM_HOST_MAX_CROSS_TYPE_SKEW=30m",
			},
			want: ssmHostMaxCrossTypeSkewEnv,
		},
		{
			name: "resolutionEngine.maintenance.env override",
			args: []string{
				"-f", fourPlusOnePath,
				"--set-string", "resolutionEngine.maintenance.env.ESHU_SSM_HOST_MAX_PLATFORM_OBSERVATION_AGE=48h",
			},
			want: ssmHostMaxPlatformObservationAgeEnv,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name+"/with-schema", func(t *testing.T) {
			t.Parallel()

			output := renderHelmChartFailure(t, tc.args...)
			if !strings.Contains(output, tc.want) || !strings.Contains(output, "ssmHostInventory") {
				t.Fatalf("duplicate env rejection missing %q and ssmHostInventory:\n%s", tc.want, output)
			}
		})
		t.Run(tc.name+"/skip-schema-validation", func(t *testing.T) {
			t.Parallel()

			args := append([]string{"--skip-schema-validation"}, tc.args...)
			output := renderHelmChartFailure(t, args...)
			if !strings.Contains(output, tc.want) || !strings.Contains(output, "ssmHostInventory") {
				t.Fatalf("skip-schema duplicate env rejection missing %q and ssmHostInventory:\n%s", tc.want, output)
			}
		})
	}
}
