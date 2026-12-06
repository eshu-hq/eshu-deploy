{{/*
Extracted eshu-webhook provider edge helpers and render-time validation
(Refs eshu-hq/eshu-deploy#35, eshu-hq/eshu-webhook#33).
*/}}
{{- define "eshu.webhookSatelliteFullname" -}}
{{- printf "%s-webhook-satellite" (include "eshu.fullname" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "eshu.webhookSatelliteImage" -}}
{{- $webhookSatellite := default dict .Values.webhookSatellite -}}
{{- $image := default dict $webhookSatellite.image -}}
{{- printf "%s:%s" (trim (default "" $image.repository)) (trim (default "" $image.tag)) -}}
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
{{- $webhookSatellite := default dict .Values.webhookSatellite -}}
{{- $serviceAccount := default dict $webhookSatellite.serviceAccount -}}
{{- $name := trim (default "" $serviceAccount.name) -}}
{{- if $name -}}
{{- $name -}}
{{- else if $serviceAccount.create -}}
{{- include "eshu.webhookSatelliteFullname" . -}}
{{- else -}}
{{- include "eshu.serviceAccountName" . -}}
{{- end -}}
{{- end -}}

{{- define "eshu.validate.webhookSatellite" -}}
{{- $webhookSatellite := default dict .Values.webhookSatellite -}}
{{- if $webhookSatellite.enabled -}}
{{- $image := default dict $webhookSatellite.image -}}
{{- if eq (trim (default "" $image.repository)) "" -}}
{{- fail "webhookSatellite.image.repository is required when webhookSatellite.enabled=true" -}}
{{- end -}}
{{- if eq (trim (default "" $image.tag)) "" -}}
{{- fail "webhookSatellite.image.tag is required when webhookSatellite.enabled=true" -}}
{{- end -}}
{{- $webhookSatelliteSA := default dict $webhookSatellite.serviceAccount -}}
{{- if and (not $webhookSatelliteSA.create) (eq (trim (default "" $webhookSatelliteSA.name)) "") -}}
{{- fail "webhookSatellite.serviceAccount.name is required when webhookSatellite.serviceAccount.create=false" -}}
{{- end -}}
{{- $intake := default dict $webhookSatellite.intake -}}
{{- if eq (trim (default "" $intake.url)) "" -}}
{{- fail "webhookSatellite.intake.url is required when webhookSatellite.enabled=true" -}}
{{- end -}}
{{- $webhookSatelliteIntakeSecret := trim (default "" $intake.secretName) -}}
{{- if eq $webhookSatelliteIntakeSecret "" -}}
{{- fail "webhookSatellite.intake.secretName is required when webhookSatellite.enabled=true" -}}
{{- end -}}
{{- $apiAuthSecret := trim (default "" (default dict .Values.apiAuth).secretName) -}}
{{- if and (ne $apiAuthSecret "") (eq $webhookSatelliteIntakeSecret $apiAuthSecret) -}}
{{- fail (printf "webhookSatellite.intake.secretName must not reuse apiAuth.secretName (%q); supply a dedicated intake secret" $apiAuthSecret) -}}
{{- end -}}
{{- if eq (trim (default "" $intake.secretKey)) "" -}}
{{- fail "webhookSatellite.intake.secretKey is required when webhookSatellite.enabled=true" -}}
{{- end -}}
{{- range $name := list "ESHU_WEBHOOK_INTAKE_URL" "ESHU_WEBHOOK_INTAKE_TOKEN" -}}
{{- if hasKey (default (dict) $webhookSatellite.env) $name -}}
{{- fail (printf "%s is set from webhookSatellite.intake; remove it from webhookSatellite.env" $name) -}}
{{- end -}}
{{- range $entry := default (list) $webhookSatellite.extraEnv -}}
{{- if eq (toString (get (default dict $entry) "name")) $name -}}
{{- fail (printf "%s is set from webhookSatellite.intake; remove it from webhookSatellite.extraEnv" $name) -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- $github := default dict $webhookSatellite.github -}}
{{- if and $github.enabled (not $github.secretName) -}}
{{- fail "webhookSatellite.github.secretName is required when webhookSatellite.github.enabled=true" -}}
{{- end -}}
{{- $gitlab := default dict $webhookSatellite.gitlab -}}
{{- if and $gitlab.enabled (not $gitlab.secretName) -}}
{{- fail "webhookSatellite.gitlab.secretName is required when webhookSatellite.gitlab.enabled=true" -}}
{{- end -}}
{{- $bitbucket := default dict $webhookSatellite.bitbucket -}}
{{- if and $bitbucket.enabled (not $bitbucket.secretName) -}}
{{- fail "webhookSatellite.bitbucket.secretName is required when webhookSatellite.bitbucket.enabled=true" -}}
{{- end -}}
{{- $awsFreshness := default dict $webhookSatellite.awsFreshness -}}
{{- if and $awsFreshness.enabled (not $awsFreshness.secretName) -}}
{{- fail "webhookSatellite.awsFreshness.secretName is required when webhookSatellite.awsFreshness.enabled=true" -}}
{{- end -}}
{{- $gcpFreshness := default dict $webhookSatellite.gcpFreshness -}}
{{- if $gcpFreshness.enabled -}}
{{- $gcpOIDC := default dict $gcpFreshness.oidc -}}
{{- $satGcpOIDCConfigured := and $gcpOIDC.enabled $gcpOIDC.audience $gcpOIDC.allowedServiceAccountEmail -}}
{{- if and $gcpOIDC.enabled (not $satGcpOIDCConfigured) -}}
{{- fail "webhookSatellite.gcpFreshness.oidc requires both audience and allowedServiceAccountEmail when oidc.enabled=true" -}}
{{- end -}}
{{- if and (not $gcpFreshness.secretName) (not $satGcpOIDCConfigured) -}}
{{- fail "webhookSatellite.gcpFreshness requires either secretName (shared token) or oidc.enabled=true with both oidc.audience and oidc.allowedServiceAccountEmail when enabled=true" -}}
{{- end -}}
{{- end -}}
{{- $pagerDuty := default dict $webhookSatellite.pagerDuty -}}
{{- if and $pagerDuty.enabled (not $pagerDuty.secretName) -}}
{{- fail "webhookSatellite.pagerDuty.secretName is required when webhookSatellite.pagerDuty.enabled=true" -}}
{{- end -}}
{{- if and $pagerDuty.enabled (not $pagerDuty.scopeId) -}}
{{- fail "webhookSatellite.pagerDuty.scopeId is required when webhookSatellite.pagerDuty.enabled=true" -}}
{{- end -}}
{{- $jira := default dict $webhookSatellite.jira -}}
{{- if and $jira.enabled (not $jira.secretName) -}}
{{- fail "webhookSatellite.jira.secretName is required when webhookSatellite.jira.enabled=true" -}}
{{- end -}}
{{- if and $jira.enabled (not $jira.scopeId) -}}
{{- fail "webhookSatellite.jira.scopeId is required when webhookSatellite.jira.enabled=true" -}}
{{- end -}}
{{- end -}}
{{- end -}}
