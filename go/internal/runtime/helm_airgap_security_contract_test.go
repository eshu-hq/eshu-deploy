// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestHelmAirgapImagePullSecretsPropagateToAllWorkloads(t *testing.T) {
	t.Parallel()

	root := deployRepositoryRoot(t)
	fourPlusOne := filepath.Join(root, "helm", "eshu", "ci", "reducer-four-plus-one-lanes.values.yaml")

	cases := []struct {
		name string
		args []string
	}{
		{
			name: "default plus optional core/satellite workloads and jobs",
			args: []string{
				"--set", "imagePullSecrets[0].name=private-regcred",
				"--set", "imagePullSecrets[1].name=mirror-pull",
				"--set", "api.enabled=true",
				"--set", "extractedApi.roleGrants.enabled=true",
				"--set", "workflowClaimPlane.enabled=true",
				"--set", "workflowClaimPlane.secretName=eshu-workflow-pg",
				"--set", "workflowCoordinator.enabled=true",
				"--set", "derivedPlanner.enabled=true",
				"--set", "webhookSatellite.enabled=true",
				"--set", "webhookSatellite.intake.url=http://eshu-webhook-intake:8080",
				"--set", "webhookSatellite.intake.secretName=eshu-webhook-intake",
			},
		},
		{
			name: "4+1 reducer lanes and maintenance",
			args: []string{
				"-f", fourPlusOne,
				"--set", "imagePullSecrets[0].name=private-regcred",
				"--set", "imagePullSecrets[1].name=mirror-pull",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			manifests := renderHelmChart(t, tc.args...)
			checked := 0
			for _, m := range manifests {
				podSpec := helmWorkloadPodSpec(m)
				if podSpec == nil {
					continue
				}
				checked++
				pullSecrets := helmMapSlice(podSpec["imagePullSecrets"])
				if len(pullSecrets) != 2 ||
					helmString(pullSecrets[0]["name"]) != "private-regcred" ||
					helmString(pullSecrets[1]["name"]) != "mirror-pull" {
					t.Errorf("%s/%s imagePullSecrets = %#v, want [private-regcred mirror-pull]",
						m["kind"], helmMap(m["metadata"])["name"], pullSecrets)
				}
			}
			if checked == 0 {
				t.Fatal("inspected 0 workload pod specs")
			}
		})
	}

	t.Run("empty imagePullSecrets omits field from PodSpec", func(t *testing.T) {
		t.Parallel()

		manifests := renderDefaultHelmChart(t)
		for _, m := range manifests {
			podSpec := helmWorkloadPodSpec(m)
			if podSpec == nil {
				continue
			}
			if _, present := podSpec["imagePullSecrets"]; present {
				t.Errorf("%s/%s unexpectedly rendered imagePullSecrets when empty",
					m["kind"], helmMap(m["metadata"])["name"])
			}
		}
	})
}

