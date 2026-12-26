// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func requireHelmInitContainer(t *testing.T, manifest helmManifest, name string) map[string]any {
	t.Helper()

	podSpec := helmPodSpec(t, manifest)
	for _, init := range helmMapSlice(podSpec["initContainers"]) {
		if helmString(init["name"]) == name {
			return init
		}
	}
	t.Fatalf("manifest %s/%s missing initContainer %q", helmString(manifest["kind"]), helmString(helmMap(manifest["metadata"])["name"]), name)
	return nil
}

func stringSliceContains(items []string, target string) bool {
	return slices.Contains(items, target)
}

func TestHelmTemplatesHaveNoRetiredWorkflowCoordinatorBinary(t *testing.T) {
	t.Parallel()

	templatesDir := filepath.Join(deployRepositoryRoot(t), "helm", "eshu", "templates")
	entries, err := os.ReadDir(templatesDir)
	if err != nil {
		t.Fatalf("read templates dir: %v", err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(templatesDir, entry.Name()))
		if err != nil {
			t.Fatalf("read template %s: %v", entry.Name(), err)
		}
		if strings.Contains(string(raw), "/usr/local/bin/eshu-workflow-coordinator") {
			t.Errorf("helm/eshu/templates/%s still references retired /usr/local/bin/eshu-workflow-coordinator", entry.Name())
		}
	}
}

