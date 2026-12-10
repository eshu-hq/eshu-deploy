{{/*
SSM host inventory freshness bounds (Refs eshu-hq/eshu-deploy#80,
eshu-hq/eshu#12453).

Core API, MCP server, and all resolution-engine workloads (single Deployment,
per-lane worker Deployments, and singleton maintenance Deployment) require three
positive Go duration env vars:
  - ESHU_SSM_HOST_MAX_CAPTURE_AGE
  - ESHU_SSM_HOST_MAX_CROSS_TYPE_SKEW
  - ESHU_SSM_HOST_MAX_PLATFORM_OBSERVATION_AGE

Core fails closed if any value is non-positive or if maxCrossTypeSkew >
maxCaptureAge. These helpers render the three env vars consistently and enforce
positive duration syntax, the cross-field skew <= capture-age invariant, and
chart ownership (forbidding duplicate/override entries in raw env/extraEnv
blocks), including under --skip-schema-validation and --reuse-values upgrades.
*/}}
{{- define "eshu.renderSSMHostInventoryEnv" -}}
{{- $cfg := default (dict) .Values.ssmHostInventory -}}
- name: ESHU_SSM_HOST_MAX_CAPTURE_AGE
  value: {{ get $cfg "maxCaptureAge" | quote }}
- name: ESHU_SSM_HOST_MAX_CROSS_TYPE_SKEW
  value: {{ get $cfg "maxCrossTypeSkew" | quote }}
- name: ESHU_SSM_HOST_MAX_PLATFORM_OBSERVATION_AGE
  value: {{ get $cfg "maxPlatformObservationAge" | quote }}
{{- end -}}

{{- define "eshu.parsePositiveGoDurationNanos" -}}
{{- $field := .field -}}
{{- $raw := .value -}}
{{- if kindIs "invalid" $raw -}}
{{- fail (printf "ssmHostInventory.%s is required and must be a positive Go duration" $field) -}}
{{- end -}}
{{- if not (kindIs "string" $raw) -}}
{{- fail (printf "ssmHostInventory.%s must be a positive Go duration string, got %T" $field $raw) -}}
{{- end -}}
{{- $pattern := `^((0+(\.0+)?|\.0+)(ns|us|µs|μs|ms|s|m|h))*((0*[1-9][0-9]*(\.[0-9]*)?|0*\.0*[1-9][0-9]*)(ns|us|µs|μs|ms|s|m|h))(([0-9]+(\.[0-9]*)?|\.[0-9]+)(ns|us|µs|μs|ms|s|m|h))*$` -}}
{{- if not (regexMatch $pattern $raw) -}}
{{- fail (printf "ssmHostInventory.%s=%q must be a positive Go duration (e.g. \"24h\", \"1h\", \"90m\")" $field $raw) -}}
{{- end -}}
{{- $unitMultipliers := dict "ns" (int64 1) "us" (int64 1000) "µs" (int64 1000) "μs" (int64 1000) "ms" (int64 1000000) "s" (int64 1000000000) "m" (int64 60000000000) "h" (int64 3600000000000) -}}
{{- $total := int64 0 -}}
{{- range $part := regexFindAll `([0-9]+(\.[0-9]*)?|\.[0-9]+)(ns|us|µs|μs|ms|s|m|h)` $raw -1 -}}
{{- $unit := regexFind `(ns|us|µs|μs|ms|s|m|h)$` $part -}}
{{- $mult := get $unitMultipliers $unit | int64 -}}
{{- $num := trimSuffix $unit $part -}}
{{- $intStr := $num -}}
{{- $fracStr := "" -}}
{{- if contains "." $num -}}
{{- $pieces := splitList "." $num -}}
{{- $intStr = index $pieces 0 -}}
{{- $fracStr = index $pieces 1 -}}
{{- end -}}
{{- $intStr = regexReplaceAll `^0+` $intStr "" | default "0" -}}
{{- $partNanos := mul (int64 $intStr) $mult -}}
{{- if ne $fracStr "" -}}
{{- $fracVal := float64 (printf "0.%s" $fracStr) -}}
{{- $partNanos = add $partNanos (int64 (mulf $fracVal (float64 $mult))) -}}
{{- end -}}
{{- $total = add $total $partNanos -}}
{{- end -}}
{{- if le $total (int64 0) -}}
{{- fail (printf "ssmHostInventory.%s=%q must be a positive Go duration" $field $raw) -}}
{{- end -}}
{{- $total -}}
{{- end -}}

