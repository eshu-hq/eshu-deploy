// SPDX-License-Identifier: MIT
// Copyright (c) 2025-2026 eshu-hq

package runtime

import (
	"slices"
	"strings"
	"testing"
)

// TestHelmWebhookSatelliteCustomServiceAccountAndImagePin covers pre-created
// ServiceAccount binding (create=false + explicit name), whitespace-only SA
// name trimming fallback, SA annotations, and image digest pin toggling.
func TestHelmWebhookSatelliteCustomServiceAccountAndImagePin(t *testing.T) {
	t.Parallel()

	t.Run("pre-created serviceAccount omits ServiceAccount manifest and keeps automount false", func(t *testing.T) {
		t.Parallel()

		manifests := renderHelmChart(
			t,
			"--set", "webhookSatellite.enabled=true",
			"--set", "webhookSatellite.intake.url=http://eshu-webhook-intake:8080",
			"--set", "webhookSatellite.intake.secretName=eshu-webhook-intake",
			"--set", "webhookSatellite.serviceAccount.create=false",
			"--set", "webhookSatellite.serviceAccount.name=precreated-webhook-sa",
			"--set-string", "webhookSatellite.image.digest=",
		)
		if helmManifestExists(manifests, "ServiceAccount", "eshu-webhook-satellite") {
			t.Fatal("ServiceAccount/eshu-webhook-satellite rendered when create=false")
		}
		deployment := requireHelmManifest(t, manifests, "Deployment", "eshu-webhook-satellite")
		podSpec := helmPodSpec(t, deployment)
		if got := helmString(podSpec["serviceAccountName"]); got != "precreated-webhook-sa" {
			t.Fatalf("serviceAccountName = %q, want precreated-webhook-sa", got)
		}
		assertExactBoolField(t, podSpec, "automountServiceAccountToken", false, "Deployment/eshu-webhook-satellite podSpec")
		container := requireHelmContainer(t, deployment, "webhook-satellite")
		if got := helmString(container["image"]); strings.Contains(got, "@") {
			t.Fatalf("image = %q, want tag-only without @digest when digest is empty", got)
		}
	})

	t.Run("whitespace-only serviceAccount name falls back to webhookSatellite fullname", func(t *testing.T) {
		t.Parallel()

		manifests := renderHelmChart(
			t,
			"--set", "webhookSatellite.enabled=true",
			"--set", "webhookSatellite.intake.url=http://eshu-webhook-intake:8080",
			"--set", "webhookSatellite.intake.secretName=eshu-webhook-intake",
			"--set-string", "webhookSatellite.serviceAccount.name=   ",
		)
		requireHelmManifest(t, manifests, "ServiceAccount", "eshu-webhook-satellite")
		deployment := requireHelmManifest(t, manifests, "Deployment", "eshu-webhook-satellite")
		podSpec := helmPodSpec(t, deployment)
		if got := helmString(podSpec["serviceAccountName"]); got != "eshu-webhook-satellite" {
			t.Fatalf("serviceAccountName = %q, want eshu-webhook-satellite", got)
		}
	})

	t.Run("serviceAccount annotations propagate", func(t *testing.T) {
		t.Parallel()

		manifests := renderHelmChart(
			t,
			"--set", "webhookSatellite.enabled=true",
			"--set", "webhookSatellite.intake.url=http://eshu-webhook-intake:8080",
			"--set", "webhookSatellite.intake.secretName=eshu-webhook-intake",
			"--set", "webhookSatellite.serviceAccount.annotations.eks\\.amazonaws\\.com/role-arn=arn:aws:iam::123456789012:role/webhook",
		)
		sa := requireHelmManifest(t, manifests, "ServiceAccount", "eshu-webhook-satellite")
		annotations := helmMapToStrings(helmMap(sa["metadata"])["annotations"])
		if got := annotations["eks.amazonaws.com/role-arn"]; got != "arn:aws:iam::123456789012:role/webhook" {
			t.Fatalf("ServiceAccount annotations = %#v, missing role-arn", annotations)
		}
		assertExactBoolField(t, sa, "automountServiceAccountToken", false, "ServiceAccount/eshu-webhook-satellite")
	})
}