func TestHelmWorkflowSatelliteCoordinatorClaimPlaneAndDerivedPlanner(t *testing.T) {
	t.Parallel()

	defaultManifests := renderHelmChart(t)
	for _, tc := range []struct {
		kind string
		name string
	}{
		{"Deployment", "eshu-workflow-coordinator"},
		{"Deployment", "eshu-workflow-claim-plane"},
		{"Deployment", "eshu-derived-planner"},
		{"ConfigMap", "eshu-workflow-coordinator-instances"},
	} {
		if helmManifestExists(defaultManifests, tc.kind, tc.name) {
			t.Fatalf("default render unexpectedly emitted %s/%s", tc.kind, tc.name)
		}
	}

	values := `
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
workflowClaimPlane:
  enabled: true
  secretName: workflow-claim-plane-auth
  secretKey: database-url
  coreCommitURL: http://eshu-api-commit:8089
workflowCoordinator:
  enabled: true
  deploymentMode: active
  claimsEnabled: true
  reconcileInterval: 30m
  collectorInstances:
    - instance_id: tfstate-prod
      collector_kind: terraform_state
      mode: scheduled
      enabled: true
      claims_enabled: true
      configuration:
        target_scopes:
          - target_scope_id: aws-prod
            provider: aws
derivedPlanner:
  enabled: true
  reconcileInterval: 30m
  enableSecurityAlertOrg: true
`
	manifests := renderHelmChart(t, "-f", writeComponentActivationValues(t, values))

	// Workflow claim plane runs /claim-plane on the digest-pinned satellite image.
	cpDeploy := requireHelmManifest(t, manifests, "Deployment", "eshu-workflow-claim-plane")
	cpContainer := requireHelmContainer(t, cpDeploy, "workflow-claim-plane")
	if got := helmString(cpContainer["image"]); !strings.HasPrefix(got, "ghcr.io/eshu-hq/eshu-workflow:v0.3.0@sha256:") {
		t.Fatalf("claim-plane image = %q, want digest-pinned eshu-workflow", got)
	}
	if got := helmStringSlice(cpContainer["command"]); !slices.Equal(got, []string{"/claim-plane"}) {
		t.Fatalf("claim-plane command = %#v, want [/claim-plane]", got)
	}
	cpEnv := helmEnvByName(cpContainer)
	assertHelmLiteralEnv(t, cpEnv, "CLAIMPLANE_CORE_COMMIT_URL", "http://eshu-api-commit:8089")
	if _, ok := cpEnv["CLAIMPLANE_DATABASE_URL"]; !ok {
		t.Fatal("claim-plane missing CLAIMPLANE_DATABASE_URL")
	}
	requireHelmManifest(t, manifests, "Service", "eshu-workflow-claim-plane")
	requireHelmManifest(t, manifests, "PodDisruptionBudget", "eshu-workflow-claim-plane")
	requireHelmManifest(t, manifests, "NetworkPolicy", "eshu-workflow-claim-plane")
	requireHelmManifest(t, manifests, "ServiceMonitor", "eshu-workflow-claim-plane")

	// Workflow coordinator runs /workflow-coordinator with zero core Postgres DSN.
	coordDeploy := requireHelmManifest(t, manifests, "Deployment", "eshu-workflow-coordinator")
	coordContainer := requireHelmContainer(t, coordDeploy, "workflow-coordinator")
	if got := helmString(coordContainer["image"]); !strings.HasPrefix(got, "ghcr.io/eshu-hq/eshu-workflow:v0.3.0@sha256:") {
		t.Fatalf("workflow-coordinator image = %q, want digest-pinned eshu-workflow", got)
	}
	if got := helmStringSlice(coordContainer["command"]); !slices.Equal(got, []string{"/workflow-coordinator"}) {
		t.Fatalf("workflow-coordinator command = %#v, want [/workflow-coordinator]", got)
	}
	coordArgs := helmStringSlice(coordContainer["args"])
	for _, wantArg := range []string{
		"--admin-listen=:8082",
		"--deployment-mode=active",
		"--claims-enabled=true",
		"--instances-file=/config/instances.json",
		"--reconcile-interval=30m",
	} {
		if !slices.Contains(coordArgs, wantArg) {
			t.Fatalf("workflow-coordinator args = %#v, missing %q", coordArgs, wantArg)
		}
	}
	coordEnv := helmEnvByName(coordContainer)
	assertHelmLiteralEnv(t, coordEnv, "WORKFLOW_COORDINATOR_CLAIM_PLANE_URL", "http://eshu-workflow-claim-plane:8080")
	for _, forbidden := range []string{"ESHU_POSTGRES_DSN", "ESHU_CONTENT_STORE_DSN"} {
		if _, ok := coordEnv[forbidden]; ok {
			t.Fatalf("workflow-coordinator unexpectedly carries core Postgres env %s", forbidden)
		}
	}

	// Static instances ConfigMap normalizes object configuration to a JSON string.
	instancesCM := requireHelmManifest(t, manifests, "ConfigMap", "eshu-workflow-coordinator-instances")
	rawInstances := helmString(helmMap(instancesCM["data"])["instances.json"])
	var decoded []struct {
		InstanceID    string `json:"instance_id"`
		CollectorKind string `json:"collector_kind"`
		Configuration string `json:"configuration"`
	}
	if err := json.Unmarshal([]byte(rawInstances), &decoded); err != nil {
		t.Fatalf("unmarshal instances.json: %v\nraw: %s", err, rawInstances)
	}
	if len(decoded) != 1 || decoded[0].InstanceID != "tfstate-prod" || !strings.Contains(decoded[0].Configuration, `"target_scope_id":"aws-prod"`) {
		t.Fatalf("decoded instances = %#v", decoded)
	}

	// Derived planner runs /usr/local/bin/eshu-derived-planner with claim-plane URL and flag.
	dpDeploy := requireHelmManifest(t, manifests, "Deployment", "eshu-derived-planner")
	dpContainer := requireHelmContainer(t, dpDeploy, "derived-planner")
	if got := helmStringSlice(dpContainer["command"]); !slices.Equal(got, []string{"/usr/local/bin/eshu-derived-planner"}) {
		t.Fatalf("derived-planner command = %#v", got)
	}
	if got := helmStringSlice(dpContainer["args"]); !slices.Equal(got, []string{"--enable-security-alert-org=true"}) {
		t.Fatalf("derived-planner args = %#v", got)
	}
	dpEnv := helmEnvByName(dpContainer)
	assertHelmLiteralEnv(t, dpEnv, "ESHU_WORKFLOW_CLAIM_PLANE_URL", "http://eshu-workflow-claim-plane:8080")
	assertHelmLiteralEnv(t, dpEnv, "ESHU_WORKFLOW_COORDINATOR_RECONCILE_INTERVAL", "30m")
	requireHelmManifest(t, manifests, "Service", "eshu-derived-planner-metrics")
	requireHelmManifest(t, manifests, "PodDisruptionBudget", "eshu-derived-planner")
	requireHelmManifest(t, manifests, "NetworkPolicy", "eshu-derived-planner")
	requireHelmManifest(t, manifests, "ServiceMonitor", "eshu-derived-planner-metrics")
}

