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

const liveCollectorClusterRole = "eshu-kubernetes-live-collector"

// liveCollectorCoreResources is the read-only surface the kubernetes-live
// collector always receives, keyed as "<apiGroup>/<resource>". The empty API
// group is the core group, so core resources start with a bare "/".
var liveCollectorCoreResources = []string{
	"/namespaces",
	"/nodes",
	"/pods",
	"/services",
	"/serviceaccounts",
	"/persistentvolumeclaims",
	"/persistentvolumes",
	"/configmaps",
	"apps/deployments",
	"apps/replicasets",
	"apps/statefulsets",
	"apps/daemonsets",
	"batch/jobs",
	"batch/cronjobs",
	"networking.k8s.io/ingresses",
	"networking.k8s.io/networkpolicies",
	"autoscaling/horizontalpodautoscalers",
	"policy/poddisruptionbudgets",
	"rbac.authorization.k8s.io/roles",
	"rbac.authorization.k8s.io/rolebindings",
	"rbac.authorization.k8s.io/clusterroles",
	"rbac.authorization.k8s.io/clusterrolebindings",
}

// liveCollectorOptionalCRDGroups maps each optionalCrds toggle to the
// "<apiGroup>/<resource>" entries it controls.
var liveCollectorOptionalCRDGroups = map[string][]string{
	"externalSecrets": {
		"external-secrets.io/externalsecrets",
		"external-secrets.io/secretstores",
		"external-secrets.io/clustersecretstores",
	},
	"secretsStoreCsi": {"secrets-store.csi.x-k8s.io/secretproviderclasses"},
	"gatewayApi": {
		"gateway.networking.k8s.io/gateways",
		"gateway.networking.k8s.io/httproutes",
		"gateway.networking.k8s.io/grpcroutes",
	},
	"argocd": {
		"argoproj.io/applications",
		"argoproj.io/applicationsets",
	},
	"fluxKustomize": {"kustomize.toolkit.fluxcd.io/kustomizations"},
	"fluxHelm":      {"helm.toolkit.fluxcd.io/helmreleases"},
}

// liveCollectorGetListOnlyResources are the rules that grant exactly get and
// list, never watch. The collector needs only the provider family name from
// SecretStore and ClusterSecretStore objects
// (eshu-hq/eshu-collector-kubernetes-live#45), so it gets no watch stream on
// them.
var liveCollectorGetListOnlyResources = []string{
	"external-secrets.io/secretstores",
	"external-secrets.io/clustersecretstores",
}

const liveCollectorInClusterValues = `
contentStore:
  dsn: postgresql://eshu:secret@postgres:5432/eshu
kubernetesLiveCollector:
  enabled: true
  instanceId: kubernetes-live-primary
  serviceAccount:
    create: true
  rbac:
    create: true
  clusters:
    - cluster_id: example-cluster
      auth_mode: in_cluster
`

// renderLiveCollectorRules renders the chart with an in-cluster live
// collector, applies extra helm args, and returns the ClusterRole rules
// flattened to "<apiGroup>/<resource>" -> verbs. Every rule entry must be
// representable that way; extraRules are not used by these tests.
func renderLiveCollectorRules(t *testing.T, extraArgs ...string) map[string][]string {
	t.Helper()

	valuesPath := writeLiveCollectorValues(t, liveCollectorInClusterValues)
	args := append([]string{"-f", valuesPath}, extraArgs...)
	manifests := renderHelmChart(t, args...)
	role := requireHelmManifest(t, manifests, "ClusterRole", liveCollectorClusterRole)

	rules := map[string][]string{}
	rawRules, _ := role["rules"].([]any)
	for _, rule := range helmMapSlice(rawRules) {
		verbs := helmStringSlice(rule["verbs"])
		for _, group := range helmStringSlice(rule["apiGroups"]) {
			for _, resource := range helmStringSlice(rule["resources"]) {
				key := group + "/" + resource
				if _, dup := rules[key]; dup {
					t.Fatalf("ClusterRole lists %q more than once", key)
				}
				rules[key] = verbs
			}
		}
	}
	return rules
}

func writeLiveCollectorValues(t *testing.T, content string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "live-collector-rbac-values.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write live collector rbac values: %v", err)
	}
	return path
}

// requireOnlyReadVerbs fails when any rule grants more than get, list, watch,
// or when a get/list-only rule grants anything but exactly get and list. The
// collector is read-only by contract, so a write verb or wildcard on any
// resource is a regression.
func requireOnlyReadVerbs(t *testing.T, rules map[string][]string) {
	t.Helper()

	for key, verbs := range rules {
		want := []string{"get", "list", "watch"}
		if slices.Contains(liveCollectorGetListOnlyResources, key) {
			want = []string{"get", "list"}
		}
		if !slices.Equal(verbs, want) {
			t.Fatalf("ClusterRole rule %q verbs = %v, want read-only %v", key, verbs, want)
		}
	}
}

func requireRuleKeys(t *testing.T, rules map[string][]string, want []string) {
	t.Helper()

	got := make([]string, 0, len(rules))
	for key := range rules {
		got = append(got, key)
	}
	slices.Sort(got)
	want = slices.Clone(want)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("ClusterRole rule set mismatch\n got: %v\nwant: %v", got, want)
	}
}

func allLiveCollectorOptionalCRDs() []string {
	var all []string
	for _, entries := range liveCollectorOptionalCRDGroups {
		all = append(all, entries...)
	}
	return all
}

func hasSecretsRule(rules map[string][]string) bool {
	for key := range rules {
		if strings.HasSuffix(key, "/secrets") || strings.Contains(key, "/secrets/") || strings.HasSuffix(key, "/*") {
			return true
		}
	}
	return false
}