// TestHelmWebhookSatelliteFailClosedValidation ensures missing intake URL,
// missing intake secret, reuse of apiAuth.secretName, env/extraEnv shadowing of
// intake vars, missing SA name when create=false, misconfigured provider
// secrets, and malformed schema inputs fail render cleanly.
func TestHelmWebhookSatelliteFailClosedValidation(t *testing.T) {
	t.Parallel()

	base := []string{
		"--set", "webhookSatellite.enabled=true",
		"--set", "webhookSatellite.intake.url=http://eshu-webhook-intake:8080",
		"--set", "webhookSatellite.intake.secretName=eshu-webhook-intake",
	}
	withBase := func(extra ...string) []string {
		return append(slices.Clone(base), extra...)
	}

	type failCase struct {
		name string
		args []string
		want string
	}
	cases := []failCase{
		{
			name: "missing intake url",
			args: []string{
				"--set", "webhookSatellite.enabled=true",
				"--set", "webhookSatellite.intake.secretName=eshu-webhook-intake",
			},
			want: "webhookSatellite.intake.url",
		},
		{
			name: "missing intake secretName",
			args: []string{
				"--set", "webhookSatellite.enabled=true",
				"--set", "webhookSatellite.intake.url=http://eshu-webhook-intake:8080",
			},
			want: "webhookSatellite.intake.secretName",
		},
		{
			name: "missing intake secretKey",
			args: withBase("--set-string", "webhookSatellite.intake.secretKey="),
			want: "webhookSatellite.intake.secretKey",
		},
		{
			name: "whitespace-padded intake url rejected",
			args: withBase("--set-string", "webhookSatellite.intake.url= http://eshu-webhook-intake:8080 "),
			want: "webhookSatellite.intake.url",
		},
		{
			name: "whitespace-padded intake secretName rejected",
			args: withBase("--set-string", "webhookSatellite.intake.secretName= eshu-webhook-intake "),
			want: "webhookSatellite.intake.secretName",
		},
		{
			name: "whitespace-padded intake secretKey rejected",
			args: withBase("--set-string", "webhookSatellite.intake.secretKey= intake-token "),
			want: "webhookSatellite.intake.secretKey",
		},
		{
			name: "reusing shared apiAuth secret rejected",
			args: withBase("--set", "webhookSatellite.intake.secretName=eshu-api-auth"),
			want: "apiAuth.secretName",
		},
		{
			name: "env shadowing ESHU_WEBHOOK_INTAKE_URL rejected",
			args: withBase("--set", "webhookSatellite.env.ESHU_WEBHOOK_INTAKE_URL=http://override.example.test"),
			want: "ESHU_WEBHOOK_INTAKE_URL",
		},
		{
			name: "env shadowing ESHU_WEBHOOK_INTAKE_TOKEN rejected",
			args: withBase("--set", "webhookSatellite.env.ESHU_WEBHOOK_INTAKE_TOKEN=inline-secret"),
			want: "ESHU_WEBHOOK_INTAKE_TOKEN",
		},
		{
			name: "extraEnv shadowing ESHU_WEBHOOK_INTAKE_URL rejected",
			args: withBase(
				"--set", "webhookSatellite.extraEnv[0].name=ESHU_WEBHOOK_INTAKE_URL",
				"--set", "webhookSatellite.extraEnv[0].value=http://override.example.test",
			),
			want: "ESHU_WEBHOOK_INTAKE_URL",
		},
		{
			name: "extraEnv shadowing ESHU_WEBHOOK_INTAKE_TOKEN rejected",
			args: withBase(
				"--set", "webhookSatellite.extraEnv[0].name=ESHU_WEBHOOK_INTAKE_TOKEN",
				"--set", "webhookSatellite.extraEnv[0].valueFrom.secretKeyRef.name=eshu-api-auth",
				"--set", "webhookSatellite.extraEnv[0].valueFrom.secretKeyRef.key=token",
			),
			want: "ESHU_WEBHOOK_INTAKE_TOKEN",
		},
		{
			name: "serviceAccount create=false without name rejected",
			args: withBase("--set", "webhookSatellite.serviceAccount.create=false"),
			want: "webhookSatellite.serviceAccount.name",
		},
		{
			name: "serviceAccount create=false whitespace-padded name rejected",
			args: withBase(
				"--set", "webhookSatellite.serviceAccount.create=false",
				"--set-string", "webhookSatellite.serviceAccount.name= precreated-sa ",
			),
			want: "webhookSatellite.serviceAccount.name",
		},
		{
			name: "serviceAccount create=true whitespace-padded name rejected",
			args: withBase("--set-string", "webhookSatellite.serviceAccount.name= custom-sa "),
			want: "webhookSatellite.serviceAccount.name",
		},
		{
			name: "github enabled with empty path rejected",
			args: withBase(
				"--set", "webhookSatellite.github.enabled=true",
				"--set", "webhookSatellite.github.secretName=eshu-github-webhook",
				"--set-string", "webhookSatellite.github.path=   ",
			),
			want: "webhookSatellite.github.path",
		},
		{
			name: "whitespace-padded defaultBranch rejected",
			args: withBase("--set-string", "webhookSatellite.defaultBranch= main "),
			want: "webhookSatellite.defaultBranch",
		},
		{
			name: "gcpFreshness enabled without token or OIDC rejected",
			args: withBase("--set", "webhookSatellite.gcpFreshness.enabled=true"),
			want: "webhookSatellite.gcpFreshness",
		},
		{
			name: "gcpFreshness enabled with whitespace-only secretName rejected",
			args: withBase(
				"--set", "webhookSatellite.gcpFreshness.enabled=true",
				"--set-string", "webhookSatellite.gcpFreshness.secretName=   ",
			),
			want: "webhookSatellite.gcpFreshness",
		},
		{
			name: "gcpFreshness enabled with whitespace-only secretName alongside OIDC rejected",
			args: withBase(
				"--set", "webhookSatellite.gcpFreshness.enabled=true",
				"--set-string", "webhookSatellite.gcpFreshness.secretName=   ",
				"--set", "webhookSatellite.gcpFreshness.oidc.enabled=true",
				"--set", "webhookSatellite.gcpFreshness.oidc.audience=https://webhooks.example.test/gcp",
				"--set", "webhookSatellite.gcpFreshness.oidc.allowedServiceAccountEmail=pubsub@example.iam.gserviceaccount.com",
			),
			want: "webhookSatellite.gcpFreshness.secretName",
		},
		{
			name: "gcpFreshness enabled with whitespace-padded secretName rejected",
			args: withBase(
				"--set", "webhookSatellite.gcpFreshness.enabled=true",
				"--set-string", "webhookSatellite.gcpFreshness.secretName= eshu-gcp-freshness ",
			),
			want: "webhookSatellite.gcpFreshness.secretName",
		},
		{
			name: "gcpFreshness enabled with empty tokenKey rejected",
			args: withBase(
				"--set", "webhookSatellite.gcpFreshness.enabled=true",
				"--set", "webhookSatellite.gcpFreshness.secretName=eshu-gcp-freshness",
				"--set-string", "webhookSatellite.gcpFreshness.tokenKey=",
			),
			want: "webhookSatellite.gcpFreshness.tokenKey",
		},
		{
			name: "gcpFreshness oidc whitespace-only audience rejected",
			args: withBase(
				"--set", "webhookSatellite.gcpFreshness.enabled=true",
				"--set", "webhookSatellite.gcpFreshness.oidc.enabled=true",
				"--set-string", "webhookSatellite.gcpFreshness.oidc.audience=   ",
				"--set", "webhookSatellite.gcpFreshness.oidc.allowedServiceAccountEmail=pubsub@example.iam.gserviceaccount.com",
			),
			want: "webhookSatellite.gcpFreshness.oidc.audience",
		},
		{
			name: "gcpFreshness oidc whitespace-padded allowedServiceAccountEmail rejected",
			args: withBase(
				"--set", "webhookSatellite.gcpFreshness.enabled=true",
				"--set", "webhookSatellite.gcpFreshness.oidc.enabled=true",
				"--set", "webhookSatellite.gcpFreshness.oidc.audience=https://webhooks.example.test/gcp",
				"--set-string", "webhookSatellite.gcpFreshness.oidc.allowedServiceAccountEmail= pubsub@example.iam.gserviceaccount.com ",
			),
			want: "webhookSatellite.gcpFreshness.oidc.allowedServiceAccountEmail",
		},
		{
			name: "pagerDuty enabled with whitespace-only scopeId rejected",
			args: withBase(
				"--set", "webhookSatellite.pagerDuty.enabled=true",
				"--set", "webhookSatellite.pagerDuty.secretName=eshu-pagerduty-webhook",
				"--set-string", "webhookSatellite.pagerDuty.scopeId=   ",
			),
			want: "webhookSatellite.pagerDuty.scopeId",
		},
		{
			name: "jira enabled with whitespace-padded scopeId rejected",
			args: withBase(
				"--set", "webhookSatellite.jira.enabled=true",
				"--set", "webhookSatellite.jira.secretName=eshu-jira-webhook",
				"--set-string", "webhookSatellite.jira.scopeId= jira-scope ",
			),
			want: "webhookSatellite.jira.scopeId",
		},
		{
			name: "null image rejected",
			args: withBase("--set", "webhookSatellite.image=null"),
			want: "webhookSatellite.image.repository",
		},
		{
			name: "whitespace-only image repository rejected",
			args: withBase("--set-string", "webhookSatellite.image.repository=   "),
			want: "webhookSatellite.image.repository",
		},
		{
			name: "whitespace-padded image repository rejected",
			args: withBase("--set-string", "webhookSatellite.image.repository= ghcr.io/eshu-hq/eshu-webhook "),
			want: "webhookSatellite.image.repository",
		},
		{
			name: "null image tag rejected",
			args: withBase("--set", "webhookSatellite.image.tag=null"),
			want: "webhookSatellite.image.tag",
		},
		{
			name: "whitespace-only image tag rejected",
			args: withBase("--set-string", "webhookSatellite.image.tag=   "),
			want: "webhookSatellite.image.tag",
		},
		{
			name: "whitespace-padded image tag rejected",
			args: withBase("--set-string", "webhookSatellite.image.tag= v0.1.0 "),
			want: "webhookSatellite.image.tag",
		},
		{
			name: "malformed image digest rejected by schema",
			args: withBase("--set", "webhookSatellite.image.digest=not-a-digest"),
			want: "schema",
		},
		{
			name: "null automountServiceAccountToken rejected by schema",
			args: withBase("--set", "webhookSatellite.serviceAccount.automountServiceAccountToken=null"),
			want: "schema",
		},
	}

	for _, provider := range []struct {
		name     string
		keyField string
		extra    []string
	}{
		{name: "github", keyField: "secretKey"},
		{name: "gitlab", keyField: "tokenKey"},
		{name: "bitbucket", keyField: "secretKey"},
		{name: "awsFreshness", keyField: "tokenKey"},
		{name: "pagerDuty", keyField: "secretKey", extra: []string{"--set", "webhookSatellite.pagerDuty.scopeId=pd-scope"}},
		{name: "jira", keyField: "secretKey", extra: []string{"--set", "webhookSatellite.jira.scopeId=jira-scope"}},
	} {
		prefix := "webhookSatellite." + provider.name
		enabledArgs := func(more ...string) []string {
			args := withBase("--set", prefix+".enabled=true")
			args = append(args, provider.extra...)
			return append(args, more...)
		}
		cases = append(cases,
			failCase{
				name: provider.name + " without secretName rejected",
				args: enabledArgs(),
				want: prefix + ".secretName",
			},
			failCase{
				name: provider.name + " whitespace-only secretName rejected",
				args: enabledArgs("--set-string", prefix+".secretName=   "),
				want: prefix + ".secretName",
			},
			failCase{
				name: provider.name + " whitespace-padded secretName rejected",
				args: enabledArgs("--set-string", prefix+".secretName= eshu-secret "),
				want: prefix + ".secretName",
			},
			failCase{
				name: provider.name + " empty " + provider.keyField + " rejected",
				args: enabledArgs("--set", prefix+".secretName=eshu-secret", "--set-string", prefix+"."+provider.keyField+"="),
				want: prefix + "." + provider.keyField,
			},
			failCase{
				name: provider.name + " whitespace-only " + provider.keyField + " rejected",
				args: enabledArgs("--set", prefix+".secretName=eshu-secret", "--set-string", prefix+"."+provider.keyField+"=  "),
				want: prefix + "." + provider.keyField,
			},
			failCase{
				name: provider.name + " whitespace-padded " + provider.keyField + " rejected",
				args: enabledArgs("--set", prefix+".secretName=eshu-secret", "--set-string", prefix+"."+provider.keyField+"= key "),
				want: prefix + "." + provider.keyField,
			},
		)
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			output := renderHelmChartFailure(t, tc.args...)
			if !strings.Contains(output, tc.want) {
				t.Fatalf("failure output missing %q:\n%s", tc.want, output)
			}
		})
	}
}

