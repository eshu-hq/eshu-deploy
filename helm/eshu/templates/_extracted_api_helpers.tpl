{{/*
Extracted eshu-api helpers and render-time validation (Refs eshu-hq/eshu-deploy#58,
eshu-hq/eshu-deploy#88; binary side eshu-hq/eshu-api#507, #888, #889).

Covers:
  - Graceful drain budget derivation and adminWrite 387s floor enforcement.
  - 3+1 cohesive least-privilege Postgres pools (ESHU_API_{READ,AUTH_WRITE,
    ADMIN_WRITE,AUDIT_WRITE}_{DSN,MAX_CONNS}), 124-connection primary share cap,
    and distinct login-identity checks.
  - Optional Neo4j graph-read pool (ESHU_API_GRAPH_READ_*) with neo4j-only guard.
  - Unified auth (ESHU_API_UNIFIED_AUTH) dependency guard.
  - Fail-closed rejection of retired coreBaseURL, legacy ESHU_API_*_COMPUTE
    flags, and legacy per-lane ESHU_API_*_{DSN,MAX_CONNS} variables.
  - Optional post-migration Postgres role-grant SQL assembly (3-role 360 stmts
    vs 4-role audit-isolation 361 stmts).
*/}}
{{- define "eshu.extractedApiRoleGrantsFullname" -}}
{{- printf "%s-api-role-grants" (include "eshu.fullname" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "eshu.extractedApiRoleGrantsSelectorLabels" -}}
{{- include "eshu.selectorLabels" . }}
app.kubernetes.io/component: api-role-grants
{{- end -}}

{{- define "eshu.extractedApiMinTerminationGracePeriodSeconds" -}}
{{- $drain := .Values.extractedApi.drain -}}
{{- add (int $drain.readinessDelaySeconds) (int $drain.budgetSeconds) 25 -}}
{{- end -}}

{{- define "eshu.extractedApiTerminationGracePeriodSeconds" -}}
{{- $min := include "eshu.extractedApiMinTerminationGracePeriodSeconds" . | int -}}
{{- $override := .Values.extractedApi.terminationGracePeriodSeconds -}}
{{- if kindIs "invalid" $override -}}
{{- $min -}}
{{- else -}}
{{- if lt (int $override) $min -}}
{{- fail (printf "extractedApi.terminationGracePeriodSeconds=%d is below the %d s drain minimum (drain.readinessDelaySeconds + drain.budgetSeconds + 25); raise it or leave it unset to derive it" (int $override) $min) -}}
{{- end -}}
{{- int $override -}}
{{- end -}}
{{- end -}}

{{/* Resolves the Secret name for one cohesive pool, or "" when unconfigured. */}}
{{- define "eshu.extractedApiPoolSecretName" -}}
{{- $pg := default dict .postgres -}}
{{- $pool := default dict (get $pg .poolName) -}}
{{- if and (eq .poolName "auditWrite") (not (default false $pool.enabled)) -}}
{{- "" -}}
{{- else -}}
{{- $poolSecret := trim (toString (default "" $pool.secretName)) -}}
{{- if ne $poolSecret "" -}}
{{- $poolSecret -}}
{{- else -}}
{{- trim (toString (default "" $pg.secretName)) -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{/* Returns "true" if any cohesive pool DSN is mounted via postgres or extraEnv. */}}
{{- define "eshu.extractedApiHasPoolEnv" -}}
{{- $root := .root -}}
{{- $poolName := .poolName -}}
{{- $dsnEnv := .dsnEnv -}}
{{- $pg := default dict $root.Values.extractedApi.postgres -}}
{{- $found := ne (include "eshu.extractedApiPoolSecretName" (dict "postgres" $pg "poolName" $poolName)) "" -}}
{{- if not $found -}}
{{- range $entry := default list $root.Values.extractedApi.extraEnv -}}
{{- if and (kindIs "map" $entry) (eq (toString (get $entry "name")) $dsnEnv) -}}
{{- $found = true -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- if $found -}}true{{- end -}}
{{- end -}}

{{/* Computes effective ESHU_GRAPH_BACKEND for extractedApi. */}}
{{- define "eshu.extractedApiEffectiveGraphBackend" -}}
{{- $backend := "" -}}
{{- $globalEnv := default dict .Values.env -}}
{{- if hasKey $globalEnv "ESHU_GRAPH_BACKEND" -}}
{{- $backend = toString (get $globalEnv "ESHU_GRAPH_BACKEND") -}}
{{- end -}}
{{- $localEnv := default dict .Values.extractedApi.env -}}
{{- if hasKey $localEnv "ESHU_GRAPH_BACKEND" -}}
{{- $backend = toString (get $localEnv "ESHU_GRAPH_BACKEND") -}}
{{- end -}}
{{- range $entry := default list .Values.extractedApi.extraEnv -}}
{{- if and (kindIs "map" $entry) (eq (toString (get $entry "name")) "ESHU_GRAPH_BACKEND") (hasKey $entry "value") -}}
{{- $backend = toString (get $entry "value") -}}
{{- end -}}
{{- end -}}
{{- trim $backend -}}
{{- end -}}

{{/* Renders 3+1 cohesive Postgres pool env vars. Emits *_MAX_CONNS strictly when matching *_DSN is configured. */}}
{{- define "eshu.renderExtractedApiPostgresEnv" -}}
{{- $pg := default dict .Values.extractedApi.postgres -}}
{{- $pools := list
  (dict "name" "read" "dsnEnv" "ESHU_API_READ_DSN" "maxEnv" "ESHU_API_READ_MAX_CONNS" "defaultKey" "read-dsn" "defaultMax" 12)
  (dict "name" "authWrite" "dsnEnv" "ESHU_API_AUTH_WRITE_DSN" "maxEnv" "ESHU_API_AUTH_WRITE_MAX_CONNS" "defaultKey" "auth-write-dsn" "defaultMax" 6)
  (dict "name" "adminWrite" "dsnEnv" "ESHU_API_ADMIN_WRITE_DSN" "maxEnv" "ESHU_API_ADMIN_WRITE_MAX_CONNS" "defaultKey" "admin-write-dsn" "defaultMax" 4)
  (dict "name" "auditWrite" "dsnEnv" "ESHU_API_AUDIT_WRITE_DSN" "maxEnv" "ESHU_API_AUDIT_WRITE_MAX_CONNS" "defaultKey" "audit-write-dsn" "defaultMax" 2)
-}}
{{- range $spec := $pools -}}
{{- $secret := include "eshu.extractedApiPoolSecretName" (dict "postgres" $pg "poolName" $spec.name) -}}
{{- if ne $secret "" -}}
{{- $pool := default dict (get $pg $spec.name) -}}
{{- $key := default $spec.defaultKey $pool.key -}}
{{- $maxConns := default $spec.defaultMax $pool.maxConns }}
- name: {{ $spec.dsnEnv }}
  valueFrom:
    secretKeyRef:
      name: {{ $secret | quote }}
      key: {{ $key | quote }}
- name: {{ $spec.maxEnv }}
  value: {{ printf "%d" (int $maxConns) | quote }}
{{- end -}}
{{- end -}}
{{- end -}}

{{/* Renders optional Neo4j read-only graph pool env vars (all credentials via secretKeyRef). */}}
{{- define "eshu.renderExtractedApiGraphReadEnv" -}}
{{- $gr := default dict .Values.extractedApi.graphRead -}}
{{- if $gr.enabled -}}
{{- $auth := default dict $gr.auth }}
- name: ESHU_API_GRAPH_READ_URI
  value: {{ $gr.uri | quote }}
- name: ESHU_API_GRAPH_READ_USERNAME
  valueFrom:
    secretKeyRef:
      name: {{ $auth.secretName | quote }}
      key: {{ default "username" $auth.usernameKey | quote }}
- name: ESHU_API_GRAPH_READ_PASSWORD
  valueFrom:
    secretKeyRef:
      name: {{ $auth.secretName | quote }}
      key: {{ default "password" $auth.passwordKey | quote }}
- name: ESHU_API_GRAPH_READ_DATABASE
  value: {{ default "neo4j" $gr.database | quote }}
- name: ESHU_API_GRAPH_READ_MAX_CONNS
  value: {{ printf "%d" (int (default 4 $gr.maxConns)) | quote }}
{{- end -}}
{{- end -}}

{{/* Assembles the verbatim role-grant SQL for 3-role (360 stmts) or 4-role audit-isolation (361 stmts) mode. */}}
{{- define "eshu.renderExtractedApiRoleGrantsSQL" -}}
{{- $rg := default dict .Values.extractedApi.roleGrants -}}
{{- $roles := default dict $rg.roles -}}
{{- $readRole := default "eshu_api_read" $roles.read -}}
{{- $authRole := default "eshu_api_auth_write" $roles.authWrite -}}
{{- $adminRole := default "eshu_api_admin_write" $roles.adminWrite -}}
{{- $auditRole := default "eshu_api_audit_write" $roles.auditWrite -}}
{{- $pg := default dict .Values.extractedApi.postgres -}}
{{- $auditCfg := default dict $pg.auditWrite -}}
{{- $auditIsolation := default false $auditCfg.enabled -}}
{{- $blocks := list -}}
{{- if $rg.createRoles -}}
{{- $activeRoles := list $readRole $authRole $adminRole -}}
{{- if $auditIsolation -}}
{{- $activeRoles = append $activeRoles $auditRole -}}
{{- end -}}
{{- $creates := list -}}
{{- range $r := $activeRoles -}}
{{- $creates = append $creates (printf "DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = '%s') THEN CREATE ROLE \"%s\" LOGIN; END IF; END $$;" $r $r) -}}
{{- end -}}
{{- $blocks = append $blocks (printf "%s\n" (join "\n" $creates)) -}}
{{- end -}}
{{- $parts := list
  (.Files.Get "files/api-role-grants/eshu_api_read.sql")
  (.Files.Get "files/api-role-grants/eshu_api_auth_write.sql")
  (.Files.Get "files/api-role-grants/eshu_api_admin_write.sql")
-}}
{{- if $auditIsolation -}}
{{- $parts = append $parts (.Files.Get "files/api-role-grants/eshu_api_audit_write.sql") -}}
{{- else -}}
{{- $parts = append $parts (.Files.Get "files/api-role-grants/eshu_api_audit_folded.sql") -}}
{{- end -}}
{{- $sql := join "\n" $parts -}}
{{- $sql = replace "-- Role: eshu_api_read" "-- Role: __ESHU_ROLE_READ__" $sql -}}
{{- $sql = replace "-- Role: eshu_api_auth_write" "-- Role: __ESHU_ROLE_AUTH_WRITE__" $sql -}}
{{- $sql = replace "-- Role: eshu_api_admin_write" "-- Role: __ESHU_ROLE_ADMIN_WRITE__" $sql -}}
{{- $sql = replace "-- Role: eshu_api_audit_write" "-- Role: __ESHU_ROLE_AUDIT_WRITE__" $sql -}}
{{- $sql = replace "\"eshu_api_read\"" "\"__ESHU_ROLE_READ__\"" $sql -}}
{{- $sql = replace "\"eshu_api_auth_write\"" "\"__ESHU_ROLE_AUTH_WRITE__\"" $sql -}}
{{- $sql = replace "\"eshu_api_admin_write\"" "\"__ESHU_ROLE_ADMIN_WRITE__\"" $sql -}}
{{- $sql = replace "\"eshu_api_audit_write\"" "\"__ESHU_ROLE_AUDIT_WRITE__\"" $sql -}}
{{- $sql = replace "__ESHU_ROLE_READ__" $readRole $sql -}}
{{- $sql = replace "__ESHU_ROLE_AUTH_WRITE__" $authRole $sql -}}
{{- $sql = replace "__ESHU_ROLE_ADMIN_WRITE__" $adminRole $sql -}}
{{- $sql = replace "__ESHU_ROLE_AUDIT_WRITE__" $auditRole $sql -}}
{{- $blocks = append $blocks $sql -}}
{{- join "\n" $blocks -}}
{{- end -}}

{{/* Render-time validation for extractedApi (pools, flags, drain floor, graphRead, unifiedAuth, roleGrants). */}}
{{- define "eshu.validate.extractedApi" -}}
{{- $ea := default dict .Values.extractedApi -}}
{{- $rg := default dict $ea.roleGrants -}}
{{- $rgArgo := default dict $rg.argocdPreSync -}}
{{- if and (not (default false $rg.enabled)) (default false $rgArgo.enabled) -}}
{{- fail "extractedApi.roleGrants.argocdPreSync.enabled=true requires extractedApi.roleGrants.enabled=true" -}}
{{- end -}}
{{- if default false $rg.enabled -}}
{{- $rgUseHelmHooks := true -}}
{{- if hasKey $rg "useHelmHooks" -}}
{{- $rgUseHelmHooks = $rg.useHelmHooks -}}
{{- end -}}
{{- if and $rgUseHelmHooks (default false $rgArgo.enabled) -}}
{{- fail "extractedApi.roleGrants.useHelmHooks and extractedApi.roleGrants.argocdPreSync.enabled are mutually exclusive; set useHelmHooks=false when ArgoCD owns the sync" -}}
{{- end -}}
{{- $roles := default dict $rg.roles -}}
{{- $seenRoles := dict -}}
{{- range $rk := list "read" "authWrite" "adminWrite" "auditWrite" -}}
{{- $rn := toString (default "" (get $roles $rk)) -}}
{{- if not (regexMatch `^[a-z_][a-z0-9_]*$` $rn) -}}
{{- fail (printf "extractedApi.roleGrants.roles.%s=%q must be a lowercase Postgres identifier (^[a-z_][a-z0-9_]*$)" $rk $rn) -}}
{{- end -}}
{{- if hasKey $seenRoles $rn -}}
{{- fail (printf "extractedApi.roleGrants.roles.%s duplicates role name %q; each cohesive pool must use a distinct Postgres role" $rk $rn) -}}
{{- end -}}
{{- $_ := set $seenRoles $rn $rk -}}
{{- end -}}
{{- end -}}
{{- if $ea.enabled -}}
{{- if and (hasKey $ea "coreBaseURL") (ne (trim (toString (get $ea "coreBaseURL"))) "") -}}
{{- fail "extractedApi.coreBaseURL was removed in ADR-0002 P8; eshu-api no longer accepts --core-base-url — remove extractedApi.coreBaseURL" -}}
{{- end -}}
{{- $globalEnv := default dict .Values.env -}}
{{- $localEnv := default dict $ea.env -}}
{{- $extraEnv := default list $ea.extraEnv -}}
{{- range $name := list "ESHU_API_DRAIN_READINESS_DELAY" "ESHU_API_DRAIN_BUDGET" -}}
{{- if or (hasKey $globalEnv $name) (hasKey $localEnv $name) -}}
{{- fail (printf "%s is set from extractedApi.drain; remove it from env and extractedApi.env" $name) -}}
{{- end -}}
{{- range $entry := $extraEnv -}}
{{- if and (kindIs "map" $entry) (eq (toString (get $entry "name")) $name) -}}
{{- fail (printf "%s is set from extractedApi.drain; remove it from extractedApi.extraEnv" $name) -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- $pg := default dict $ea.postgres -}}
{{- $auditCfg := default dict $pg.auditWrite -}}
{{- if and (not (default false $auditCfg.enabled)) (ne (trim (toString (default "" $auditCfg.secretName))) "") -}}
{{- fail "extractedApi.postgres.auditWrite.secretName requires extractedApi.postgres.auditWrite.enabled=true" -}}
{{- end -}}
{{- if and (default false $auditCfg.enabled) (eq (include "eshu.extractedApiPoolSecretName" (dict "postgres" $pg "poolName" "auditWrite")) "") -}}
{{- fail "extractedApi.postgres.auditWrite.enabled=true requires extractedApi.postgres.secretName or extractedApi.postgres.auditWrite.secretName" -}}
{{- end -}}
{{- $poolSpecs := list
  (dict "name" "read" "dsnEnv" "ESHU_API_READ_DSN" "maxEnv" "ESHU_API_READ_MAX_CONNS" "defaultKey" "read-dsn" "defaultMax" 12 "minMax" 4)
  (dict "name" "authWrite" "dsnEnv" "ESHU_API_AUTH_WRITE_DSN" "maxEnv" "ESHU_API_AUTH_WRITE_MAX_CONNS" "defaultKey" "auth-write-dsn" "defaultMax" 6 "minMax" 2)
  (dict "name" "adminWrite" "dsnEnv" "ESHU_API_ADMIN_WRITE_DSN" "maxEnv" "ESHU_API_ADMIN_WRITE_MAX_CONNS" "defaultKey" "admin-write-dsn" "defaultMax" 4 "minMax" 2)
  (dict "name" "auditWrite" "dsnEnv" "ESHU_API_AUDIT_WRITE_DSN" "maxEnv" "ESHU_API_AUDIT_WRITE_MAX_CONNS" "defaultKey" "audit-write-dsn" "defaultMax" 2 "minMax" 2)
-}}
{{- $ownedKeys := dict -}}
{{- $seenSecretKey := dict -}}
{{- $sumMaxConns := 0 -}}
{{- range $spec := $poolSpecs -}}
{{- $secret := include "eshu.extractedApiPoolSecretName" (dict "postgres" $pg "poolName" $spec.name) -}}
{{- if ne $secret "" -}}
{{- $pool := default dict (get $pg $spec.name) -}}
{{- $key := trim (toString (default $spec.defaultKey $pool.key)) -}}
{{- if eq $key "" -}}
{{- fail (printf "extractedApi.postgres.%s.key must not be empty when configured" $spec.name) -}}
{{- end -}}
{{- $pair := printf "%s/%s" $secret $key -}}
{{- if hasKey $seenSecretKey $pair -}}
{{- fail (printf "extractedApi.postgres.%s and %s reference the same Secret key (%s); each cohesive pool must use a distinct login identity" (get $seenSecretKey $pair) $spec.name $pair) -}}
{{- end -}}
{{- $_ := set $seenSecretKey $pair $spec.name -}}
{{- $maxVal := int (default $spec.defaultMax $pool.maxConns) -}}
{{- if or (lt $maxVal $spec.minMax) (gt $maxVal 124) -}}
{{- fail (printf "extractedApi.postgres.%s.maxConns=%d must be between %d and 124" $spec.name $maxVal $spec.minMax) -}}
{{- end -}}
{{- $sumMaxConns = add $sumMaxConns $maxVal -}}
{{- $_ := set $ownedKeys $spec.dsnEnv (printf "extractedApi.postgres.%s" $spec.name) -}}
{{- $_ := set $ownedKeys $spec.maxEnv (printf "extractedApi.postgres.%s" $spec.name) -}}
{{- end -}}
{{- end -}}
{{- if gt $sumMaxConns 124 -}}
{{- fail (printf "sum of configured extractedApi.postgres.*.maxConns (%d) exceeds the 124-connection per-replica primary budget" $sumMaxConns) -}}
{{- end -}}
{{- $gr := default dict $ea.graphRead -}}
{{- if default false $gr.enabled -}}
{{- $effBackend := include "eshu.extractedApiEffectiveGraphBackend" . -}}
{{- if ne $effBackend "neo4j" -}}
{{- fail (printf "extractedApi.graphRead.enabled=true requires effective ESHU_GRAPH_BACKEND=neo4j, got %q (graphread refuses boot on non-neo4j backends)" $effBackend) -}}
{{- end -}}
{{- $grURI := trim (toString (default "" $gr.uri)) -}}
{{- if not (regexMatch `^(bolt|bolt\+s|bolt\+ssc|neo4j|neo4j\+s|neo4j\+ssc)://[^/@\s]+$` $grURI) -}}
{{- fail (printf "extractedApi.graphRead.uri=%q must use a valid Bolt/Neo4j URI scheme with host and no embedded credentials" $grURI) -}}
{{- end -}}
{{- $grDB := trim (toString (default "neo4j" $gr.database)) -}}
{{- if or (eq $grDB "") (eq (lower $grDB) "system") -}}
{{- fail (printf "extractedApi.graphRead.database=%q must be non-empty and must not name the system database" $grDB) -}}
{{- end -}}
{{- $grMax := int (default 4 $gr.maxConns) -}}
{{- if or (lt $grMax 1) (gt $grMax 4) -}}
{{- fail (printf "extractedApi.graphRead.maxConns=%d must be between 1 and 4" $grMax) -}}
{{- end -}}
{{- $grAuth := default dict $gr.auth -}}
{{- if eq (trim (toString (default "" $grAuth.secretName))) "" -}}
{{- fail "extractedApi.graphRead.auth.secretName is required when extractedApi.graphRead.enabled=true" -}}
{{- end -}}
{{- if or (eq (trim (toString (default "username" $grAuth.usernameKey))) "") (eq (trim (toString (default "password" $grAuth.passwordKey))) "") -}}
{{- fail "extractedApi.graphRead.auth.usernameKey and passwordKey must be non-empty when extractedApi.graphRead.enabled=true" -}}
{{- end -}}
{{- range $gk := list "ESHU_API_GRAPH_READ_URI" "ESHU_API_GRAPH_READ_USERNAME" "ESHU_API_GRAPH_READ_PASSWORD" "ESHU_API_GRAPH_READ_DATABASE" "ESHU_API_GRAPH_READ_MAX_CONNS" -}}
{{- $_ := set $ownedKeys $gk "extractedApi.graphRead" -}}
{{- end -}}
{{- end -}}
{{- if default false $ea.unifiedAuth -}}
{{- $_ := set $ownedKeys "ESHU_API_UNIFIED_AUTH" "extractedApi.unifiedAuth" -}}
{{- end -}}
{{- $allowedApiPoolVars := dict
  "ESHU_API_READ_DSN" "ESHU_API_READ_DSN"
  "ESHU_API_READ_MAX_CONNS" "ESHU_API_READ_DSN"
  "ESHU_API_AUTH_WRITE_DSN" "ESHU_API_AUTH_WRITE_DSN"
  "ESHU_API_AUTH_WRITE_MAX_CONNS" "ESHU_API_AUTH_WRITE_DSN"
  "ESHU_API_ADMIN_WRITE_DSN" "ESHU_API_ADMIN_WRITE_DSN"
  "ESHU_API_ADMIN_WRITE_MAX_CONNS" "ESHU_API_ADMIN_WRITE_DSN"
  "ESHU_API_AUDIT_WRITE_DSN" "ESHU_API_AUDIT_WRITE_DSN"
  "ESHU_API_AUDIT_WRITE_MAX_CONNS" "ESHU_API_AUDIT_WRITE_DSN"
  "ESHU_API_GRAPH_READ_MAX_CONNS" "ESHU_API_GRAPH_READ_URI"
-}}
{{- $extraNames := dict -}}
{{- range $entry := $extraEnv -}}
{{- if kindIs "map" $entry -}}
{{- $k := toString (get $entry "name") -}}
{{- $_ := set $extraNames $k true -}}
{{- if regexMatch `^ESHU_API_[A-Z0-9_]+_COMPUTE$` $k -}}
{{- fail (printf "legacy per-lane compute flag %s in extractedApi.extraEnv was removed in eshu-hq/eshu-api#888; remove it" $k) -}}
{{- end -}}
{{- if regexMatch `^ESHU_API_[A-Z0-9_]+_(DSN|MAX_CONNS)$` $k -}}
{{- if not (hasKey $allowedApiPoolVars $k) -}}
{{- fail (printf "legacy per-lane Postgres variable %s in extractedApi.extraEnv was removed in eshu-hq/eshu-api#889; configure cohesive pools under extractedApi.postgres instead" $k) -}}
{{- end -}}
{{- end -}}
{{- if hasKey $ownedKeys $k -}}
{{- fail (printf "%s is owned by %s; remove duplicate from extractedApi.extraEnv" $k (get $ownedKeys $k)) -}}
{{- end -}}
{{- if or (eq $k "ESHU_API_READ_DSN") (eq $k "ESHU_API_AUTH_WRITE_DSN") (eq $k "ESHU_API_ADMIN_WRITE_DSN") (eq $k "ESHU_API_AUDIT_WRITE_DSN") (eq $k "ESHU_API_GRAPH_READ_USERNAME") (eq $k "ESHU_API_GRAPH_READ_PASSWORD") -}}
{{- if hasKey $entry "value" -}}
{{- fail (printf "extractedApi.extraEnv %s must use valueFrom.secretKeyRef, never a literal value" $k) -}}
{{- end -}}
{{- $vf := get $entry "valueFrom" -}}
{{- if not (kindIs "map" $vf) -}}
{{- fail (printf "extractedApi.extraEnv %s must set valueFrom.secretKeyRef" $k) -}}
{{- end -}}
{{- $sk := get $vf "secretKeyRef" -}}
{{- if or (not (kindIs "map" $sk)) (ne (len $vf) 1) -}}
{{- fail (printf "extractedApi.extraEnv %s must set valueFrom.secretKeyRef (non-secret valueFrom sources are not allowed)" $k) -}}
{{- end -}}
{{- $skName := trim (toString (default "" (get $sk "name"))) -}}
{{- $skKey := trim (toString (default "" (get $sk "key"))) -}}
{{- if or (eq $skName "") (eq $skKey "") -}}
{{- fail (printf "extractedApi.extraEnv %s valueFrom.secretKeyRef requires non-empty name and key" $k) -}}
{{- end -}}
{{- if eq (lower (trim (toString (default "" (get $sk "optional"))))) "true" -}}
{{- fail (printf "extractedApi.extraEnv %s secretKeyRef.optional=true is not allowed" $k) -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- range $src := list (dict "label" "env" "m" $globalEnv) (dict "label" "extractedApi.env" "m" $localEnv) -}}
{{- range $k, $_ := $src.m -}}
{{- if regexMatch `^ESHU_API_[A-Z0-9_]+_COMPUTE$` $k -}}
{{- fail (printf "legacy per-lane compute flag %s in %s was removed in eshu-hq/eshu-api#888; remove it" $k $src.label) -}}
{{- end -}}
{{- if regexMatch `^ESHU_API_[A-Z0-9_]+_(DSN|MAX_CONNS)$` $k -}}
{{- if not (hasKey $allowedApiPoolVars $k) -}}
{{- fail (printf "legacy per-lane Postgres variable %s in %s was removed in eshu-hq/eshu-api#889; configure cohesive pools under extractedApi.postgres instead" $k $src.label) -}}
{{- end -}}
{{- if hasSuffix "_DSN" $k -}}
{{- fail (printf "%s must be mounted via extractedApi.postgres (secretKeyRef) or extractedApi.extraEnv, never as a literal value in %s" $k $src.label) -}}
{{- end -}}
{{- end -}}
{{- if or (eq $k "ESHU_API_GRAPH_READ_USERNAME") (eq $k "ESHU_API_GRAPH_READ_PASSWORD") -}}
{{- fail (printf "%s must be mounted via extractedApi.graphRead.auth (secretKeyRef) or extractedApi.extraEnv, never as a literal value in %s" $k $src.label) -}}
{{- end -}}
{{- if hasKey $ownedKeys $k -}}
{{- fail (printf "%s is owned by %s; remove duplicate from %s" $k (get $ownedKeys $k) $src.label) -}}
{{- end -}}
{{- if and (hasPrefix "ESHU_API_" $k) (hasSuffix "_MAX_CONNS" $k) (not (hasKey $ownedKeys $k)) -}}
{{- $needDSN := get $allowedApiPoolVars $k -}}
{{- if not (hasKey $extraNames $needDSN) -}}
{{- fail (printf "%s in %s requires matching %s to be configured (pgpools.LoadConfig refuses *_MAX_CONNS without *_DSN)" $k $src.label $needDSN) -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- range $k, $_ := $extraNames -}}
{{- if and (hasPrefix "ESHU_API_" $k) (hasSuffix "_MAX_CONNS" $k) (not (hasKey $ownedKeys $k)) -}}
{{- $needDSN := get $allowedApiPoolVars $k -}}
{{- if not (or (hasKey $ownedKeys $needDSN) (hasKey $extraNames $needDSN)) -}}
{{- fail (printf "%s in extractedApi.extraEnv requires matching %s to be configured (pgpools.LoadConfig refuses *_MAX_CONNS without *_DSN)" $k $needDSN) -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- if and (not (default false $gr.enabled)) (or (hasKey $globalEnv "ESHU_API_GRAPH_READ_URI") (hasKey $localEnv "ESHU_API_GRAPH_READ_URI") (hasKey $extraNames "ESHU_API_GRAPH_READ_URI")) -}}
{{- $effBackend := include "eshu.extractedApiEffectiveGraphBackend" . -}}
{{- if ne $effBackend "neo4j" -}}
{{- fail (printf "ESHU_API_GRAPH_READ_URI requires effective ESHU_GRAPH_BACKEND=neo4j, got %q" $effBackend) -}}
{{- end -}}
{{- end -}}
{{- if default false $ea.unifiedAuth -}}
{{- $hasAuth := eq (include "eshu.extractedApiHasPoolEnv" (dict "root" . "poolName" "authWrite" "dsnEnv" "ESHU_API_AUTH_WRITE_DSN")) "true" -}}
{{- if not $hasAuth -}}
{{- fail "extractedApi.unifiedAuth=true requires the authWrite Postgres pool (ESHU_API_AUTH_WRITE_DSN) to be configured" -}}
{{- end -}}
{{- end -}}
{{- $hasAdminWrite := eq (include "eshu.extractedApiHasPoolEnv" (dict "root" . "poolName" "adminWrite" "dsnEnv" "ESHU_API_ADMIN_WRITE_DSN")) "true" -}}
{{- if and $hasAdminWrite (lt (int $ea.drain.budgetSeconds) 387) -}}
{{- fail (printf "extractedApi.drain.budgetSeconds=%d is below the 387s floor required when ESHU_API_ADMIN_WRITE_DSN is configured (10s read + 375s long admin write + 2s finalize); set extractedApi.drain.budgetSeconds >= 390" (int $ea.drain.budgetSeconds)) -}}
{{- end -}}
{{- $_ := include "eshu.extractedApiTerminationGracePeriodSeconds" . -}}
{{- end -}}
{{- end -}}
