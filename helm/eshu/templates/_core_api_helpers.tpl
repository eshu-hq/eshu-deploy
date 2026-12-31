{{/*
Core API and CommitClaimFacts helpers and validation (Refs eshu-hq/eshu#13260,
eshu-hq/eshu#13520, eshu-hq/eshu-deploy#88).

On core v0.1.1+ (api.enabled=false default), standalone eshu-api (extractedApi)
serves /api/* and owns auth/session lifecycle, while eshu-ingester hosts the
optional :8089 CommitClaimFacts listener configured via api.commitListener.
When api.enabled=true on legacy pre-0.1.1 images with api.headless=true,
Deployment/<release>-api runs /usr/local/bin/eshu-core-api with Postgres +
telemetry only and optional :8089 CommitClaimFacts intake.
*/}}
{{- define "eshu.coreApiCommitServiceName" -}}
{{- printf "%s-api-commit" (include "eshu.fullname" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "eshu.coreApiListenAddr" -}}
{{- $bind := default "0.0.0.0" .Values.api.bindAddress -}}
{{- $port := int (default 8080 .Values.api.port) -}}
{{- if eq $bind "0.0.0.0" -}}
{{- printf ":%d" $port -}}
{{- else -}}
{{- printf "%s:%d" $bind $port -}}
{{- end -}}
{{- end -}}

{{/* Postgres-only connection tuning for headless core-api (omits all Neo4j vars). */}}
{{- define "eshu.renderCoreApiPostgresTuningEnv" -}}
{{- with . -}}
{{- with .postgres -}}
{{- with .maxOpenConns }}
- name: ESHU_POSTGRES_MAX_OPEN_CONNS
  value: {{ . | quote }}
{{- end }}
{{- with .maxIdleConns }}
- name: ESHU_POSTGRES_MAX_IDLE_CONNS
  value: {{ . | quote }}
{{- end }}
{{- with .connMaxLifetime }}
- name: ESHU_POSTGRES_CONN_MAX_LIFETIME
  value: {{ . | quote }}
{{- end }}
{{- with .connMaxIdleTime }}
- name: ESHU_POSTGRES_CONN_MAX_IDLE_TIME
  value: {{ . | quote }}
{{- end }}
{{- with .pingTimeout }}
- name: ESHU_POSTGRES_PING_TIMEOUT
  value: {{ . | quote }}
{{- end }}
{{- end -}}
{{- end -}}
{{- end -}}

{{- define "eshu.renderCoreApiCommitEnv" -}}
{{- $cl := default dict .Values.api.commitListener -}}
{{- if $cl.enabled }}
- name: ESHU_COMMIT_LISTEN
  value: {{ $cl.listenAddr | quote }}
- name: ESHU_COMMIT_MANIFEST_PATH
  value: {{ $cl.manifestPath | quote }}
{{- with $cl.grantsPath }}
- name: ESHU_COMMIT_GRANTS_PATH
  value: {{ . | quote }}
{{- end }}
- name: ESHU_COMMIT_CLAIM_PLANE_URL
  value: {{ $cl.claimPlaneURL | quote }}
- name: ESHU_COMMIT_SOURCE_SYSTEM
  value: {{ $cl.sourceSystem | quote }}
- name: ESHU_COMMIT_SCOPE_KIND
  value: {{ $cl.scopeKind | quote }}
- name: ESHU_COMMIT_INSTANCE_ID
  value: {{ $cl.instanceID | quote }}
{{- end }}
{{- end -}}

{{- define "eshu.validate.coreApi" -}}
{{- $cl := default dict .Values.api.commitListener -}}
{{- if $cl.enabled -}}
{{- if and .Values.api.enabled (not .Values.api.headless) -}}
{{- fail "api.commitListener.enabled=true requires api.headless=true when api.enabled=true" -}}
{{- end -}}
{{- if and (not .Values.api.enabled) (not .Values.repoSync.enabled) -}}
{{- fail "api.commitListener.enabled=true with api.enabled=false requires repoSync.enabled=true (eshu-ingester hosts the :8089 CommitClaimFacts listener on v0.1.1+)" -}}
{{- end -}}
{{- $listen := trim (toString (default "" $cl.listenAddr)) -}}
{{- if eq $listen "" -}}
{{- fail "api.commitListener.listenAddr is required when api.commitListener.enabled=true" -}}
{{- end -}}
{{- $ipv4Pattern := `^((25[0-5]|2[0-4][0-9]|1[0-9]{2}|[1-9]?[0-9])\.){3}(25[0-5]|2[0-4][0-9]|1[0-9]{2}|[1-9]?[0-9]):[0-9]{1,5}$` -}}
{{- $emptyHostPattern := `^:[0-9]{1,5}$` -}}
{{- $ipv6Pattern := `^\[[0-9a-fA-F:]+\]:[0-9]{1,5}$` -}}
{{- if not (or (regexMatch $emptyHostPattern $listen) (regexMatch $ipv4Pattern $listen) (regexMatch $ipv6Pattern $listen)) -}}
{{- fail (printf "api.commitListener.listenAddr=%q must be an empty host or literal IP with port (hostnames are refused by commit listener)" $listen) -}}
{{- end -}}
{{- $portStr := regexFind `[0-9]+$` $listen -}}
{{- $listenPort := int $portStr -}}
{{- if or (lt $listenPort 1) (gt $listenPort 65535) -}}
{{- fail (printf "api.commitListener.listenAddr=%q port must be between 1 and 65535" $listen) -}}
{{- end -}}
{{- $requiredFields := list (dict "field" "manifestPath" "env" "ESHU_COMMIT_MANIFEST_PATH") (dict "field" "claimPlaneURL" "env" "ESHU_COMMIT_CLAIM_PLANE_URL") (dict "field" "sourceSystem" "env" "ESHU_COMMIT_SOURCE_SYSTEM") (dict "field" "scopeKind" "env" "ESHU_COMMIT_SCOPE_KIND") (dict "field" "instanceID" "env" "ESHU_COMMIT_INSTANCE_ID") -}}
{{- range $item := $requiredFields -}}
{{- if eq (trim (toString (default "" (get $cl $item.field)))) "" -}}
{{- fail (printf "api.commitListener.%s (%s) is required when api.commitListener.enabled=true" $item.field $item.env) -}}
{{- end -}}
{{- end -}}
{{- $claimURL := trim (toString $cl.claimPlaneURL) -}}
{{- if not (regexMatch `^https?://(\[[0-9a-fA-F:]+\]|[^/@?#\s:]+)(:[0-9]{1,5})?/?$` $claimURL) -}}
{{- fail (printf "api.commitListener.claimPlaneURL=%q must be a bare http or https base URL with host and no user, path, query, or fragment" $claimURL) -}}
{{- end -}}
{{- $commitKeys := list "ESHU_COMMIT_LISTEN" "ESHU_COMMIT_MANIFEST_PATH" "ESHU_COMMIT_GRANTS_PATH" "ESHU_COMMIT_CLAIM_PLANE_URL" "ESHU_COMMIT_SOURCE_SYSTEM" "ESHU_COMMIT_SCOPE_KIND" "ESHU_COMMIT_INSTANCE_ID" -}}
{{- $globalEnv := default dict .Values.env -}}
{{- $apiEnv := default dict .Values.api.env -}}
{{- $ingesterEnv := default dict .Values.ingester.env -}}
{{- $apiExtraEnv := default list .Values.api.extraEnv -}}
{{- range $k := $commitKeys -}}
{{- if or (hasKey $globalEnv $k) (and $.Values.api.enabled (hasKey $apiEnv $k)) (and (not $.Values.api.enabled) (hasKey $ingesterEnv $k)) -}}
{{- fail (printf "%s is owned by api.commitListener; remove it from env, api.env, and ingester.env" $k) -}}
{{- end -}}
{{- if $.Values.api.enabled -}}
{{- range $entry := $apiExtraEnv -}}
{{- if and (kindIs "map" $entry) (eq (toString (get $entry "name")) $k) -}}
{{- fail (printf "%s is owned by api.commitListener; remove it from api.extraEnv" $k) -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- end -}}
