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

{{- define "eshu.validate.webhookSatelliteRequiredString" -}}
{{- $raw := default "" .value -}}
{{- $trimmed := trim $raw -}}
{{- if eq $trimmed "" -}}
{{- fail (printf "%s is required when %s" .path .when) -}}
{{- end -}}
{{- if ne $raw $trimmed -}}
{{- fail (printf "%s must not have leading or trailing whitespace" .path) -}}
{{- end -}}
{{- end -}}

{{- define "eshu.validate.webhookSatelliteProviderSecret" -}}
{{- $provider := default dict .provider -}}
{{- if $provider.enabled -}}
{{- $when := printf "webhookSatellite.%s.enabled=true" .name -}}
{{- include "eshu.validate.webhookSatelliteRequiredString" (dict "path" (printf "webhookSatellite.%s.path" .name) "value" $provider.path "when" $when) -}}
{{- include "eshu.validate.webhookSatelliteRequiredString" (dict "path" (printf "webhookSatellite.%s.secretName" .name) "value" $provider.secretName "when" $when) -}}
{{- include "eshu.validate.webhookSatelliteRequiredString" (dict "path" (printf "webhookSatellite.%s.%s" .name .keyField) "value" (get $provider .keyField) "when" $when) -}}
{{- if .requireScopeId -}}
{{- include "eshu.validate.webhookSatelliteRequiredString" (dict "path" (printf "webhookSatellite.%s.scopeId" .name) "value" $provider.scopeId "when" $when) -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{- define "eshu.validate.webhookSatellite" -}}
{{- $webhookSatellite := default dict .Values.webhookSatellite -}}
{{- if $webhookSatellite.enabled -}}
{{- $image := default dict $webhookSatellite.image -}}
{{- include "eshu.validate.webhookSatelliteRequiredString" (dict "path" "webhookSatellite.image.repository" "value" $image.repository "when" "webhookSatellite.enabled=true") -}}
{{- include "eshu.validate.webhookSatelliteRequiredString" (dict "path" "webhookSatellite.image.tag" "value" $image.tag "when" "webhookSatellite.enabled=true") -}}
{{- $webhookSatelliteSA := default dict $webhookSatellite.serviceAccount -}}
{{- $saNameRaw := default "" $webhookSatelliteSA.name -}}
{{- $saNameTrimmed := trim $saNameRaw -}}
{{- if not $webhookSatelliteSA.create -}}
{{- include "eshu.validate.webhookSatelliteRequiredString" (dict "path" "webhookSatellite.serviceAccount.name" "value" $webhookSatelliteSA.name "when" "webhookSatellite.serviceAccount.create=false") -}}
{{- else if and (ne $saNameTrimmed "") (ne $saNameRaw $saNameTrimmed) -}}
{{- fail "webhookSatellite.serviceAccount.name must not have leading or trailing whitespace" -}}
{{- end -}}
{{- $intake := default dict $webhookSatellite.intake -}}
{{- include "eshu.validate.webhookSatelliteRequiredString" (dict "path" "webhookSatellite.intake.url" "value" $intake.url "when" "webhookSatellite.enabled=true") -}}
{{- include "eshu.validate.webhookSatelliteRequiredString" (dict "path" "webhookSatellite.intake.secretName" "value" $intake.secretName "when" "webhookSatellite.enabled=true") -}}
{{- $webhookSatelliteIntakeSecret := trim (default "" $intake.secretName) -}}
{{- $apiAuthSecret := trim (default "" (default dict .Values.apiAuth).secretName) -}}
{{- if and (ne $apiAuthSecret "") (eq $webhookSatelliteIntakeSecret $apiAuthSecret) -}}
{{- fail (printf "webhookSatellite.intake.secretName must not reuse apiAuth.secretName (%q); supply a dedicated intake secret" $apiAuthSecret) -}}
{{- end -}}
{{- include "eshu.validate.webhookSatelliteRequiredString" (dict "path" "webhookSatellite.intake.secretKey" "value" $intake.secretKey "when" "webhookSatellite.enabled=true") -}}
{{- $defaultBranchRaw := default "" $webhookSatellite.defaultBranch -}}
{{- if ne $defaultBranchRaw (trim $defaultBranchRaw) -}}
{{- fail "webhookSatellite.defaultBranch must not have leading or trailing whitespace" -}}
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
{{- include "eshu.validate.webhookSatelliteProviderSecret" (dict "name" "github" "provider" $webhookSatellite.github "keyField" "secretKey") -}}
{{- include "eshu.validate.webhookSatelliteProviderSecret" (dict "name" "gitlab" "provider" $webhookSatellite.gitlab "keyField" "tokenKey") -}}
{{- include "eshu.validate.webhookSatelliteProviderSecret" (dict "name" "bitbucket" "provider" $webhookSatellite.bitbucket "keyField" "secretKey") -}}
{{- include "eshu.validate.webhookSatelliteProviderSecret" (dict "name" "awsFreshness" "provider" $webhookSatellite.awsFreshness "keyField" "tokenKey") -}}
{{- $gcpFreshness := default dict $webhookSatellite.gcpFreshness -}}
{{- if $gcpFreshness.enabled -}}
{{- include "eshu.validate.webhookSatelliteRequiredString" (dict "path" "webhookSatellite.gcpFreshness.path" "value" $gcpFreshness.path "when" "webhookSatellite.gcpFreshness.enabled=true") -}}
{{- $gcpOIDC := default dict $gcpFreshness.oidc -}}
{{- $gcpSecretRaw := default "" $gcpFreshness.secretName -}}
{{- $gcpSecretTrimmed := trim $gcpSecretRaw -}}
{{- if $gcpOIDC.enabled -}}
{{- include "eshu.validate.webhookSatelliteRequiredString" (dict "path" "webhookSatellite.gcpFreshness.oidc.audience" "value" $gcpOIDC.audience "when" "webhookSatellite.gcpFreshness.oidc.enabled=true") -}}
{{- include "eshu.validate.webhookSatelliteRequiredString" (dict "path" "webhookSatellite.gcpFreshness.oidc.allowedServiceAccountEmail" "value" $gcpOIDC.allowedServiceAccountEmail "when" "webhookSatellite.gcpFreshness.oidc.enabled=true") -}}
{{- end -}}
{{- if and (eq $gcpSecretTrimmed "") (not $gcpOIDC.enabled) -}}
{{- fail "webhookSatellite.gcpFreshness requires either secretName (shared token) or oidc.enabled=true with both oidc.audience and oidc.allowedServiceAccountEmail when enabled=true" -}}
{{- end -}}
{{- if ne $gcpSecretRaw $gcpSecretTrimmed -}}
{{- fail "webhookSatellite.gcpFreshness.secretName must not have leading or trailing whitespace" -}}
{{- end -}}
{{- if ne $gcpSecretTrimmed "" -}}
{{- include "eshu.validate.webhookSatelliteRequiredString" (dict "path" "webhookSatellite.gcpFreshness.tokenKey" "value" $gcpFreshness.tokenKey "when" "webhookSatellite.gcpFreshness.secretName is set") -}}
{{- end -}}
{{- end -}}
{{- include "eshu.validate.webhookSatelliteProviderSecret" (dict "name" "pagerDuty" "provider" $webhookSatellite.pagerDuty "keyField" "secretKey" "requireScopeId" true) -}}
{{- include "eshu.validate.webhookSatelliteProviderSecret" (dict "name" "jira" "provider" $webhookSatellite.jira "keyField" "secretKey" "requireScopeId" true) -}}
{{- end -}}
{{- end -}}
