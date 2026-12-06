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

	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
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
			name: "github enabled without secretName rejected",
			args: withBase("--set", "webhookSatellite.github.enabled=true"),
			want: "webhookSatellite.github.secretName",
		},
		{
			name: "gcpFreshness enabled without token or OIDC rejected",
			args: withBase("--set", "webhookSatellite.gcpFreshness.enabled=true"),
			want: "webhookSatellite.gcpFreshness",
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
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			output := renderHelmChartFailure(t, tc.args...)
			if !strings.Contains(output, tc.want) {
				t.Fatalf("failure output missing %q:\n%s", tc.want, output)
			}
		})
	}
}
