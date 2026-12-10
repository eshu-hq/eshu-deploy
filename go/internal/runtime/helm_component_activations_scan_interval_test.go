// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const scanIntervalAnchor = "      componentVersion: 0.1.0\n"

// withPagerDutyScanInterval returns the two-activation values with scanInterval
// set on the pagerduty-a activation only.
func withPagerDutyScanInterval(t *testing.T, interval string) string {
	t.Helper()

	activation := strings.Replace(pagerDutyActivationValues, scanIntervalAnchor,
		scanIntervalAnchor+"      scanInterval: "+interval+"\n", 1)
	if activation == pagerDutyActivationValues {
		t.Fatal("scanInterval fixture rewrite did not change the activation values")
	}
	return componentActivationsValues(activation, jiraActivationValues)
}

// activationRuntimeFile decodes one rendered activation runtime file, the YAML
// the coordinator and the worker read from the component-activations ConfigMap.
func activationRuntimeFile(t *testing.T, manifests []helmManifest, key string) (string, map[string]any) {
	t.Helper()

	data := helmMap(requireHelmManifest(t, manifests, "ConfigMap", "eshu-component-activations")["data"])
	raw := helmString(data[key])
	var decoded map[string]any
	if err := yaml.Unmarshal([]byte(raw), &decoded); err != nil {
		t.Fatalf("decode %s: %v\n%s", key, err, raw)
	}
	return raw, decoded
}

func TestHelmComponentActivationsOmitScanIntervalWhenUnset(t *testing.T) {
	t.Parallel()

	manifests := renderComponentActivations(t, componentActivationsValues(pagerDutyActivationValues, jiraActivationValues))
	for _, key := range []string{"pagerduty-a.yaml", "jira-b.yaml"} {
		raw, file := activationRuntimeFile(t, manifests, key)
		if _, ok := file["scan_interval"]; ok || strings.Contains(raw, "scan_interval") {
			t.Fatalf("%s rendered scan_interval without scanInterval set:\n%s", key, raw)
		}
	}
}

func TestHelmComponentActivationsRenderScanIntervalTopLevel(t *testing.T) {
	t.Parallel()

	unsetRaw, _ := activationRuntimeFile(t, renderComponentActivations(t,
		componentActivationsValues(pagerDutyActivationValues, jiraActivationValues)), "pagerduty-a.yaml")

	manifests := renderComponentActivations(t, withPagerDutyScanInterval(t, "6h"))
	setRaw, file := activationRuntimeFile(t, manifests, "pagerduty-a.yaml")
	if got := file["scan_interval"]; got != "6h" {
		t.Fatalf("top-level scan_interval = %#v, want %q:\n%s", got, "6h", setRaw)
	}
	for _, sibling := range []string{"host", "process", "config"} {
		if _, ok := file[sibling]; !ok {
			t.Fatalf("activation file lost top-level %s:\n%s", sibling, setRaw)
		}
	}
	if config, _ := file["config"].(map[string]any); config["scan_interval"] != nil {
		t.Fatalf("scan_interval leaked into config:\n%s", setRaw)
	}

	// The key is the only difference from the unset render.
	var stripped []string
	for _, line := range strings.Split(setRaw, "\n") {
		if strings.HasPrefix(line, "scan_interval:") {
			continue
		}
		stripped = append(stripped, line)
	}
	if got := strings.Join(stripped, "\n"); got != unsetRaw {
		t.Fatalf("scanInterval changed more than the scan_interval key:\nunset:\n%s\nset:\n%s", unsetRaw, setRaw)
	}

	// Another activation without the value stays unchanged.
	if raw, other := activationRuntimeFile(t, manifests, "jira-b.yaml"); other["scan_interval"] != nil {
		t.Fatalf("jira-b inherited scan_interval:\n%s", raw)
	}
}

func TestHelmComponentActivationsAcceptGoDurationScanIntervals(t *testing.T) {
	t.Parallel()

	for _, interval := range []string{"30m", "24h", "1h30m", "1.5h", ".5h", "1.h", "90s", "500ms", "100us", "100µs", "100μs", "10ns"} {
		t.Run(interval, func(t *testing.T) {
			t.Parallel()

			raw, file := activationRuntimeFile(t, renderComponentActivations(t, withPagerDutyScanInterval(t, `"`+interval+`"`)), "pagerduty-a.yaml")
			if got := file["scan_interval"]; got != interval {
				t.Fatalf("scan_interval = %#v, want %q:\n%s", got, interval, raw)
			}
		})
	}
}

func TestHelmComponentActivationsRejectInvalidScanInterval(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct{ name, value string }{
		{"words", "soon"},
		{"bare number string", `"6"`},
		{"integer scalar", "6"},
		{"unknown unit", `"1d"`},
		{"missing unit", `"1h30"`},
		{"negative", `"-1h"`},
		{"signed", `"+1h"`},
		{"empty string", `""`},
		{"padded", `" 6h"`},
		{"boolean", "true"},
		{"bare dot", `".h"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			output := renderHelmChartFailure(t, "-f", writeComponentActivationValues(t, withPagerDutyScanInterval(t, tc.value)))
			if !strings.Contains(output, "scanInterval") {
				t.Fatalf("rejection does not name scanInterval:\n%s", output)
			}
			// "additional properties" would mean the key is still unknown to
			// the schema, not that its value was judged.
			if strings.Contains(output, "additional properties") {
				t.Fatalf("scanInterval is not declared in the schema:\n%s", output)
			}
		})
	}
}
