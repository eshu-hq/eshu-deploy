// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestHelmDefaultResolutionEngineOmitsRulePacksAndPlugins(t *testing.T) {
	t.Parallel()

	manifests := renderDefaultHelmChart(t)
	for _, name := range []string{"eshu-rule-packs", "eshu-reducer-plugins"} {
		if helmManifestExists(manifests, "ConfigMap", name) {
			t.Fatalf("default render unexpectedly included ConfigMap/%s", name)
		}
	}
	deployment := requireHelmManifest(t, manifests, "Deployment", "eshu-resolution-engine")
	podSpec := helmPodSpec(t, deployment)
	if len(helmMapSlice(podSpec["initContainers"])) != 0 {
		t.Fatalf("default resolution-engine unexpectedly rendered initContainers: %#v", podSpec["initContainers"])
	}
	container := requireHelmContainer(t, deployment, "resolution-engine")
	env := helmEnvByName(container)
	for _, forbidden := range []string{"ESHU_RULE_PACK_DIR", "ESHU_REDUCER_PLUGINS_DIR"} {
		if _, exists := env[forbidden]; exists {
			t.Fatalf("default resolution-engine unexpectedly set %s", forbidden)
		}
	}
}

func TestHelmRulePacksAndPluginsRenderAcrossAllThreeDeploymentBlocks(t *testing.T) {
	t.Parallel()

	root := deployRepositoryRoot(t)
	rulePacksFile := filepath.Join(root, "helm", "eshu", "ci", "rule-packs.values.yaml")
	fourPlusOneFile := filepath.Join(root, "helm", "eshu", "ci", "reducer-four-plus-one-lanes.values.yaml")

	t.Run("single deployment", func(t *testing.T) {
		t.Parallel()

		manifests := renderHelmChart(t, "-f", rulePacksFile)
		assertRulePacksConfigMaps(t, manifests)
		dep := requireHelmManifest(t, manifests, "Deployment", "eshu-resolution-engine")
		assertResolutionEngineRulePacksAndPluginsDeployment(t, dep)
	})

	t.Run("per-lane and maintenance deployments", func(t *testing.T) {
		t.Parallel()

		manifests := renderHelmChart(t, "-f", fourPlusOneFile, "-f", rulePacksFile)
		assertRulePacksConfigMaps(t, manifests)
		for _, depName := range []string{
			"eshu-resolution-engine-reducer-vuln-impact",
			"eshu-resolution-engine-reducer-code-search",
			"eshu-resolution-engine-reducer-cloud-infra",
			"eshu-resolution-engine-reducer-correlation",
			"eshu-resolution-engine-maintenance",
		} {
			dep := requireHelmManifest(t, manifests, "Deployment", depName)
			assertResolutionEngineRulePacksAndPluginsDeployment(t, dep)
			if depName == "eshu-resolution-engine-reducer-cloud-infra" {
				claimDomains := helmString(helmEnvByName(requireHelmContainer(t, dep, "resolution-engine"))["ESHU_REDUCER_CLAIM_DOMAINS"]["value"])
				if !strings.Contains(","+claimDomains+",", ",aws_custom_posture,") {
					t.Fatalf("%s ESHU_REDUCER_CLAIM_DOMAINS missing rulePack domain aws_custom_posture: %q", depName, claimDomains)
				}
			}
			if depName == "eshu-resolution-engine-reducer-correlation" {
				claimDomains := helmString(helmEnvByName(requireHelmContainer(t, dep, "resolution-engine"))["ESHU_REDUCER_CLAIM_DOMAINS"]["value"])
				if strings.Contains(","+claimDomains+",", ",custom_tier3_analysis,") {
					t.Fatalf("%s ESHU_REDUCER_CLAIM_DOMAINS must not append un-wired plugin domain custom_tier3_analysis: %q", depName, claimDomains)
				}
			}
		}
	})
}

