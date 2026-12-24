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
{{- $cfg := dict -}}
{{- if kindIs "map" .Values.ssmHostInventory -}}
{{- $cfg = .Values.ssmHostInventory -}}
{{- end -}}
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
{{- $maxInt64 := int64 9223372036854775807 -}}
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
{{- if or (gt (len $intStr) 19) (ne (toString (int64 $intStr)) $intStr) -}}
{{- fail (printf "ssmHostInventory.%s=%q overflows Go time.Duration (int64 nanoseconds)" $field $raw) -}}
{{- end -}}
{{- $intVal := int64 $intStr -}}
{{- if gt $intVal (div $maxInt64 $mult) -}}
{{- fail (printf "ssmHostInventory.%s=%q overflows Go time.Duration (int64 nanoseconds)" $field $raw) -}}
{{- end -}}
{{- $intNanos := mul $intVal $mult -}}
{{- $fracNanos := int64 0 -}}
{{- if ne $fracStr "" -}}
{{- $fracLen := len $fracStr -}}
{{- range $idx := untilStep (int (sub $fracLen 1)) -1 -1 -}}
{{- $digit := int64 (substr $idx (int (add $idx 1)) $fracStr) -}}
{{- $fracNanos = div (add (mul $digit $mult) $fracNanos) (int64 10) -}}
{{- end -}}
{{- end -}}
{{- if gt $fracNanos (sub $maxInt64 $intNanos) -}}
{{- fail (printf "ssmHostInventory.%s=%q overflows Go time.Duration (int64 nanoseconds)" $field $raw) -}}
{{- end -}}
{{- $partNanos := add $intNanos $fracNanos -}}
{{- if gt $partNanos (sub $maxInt64 $total) -}}
{{- fail (printf "ssmHostInventory.%s=%q overflows Go time.Duration (int64 nanoseconds)" $field $raw) -}}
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
{{- $ea := default (dict) .Values.extractedApi -}}
{{- $eaEnv := default (dict) $ea.env -}}
{{- $eaExtraEnv := default (list) $ea.extraEnv -}}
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
{{- if hasKey $eaEnv $key -}}
{{- fail (printf "%s is owned by ssmHostInventory; remove it from extractedApi.env" $key) -}}
{{- end -}}
{{- range $entry := $eaExtraEnv -}}
{{- if and (kindIs "map" $entry) (eq (toString (get $entry "name")) $key) -}}
{{- fail (printf "%s is owned by ssmHostInventory; remove it from extractedApi.extraEnv" $key) -}}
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