// TestHelmWebhookSatelliteNetworkPolicyModes verifies NetworkPolicy respects
// networkPolicy.enabled=false, restricted egress classes (internalServices for
// in-cluster intake + collectorProviders/extensions for OIDC JWKS/providers),
// and custom webhookSatellite.port.
func TestHelmWebhookSatelliteNetworkPolicyModes(t *testing.T) {
	t.Parallel()

	t.Run("networkPolicy disabled omits NetworkPolicy manifest", func(t *testing.T) {
		t.Parallel()

		manifests := renderHelmChart(
			t,
			"--set", "networkPolicy.enabled=false",
			"--set", "webhookSatellite.enabled=true",
			"--set", "webhookSatellite.intake.url=http://eshu-webhook-intake:8080",
			"--set", "webhookSatellite.intake.secretName=eshu-webhook-intake",
		)
		if helmManifestExists(manifests, "NetworkPolicy", "eshu-webhook-satellite") {
			t.Fatal("NetworkPolicy/eshu-webhook-satellite rendered when networkPolicy.enabled=false")
		}
	})

	t.Run("restricted egress renders DNS, internalServices, collectorProviders, extensions, and custom port", func(t *testing.T) {
		t.Parallel()

		valuesPath := writeWebhookSatelliteValues(t, `
networkPolicy:
  enabled: true
  egress:
    mode: restricted
    classes:
      collectorProviders:
        to:
          - namespaceSelector:
              matchLabels:
                egress.eshu.io/class: collector-provider
      extensions:
        to:
          - namespaceSelector:
              matchLabels:
                egress.eshu.io/class: extension
webhookSatellite:
  enabled: true
  port: 8443
  intake:
    url: http://eshu-webhook-intake:8080
    secretName: eshu-webhook-intake
    secretKey: intake-token
`)
		manifests := renderHelmChart(t, "-f", valuesPath)
		np := requireHelmManifest(t, manifests, "NetworkPolicy", "eshu-webhook-satellite")
		npSpec := helmMap(np["spec"])
		npIngress := helmMapSlice(npSpec["ingress"])
		if len(npIngress) != 1 {
			t.Fatalf("NetworkPolicy ingress len = %d, want 1", len(npIngress))
		}
		npIngressPorts := helmMapSlice(npIngress[0]["ports"])
		if len(npIngressPorts) != 1 {
			t.Fatalf("NetworkPolicy ingress ports = %#v, want single port 8443", npIngressPorts)
		}
		assertExactIntField(t, npIngressPorts[0], "port", 8443, "NetworkPolicy/eshu-webhook-satellite custom ingress port")

		body := helmManifestText(t, manifests, "NetworkPolicy", "eshu-webhook-satellite")
		for _, want := range []string{
			"k8s-app: kube-dns",
			"port: 8080",
			"egress.eshu.io/class: collector-provider",
			"egress.eshu.io/class: extension",
		} {
			if !strings.Contains(body, want) {
				t.Fatalf("restricted NetworkPolicy/eshu-webhook-satellite missing %q:\n%s", want, body)
			}
		}
	})
}