func assertRulePacksConfigMaps(t *testing.T, manifests []helmManifest) {
	t.Helper()

	rpCM := requireHelmManifest(t, manifests, "ConfigMap", "eshu-rule-packs")
	rpData := helmMap(rpCM["data"])
	var manifestDoc struct {
		APIVersion string `yaml:"api_version"`
		Packs      []struct {
			File              string `yaml:"file"`
			Digest            string `yaml:"digest"`
			Domain            string `yaml:"domain"`
			WorkerLane        string `yaml:"worker_lane"`
			ReadinessKeyspace string `yaml:"readiness_keyspace"`
			ReadinessPhase    string `yaml:"readiness_phase"`
			Grants            struct {
				Labels    []string `yaml:"labels"`
				EdgeTypes []string `yaml:"edge_types"`
			} `yaml:"grants"`
			Edges map[string]struct {
				SourceLabel string `yaml:"source_label"`
				SourceKey   string `yaml:"source_key"`
				TargetLabel string `yaml:"target_label"`
				TargetKey   string `yaml:"target_key"`
			} `yaml:"edges"`
		} `yaml:"packs"`
	}
	if err := yaml.Unmarshal([]byte(helmString(rpData["manifest.yaml"])), &manifestDoc); err != nil {
		t.Fatalf("parse rendered manifest.yaml: %v", err)
	}
	if manifestDoc.APIVersion != "rule-pack-manifest/v1" {
		t.Fatalf("manifest api_version = %q, want rule-pack-manifest/v1", manifestDoc.APIVersion)
	}
	if len(manifestDoc.Packs) != 1 || manifestDoc.Packs[0].File != "aws_custom_posture.yaml" {
		t.Fatalf("manifest packs = %+v, want single aws_custom_posture.yaml entry", manifestDoc.Packs)
	}
	if manifestDoc.Packs[0].WorkerLane != "reducer-cloud-infra" ||
		manifestDoc.Packs[0].ReadinessKeyspace != "cloud_resource_uid" ||
		manifestDoc.Packs[0].ReadinessPhase != "canonical_nodes_committed" {
		t.Fatalf("manifest pack wiring mismatch: %+v", manifestDoc.Packs[0])
	}
	logsTo := manifestDoc.Packs[0].Edges["LOGS_TO"]
	if logsTo.SourceLabel != "CloudResource" || logsTo.SourceKey != "uid" ||
		logsTo.TargetLabel != "CloudResource" || logsTo.TargetKey != "uid" {
		t.Fatalf("LOGS_TO edge binding = %+v, want CloudResource uid->uid", logsTo)
	}

	var grants []map[string]any
	if err := json.Unmarshal([]byte(helmString(rpData["reducer-grants.json"])), &grants); err != nil {
		t.Fatalf("parse rendered rule-packs reducer-grants.json: %v", err)
	}
	if len(grants) != 1 || helmString(grants[0]["surface"]) != "edge_type" {
		t.Fatalf("rule-packs reducer-grants.json = %+v, want one edge_type grant", grants)
	}

	plCM := requireHelmManifest(t, manifests, "ConfigMap", "eshu-reducer-plugins")
	plData := helmMap(plCM["data"])
	if !strings.Contains(helmString(plData["plugins-manifest.yaml"]), "reducer-plugins-manifest/v1alpha1") {
		t.Fatalf("plugins-manifest.yaml missing api_version: %s", helmString(plData["plugins-manifest.yaml"]))
	}
	if !strings.Contains(helmString(plData["stage-reducer-plugins.sh"]), "walk_no_symlinks") {
		t.Fatalf("stage-reducer-plugins.sh missing symlink post-condition sweep")
	}
}

