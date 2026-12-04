// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const k8sAnnotationLimitBytes = 262144

var coordinatorSeedNamePattern = regexp.MustCompile(`^seed-[0-9a-f]{12}$`)

// coordinatorSeedHash mirrors eshu.workflowCoordinatorSeedHash in
// helm/eshu/templates/_workflow_coordinator_reconcile_helpers.tpl.
func coordinatorSeedHash(image string, command []string, pullPolicy string) string {
	if len(command) == 0 {
		command = []string{"/collector", "seed"}
	}
	if pullPolicy == "" {
		pullPolicy = "IfNotPresent"
	}
	payload, err := json.Marshal(map[string]any{
		"command":    command,
		"image":      image,
		"pullPolicy": pullPolicy,
	})
	if err != nil {
		panic(err)
	}
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])[:12]
}

// renderedDocumentBytes finds a single YAML document inside raw `helm template`
// output by kind and metadata.name and returns its exact rendered byte length.
func renderedDocumentBytes(t *testing.T, raw []byte, kind, name string) int {
	t.Helper()

	docs := strings.Split(string(raw), "\n---\n")
	wantKind := "\nkind: " + kind + "\n"
	wantName := "\n  name: " + name + "\n"
	for _, doc := range docs {
		padded := "\n" + doc + "\n"
		if strings.Contains(padded, wantKind) && strings.Contains(padded, wantName) {
			return len(doc)
		}
	}
	t.Fatalf("document %s/%s not found in rendered YAML", kind, name)
	return 0
}

func TestHelmWorkflowCoordinatorReconcileConfigMapOmittedByDefault(t *testing.T) {
	t.Parallel()

	defaultManifests := renderHelmChart(t)
	if helmManifestExists(defaultManifests, "ConfigMap", "eshu-workflow-coordinator-reconcile") {
		t.Fatal("default render emitted ConfigMap/eshu-workflow-coordinator-reconcile")
	}

	// Disabling workflowCoordinator also omits the coordinator reconcile ConfigMap.
	noCoord := renderHelmChart(t, "--set", "workflowCoordinator.enabled=false")
	if helmManifestExists(noCoord, "ConfigMap", "eshu-workflow-coordinator-reconcile") {
		t.Fatal("workflowCoordinator.enabled=false emitted ConfigMap/eshu-workflow-coordinator-reconcile")
	}
}

