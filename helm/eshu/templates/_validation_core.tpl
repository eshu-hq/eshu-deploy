{{- define "eshu.validate.core" -}}
{{- include "eshu.validate.authSecretEncKey" . -}}
{{- if and .Values.exposure.ingress.enabled .Values.exposure.gateway.enabled -}}
{{- fail "exposure.ingress.enabled and exposure.gateway.enabled cannot both be true" -}}
{{- end -}}
{{- $nornicdbBackendSelected := false -}}
{{- $globalEnv := default (dict) .Values.env -}}
{{- if and (not .Values.api.headless) (eq (include "eshu.envMapsSelectNornicDB" (list $globalEnv (default (dict) .Values.api.env))) "true") -}}
{{- $nornicdbBackendSelected = true -}}
{{- end -}}
{{- if and .Values.extractedApi.enabled (eq (include "eshu.envMapsSelectNornicDB" (list $globalEnv (default (dict) .Values.extractedApi.env))) "true") -}}
{{- $nornicdbBackendSelected = true -}}
{{- end -}}
{{- if and .Values.mcpServer.enabled (eq (include "eshu.envMapsSelectNornicDB" (list $globalEnv (default (dict) .Values.mcpServer.env))) "true") -}}
{{- $nornicdbBackendSelected = true -}}
{{- end -}}
{{- if and .Values.repoSync.enabled (eq (include "eshu.envMapsSelectNornicDB" (list $globalEnv (default (dict) .Values.ingester.env))) "true") -}}
{{- $nornicdbBackendSelected = true -}}
{{- end -}}
{{- if .Values.resolutionEngine.enabled -}}
{{- $resolutionLanes := default (list) .Values.resolutionEngine.lanes -}}
{{- $resolutionMaintenance := default (dict) .Values.resolutionEngine.maintenance -}}
{{- if eq (len $resolutionLanes) 0 -}}
{{- if eq (include "eshu.envMapsSelectNornicDB" (list $globalEnv (default (dict) .Values.resolutionEngine.env))) "true" -}}
{{- $nornicdbBackendSelected = true -}}
{{- end -}}
{{- else -}}
{{- range $lane := $resolutionLanes -}}
{{- if eq (include "eshu.envMapsSelectNornicDB" (list $globalEnv (default (dict) $.Values.resolutionEngine.env) (default (dict) $lane.env))) "true" -}}
{{- $nornicdbBackendSelected = true -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- if $resolutionMaintenance.enabled -}}
{{- if eq (include "eshu.envMapsSelectNornicDB" (list $globalEnv (default (dict) .Values.resolutionEngine.env) (default (dict) $resolutionMaintenance.env))) "true" -}}
{{- $nornicdbBackendSelected = true -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- if and .Values.workflowCoordinator.enabled (eq (include "eshu.envMapsSelectNornicDB" (list $globalEnv (default (dict) .Values.workflowCoordinator.env))) "true") -}}
{{- $nornicdbBackendSelected = true -}}
{{- end -}}
{{- $globalOnlyWorkloads := list .Values.schemaBootstrap .Values.awsCloudCollector .Values.cicdRunCollector .Values.componentExtensionCollector .Values.confluenceCollector .Values.gcpCloudCollector .Values.grafanaCollector .Values.jiraCollector .Values.kubernetesLiveCollector .Values.lokiCollector .Values.ociRegistryCollector .Values.packageRegistryCollector .Values.pagerDutyCollector .Values.prometheusMimirCollector .Values.sbomAttestationCollector .Values.securityAlertCollector .Values.tempoCollector .Values.terraformStateCollector .Values.vaultLiveCollector .Values.vulnerabilityIntelligenceCollector .Values.scannerWorker -}}
{{- range $workload := $globalOnlyWorkloads -}}
{{- if and $workload.enabled (eq (include "eshu.envMapsSelectNornicDB" (list $globalEnv)) "true") -}}
{{- $nornicdbBackendSelected = true -}}
{{- end -}}
{{- end -}}
{{- if and $nornicdbBackendSelected (not .Values.nornicdb.capabilities.relationshipMergePropertyIdentity) -}}
{{- fail "ESHU_GRAPH_BACKEND=nornicdb requires a backend that preserves relationship MERGE identity properties; verify the selected external or bundled endpoint uses orneryd/NornicDB#290 or a later compatible build, then set nornicdb.capabilities.relationshipMergePropertyIdentity=true" -}}
{{- end -}}
{{- if and .Values.nornicdb.enabled .Values.nornicdb.persistence.enabled (eq .Values.nornicdb.persistence.existingClaim (include "eshu.nornicdbLegacyClaimName" .)) -}}
{{- fail "nornicdb.persistence.existingClaim cannot reuse the pre-v1.3.2 NornicDB PVC; stop NornicDB, snapshot or back up the graph, use a fresh v1.3.3-compatible claim, and rebuild the graph from Postgres facts" -}}
{{- end -}}
{{- $generationRetentionDisabled := false -}}
{{- $generationRetentionEnvMaps := list (default (dict) .Values.env) (default (dict) .Values.resolutionEngine.env) -}}
{{- $resolutionMaintenance := default (dict) .Values.resolutionEngine.maintenance -}}
{{- if $resolutionMaintenance.enabled -}}
{{- $generationRetentionEnvMaps = append $generationRetentionEnvMaps (default (dict) $resolutionMaintenance.env) -}}
{{- end -}}
{{- range $envMap := $generationRetentionEnvMaps -}}
{{- if and (hasKey $envMap "ESHU_GENERATION_RETENTION_ENABLED") (eq (lower (trim (toString (get $envMap "ESHU_GENERATION_RETENTION_ENABLED")))) "false") -}}
{{- $generationRetentionDisabled = true -}}
{{- end -}}
{{- end -}}
{{- range $lane := default (list) .Values.resolutionEngine.lanes -}}
{{- $laneEnv := default (dict) $lane.env -}}
{{- if and (hasKey $laneEnv "ESHU_GENERATION_RETENTION_ENABLED") (eq (lower (trim (toString (get $laneEnv "ESHU_GENERATION_RETENTION_ENABLED")))) "false") -}}
{{- $generationRetentionDisabled = true -}}
{{- end -}}
{{- end -}}
{{- if and .Values.resolutionEngine.enabled $generationRetentionDisabled -}}
{{- fail "ESHU_GENERATION_RETENTION_ENABLED=false is not allowed for production resolutionEngine Helm deployments; generation retention must run beside reducer work" -}}
{{- end -}}
{{- if and .Values.contentStore.dsn .Values.contentStore.secretName -}}
{{- fail "contentStore.dsn and contentStore.secretName cannot both be set" -}}
{{- end -}}
{{- if and .Values.contentStore.secretName (not (.Values.contentStore.dsnKey | default "dsn")) -}}
{{- fail "contentStore.dsnKey is required when contentStore.secretName is set" -}}
{{- end -}}
{{- if and (eq .Values.repoSync.auth.method "ssh") (eq .Values.repoSync.source.mode "githubOrg") -}}
{{- fail "repoSync.auth.method=ssh requires repoSync.source.mode=explicit or filesystem" -}}
{{- end -}}
{{- if and (eq .Values.repoSync.source.mode "gitlabGroup") (not .Values.repoSync.source.gitlabGroup) -}}
{{- fail "repoSync.source.mode=gitlabGroup requires a non-empty repoSync.source.gitlabGroup" -}}
{{- end -}}
{{- if and (eq .Values.repoSync.source.mode "gitlabGroup") (ne .Values.repoSync.auth.method "token") -}}
{{- fail "repoSync.source.mode=gitlabGroup requires repoSync.auth.method=token" -}}
{{- end -}}
{{- if and .Values.repoSync.enabled (gt (.Values.ingester.replicas | int) 1) -}}
{{- if not (semverCompare ">=1.32.0-0" .Capabilities.KubeVersion.Version) -}}
{{- fail "ingester.replicas greater than 1 requires Kubernetes 1.32 or newer for the stable StatefulSet apps.kubernetes.io/pod-index label" -}}
{{- end -}}
{{- if .Values.ingester.persistence.existingClaim -}}
{{- fail "ingester.persistence.existingClaim cannot be used with ingester.replicas greater than 1; use StatefulSet volumeClaimTemplates so each shard owns one workspace PVC" -}}
{{- end -}}
{{- $shardEnvMaps := list (default (dict) .Values.env) (default (dict) .Values.ingester.env) -}}
{{- range $envMap := $shardEnvMaps -}}
{{- if or (hasKey $envMap "ESHU_REPO_SHARD_COUNT") (hasKey $envMap "ESHU_REPO_SHARD_INDEX") -}}
{{- fail "horizontal ingesters manage ESHU_REPO_SHARD_COUNT and ESHU_REPO_SHARD_INDEX from replicas and pod ordinal; remove static shard env overrides" -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- if and (eq .Values.exposure.ingress.backend "mcp") (not .Values.mcpServer.enabled) -}}
{{- fail "exposure.ingress.backend=mcp requires mcpServer.enabled=true" -}}
{{- end -}}
{{- if and (eq .Values.exposure.gateway.backend "mcp") (not .Values.mcpServer.enabled) -}}
{{- fail "exposure.gateway.backend=mcp requires mcpServer.enabled=true" -}}
{{- end -}}
{{- if and .Values.exposure.ingress.enabled (eq .Values.exposure.ingress.backend "api") .Values.api.headless (not .Values.extractedApi.enabled) -}}
{{- fail "exposure.ingress.backend=api with api.headless=true requires extractedApi.enabled=true" -}}
{{- end -}}
{{- if and .Values.exposure.gateway.enabled (eq .Values.exposure.gateway.backend "api") .Values.api.headless (not .Values.extractedApi.enabled) -}}
{{- fail "exposure.gateway.backend=api with api.headless=true requires extractedApi.enabled=true" -}}
{{- end -}}
{{- if and .Values.ociRegistryCollector.enabled (not .Values.ociRegistryCollector.targets) -}}
{{- fail "ociRegistryCollector.targets must contain at least one target when ociRegistryCollector.enabled=true" -}}
{{- end -}}
{{- if .Values.terraformStateCollector.enabled -}}
{{- if not .Values.terraformStateCollector.instanceId -}}
{{- fail "terraformStateCollector.instanceId is required when terraformStateCollector.enabled=true" -}}
{{- end -}}
{{- if not .Values.terraformStateCollector.collectorInstances -}}
{{- fail "terraformStateCollector.collectorInstances must contain at least one instance when terraformStateCollector.enabled=true" -}}
{{- end -}}
{{- if not .Values.terraformStateCollector.redaction.secretName -}}
{{- fail "terraformStateCollector.redaction.secretName is required when terraformStateCollector.enabled=true" -}}
{{- end -}}
{{- if not .Values.terraformStateCollector.redaction.keyKey -}}
{{- fail "terraformStateCollector.redaction.keyKey is required when terraformStateCollector.enabled=true" -}}
{{- end -}}
{{- if not .Values.terraformStateCollector.redaction.rulesetVersion -}}
{{- fail "terraformStateCollector.redaction.rulesetVersion is required when terraformStateCollector.enabled=true" -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{- define "eshu.validate.authSecretEncKey" -}}
{{- $auth := default dict .Values.auth -}}
{{- $dek := default dict $auth.secretEncKey -}}
{{- $dekSecretName := trim (toString (default "" $dek.secretName)) -}}
{{- $dekKey := trim (toString (default "" $dek.key)) -}}
{{- if and (ne $dekSecretName "") (eq $dekKey "") -}}
{{- fail "auth.secretEncKey.key must be non-empty when auth.secretEncKey.secretName is set" -}}
{{- end -}}
{{- $globalEnv := default dict .Values.env -}}
{{- $apiEnv := default dict .Values.api.env -}}
{{- $extractedApiEnv := default dict .Values.extractedApi.env -}}
{{- $mcpServerEnv := default dict .Values.mcpServer.env -}}
{{- $apiExtraEnv := default list .Values.api.extraEnv -}}
{{- $extractedApiExtraEnv := default list .Values.extractedApi.extraEnv -}}
{{- $mcpServerExtraEnv := default list .Values.mcpServer.extraEnv -}}
{{- range $src := list
  (dict "label" "env" "m" $globalEnv "enabled" true)
  (dict "label" "api.env" "m" $apiEnv "enabled" true)
  (dict "label" "extractedApi.env" "m" $extractedApiEnv "enabled" .Values.extractedApi.enabled)
  (dict "label" "mcpServer.env" "m" $mcpServerEnv "enabled" .Values.mcpServer.enabled)
-}}
{{- if hasKey $src.m "ESHU_AUTH_SECRET_ENC_KEY" -}}
{{- if and $src.enabled (ne $dekSecretName "") -}}
{{- fail (printf "ESHU_AUTH_SECRET_ENC_KEY in %s duplicates auth.secretEncKey and must not be a literal value; configure auth.secretEncKey instead" $src.label) -}}
{{- else -}}
{{- fail (printf "ESHU_AUTH_SECRET_ENC_KEY must be mounted via auth.secretEncKey or *.extraEnv with valueFrom.secretKeyRef, never as a literal value in %s" $src.label) -}}
{{- end -}}
{{- end -}}
{{- if and $src.enabled (ne $dekSecretName "") (hasKey $src.m "ESHU_AUTH_SECRET_ENC_KEY_FILE") (ne (trim (toString (default "" (get $src.m "ESHU_AUTH_SECRET_ENC_KEY_FILE")))) "") -}}
{{- fail (printf "ESHU_AUTH_SECRET_ENC_KEY_FILE in %s conflicts with auth.secretEncKey (file mount shadows ESHU_AUTH_SECRET_ENC_KEY at runtime); clear auth.secretEncKey.secretName or remove ESHU_AUTH_SECRET_ENC_KEY_FILE" $src.label) -}}
{{- end -}}
{{- end -}}
{{- $apiHasExtraEnvDEK := false -}}
{{- $extractedApiHasExtraEnvDEK := false -}}
{{- range $wl := list
  (dict "label" "api" "extraEnv" $apiExtraEnv "enabled" true)
  (dict "label" "extractedApi" "extraEnv" $extractedApiExtraEnv "enabled" .Values.extractedApi.enabled)
  (dict "label" "mcpServer" "extraEnv" $mcpServerExtraEnv "enabled" .Values.mcpServer.enabled)
-}}
{{- $seenDEK := false -}}
{{- range $entry := $wl.extraEnv -}}
{{- if and (kindIs "map" $entry) (eq (toString (default "" (get $entry "name"))) "ESHU_AUTH_SECRET_ENC_KEY") -}}
{{- if and $wl.enabled (ne $dekSecretName "") -}}
{{- fail (printf "%s.extraEnv ESHU_AUTH_SECRET_ENC_KEY duplicates auth.secretEncKey; clear auth.secretEncKey.secretName or remove the extraEnv entry" $wl.label) -}}
{{- end -}}
{{- if $seenDEK -}}
{{- fail (printf "%s.extraEnv repeats ESHU_AUTH_SECRET_ENC_KEY" $wl.label) -}}
{{- end -}}
{{- $seenDEK = true -}}
{{- if hasKey $entry "value" -}}
{{- fail (printf "%s.extraEnv ESHU_AUTH_SECRET_ENC_KEY must use valueFrom.secretKeyRef, never a literal value" $wl.label) -}}
{{- end -}}
{{- $vf := get $entry "valueFrom" -}}
{{- if not (kindIs "map" $vf) -}}
{{- fail (printf "%s.extraEnv ESHU_AUTH_SECRET_ENC_KEY must set valueFrom.secretKeyRef" $wl.label) -}}
{{- end -}}
{{- $sk := get $vf "secretKeyRef" -}}
{{- if or (not (kindIs "map" $sk)) (ne (len $vf) 1) -}}
{{- fail (printf "%s.extraEnv ESHU_AUTH_SECRET_ENC_KEY must set valueFrom.secretKeyRef (non-secret valueFrom sources are not allowed)" $wl.label) -}}
{{- end -}}
{{- $skName := trim (toString (default "" (get $sk "name"))) -}}
{{- $skKey := trim (toString (default "" (get $sk "key"))) -}}
{{- if or (eq $skName "") (eq $skKey "") -}}
{{- fail (printf "%s.extraEnv ESHU_AUTH_SECRET_ENC_KEY valueFrom.secretKeyRef requires non-empty name and key" $wl.label) -}}
{{- end -}}
{{- if eq (lower (trim (toString (default "" (get $sk "optional"))))) "true" -}}
{{- fail (printf "%s.extraEnv ESHU_AUTH_SECRET_ENC_KEY secretKeyRef.optional=true is not allowed" $wl.label) -}}
{{- end -}}
{{- if eq $wl.label "api" -}}
{{- $apiHasExtraEnvDEK = true -}}
{{- else if eq $wl.label "extractedApi" -}}
{{- $extractedApiHasExtraEnvDEK = true -}}
{{- end -}}
{{- end -}}
{{- if and $wl.enabled (ne $dekSecretName "") (kindIs "map" $entry) (eq (toString (default "" (get $entry "name"))) "ESHU_AUTH_SECRET_ENC_KEY_FILE") -}}
{{- $hasFileVal := and (hasKey $entry "value") (ne (trim (toString (default "" (get $entry "value")))) "") -}}
{{- $hasFileVF := and (hasKey $entry "valueFrom") (not (kindIs "invalid" (get $entry "valueFrom"))) -}}
{{- if or $hasFileVal $hasFileVF -}}
{{- fail (printf "%s.extraEnv ESHU_AUTH_SECRET_ENC_KEY_FILE conflicts with auth.secretEncKey (file mount shadows ESHU_AUTH_SECRET_ENC_KEY at runtime); clear auth.secretEncKey.secretName or remove ESHU_AUTH_SECRET_ENC_KEY_FILE" $wl.label) -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- $apiMode := "" -}}
{{- $apiModeNonLiteral := false -}}
{{- if hasKey $globalEnv "ESHU_AUTH_BOOTSTRAP_MODE" -}}
{{- $apiMode = lower (trim (toString (default "" (get $globalEnv "ESHU_AUTH_BOOTSTRAP_MODE")))) -}}
{{- end -}}
{{- if hasKey $apiEnv "ESHU_AUTH_BOOTSTRAP_MODE" -}}
{{- $apiMode = lower (trim (toString (default "" (get $apiEnv "ESHU_AUTH_BOOTSTRAP_MODE")))) -}}
{{- end -}}
{{- range $entry := $apiExtraEnv -}}
{{- if and (kindIs "map" $entry) (eq (toString (default "" (get $entry "name"))) "ESHU_AUTH_BOOTSTRAP_MODE") -}}
{{- if and (hasKey $entry "valueFrom") (not (kindIs "invalid" (get $entry "valueFrom"))) -}}
{{- $apiMode = "" -}}
{{- $apiModeNonLiteral = true -}}
{{- else if hasKey $entry "value" -}}
{{- $apiMode = lower (trim (toString (default "" (get $entry "value")))) -}}
{{- $apiModeNonLiteral = false -}}
{{- else -}}
{{- $apiMode = "" -}}
{{- $apiModeNonLiteral = false -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- if and (not $apiModeNonLiteral) (eq $apiMode "") -}}
{{- $apiMode = "generated" -}}
{{- end -}}
{{- $apiAdminUser := false -}}
{{- $apiAdminPass := false -}}
{{- $apiAdminPassFile := false -}}
{{- range $m := list $globalEnv $apiEnv -}}
{{- if hasKey $m "ESHU_ADMIN_USERNAME" -}}
{{- $apiAdminUser = ne (trim (toString (default "" (get $m "ESHU_ADMIN_USERNAME")))) "" -}}
{{- end -}}
{{- if hasKey $m "ESHU_ADMIN_PASSWORD" -}}
{{- $apiAdminPass = ne (trim (toString (default "" (get $m "ESHU_ADMIN_PASSWORD")))) "" -}}
{{- end -}}
{{- if hasKey $m "ESHU_ADMIN_PASSWORD_FILE" -}}
{{- $apiAdminPassFile = ne (trim (toString (default "" (get $m "ESHU_ADMIN_PASSWORD_FILE")))) "" -}}
{{- end -}}
{{- end -}}
{{- range $entry := $apiExtraEnv -}}
{{- if kindIs "map" $entry -}}
{{- $n := toString (default "" (get $entry "name")) -}}
{{- $nonEmptyLit := and (hasKey $entry "value") (ne (trim (toString (default "" (get $entry "value")))) "") -}}
{{- $nonEmptyVF := and (hasKey $entry "valueFrom") (kindIs "map" (get $entry "valueFrom")) -}}
{{- if eq $n "ESHU_ADMIN_USERNAME" -}}
{{- $apiAdminUser = or $nonEmptyLit $nonEmptyVF -}}
{{- else if eq $n "ESHU_ADMIN_PASSWORD" -}}
{{- $apiAdminPass = or $nonEmptyLit $nonEmptyVF -}}
{{- else if eq $n "ESHU_ADMIN_PASSWORD_FILE" -}}
{{- $apiAdminPassFile = $nonEmptyLit -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- $apiEnvSeededAdmin := and $apiAdminUser (or $apiAdminPass $apiAdminPassFile) -}}
{{- if and (not $apiEnvSeededAdmin) (or $apiModeNonLiteral (eq $apiMode "generated")) -}}
{{- $apiKeyFile := "" -}}
{{- if hasKey $globalEnv "ESHU_AUTH_SECRET_ENC_KEY_FILE" -}}
{{- $apiKeyFile = trim (toString (default "" (get $globalEnv "ESHU_AUTH_SECRET_ENC_KEY_FILE"))) -}}
{{- end -}}
{{- if hasKey $apiEnv "ESHU_AUTH_SECRET_ENC_KEY_FILE" -}}
{{- $apiKeyFile = trim (toString (default "" (get $apiEnv "ESHU_AUTH_SECRET_ENC_KEY_FILE"))) -}}
{{- end -}}
{{- range $entry := $apiExtraEnv -}}
{{- if and (kindIs "map" $entry) (eq (toString (default "" (get $entry "name"))) "ESHU_AUTH_SECRET_ENC_KEY_FILE") -}}
{{- if hasKey $entry "value" -}}
{{- $apiKeyFile = trim (toString (default "" (get $entry "value"))) -}}
{{- else -}}
{{- $apiKeyFile = "" -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- $apiHasDEK := or (ne $dekSecretName "") $apiHasExtraEnvDEK (ne $apiKeyFile "") -}}
{{- if not $apiHasDEK -}}
{{- fail "ESHU_AUTH_BOOTSTRAP_MODE=generated on api requires a data-encryption key: set auth.secretEncKey.secretName (default eshu-auth-secret-enc-key), supply ESHU_AUTH_SECRET_ENC_KEY via api.extraEnv secretKeyRef, set ESHU_AUTH_SECRET_ENC_KEY_FILE, or set ESHU_AUTH_BOOTSTRAP_MODE to sso-only or disabled" -}}
{{- end -}}
{{- end -}}
{{- if .Values.extractedApi.enabled -}}
{{- $eaExplicitModeSet := false -}}
{{- $eaExplicitMode := "" -}}
{{- $eaExplicitModeNonLiteral := false -}}
{{- if hasKey $globalEnv "ESHU_AUTH_BOOTSTRAP_MODE" -}}
{{- $eaExplicitModeSet = true -}}
{{- $eaExplicitMode = lower (trim (toString (default "" (get $globalEnv "ESHU_AUTH_BOOTSTRAP_MODE")))) -}}
{{- end -}}
{{- if hasKey $extractedApiEnv "ESHU_AUTH_BOOTSTRAP_MODE" -}}
{{- $eaExplicitModeSet = true -}}
{{- $eaExplicitMode = lower (trim (toString (default "" (get $extractedApiEnv "ESHU_AUTH_BOOTSTRAP_MODE")))) -}}
{{- end -}}
{{- range $entry := $extractedApiExtraEnv -}}
{{- if and (kindIs "map" $entry) (eq (toString (default "" (get $entry "name"))) "ESHU_AUTH_BOOTSTRAP_MODE") -}}
{{- $eaExplicitModeSet = true -}}
{{- if and (hasKey $entry "valueFrom") (not (kindIs "invalid" (get $entry "valueFrom"))) -}}
{{- $eaExplicitMode = "" -}}
{{- $eaExplicitModeNonLiteral = true -}}
{{- else if hasKey $entry "value" -}}
{{- $eaExplicitMode = lower (trim (toString (default "" (get $entry "value")))) -}}
{{- $eaExplicitModeNonLiteral = false -}}
{{- else -}}
{{- $eaExplicitMode = "" -}}
{{- $eaExplicitModeNonLiteral = false -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- if and $eaExplicitModeSet (or $eaExplicitModeNonLiteral (eq $eaExplicitMode "generated")) -}}
{{- $eaKeyFile := "" -}}
{{- if hasKey $globalEnv "ESHU_AUTH_SECRET_ENC_KEY_FILE" -}}
{{- $eaKeyFile = trim (toString (default "" (get $globalEnv "ESHU_AUTH_SECRET_ENC_KEY_FILE"))) -}}
{{- end -}}
{{- if hasKey $extractedApiEnv "ESHU_AUTH_SECRET_ENC_KEY_FILE" -}}
{{- $eaKeyFile = trim (toString (default "" (get $extractedApiEnv "ESHU_AUTH_SECRET_ENC_KEY_FILE"))) -}}
{{- end -}}
{{- range $entry := $extractedApiExtraEnv -}}
{{- if and (kindIs "map" $entry) (eq (toString (default "" (get $entry "name"))) "ESHU_AUTH_SECRET_ENC_KEY_FILE") -}}
{{- if hasKey $entry "value" -}}
{{- $eaKeyFile = trim (toString (default "" (get $entry "value"))) -}}
{{- else -}}
{{- $eaKeyFile = "" -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- $eaHasDEK := or (ne $dekSecretName "") $extractedApiHasExtraEnvDEK (ne $eaKeyFile "") -}}
{{- if not $eaHasDEK -}}
{{- fail "extractedApi explicitly sets ESHU_AUTH_BOOTSTRAP_MODE=generated, which requires a data-encryption key: set auth.secretEncKey.secretName, supply ESHU_AUTH_SECRET_ENC_KEY via extractedApi.extraEnv secretKeyRef, or set ESHU_AUTH_SECRET_ENC_KEY_FILE" -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- end -}}