func assertResolutionEngineRulePacksAndPluginsDeployment(t *testing.T, deployment helmManifest) {
	t.Helper()

	name := helmString(helmMap(deployment["metadata"])["name"])
	templateMeta := helmMap(helmMap(helmMap(deployment["spec"])["template"])["metadata"])
	annotations := helmMap(templateMeta["annotations"])
	for _, key := range []string{"checksum/rule-packs", "checksum/reducer-plugins"} {
		if helmString(annotations[key]) == "" {
			t.Fatalf("%s missing pod annotation %s", name, key)
		}
	}

	podSpec := helmPodSpec(t, deployment)
	initNames := map[string]map[string]any{}
	var hasRulePackSeed, hasPluginSeed bool
	for _, init := range helmMapSlice(podSpec["initContainers"]) {
		initName := helmString(init["name"])
		initNames[initName] = init
		if strings.HasPrefix(initName, "seed-rulepack-") {
			hasRulePackSeed = true
			if !strings.Contains(helmString(init["image"]), "@sha256:") {
				t.Fatalf("%s %s image not digest-pinned: %s", name, initName, helmString(init["image"]))
			}
		}
		if strings.HasPrefix(initName, "seed-plugin-") {
			hasPluginSeed = true
			if !strings.Contains(helmString(init["image"]), "@sha256:") {
				t.Fatalf("%s %s image not digest-pinned: %s", name, initName, helmString(init["image"]))
			}
			res := helmMap(init["resources"])
			if helmString(helmMap(res["requests"])["cpu"]) != "50m" {
				t.Fatalf("%s %s missing plugin seed resources: %#v", name, initName, res)
			}
		}
	}
	if !hasRulePackSeed || !hasPluginSeed {
		t.Fatalf("%s missing seed initContainers (rulePack=%t plugin=%t)", name, hasRulePackSeed, hasPluginSeed)
	}
	if _, ok := initNames["stage-rule-packs"]; !ok {
		t.Fatalf("%s missing stage-rule-packs initContainer", name)
	}
	if _, ok := initNames["stage-reducer-plugins"]; !ok {
		t.Fatalf("%s missing stage-reducer-plugins initContainer", name)
	}

	container := requireHelmContainer(t, deployment, "resolution-engine")
	env := helmEnvByName(container)
	assertHelmLiteralEnv(t, env, "ESHU_RULE_PACK_DIR", "/etc/eshu/rule-packs")
	assertHelmLiteralEnv(t, env, "ESHU_REDUCER_PLUGINS_DIR", "/var/lib/eshu/reducer-plugins")
	assertHelmLiteralEnv(t, env, "ESHU_CUSTOM_PLUGIN_LOG_LEVEL", "info")

	assertHelmReadOnlyVolumeMount(t, container, "rule-packs", "/etc/eshu/rule-packs")
	assertHelmReadOnlyVolumeMount(t, container, "reducer-plugins", "/var/lib/eshu/reducer-plugins")

	// Prove ConfigMaps are NEVER mounted directly onto the main container:
	// kubelet ConfigMap ..data symlinks would trip os.OpenRoot.
	for _, mount := range helmMapSlice(container["volumeMounts"]) {
		if mName := helmString(mount["name"]); mName == "rule-packs-config" || mName == "reducer-plugins-config" {
			t.Fatalf("%s mounted ConfigMap volume %s directly onto resolution-engine container", name, mName)
		}
	}

	volumesByName := map[string]map[string]any{}
	for _, vol := range helmMapSlice(podSpec["volumes"]) {
		volumesByName[helmString(vol["name"])] = vol
	}
	for _, emptyVol := range []string{"rule-packs", "rule-packs-staging", "reducer-plugins", "reducer-plugins-staging"} {
		vol, ok := volumesByName[emptyVol]
		if !ok || vol["emptyDir"] == nil {
			t.Fatalf("%s volume %s must be an emptyDir, got %#v", name, emptyVol, vol)
		}
	}
}