func TestHelmWorkflowSatelliteValidationAndActivationCutover(t *testing.T) {
	t.Parallel()

	// Claim plane without dedicated databaseURL or secretName fails closed.
	out := renderHelmChartFailure(t, "--set", "workflowClaimPlane.enabled=true")
	if !strings.Contains(out, "workflowClaimPlane requires either workflowClaimPlane.databaseURL or workflowClaimPlane.secretName") {
		t.Fatalf("missing claim-plane DB validation error, got: %s", out)
	}

	// Coordinator enabled without in-chart claim plane or explicit claimPlaneURL fails closed (R1 P1 #2).
	coordErr := renderHelmChartFailure(t, "--set", "workflowCoordinator.enabled=true")
	if !strings.Contains(coordErr, "workflowCoordinator.enabled=true requires either workflowClaimPlane.enabled=true or a non-empty workflowCoordinator.claimPlaneURL") {
		t.Fatalf("missing coordinator claim-plane validation error, got: %s", coordErr)
	}

	// Legacy single-worker componentExtensionCollector without cutover pin fails closed when claim-plane is active (R1 P1 #3).
	legacyErr := renderHelmChartFailure(t, "-f", writeComponentActivationValues(t, `
contentStore:
  dsn: postgresql://eshu:secret@postgres:5432/eshu
neo4j:
  auth:
    secretName: ""
workflowCoordinator:
  enabled: true
  claimPlaneURL: http://eshu-workflow-claim-plane:8080
  deploymentMode: active
  claimsEnabled: true
  extraVolumes:
    - name: component-registry
      persistentVolumeClaim:
        claimName: eshu-component-registry
  extraVolumeMounts:
    - name: component-registry
      mountPath: /data/.eshu/components
componentExtensionCollector:
  enabled: true
  instanceId: pagerduty-reference
  componentHome: /data/.eshu/components
  trustMode: allowlist
  allowIds: dev.eshu.examples.pagerduty
  allowPublishers: eshu-hq
  extensionEgressPolicyJSON: '{"mode":"restricted"}'
  extraVolumes:
    - name: component-registry
      persistentVolumeClaim:
        claimName: eshu-component-registry
  extraVolumeMounts:
    - name: component-registry
      mountPath: /data/.eshu/components
`))
	if !strings.Contains(legacyErr, "requires componentExtensionCollector.cutover.enabled=true") {
		t.Fatalf("missing legacy cutover validation error, got: %s", legacyErr)
	}

	// Derived planner rejects hosted tenant/egress env vars in derivedPlanner.env and extraEnv.
	for _, tc := range []struct {
		name   string
		values string
	}{
		{
			name: "derivedPlanner.env",
			values: `
workflowCoordinator:
  enabled: true
  claimPlaneURL: http://eshu-workflow-claim-plane:8080
derivedPlanner:
  enabled: true
  env:
    ESHU_HOSTED_EXTENSION_EGRESS_POLICY_JSON: '{"mode":"restricted"}'
`,
		},
		{
			name: "derivedPlanner.extraEnv",
			values: `
workflowCoordinator:
  enabled: true
  claimPlaneURL: http://eshu-workflow-claim-plane:8080
derivedPlanner:
  enabled: true
  extraEnv:
    - name: ESHU_HOSTED_COLLECTOR_EGRESS_POLICY_JSON
      value: '{}'
`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hostedErr := renderHelmChartFailure(t, "-f", writeComponentActivationValues(t, tc.values))
			if !strings.Contains(hostedErr, "is not supported on derivedPlanner") {
				t.Fatalf("missing derivedPlanner hosted env validation error for %s, got: %s", tc.name, hostedErr)
			}
		})
	}

	// OCI registry collector and claim-plane NetworkPolicy ports (R1 P1 #1 + P2-nb #3/#4).
	lokiManifests := renderHelmChart(t, "-f", writeComponentActivationValues(t, `
contentStore:
  dsn: postgresql://eshu:secret@postgres:5432/eshu
neo4j:
  auth:
    secretName: ""
networkPolicy:
  enabled: true
  egress:
    mode: restricted
workflowClaimPlane:
  enabled: true
  databaseURL: postgresql://eshu:secret@postgres:5432/eshu_workflow
  coreCommitURL: http://eshu-api-commit:8089
workflowCoordinator:
  enabled: true
  deploymentMode: active
  claimsEnabled: true
  collectorInstances:
    - instance_id: loki-primary
      collector_kind: loki
      mode: continuous
      enabled: true
      claims_enabled: true
      configuration:
        targets:
          - scope_id: loki:prod
            instance_id: prod
            base_url: https://loki.example.test
            enabled: true
componentExtensionCollector:
  allowIds: dev.eshu.collector.loki
lokiCollector:
  enabled: true
  instanceId: loki-primary
  componentId: dev.eshu.collector.loki
  componentVersion: "0.2.0"
  seed:
    image: ghcr.io/eshu-hq/eshu-collector-loki@sha256:9c2c6712d6aa3e368feaf5137c5d82b16c3d02fbfe7f71148a32d2d23b649c6e
  host:
    sourceSystem: loki
    scope:
      id: "loki:prod"
      kind: log_source
  collectorInstances:
    - instance_id: loki-primary
      collector_kind: loki
      mode: continuous
      enabled: true
      claims_enabled: true
      configuration:
        targets:
          - scope_id: loki:prod
            instance_id: prod
            base_url: https://loki.example.test
            enabled: true
`))
	lokiDeploy := requireHelmManifest(t, lokiManifests, "Deployment", "eshu-loki-collector")
	assertHelmLiteralEnv(t, helmEnvByName(requireHelmContainer(t, lokiDeploy, "loki-collector")), "ESHU_WORKFLOW_CLAIM_PLANE_URL", "http://eshu-workflow-claim-plane:8080")
	cpNP := requireHelmManifest(t, lokiManifests, "NetworkPolicy", "eshu-workflow-claim-plane")
	cpSpec := helmMap(cpNP["spec"])
	ingressRules := helmMapSlice(cpSpec["ingress"])
	var ingressPorts []int
	for _, rule := range ingressRules {
		for _, p := range helmMapSlice(rule["ports"]) {
			if portNum, ok := p["port"].(int); ok {
				ingressPorts = append(ingressPorts, portNum)
			}
		}
	}
	if !slices.Contains(ingressPorts, 8080) || !slices.Contains(ingressPorts, 8081) {
		t.Fatalf("claim-plane NetworkPolicy ingress ports = %v, want 8080 and 8081", ingressPorts)
	}
	var egressPorts []int
	for _, rule := range helmMapSlice(cpSpec["egress"]) {
		for _, p := range helmMapSlice(rule["ports"]) {
			if portNum, ok := p["port"].(int); ok {
				egressPorts = append(egressPorts, portNum)
			}
		}
	}
	if !slices.Contains(egressPorts, 8089) {
		t.Fatalf("claim-plane NetworkPolicy egress ports = %v, want core commit port 8089", egressPorts)
	}

	// Derived planner rejects ESHU_GRAPH_BACKEND in derivedPlanner.env and extraEnv (including valueFrom),
	// and does not inherit global .Values.env (so global ESHU_GRAPH_BACKEND=nornicdb never leaks onto it).
	nornicErr := renderHelmChartFailure(t, "-f", writeComponentActivationValues(t, `
workflowCoordinator:
  enabled: true
  claimPlaneURL: http://eshu-workflow-claim-plane:8080
derivedPlanner:
  enabled: true
  env:
    ESHU_GRAPH_BACKEND: nornicdb
`))
	if !strings.Contains(nornicErr, "derivedPlanner does not connect to a graph backend") {
		t.Fatalf("missing derivedPlanner nornicdb rejection error, got: %s", nornicErr)
	}
	nornicExtraErr := renderHelmChartFailure(t, "-f", writeComponentActivationValues(t, `
workflowCoordinator:
  enabled: true
  claimPlaneURL: http://eshu-workflow-claim-plane:8080
derivedPlanner:
  enabled: true
  extraEnv:
    - name: ESHU_GRAPH_BACKEND
      valueFrom:
        configMapKeyRef:
          name: graph-cfg
          key: backend
`))
	if !strings.Contains(nornicExtraErr, "derivedPlanner does not connect to a graph backend") {
		t.Fatalf("missing derivedPlanner extraEnv graph rejection error, got: %s", nornicExtraErr)
	}
	globalGraphManifests := renderHelmChart(t, "-f", writeComponentActivationValues(t, `
env:
  ESHU_GRAPH_BACKEND: nornicdb
nornicdb:
  capabilities:
    relationshipMergePropertyIdentity: true
workflowCoordinator:
  enabled: true
  claimPlaneURL: http://eshu-workflow-claim-plane:8080
derivedPlanner:
  enabled: true
`))
	dpGlobal := requireHelmManifest(t, globalGraphManifests, "Deployment", "eshu-derived-planner")
	if _, leaked := helmEnvByName(requireHelmContainer(t, dpGlobal, "derived-planner"))["ESHU_GRAPH_BACKEND"]; leaked {
		t.Fatal("global ESHU_GRAPH_BACKEND leaked onto eshu-derived-planner")
	}

	// Per-activation workers receive claim-plane URL and cutover producer pin.
	manifests := renderComponentActivations(t, componentActivationsValues(pagerDutyActivationValues))
	worker := requireHelmManifest(t, manifests, "Deployment", "eshu-cx-pagerduty-a")
	workerEnv := helmEnvByName(requireHelmContainer(t, worker, "component-extension-collector"))
	assertHelmLiteralEnv(t, workerEnv, "ESHU_WORKFLOW_CLAIM_PLANE_URL", "http://eshu-workflow-claim-plane:8080")
	assertHelmLiteralEnv(t, workerEnv, "ESHU_EXTENSIONHOST_CUTOVER_ENABLED", "true")
	assertHelmLiteralEnv(t, workerEnv, "ESHU_EXTENSIONHOST_CUTOVER_PRODUCER_ID", "dev.example.collector.pagerduty")
	assertHelmLiteralEnv(t, workerEnv, "ESHU_EXTENSIONHOST_CUTOVER_PRODUCER_VERSION", "0.1.0")
}