func TestHelmAirgapImageDigestsAndAppVersionFallback(t *testing.T) {
	t.Parallel()

	coreDigest := "sha256:" + strings.Repeat("a", 64)
	precheckDigest := "sha256:" + strings.Repeat("b", 64)
	roleGrantsDigest := "sha256:" + strings.Repeat("c", 64)

	t.Run("digest overrides tag on core, precheck, and roleGrants images", func(t *testing.T) {
		t.Parallel()

		manifests := renderHelmChart(
			t,
			"--set", "image.repository=registry.internal.local/eshu/core",
			"--set", "image.digest="+coreDigest,
			"--set", "schemaBootstrap.precheckImage.repository=registry.internal.local/library/postgres",
			"--set", "schemaBootstrap.precheckImage.digest="+precheckDigest,
			"--set", "extractedApi.roleGrants.enabled=true",
			"--set", "extractedApi.roleGrants.image.repository=registry.internal.local/library/postgres",
			"--set", "extractedApi.roleGrants.image.digest="+roleGrantsDigest,
		)

		wantCore := "registry.internal.local/eshu/core@" + coreDigest
		for _, target := range []struct {
			kind      string
			name      string
			container string
		}{
			{kind: "StatefulSet", name: "eshu", container: "ingester"},
			{kind: "Deployment", name: "eshu-resolution-engine", container: "resolution-engine"},
			{kind: "Deployment", name: "eshu-mcp-server", container: "mcp-server"},
			{kind: "Job", name: "eshu-schema-bootstrap", container: "schema-bootstrap"},
		} {
			m := requireHelmManifest(t, manifests, target.kind, target.name)
			c := requireHelmContainer(t, m, target.container)
			if got := helmString(c["image"]); got != wantCore {
				t.Errorf("%s/%s container %s image = %q, want %q", target.kind, target.name, target.container, got, wantCore)
			}
		}

		// Verify init containers also honor digests (workspace-setup + xmin-precheck).
		stsSpec := helmPodSpec(t, requireHelmManifest(t, manifests, "StatefulSet", "eshu"))
		for _, ic := range helmMapSlice(stsSpec["initContainers"]) {
			if helmString(ic["name"]) == "workspace-setup" {
				if got := helmString(ic["image"]); got != wantCore {
					t.Errorf("workspace-setup image = %q, want %q", got, wantCore)
				}
			}
		}

		jobSpec := helmPodSpec(t, requireHelmManifest(t, manifests, "Job", "eshu-schema-bootstrap"))
		for _, ic := range helmMapSlice(jobSpec["initContainers"]) {
			if helmString(ic["name"]) == "xmin-precheck" {
				wantPrecheck := "registry.internal.local/library/postgres@" + precheckDigest
				if got := helmString(ic["image"]); got != wantPrecheck {
					t.Errorf("xmin-precheck image = %q, want %q", got, wantPrecheck)
				}
			}
		}

		rgJob := requireHelmManifest(t, manifests, "Job", "eshu-api-role-grants")
		rgContainer := requireHelmContainer(t, rgJob, "api-role-grants")
		wantRG := "registry.internal.local/library/postgres@" + roleGrantsDigest
		if got := helmString(rgContainer["image"]); got != wantRG {
			t.Errorf("api-role-grants image = %q, want %q", got, wantRG)
		}
	})

	t.Run("empty image.tag falls back to Chart.appVersion when digest empty", func(t *testing.T) {
		t.Parallel()

		manifests := renderHelmChart(t, "--set-string", "image.tag=")
		c := requireHelmContainer(t, requireHelmManifest(t, manifests, "StatefulSet", "eshu"), "ingester")
		if got := helmString(c["image"]); got != "ghcr.io/eshu-hq/eshu:0.1.1" {
			t.Fatalf("empty-tag fallback image = %q, want ghcr.io/eshu-hq/eshu:0.1.1", got)
		}
	})

	t.Run("schema rejects malformed core and precheck digests", func(t *testing.T) {
		t.Parallel()

		for _, args := range [][]string{
			{"--set", "image.digest=not-a-digest"},
			{"--set", "schemaBootstrap.precheckImage.digest=sha256:short"},
		} {
			out := renderHelmChartFailure(t, args...)
			if !strings.Contains(out, "schema") {
				t.Fatalf("expected schema rejection for %v, got:\n%s", args, out)
			}
		}
	})
}

func TestHelmDefaultServiceAccountDisablesAutomountToken(t *testing.T) {
	t.Parallel()

	t.Run("default ServiceAccount sets automountServiceAccountToken false", func(t *testing.T) {
		t.Parallel()

		manifests := renderDefaultHelmChart(t)
		sa := requireHelmManifest(t, manifests, "ServiceAccount", "eshu")
		assertExactBoolField(t, sa, "automountServiceAccountToken", false, "ServiceAccount/eshu")
	})

	t.Run("explicit opt-in sets automountServiceAccountToken true", func(t *testing.T) {
		t.Parallel()

		manifests := renderHelmChart(t, "--set", "serviceAccount.automountServiceAccountToken=true")
		sa := requireHelmManifest(t, manifests, "ServiceAccount", "eshu")
		assertExactBoolField(t, sa, "automountServiceAccountToken", true, "ServiceAccount/eshu")
	})
}
