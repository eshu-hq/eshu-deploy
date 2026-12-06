{{/*
Extracted eshu-webhook provider edge helpers and render-time validation
(Refs eshu-hq/eshu-deploy#35, eshu-hq/eshu-webhook#33).
*/}}
{{- define "eshu.webhookSatelliteFullname" -}}
{{- printf "%s-webhook-satellite" (include "eshu.fullname" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "eshu.webhookSatelliteImage" -}}
{{- $image := .Values.webhookSatellite.image -}}
{{- printf "%s:%s" $image.repository $image.tag -}}
{{- with $image.digest }}@{{ . }}{{- end -}}
{{- end -}}

{{- define "eshu.webhookSatelliteMetricsServiceName" -}}
{{- printf "%s-webhook-satellite-metrics" (include "eshu.fullname" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "eshu.webhookSatelliteSelectorLabels" -}}
{{- include "eshu.selectorLabels" . }}
app.kubernetes.io/component: webhook-satellite
{{- end -}}

{{- define "eshu.webhookSatelliteServiceAccountName" -}}
{{- $serviceAccount := default dict .Values.webhookSatellite.serviceAccount -}}
{{- if $serviceAccount.name -}}
{{- $serviceAccount.name -}}
{{- else if $serviceAccount.create -}}
{{- include "eshu.webhookSatelliteFullname" . -}}
{{- else -}}
{{- include "eshu.serviceAccountName" . -}}
{{- end -}}
{{- end -}}

{{- define "eshu.validate.webhookSatellite" -}}
{{- if .Values.webhookSatellite.enabled -}}
{{- $webhookSatelliteSA := default dict .Values.webhookSatellite.serviceAccount -}}
{{- if and (not $webhookSatelliteSA.create) (eq (trim (default "" $webhookSatelliteSA.name)) "") -}}
{{- fail "webhookSatellite.serviceAccount.name is required when webhookSatellite.serviceAccount.create=false" -}}
{{- end -}}
{{- if eq (trim (default "" .Values.webhookSatellite.intake.url)) "" -}}
{{- fail "webhookSatellite.intake.url is required when webhookSatellite.enabled=true" -}}
{{- end -}}
{{- $webhookSatelliteIntakeSecret := trim (default "" .Values.webhookSatellite.intake.secretName) -}}
{{- if eq $webhookSatelliteIntakeSecret "" -}}
{{- fail "webhookSatellite.intake.secretName is required when webhookSatellite.enabled=true" -}}
{{- end -}}
{{- $apiAuthSecret := trim (default "" .Values.apiAuth.secretName) -}}
{{- if and (ne $apiAuthSecret "") (eq $webhookSatelliteIntakeSecret $apiAuthSecret) -}}
{{- fail (printf "webhookSatellite.intake.secretName must not reuse apiAuth.secretName (%q); supply a dedicated intake secret" $apiAuthSecret) -}}
{{- end -}}
{{- if eq (trim (default "" .Values.webhookSatellite.intake.secretKey)) "" -}}
{{- fail "webhookSatellite.intake.secretKey is required when webhookSatellite.enabled=true" -}}
{{- end -}}
{{- if and .Values.webhookSatellite.github.enabled (not .Values.webhookSatellite.github.secretName) -}}
{{- fail "webhookSatellite.github.secretName is required when webhookSatellite.github.enabled=true" -}}
{{- end -}}
{{- if and .Values.webhookSatellite.gitlab.enabled (not .Values.webhookSatellite.gitlab.secretName) -}}
{{- fail "webhookSatellite.gitlab.secretName is required when webhookSatellite.gitlab.enabled=true" -}}
{{- end -}}
{{- if and .Values.webhookSatellite.bitbucket.enabled (not .Values.webhookSatellite.bitbucket.secretName) -}}
{{- fail "webhookSatellite.bitbucket.secretName is required when webhookSatellite.bitbucket.enabled=true" -}}
{{- end -}}
{{- if and .Values.webhookSatellite.awsFreshness.enabled (not .Values.webhookSatellite.awsFreshness.secretName) -}}
{{- fail "webhookSatellite.awsFreshness.secretName is required when webhookSatellite.awsFreshness.enabled=true" -}}
{{- end -}}
{{- if .Values.webhookSatellite.gcpFreshness.enabled -}}
{{- $satGcpOIDCConfigured := and .Values.webhookSatellite.gcpFreshness.oidc.enabled .Values.webhookSatellite.gcpFreshness.oidc.audience .Values.webhookSatellite.gcpFreshness.oidc.allowedServiceAccountEmail -}}
{{- if and .Values.webhookSatellite.gcpFreshness.oidc.enabled (not $satGcpOIDCConfigured) -}}
{{- fail "webhookSatellite.gcpFreshness.oidc requires both audience and allowedServiceAccountEmail when oidc.enabled=true" -}}
{{- end -}}
{{- if and (not .Values.webhookSatellite.gcpFreshness.secretName) (not $satGcpOIDCConfigured) -}}
{{- fail "webhookSatellite.gcpFreshness requires either secretName (shared token) or oidc.enabled=true with both oidc.audience and oidc.allowedServiceAccountEmail when enabled=true" -}}
{{- end -}}
{{- end -}}
{{- if and .Values.webhookSatellite.pagerDuty.enabled (not .Values.webhookSatellite.pagerDuty.secretName) -}}
{{- fail "webhookSatellite.pagerDuty.secretName is required when webhookSatellite.pagerDuty.enabled=true" -}}
{{- end -}}
{{- if and .Values.webhookSatellite.pagerDuty.enabled (not .Values.webhookSatellite.pagerDuty.scopeId) -}}
{{- fail "webhookSatellite.pagerDuty.scopeId is required when webhookSatellite.pagerDuty.enabled=true" -}}
{{- end -}}
{{- if and .Values.webhookSatellite.jira.enabled (not .Values.webhookSatellite.jira.secretName) -}}
{{- fail "webhookSatellite.jira.secretName is required when webhookSatellite.jira.enabled=true" -}}
{{- end -}}
{{- if and .Values.webhookSatellite.jira.enabled (not .Values.webhookSatellite.jira.scopeId) -}}
{{- fail "webhookSatellite.jira.scopeId is required when webhookSatellite.jira.enabled=true" -}}
{{- end -}}
{{- end -}}
{{- end -}}