// TestHelmKubernetesLiveCollectorDefaultRBACRules proves the default render
// carries every core and optional-CRD read rule, only read verbs, and no
// access to core secrets.
func TestHelmKubernetesLiveCollectorDefaultRBACRules(t *testing.T) {
	t.Parallel()

	rules := renderLiveCollectorRules(t)

	requireRuleKeys(t, rules, append(slices.Clone(liveCollectorCoreResources), allLiveCollectorOptionalCRDs()...))
	requireOnlyReadVerbs(t, rules)
	if hasSecretsRule(rules) {
		t.Fatalf("default ClusterRole grants secrets access: %v", rules)
	}
}

// TestHelmKubernetesLiveCollectorSecretStoreRules proves the default render
// grants exactly get and list on SecretStore and ClusterSecretStore, with no
// watch, and still names no core secrets.
func TestHelmKubernetesLiveCollectorSecretStoreRules(t *testing.T) {
	t.Parallel()

	rules := renderLiveCollectorRules(t)

	for _, key := range liveCollectorGetListOnlyResources {
		verbs, ok := rules[key]
		if !ok {
			t.Fatalf("default ClusterRole is missing %q", key)
		}
		if !slices.Equal(verbs, []string{"get", "list"}) {
			t.Fatalf("ClusterRole rule %q verbs = %v, want exactly [get list]", key, verbs)
		}
	}
	if _, ok := rules["/secrets"]; ok {
		t.Fatalf("default ClusterRole grants core secrets: %v", rules["/secrets"])
	}
}

// TestHelmKubernetesLiveCollectorOptionalCRDsDisabled proves
// rbac.optionalCrds.enabled=false drops every CRD rule and keeps the core set.
func TestHelmKubernetesLiveCollectorOptionalCRDsDisabled(t *testing.T) {
	t.Parallel()

	rules := renderLiveCollectorRules(t, "--set", "kubernetesLiveCollector.rbac.optionalCrds.enabled=false")

	requireRuleKeys(t, rules, liveCollectorCoreResources)
	requireOnlyReadVerbs(t, rules)
	if hasSecretsRule(rules) {
		t.Fatalf("ClusterRole with optionalCrds disabled grants secrets access: %v", rules)
	}
}

// TestHelmKubernetesLiveCollectorOptionalCRDGroupToggles proves each CRD group
// toggle removes only its own rules.
func TestHelmKubernetesLiveCollectorOptionalCRDGroupToggles(t *testing.T) {
	t.Parallel()

	for toggle, entries := range liveCollectorOptionalCRDGroups {
		t.Run(toggle, func(t *testing.T) {
			t.Parallel()

			rules := renderLiveCollectorRules(t, "--set", "kubernetesLiveCollector.rbac.optionalCrds."+toggle+"=false")

			var want []string
			want = append(want, liveCollectorCoreResources...)
			for _, other := range allLiveCollectorOptionalCRDs() {
				if !slices.Contains(entries, other) {
					want = append(want, other)
				}
			}
			requireRuleKeys(t, rules, want)
			requireOnlyReadVerbs(t, rules)
		})
	}
}

// TestHelmKubernetesLiveCollectorSecretListOptIn proves
// allowSecretMetadataList=true appends read-only secrets access and nothing
// else, and that explicit false stays identical to the default.
func TestHelmKubernetesLiveCollectorSecretListOptIn(t *testing.T) {
	t.Parallel()

	opted := renderLiveCollectorRules(t, "--set", "kubernetesLiveCollector.rbac.allowSecretMetadataList=true")

	wantKeys := append(slices.Clone(liveCollectorCoreResources), allLiveCollectorOptionalCRDs()...)
	wantKeys = append(wantKeys, "/secrets")
	requireRuleKeys(t, opted, wantKeys)
	requireOnlyReadVerbs(t, opted)

	explicitOff := renderLiveCollectorRules(t, "--set", "kubernetesLiveCollector.rbac.allowSecretMetadataList=false")
	if hasSecretsRule(explicitOff) {
		t.Fatalf("allowSecretMetadataList=false grants secrets access: %v", explicitOff)
	}
	if _, ok := explicitOff["/secrets"]; ok {
		t.Fatalf("allowSecretMetadataList=false grants core secrets: %v", explicitOff["/secrets"])
	}
	requireRuleKeys(t, explicitOff, append(slices.Clone(liveCollectorCoreResources), allLiveCollectorOptionalCRDs()...))
	requireOnlyReadVerbs(t, explicitOff)
}

// TestHelmKubernetesLiveCollectorRBACSchemaRejectsBadValues proves
// values.schema.json validates the new options.
func TestHelmKubernetesLiveCollectorRBACSchemaRejectsBadValues(t *testing.T) {
	t.Parallel()

	valuesPath := writeLiveCollectorValues(t, liveCollectorInClusterValues)
	for name, set := range map[string]string{
		"secret list not boolean":     "kubernetesLiveCollector.rbac.allowSecretMetadataList=maybe",
		"optional crds not boolean":   "kubernetesLiveCollector.rbac.optionalCrds.enabled=maybe",
		"crd group not boolean":       "kubernetesLiveCollector.rbac.optionalCrds.argocd=maybe",
		"unknown optional crd toggle": "kubernetesLiveCollector.rbac.optionalCrds.unknownGroup=true",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			output := renderHelmChartFailure(t, "-f", valuesPath, "--set-string", set)
			if !strings.Contains(output, "kubernetesLiveCollector") {
				t.Fatalf("helm template error = %q, want a kubernetesLiveCollector schema error", output)
			}
		})
	}
}