func TestHelmWorkflowCoordinatorConsolidatesSixtyPlusActivationsUnderLimit(t *testing.T) {
	t.Parallel()

	type seedSpec struct {
		componentID string
		version     string
		image       string
		command     []string
		pullPolicy  string
		explicit    bool
	}
	specs := []seedSpec{
		{
			componentID: "dev.example.collector.alpha",
			version:     "0.1.0",
			image:       "ghcr.io/example/collector-alpha@sha256:" + strings.Repeat("a", 64),
		},
		{
			// Explicit defaults must hash identically to specs[0] and not add a container.
			componentID: "dev.example.collector.alpha",
			version:     "0.1.0",
			image:       "ghcr.io/example/collector-alpha@sha256:" + strings.Repeat("a", 64),
			command:     []string{"/collector", "seed"},
			pullPolicy:  "IfNotPresent",
			explicit:    true,
		},
		{
			// Distinct pullPolicy on the same image must stay a distinct seed container.
			componentID: "dev.example.collector.alpha",
			version:     "0.1.0",
			image:       "ghcr.io/example/collector-alpha@sha256:" + strings.Repeat("a", 64),
			pullPolicy:  "Always",
			explicit:    true,
		},
		{
			componentID: "dev.example.collector.beta",
			version:     "0.2.0",
			image:       "ghcr.io/example/collector-beta@sha256:" + strings.Repeat("b", 64),
			command:     []string{"/usr/local/bin/beta", "seed"},
			explicit:    true,
		},
		{
			componentID: "dev.example.collector.gamma",
			version:     "0.3.0",
			image:       "ghcr.io/example/collector-gamma@sha256:" + strings.Repeat("c", 64),
		},
	}

	const activationCount = 64
	lines := []string{
		strings.TrimRight(strings.Replace(
			componentActivationsHeader,
			"  allowIds: dev.example.collector.pagerduty,dev.example.collector.jira\n  allowPublishers: example\n",
			"  allowIds: dev.example.collector.alpha,dev.example.collector.beta,dev.example.collector.gamma\n  allowPublishers: example\n  coreVersion: \"0.4.0\"\n",
			1,
		), "\n"),
		"  activations:",
	}
	for i := range activationCount {
		s := specs[i%len(specs)]
		lines = append(lines,
			fmt.Sprintf("    - instanceId: act-%02d", i),
			fmt.Sprintf("      componentId: %s", s.componentID),
			fmt.Sprintf("      componentVersion: %s", s.version),
			"      seed:",
			fmt.Sprintf("        image: %s", s.image),
		)
		if s.explicit && len(s.command) > 0 {
			cmdJSON, err := json.Marshal(s.command)
			if err != nil {
				t.Fatalf("marshal seed command: %v", err)
			}
			lines = append(lines, fmt.Sprintf("        command: %s", cmdJSON))
		}
		if s.explicit && s.pullPolicy != "" {
			lines = append(lines, fmt.Sprintf("        pullPolicy: %s", s.pullPolicy))
		}
		lines = append(lines,
			"      host:",
			"        sourceSystem: example",
			"        scope:",
			fmt.Sprintf("          id: example:tenant:%02d", i),
			"          kind: example_tenant",
		)
	}

	valuesPath := writeComponentActivationValues(t, strings.Join(lines, "\n")+"\n")
	raw := renderHelmRaw(t, "-f", valuesPath)
	manifests := renderHelmChart(t, "-f", valuesPath)

	// 4 unique (image, command, pullPolicy) tuples + 1 reconcile-activations = 5.
	type wantSeed struct {
		hash       string
		image      string
		pullPolicy string
		command    []string
	}
	wantSeedFor := func(image string, baseCmd []string, pullPolicy string) wantSeed {
		hash := coordinatorSeedHash(image, baseCmd, pullPolicy)
		if len(baseCmd) == 0 {
			baseCmd = []string{"/collector", "seed"}
		}
		if pullPolicy == "" {
			pullPolicy = "IfNotPresent"
		}
		cmd := append(append([]string(nil), baseCmd...),
			"--dest", "/data/.eshu/components/runtime/_images/"+hash,
			"--image-ref", image,
		)
		return wantSeed{hash: hash, image: image, pullPolicy: pullPolicy, command: cmd}
	}
	wantSeeds := []wantSeed{
		wantSeedFor(specs[0].image, nil, ""),
		wantSeedFor(specs[2].image, nil, "Always"),
		wantSeedFor(specs[3].image, specs[3].command, ""),
		wantSeedFor(specs[4].image, nil, ""),
	}
	wantInits := make([]string, 0, len(wantSeeds)+1)
	for _, ws := range wantSeeds {
		wantInits = append(wantInits, "seed-"+ws.hash)
	}
	wantInits = append(wantInits, "reconcile-activations")

	coord := requireHelmManifest(t, manifests, "Deployment", "eshu-workflow-coordinator")
	coordPod := helmPodSpec(t, coord)
	inits := helmMapSlice(coordPod["initContainers"])
	if len(inits) != len(wantInits) {
		t.Fatalf("coordinator initContainers = %d, want %d (%v)", len(inits), len(wantInits), wantInits)
	}
	var gotNames []string
	for i, init := range inits {
		name := helmString(init["name"])
		gotNames = append(gotNames, name)
		assertHelmInitContainerHardened(t, "eshu-workflow-coordinator", init)
		if i < len(wantSeeds) {
			ws := wantSeeds[i]
			if !coordinatorSeedNamePattern.MatchString(name) {
				t.Fatalf("seed container name %q does not match seed-<12hex>", name)
			}
			if got := helmString(init["image"]); got != ws.image {
				t.Fatalf("%s image = %q, want %q", name, got, ws.image)
			}
			if got := helmString(init["imagePullPolicy"]); got != ws.pullPolicy {
				t.Fatalf("%s imagePullPolicy = %q, want %q", name, got, ws.pullPolicy)
			}
			if got := helmStringSlice(init["command"]); !slices.Equal(got, ws.command) {
				t.Fatalf("%s command = %#v, want %#v", name, got, ws.command)
			}
		}
	}
	if !stringSlicesEqual(gotNames, wantInits) {
		t.Fatalf("coordinator initContainers order = %v, want %v", gotNames, wantInits)
	}

	reconcile := inits[len(inits)-1]
	wantCmd := []string{"sh", "/etc/eshu/workflow-coordinator-reconcile/reconcile.sh"}
	if got := helmStringSlice(reconcile["command"]); !stringSlicesEqual(got, wantCmd) {
		t.Fatalf("reconcile-activations command = %v, want %v", got, wantCmd)
	}
	assertHelmLiteralEnv(t, helmEnvByName(reconcile), "ESHU_COMPONENT_CORE_VERSION", "0.4.0")
	assertHelmReadOnlyVolumeMount(t, reconcile, "workflow-coordinator-reconcile", "/etc/eshu/workflow-coordinator-reconcile")
	assertHelmReadOnlyVolumeMount(t, reconcile, "component-activations", "/etc/eshu/component-activations")

	// ConfigMap must use default sync wave (no argocd.argoproj.io/sync-wave annotation).
	cm := requireHelmManifest(t, manifests, "ConfigMap", "eshu-workflow-coordinator-reconcile")
	cmAnnotations := helmMap(helmMap(cm["metadata"])["annotations"])
	if _, hasWave := cmAnnotations["argocd.argoproj.io/sync-wave"]; hasWave {
		t.Fatalf("ConfigMap/eshu-workflow-coordinator-reconcile must use default sync wave, got annotations %v", cmAnnotations)
	}

	coordAnns := helmMap(helmMap(helmMap(helmMap(coord["spec"])["template"])["metadata"])["annotations"])
	if helmString(coordAnns["checksum/workflow-coordinator-reconcile"]) == "" {
		t.Fatal("coordinator pod missing checksum/workflow-coordinator-reconcile annotation")
	}

	// Rendered Deployment/eshu-workflow-coordinator and its reconcile ConfigMap
	// must both stay well below Kubernetes's 262,144-byte metadata.annotations limit.
	coordBytes := renderedDocumentBytes(t, raw, "Deployment", "eshu-workflow-coordinator")
	if coordBytes >= k8sAnnotationLimitBytes/4 {
		t.Fatalf("Deployment/eshu-workflow-coordinator rendered size = %d bytes, want well under %d", coordBytes, k8sAnnotationLimitBytes)
	}
	cmBytes := renderedDocumentBytes(t, raw, "ConfigMap", "eshu-workflow-coordinator-reconcile")
	if cmBytes >= k8sAnnotationLimitBytes/4 {
		t.Fatalf("ConfigMap/eshu-workflow-coordinator-reconcile rendered size = %d bytes, want well under %d", cmBytes, k8sAnnotationLimitBytes)
	}

	// Per-worker Deployments keep per-worker seed-<id> + reconcile-<id> unchanged.
	worker := requireHelmManifest(t, manifests, "Deployment", "eshu-cx-act-00")
	workerInits := helmMapSlice(helmPodSpec(t, worker)["initContainers"])
	if len(workerInits) != 2 || workerInits[0]["name"] != "seed-act-00" || workerInits[1]["name"] != "reconcile-act-00" {
		t.Fatalf("worker initContainers = %v, want [seed-act-00 reconcile-act-00]", workerInits)
	}
}
