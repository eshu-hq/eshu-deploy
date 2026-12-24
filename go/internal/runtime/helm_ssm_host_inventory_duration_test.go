// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"strings"
	"testing"
)

func TestHelmSSMHostInventoryDurationOverflowAndBoundary(t *testing.T) {
	t.Parallel()

	overflowCases := []struct {
		name string
		args []string
		want string
	}{
		{
			name: "single component int64 multiplication overflow",
			args: []string{"--set-string", "ssmHostInventory.maxCaptureAge=6000000h"},
			want: "overflows",
		},
		{
			name: "skew wraps positive via int64 multiplication overflow",
			args: []string{
				"--set-string", "ssmHostInventory.maxCaptureAge=24h",
				"--set-string", "ssmHostInventory.maxCrossTypeSkew=5124096h",
			},
			want: "overflows",
		},
		{
			name: "compound duration sum overflows int64",
			args: []string{"--set-string", "ssmHostInventory.maxCaptureAge=2500000h2500000h2500000h"},
			want: "overflows",
		},
		{
			name: "huge digit string fails closed instead of cast.ToInt64 silent zero",
			args: []string{
				"--set-string", "ssmHostInventory.maxCaptureAge=24h",
				"--set-string", "ssmHostInventory.maxCrossTypeSkew=99999999999999999999h1s",
			},
			want: "overflows",
		},
		{
			name: "19-digit int64 max plus one fails closed",
			args: []string{"--set-string", "ssmHostInventory.maxCaptureAge=9223372036854775808ns"},
			want: "overflows",
		},
		{
			name: "fractional addition pushes component over int64 max",
			args: []string{"--set-string", "ssmHostInventory.maxCaptureAge=9223372036854775.808us"},
			want: "overflows",
		},
		{
			name: "exact int64 max plus 1ns overflows",
			args: []string{"--set-string", "ssmHostInventory.maxCaptureAge=2562047h47m16.854775808s"},
			want: "overflows",
		},
	}

	for _, tc := range overflowCases {
		t.Run(tc.name+"/with-schema", func(t *testing.T) {
			t.Parallel()

			output := renderHelmChartFailure(t, tc.args...)
			if !strings.Contains(output, tc.want) {
				t.Fatalf("overflow rejection missing %q:\n%s", tc.want, output)
			}
		})
		t.Run(tc.name+"/skip-schema-validation", func(t *testing.T) {
			t.Parallel()

			args := append([]string{"--skip-schema-validation"}, tc.args...)
			output := renderHelmChartFailure(t, args...)
			if !strings.Contains(output, tc.want) {
				t.Fatalf("skip-schema overflow rejection missing %q:\n%s", tc.want, output)
			}
		})
	}

	t.Run("exact int64 max boundary accepted", func(t *testing.T) {
		t.Parallel()

		const maxDuration = "2562047h47m16.854775807s"
		assertValidSSMHostBounds(t, maxDuration, maxDuration, maxDuration)

		manifests := renderHelmChart(
			t,
			"--set-string", "ssmHostInventory.maxCaptureAge="+maxDuration,
			"--set-string", "ssmHostInventory.maxCrossTypeSkew="+maxDuration,
			"--set-string", "ssmHostInventory.maxPlatformObservationAge="+maxDuration,
		)
		assertSSMHostEnvOnWorkloads(
			t,
			manifests,
			[]ssmHostWorkload{
				{deployment: "eshu-extracted-api", container: "extracted-api"},
				{deployment: "eshu-mcp-server", container: "mcp-server"},
				{deployment: "eshu-resolution-engine", container: "resolution-engine"},
			},
			maxDuration, maxDuration, maxDuration,
		)
	})
}