func TestHelmRulePacksStageScriptMaterializesRegularFilesForOpenRoot(t *testing.T) {
	t.Parallel()

	root := deployRepositoryRoot(t)
	rulePacksFile := filepath.Join(root, "helm", "eshu", "ci", "rule-packs.values.yaml")
	manifests := renderHelmChart(t, "-f", rulePacksFile)

	rpCM := requireHelmManifest(t, manifests, "ConfigMap", "eshu-rule-packs")
	rpData := helmMap(rpCM["data"])
	script := helmString(rpData["stage-rule-packs.sh"])
	manifestContent := helmString(rpData["manifest.yaml"])

	dep := requireHelmManifest(t, manifests, "Deployment", "eshu-resolution-engine")
	var bundleHash string
	for _, init := range helmMapSlice(helmPodSpec(t, dep)["initContainers"]) {
		if n := helmString(init["name"]); strings.HasPrefix(n, "seed-rulepack-") {
			bundleHash = strings.TrimPrefix(n, "seed-rulepack-")
		}
	}
	if bundleHash == "" {
		t.Fatal("could not determine bundle hash from seed-rulepack-* initContainer")
	}

	work := t.TempDir()
	scriptPath := filepath.Join(work, "stage-rule-packs.sh")
	if err := os.WriteFile(scriptPath, []byte(script), 0o700); err != nil {
		t.Fatalf("write stage-rule-packs.sh: %v", err)
	}

	// Simulate Kubernetes kubelet ConfigMap projection: ..2027_01_02/manifest.yaml,
	// ..data -> ..2027_01_02, manifest.yaml -> ..data/manifest.yaml.
	configDir := filepath.Join(work, "configmap")
	tsDir := filepath.Join(configDir, "..2027_01_02")
	if err := os.MkdirAll(tsDir, 0o755); err != nil {
		t.Fatalf("mkdir kubelet timestamp dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tsDir, "manifest.yaml"), []byte(manifestContent), 0o644); err != nil {
		t.Fatalf("write kubelet manifest.yaml: %v", err)
	}
	if err := os.Symlink("..2027_01_02", filepath.Join(configDir, "..data")); err != nil {
		t.Fatalf("symlink ..data: %v", err)
	}
	if err := os.Symlink("..data/manifest.yaml", filepath.Join(configDir, "manifest.yaml")); err != nil {
		t.Fatalf("symlink manifest.yaml: %v", err)
	}

	stagingDir := filepath.Join(work, "staging")
	bundleDir := filepath.Join(stagingDir, bundleHash)
	if err := os.MkdirAll(bundleDir, 0o755); err != nil {
		t.Fatalf("mkdir bundle staging dir: %v", err)
	}
	packPayload := "api_version: correlation-pack/v1\nname: aws_custom_posture\n"
	packSrc := filepath.Join(bundleDir, "aws_custom_posture.yaml")
	if err := os.WriteFile(packSrc, []byte(packPayload), 0o644); err != nil {
		t.Fatalf("write staged pack file: %v", err)
	}

	targetDir := filepath.Join(work, "target")
	runStage := func(t *testing.T, staging, target string) ([]byte, error) {
		t.Helper()
		cmd := exec.Command("sh", scriptPath)
		cmd.Env = append(os.Environ(),
			"RULE_PACKS_CONFIG_DIR="+configDir,
			"RULE_PACKS_STAGING_DIR="+staging,
			"RULE_PACKS_TARGET_DIR="+target,
		)
		return cmd.CombinedOutput()
	}

	if out, err := runStage(t, stagingDir, targetDir); err != nil {
		t.Fatalf("stage-rule-packs.sh failed on valid kubelet ConfigMap + regular pack: %v\n%s", err, out)
	}

	// Verify staged target directory satisfies Go os.OpenRoot + Lstat().Mode().IsRegular()
	// (the exact rule enforced by eshu/go/internal/reducer/rulepack/load_packs.go).
	openRoot, err := os.OpenRoot(targetDir)
	if err != nil {
		t.Fatalf("os.OpenRoot(%s): %v", targetDir, err)
	}
	defer func() { _ = openRoot.Close() }()

	for file, want := range map[string]string{
		"manifest.yaml":           manifestContent,
		"aws_custom_posture.yaml": packPayload,
	} {
		info, statErr := openRoot.Lstat(file)
		if statErr != nil {
			t.Fatalf("openRoot.Lstat(%s): %v", file, statErr)
		}
		if !info.Mode().IsRegular() {
			t.Fatalf("staged %s mode = %v, want regular non-symlink file", file, info.Mode())
		}
		gotBytes, readErr := os.ReadFile(filepath.Join(targetDir, file))
		if readErr != nil {
			t.Fatalf("read staged %s: %v", file, readErr)
		}
		if string(gotBytes) != want {
			t.Fatalf("staged %s content mismatch", file)
		}
	}

	// Negative case: a seeded bundle that drops a symlink instead of a regular
	// file must be rejected fail-closed.
	badStaging := filepath.Join(work, "bad-staging")
	badBundleDir := filepath.Join(badStaging, bundleHash)
	if err := os.MkdirAll(badBundleDir, 0o755); err != nil {
		t.Fatalf("mkdir bad bundle staging dir: %v", err)
	}
	if err := os.Symlink(packSrc, filepath.Join(badBundleDir, "aws_custom_posture.yaml")); err != nil {
		t.Fatalf("symlink bad pack: %v", err)
	}
	if out, err := runStage(t, badStaging, filepath.Join(work, "bad-target")); err == nil {
		t.Fatalf("stage-rule-packs.sh accepted a symlink pack file:\n%s", out)
	}
}

func TestHelmReducerPluginsStageScriptMaterializesRegularFiles(t *testing.T) {
	t.Parallel()

	root := deployRepositoryRoot(t)
	rulePacksFile := filepath.Join(root, "helm", "eshu", "ci", "rule-packs.values.yaml")
	manifests := renderHelmChart(t, "-f", rulePacksFile)

	plCM := requireHelmManifest(t, manifests, "ConfigMap", "eshu-reducer-plugins")
	plData := helmMap(plCM["data"])
	script := helmString(plData["stage-reducer-plugins.sh"])

	dep := requireHelmManifest(t, manifests, "Deployment", "eshu-resolution-engine")
	var pluginHash string
	for _, init := range helmMapSlice(helmPodSpec(t, dep)["initContainers"]) {
		if n := helmString(init["name"]); strings.HasPrefix(n, "seed-plugin-") {
			pluginHash = strings.TrimPrefix(n, "seed-plugin-")
		}
	}
	if pluginHash == "" {
		t.Fatal("could not determine plugin hash from seed-plugin-* initContainer")
	}

	work := t.TempDir()
	scriptPath := filepath.Join(work, "stage-reducer-plugins.sh")
	if err := os.WriteFile(scriptPath, []byte(script), 0o700); err != nil {
		t.Fatalf("write stage-reducer-plugins.sh: %v", err)
	}

	// Simulate kubelet ..data symlink projection for plugin ConfigMap files.
	configDir := filepath.Join(work, "configmap")
	tsDir := filepath.Join(configDir, "..2027_01_02")
	if err := os.MkdirAll(tsDir, 0o755); err != nil {
		t.Fatalf("mkdir kubelet dir: %v", err)
	}
	if err := os.Symlink("..2027_01_02", filepath.Join(configDir, "..data")); err != nil {
		t.Fatalf("symlink ..data: %v", err)
	}
	for _, cfgFile := range []string{"plugins-manifest.yaml", "reducer-grants.json", "trust-policy.json"} {
		if err := os.WriteFile(filepath.Join(tsDir, cfgFile), []byte(helmString(plData[cfgFile])), 0o644); err != nil {
			t.Fatalf("write %s: %v", cfgFile, err)
		}
		if err := os.Symlink("..data/"+cfgFile, filepath.Join(configDir, cfgFile)); err != nil {
			t.Fatalf("symlink %s: %v", cfgFile, err)
		}
	}

	stagingDir := filepath.Join(work, "staging")
	itemDir := filepath.Join(stagingDir, pluginHash)
	if err := os.MkdirAll(itemDir, 0o755); err != nil {
		t.Fatalf("mkdir plugin staging dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(itemDir, "reducer-custom"), []byte("#!/bin/sh\necho ok\n"), 0o755); err != nil {
		t.Fatalf("write plugin binary: %v", err)
	}
	if err := os.WriteFile(filepath.Join(itemDir, "manifest.yaml"), []byte("api_version: reducer-sdk/v1alpha1\n"), 0o644); err != nil {
		t.Fatalf("write plugin manifest: %v", err)
	}

	targetDir := filepath.Join(work, "target")
	cmd := exec.Command("sh", scriptPath)
	cmd.Env = append(os.Environ(),
		"REDUCER_PLUGINS_CONFIG_DIR="+configDir,
		"REDUCER_PLUGINS_STAGING_DIR="+stagingDir,
		"REDUCER_PLUGINS_TARGET_DIR="+targetDir,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("stage-reducer-plugins.sh failed: %v\n%s", err, out)
	}

	binInfo, err := os.Lstat(filepath.Join(targetDir, "dev.example.reducer.custom", "reducer-custom"))
	if err != nil {
		t.Fatalf("Lstat staged plugin binary: %v", err)
	}
	if !binInfo.Mode().IsRegular() || binInfo.Mode().Perm()&0o111 == 0 {
		t.Fatalf("staged plugin binary mode = %v, want regular executable file", binInfo.Mode())
	}

	// Negative case: symlink binary must be refused.
	badStaging := filepath.Join(work, "bad-staging")
	badItemDir := filepath.Join(badStaging, pluginHash)
	if err := os.MkdirAll(badItemDir, 0o755); err != nil {
		t.Fatalf("mkdir bad plugin staging dir: %v", err)
	}
	if err := os.Symlink(filepath.Join(itemDir, "reducer-custom"), filepath.Join(badItemDir, "reducer-custom")); err != nil {
		t.Fatalf("symlink bad plugin binary: %v", err)
	}
	if err := os.WriteFile(filepath.Join(badItemDir, "manifest.yaml"), []byte("api_version: reducer-sdk/v1alpha1\n"), 0o644); err != nil {
		t.Fatalf("write bad plugin manifest: %v", err)
	}
	badCmd := exec.Command("sh", scriptPath)
	badCmd.Env = append(os.Environ(),
		"REDUCER_PLUGINS_CONFIG_DIR="+configDir,
		"REDUCER_PLUGINS_STAGING_DIR="+badStaging,
		"REDUCER_PLUGINS_TARGET_DIR="+filepath.Join(work, "bad-target"),
	)
	if out, err := badCmd.CombinedOutput(); err == nil {
		t.Fatalf("stage-reducer-plugins.sh accepted symlink plugin binary:\n%s", out)
	}
}
