// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const (
	tier2TFStateComponentID    = "dev.eshu.collector.terraform-state"
	tier2TFStateComponentVer   = "0.2.0"
	tier2TFStateManifestDigest = "9df0ff9b24fab4679911d3920e6b5f2188a52c79f0c5cba4546a7c8bdc2940aa"
)

type tier2CollectorInstanceEntry struct {
	InstanceID    string `json:"instance_id"`
	Configuration struct {
		ComponentID      string `json:"component_id"`
		ComponentVersion string `json:"component_version"`
		ManifestDigest   string `json:"manifest_digest"`
		ConfigHandle     string `json:"config_handle"`
	} `json:"configuration"`
}

func tier2TFStateExpectedConfigHandles() map[string]map[string]string {
	return map[string]map[string]string{
		"docker-compose.tier2-tfstate.yaml": {
			"tier2-terraform-state-a": "component-config:620b7b3668705ca6e42cedebfeddb5985d9bd45e114e857a34578bab38493486",
			"tier2-terraform-state-b": "component-config:5932bcf4e5e0aac52c8ec626475d055fd34599078220083ea1c4d327f639c4be",
			"tier2-terraform-state-d": "component-config:cfa6cf221d296b5d065d621881ae9cf67531a513fdd3ed9efb877587296439bf",
			"tier2-terraform-state-e": "component-config:2bd8a57e354c97b49bf6aeed633a1401cafc9ca174070f5765be0b10241e84df",
		},
		"docker-compose.tier2-tfstate-v25.yaml": {
			"tier2-v25-terraform-state-gen1-c": "component-config:b86e18ab0f03c10632a8853f2dd62788b9e22e88685963555abbe3667e0f6311",
			"tier2-v25-terraform-state-gen1-f": "component-config:2c3e899eb82cee03f828ad7aeb08c7fa291877d29333f64ff50fe3aef817bc51",
			"tier2-v25-terraform-state-gen2-c": "component-config:acba8ae9eb8d313a81c44e8a3f8833cbcef8850db373d246931ca5fb3d38535d",
			"tier2-v25-terraform-state-gen2-f": "component-config:cfff2e3bde990c1d663d4635eac5aef351316187a0c18b26b25b3ad16ce239c9",
		},
	}
}

func assertTier2CollectorInstanceIdentities(t *testing.T, overlay, rawJSON string, expectedHandles map[string]string) {
	t.Helper()

	if strings.TrimSpace(rawJSON) == "" {
		t.Fatalf("%s workflow-coordinator-config missing ESHU_COLLECTOR_INSTANCES_JSON", overlay)
	}
	var entries []tier2CollectorInstanceEntry
	if err := json.Unmarshal([]byte(rawJSON), &entries); err != nil {
		t.Fatalf("%s unmarshal ESHU_COLLECTOR_INSTANCES_JSON: %v", overlay, err)
	}
	if len(entries) != len(expectedHandles) {
		t.Fatalf("%s ESHU_COLLECTOR_INSTANCES_JSON has %d entries, want %d", overlay, len(entries), len(expectedHandles))
	}
	seen := make(map[string]struct{}, len(entries))
	for _, entry := range entries {
		wantHandle, ok := expectedHandles[entry.InstanceID]
		if !ok {
			t.Fatalf("%s unexpected instance_id %q in ESHU_COLLECTOR_INSTANCES_JSON", overlay, entry.InstanceID)
		}
		if _, dup := seen[entry.InstanceID]; dup {
			t.Fatalf("%s duplicate instance_id %q in ESHU_COLLECTOR_INSTANCES_JSON", overlay, entry.InstanceID)
		}
		seen[entry.InstanceID] = struct{}{}
		cfg := entry.Configuration
		if cfg.ComponentID != tier2TFStateComponentID {
			t.Fatalf("%s %s component_id = %q, want %q", overlay, entry.InstanceID, cfg.ComponentID, tier2TFStateComponentID)
		}
		if cfg.ComponentVersion != tier2TFStateComponentVer {
			t.Fatalf("%s %s component_version = %q, want %q", overlay, entry.InstanceID, cfg.ComponentVersion, tier2TFStateComponentVer)
		}
		if cfg.ManifestDigest != tier2TFStateManifestDigest {
			t.Fatalf("%s %s manifest_digest = %q, want %q", overlay, entry.InstanceID, cfg.ManifestDigest, tier2TFStateManifestDigest)
		}
		if cfg.ConfigHandle != wantHandle {
			t.Fatalf("%s %s config_handle = %q, want %q", overlay, entry.InstanceID, cfg.ConfigHandle, wantHandle)
		}
	}
}

// TestComposeTier2TFStateCollectorInstanceIdentities pins component_version,
// manifest_digest, and per-instance config_handle in ESHU_COLLECTOR_INSTANCES_JSON
// without requiring Docker on PATH so stale or corrupted hashes always fail CI.
func TestComposeTier2TFStateCollectorInstanceIdentities(t *testing.T) {
	t.Parallel()

	type overlayEnvDoc struct {
		Services map[string]struct {
			Environment map[string]string `yaml:"environment"`
		} `yaml:"services"`
	}

	replacer := strings.NewReplacer(
		"${ESHU_TIER2_V25_GEN1_CLAIMS:-true}", "true",
		"${ESHU_TIER2_V25_GEN2_CLAIMS:-false}", "false",
	)
	for overlay, expectedHandles := range tier2TFStateExpectedConfigHandles() {
		t.Run(overlay, func(t *testing.T) {
			t.Parallel()

			raw, err := os.ReadFile(deployComposePath(t, overlay))
			if err != nil {
				t.Fatalf("read %s: %v", overlay, err)
			}
			var doc overlayEnvDoc
			if err := yaml.Unmarshal(raw, &doc); err != nil {
				t.Fatalf("parse %s: %v", overlay, err)
			}
			svc, ok := doc.Services["workflow-coordinator-config"]
			if !ok {
				t.Fatalf("%s missing workflow-coordinator-config service", overlay)
			}
			rawJSON := replacer.Replace(svc.Environment["ESHU_COLLECTOR_INSTANCES_JSON"])
			assertTier2CollectorInstanceIdentities(t, overlay, rawJSON, expectedHandles)
		})
	}
}