func TestHelmSSMHostInventoryDurationExactFractionalPrecision(t *testing.T) {
	t.Parallel()

	acceptCases := []struct {
		name          string
		captureAge    string
		crossTypeSkew string
	}{
		{
			name:          "1.15h equals 1h9m without float64 truncation",
			captureAge:    "1.15h",
			crossTypeSkew: "1h9m",
		},
		{
			name:          "1h9m equals 1.15h symmetric",
			captureAge:    "1h9m",
			crossTypeSkew: "1.15h",
		},
		{
			name:          "0.29s equals 290ms without float64 truncation",
			captureAge:    "0.29s",
			crossTypeSkew: "290ms",
		},
		{
			name:          "290ms equals 0.29s symmetric",
			captureAge:    "290ms",
			crossTypeSkew: "0.29s",
		},
		{
			name:          "0.29h equals 17m24s exact",
			captureAge:    "0.29h",
			crossTypeSkew: "17m24s",
		},
		{
			name:          "0.57m equals 34s200ms exact",
			captureAge:    "0.57m",
			crossTypeSkew: "34s200ms",
		},
	}

	for _, tc := range acceptCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			assertValidSSMHostBounds(t, tc.captureAge, tc.crossTypeSkew, "72h")
			manifests := renderHelmChart(
				t,
				"--set-string", "ssmHostInventory.maxCaptureAge="+tc.captureAge,
				"--set-string", "ssmHostInventory.maxCrossTypeSkew="+tc.crossTypeSkew,
			)
			assertSSMHostEnvOnWorkloads(
				t,
				manifests,
				[]ssmHostWorkload{
					{deployment: "eshu-extracted-api", container: "extracted-api"},
					{deployment: "eshu-mcp-server", container: "mcp-server"},
					{deployment: "eshu-resolution-engine", container: "resolution-engine"},
				},
				tc.captureAge, tc.crossTypeSkew, "72h",
			)
		})
	}

	rejectCases := []struct {
		name string
		args []string
		want string
	}{
		{
			name: "1h8m59.999999999s is 1ns less than 1.15h",
			args: []string{
				"--set-string", "ssmHostInventory.maxCaptureAge=1h8m59.999999999s",
				"--set-string", "ssmHostInventory.maxCrossTypeSkew=1.15h",
			},
			want: "maxCrossTypeSkew",
		},
		{
			name: "17m23.999999999s is 1ns less than 0.29h",
			args: []string{
				"--set-string", "ssmHostInventory.maxCaptureAge=17m23.999999999s",
				"--set-string", "ssmHostInventory.maxCrossTypeSkew=0.29h",
			},
			want: "maxCrossTypeSkew",
		},
		{
			name: "sub-nanosecond 0.5ns truncates to zero and fails positive check",
			args: []string{"--set-string", "ssmHostInventory.maxCrossTypeSkew=0.5ns"},
			want: "must be a positive Go duration",
		},
	}

	for _, tc := range rejectCases {
		t.Run(tc.name+"/with-schema", func(t *testing.T) {
			t.Parallel()

			output := renderHelmChartFailure(t, tc.args...)
			if !strings.Contains(output, tc.want) {
				t.Fatalf("precision rejection missing %q:\n%s", tc.want, output)
			}
		})
		t.Run(tc.name+"/skip-schema-validation", func(t *testing.T) {
			t.Parallel()

			args := append([]string{"--skip-schema-validation"}, tc.args...)
			output := renderHelmChartFailure(t, args...)
			if !strings.Contains(output, tc.want) {
				t.Fatalf("skip-schema precision rejection missing %q:\n%s", tc.want, output)
			}
		})
	}
}

func TestHelmSSMHostInventoryRejectsNonMapUnderSkipSchemaValidation(t *testing.T) {
	t.Parallel()

	t.Run("with-schema rejects non-map", func(t *testing.T) {
		t.Parallel()

		output := renderHelmChartFailure(t, "--set", "ssmHostInventory=bad")
		if !strings.Contains(output, "schema") {
			t.Fatalf("non-map rejection missing schema error:\n%s", output)
		}
	})

	t.Run("skip-schema reaches validate.yaml mapping error", func(t *testing.T) {
		t.Parallel()

		output := renderHelmChartFailure(t, "--skip-schema-validation", "--set", "ssmHostInventory=bad")
		if !strings.Contains(output, "must be a mapping") {
			t.Fatalf("skip-schema non-map rejection missing 'must be a mapping':\n%s", output)
		}
		if strings.Contains(output, "wrong type for value") {
			t.Fatalf("skip-schema non-map rejection crashed in deployment template before validate.yaml:\n%s", output)
		}
	})

	t.Run("skip-schema list value reaches validate.yaml mapping error", func(t *testing.T) {
		t.Parallel()

		output := renderHelmChartFailure(t, "--skip-schema-validation", "--set", "ssmHostInventory[0]=bad")
		if !strings.Contains(output, "must be a mapping") {
			t.Fatalf("skip-schema list rejection missing 'must be a mapping':\n%s", output)
		}
		if strings.Contains(output, "wrong type for value") {
			t.Fatalf("skip-schema list rejection crashed in deployment template before validate.yaml:\n%s", output)
		}
	})
}