{{- define "eshu.validate.ssmHostInventory" -}}
{{- if or (not (hasKey .Values "ssmHostInventory")) (kindIs "invalid" .Values.ssmHostInventory) -}}
{{- fail "ssmHostInventory is required; when upgrading with --reuse-values from <= 0.0.3-pre-release-52, pass --reset-then-reuse-values or set ssmHostInventory.{maxCaptureAge,maxCrossTypeSkew,maxPlatformObservationAge}" -}}
{{- end -}}
{{- if not (kindIs "map" .Values.ssmHostInventory) -}}
{{- fail "ssmHostInventory must be a mapping with maxCaptureAge, maxCrossTypeSkew, and maxPlatformObservationAge" -}}
{{- end -}}
{{- $cfg := default (dict) .Values.ssmHostInventory -}}
{{- $captureAgeNanos := include "eshu.parsePositiveGoDurationNanos" (dict "field" "maxCaptureAge" "value" (get $cfg "maxCaptureAge")) | int64 -}}
{{- $crossTypeSkewNanos := include "eshu.parsePositiveGoDurationNanos" (dict "field" "maxCrossTypeSkew" "value" (get $cfg "maxCrossTypeSkew")) | int64 -}}
{{- $_ := include "eshu.parsePositiveGoDurationNanos" (dict "field" "maxPlatformObservationAge" "value" (get $cfg "maxPlatformObservationAge")) -}}
{{- if gt $crossTypeSkewNanos $captureAgeNanos -}}
{{- fail (printf "ssmHostInventory.maxCrossTypeSkew (%s) must not exceed ssmHostInventory.maxCaptureAge (%s)" (get $cfg "maxCrossTypeSkew") (get $cfg "maxCaptureAge")) -}}
{{- end -}}
{{- $ssmKeys := list "ESHU_SSM_HOST_MAX_CAPTURE_AGE" "ESHU_SSM_HOST_MAX_CROSS_TYPE_SKEW" "ESHU_SSM_HOST_MAX_PLATFORM_OBSERVATION_AGE" -}}
{{- $globalEnv := default (dict) .Values.env -}}
{{- $api := default (dict) .Values.api -}}
{{- $apiEnv := default (dict) $api.env -}}
{{- $apiExtraEnv := default (list) $api.extraEnv -}}
{{- $mcp := default (dict) .Values.mcpServer -}}
{{- $mcpEnv := default (dict) $mcp.env -}}
{{- $mcpExtraEnv := default (list) $mcp.extraEnv -}}
{{- $re := default (dict) .Values.resolutionEngine -}}
{{- $reEnv := default (dict) $re.env -}}
{{- $lanes := default (list) $re.lanes -}}
{{- $maintenance := default (dict) $re.maintenance -}}
{{- $maintenanceEnv := default (dict) $maintenance.env -}}
{{- range $key := $ssmKeys -}}
{{- if hasKey $globalEnv $key -}}
{{- fail (printf "%s is owned by ssmHostInventory; remove it from env" $key) -}}
{{- end -}}
{{- if hasKey $apiEnv $key -}}
{{- fail (printf "%s is owned by ssmHostInventory; remove it from api.env" $key) -}}
{{- end -}}
{{- range $entry := $apiExtraEnv -}}
{{- if and (kindIs "map" $entry) (eq (toString (get $entry "name")) $key) -}}
{{- fail (printf "%s is owned by ssmHostInventory; remove it from api.extraEnv" $key) -}}
{{- end -}}
{{- end -}}
{{- if hasKey $mcpEnv $key -}}
{{- fail (printf "%s is owned by ssmHostInventory; remove it from mcpServer.env" $key) -}}
{{- end -}}
{{- range $entry := $mcpExtraEnv -}}
{{- if and (kindIs "map" $entry) (eq (toString (get $entry "name")) $key) -}}
{{- fail (printf "%s is owned by ssmHostInventory; remove it from mcpServer.extraEnv" $key) -}}
{{- end -}}
{{- end -}}
{{- if hasKey $reEnv $key -}}
{{- fail (printf "%s is owned by ssmHostInventory; remove it from resolutionEngine.env" $key) -}}
{{- end -}}
{{- if hasKey $maintenanceEnv $key -}}
{{- fail (printf "%s is owned by ssmHostInventory; remove it from resolutionEngine.maintenance.env" $key) -}}
{{- end -}}
{{- range $lane := $lanes -}}
{{- $laneEnv := default (dict) $lane.env -}}
{{- if hasKey $laneEnv $key -}}
{{- fail (printf "%s is owned by ssmHostInventory; remove it from resolutionEngine.lanes[%q].env" $key $lane.name) -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- end -}}
