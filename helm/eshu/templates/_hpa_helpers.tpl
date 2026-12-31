{{- define "eshu.hpa.enabled" -}}
{{- $base := default dict .base -}}
{{- $override := default dict .override -}}
{{- $enabled := default false $base.enabled -}}
{{- if and (hasKey $override "enabled") (not (kindIs "invalid" $override.enabled)) -}}
{{- $enabled = $override.enabled -}}
{{- end -}}
{{- if $enabled -}}true{{- end -}}
{{- end -}}

{{- define "eshu.hpa.validateOne" -}}
{{- $base := default dict .base -}}
{{- $override := default dict .override -}}
{{- $path := .path -}}
{{- if include "eshu.hpa.enabled" (dict "base" $base "override" $override) -}}
{{- $min := default 1 $base.minReplicas -}}
{{- if and (hasKey $override "minReplicas") (not (kindIs "invalid" $override.minReplicas)) -}}
{{- $min = $override.minReplicas -}}
{{- end -}}
{{- $max := default 1 $base.maxReplicas -}}
{{- if and (hasKey $override "maxReplicas") (not (kindIs "invalid" $override.maxReplicas)) -}}
{{- $max = $override.maxReplicas -}}
{{- end -}}
{{- if lt (int $min) 1 -}}
{{- fail (printf "%s.minReplicas (%d) must be >= 1" $path (int $min)) -}}
{{- end -}}
{{- if lt (int $max) (int $min) -}}
{{- fail (printf "%s.maxReplicas (%d) must be >= %s.minReplicas (%d)" $path (int $max) $path (int $min)) -}}
{{- end -}}
{{- $cpu := get $base "targetCPUUtilizationPercentage" -}}
{{- if hasKey $override "targetCPUUtilizationPercentage" -}}
{{- $cpu = get $override "targetCPUUtilizationPercentage" -}}
{{- end -}}
{{- $mem := get $base "targetMemoryUtilizationPercentage" -}}
{{- if hasKey $override "targetMemoryUtilizationPercentage" -}}
{{- $mem = get $override "targetMemoryUtilizationPercentage" -}}
{{- end -}}
{{- $hasCPU := and (not (kindIs "invalid" $cpu)) (ne (toString $cpu) "") -}}
{{- $hasMem := and (not (kindIs "invalid" $mem)) (ne (toString $mem) "") -}}
{{- if not (or $hasCPU $hasMem) -}}
{{- fail (printf "%s requires at least one of targetCPUUtilizationPercentage or targetMemoryUtilizationPercentage when enabled=true" $path) -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{- define "eshu.validate.autoscaling" -}}
{{- if .Values.extractedApi.enabled -}}
{{- include "eshu.hpa.validateOne" (dict "path" "extractedApi.autoscaling" "base" .Values.extractedApi.autoscaling) -}}
{{- end -}}
{{- if .Values.mcpServer.enabled -}}
{{- include "eshu.hpa.validateOne" (dict "path" "mcpServer.autoscaling" "base" .Values.mcpServer.autoscaling) -}}
{{- end -}}
{{- if .Values.resolutionEngine.enabled -}}
{{- $lanes := default (list) .Values.resolutionEngine.lanes -}}
{{- if eq (len $lanes) 0 -}}
{{- include "eshu.hpa.validateOne" (dict "path" "resolutionEngine.autoscaling" "base" .Values.resolutionEngine.autoscaling) -}}
{{- else -}}
{{- range $lane := $lanes -}}
{{- include "eshu.hpa.validateOne" (dict "path" (printf "resolutionEngine.lanes[%s].autoscaling" $lane.name) "base" $.Values.resolutionEngine.autoscaling "override" (default dict $lane.autoscaling)) -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{- define "eshu.hpa.render" -}}
{{- $root := .root -}}
{{- $base := default dict .base -}}
{{- $override := default dict .override -}}
{{- if include "eshu.hpa.enabled" (dict "base" $base "override" $override) -}}
{{- $min := int (default 1 $base.minReplicas) -}}
{{- if and (hasKey $override "minReplicas") (not (kindIs "invalid" $override.minReplicas)) -}}
{{- $min = int $override.minReplicas -}}
{{- end -}}
{{- $max := int (default 1 $base.maxReplicas) -}}
{{- if and (hasKey $override "maxReplicas") (not (kindIs "invalid" $override.maxReplicas)) -}}
{{- $max = int $override.maxReplicas -}}
{{- end -}}
{{- $cpu := get $base "targetCPUUtilizationPercentage" -}}
{{- if hasKey $override "targetCPUUtilizationPercentage" -}}
{{- $cpu = get $override "targetCPUUtilizationPercentage" -}}
{{- end -}}
{{- $mem := get $base "targetMemoryUtilizationPercentage" -}}
{{- if hasKey $override "targetMemoryUtilizationPercentage" -}}
{{- $mem = get $override "targetMemoryUtilizationPercentage" -}}
{{- end -}}
{{- $annotations := dict -}}
{{- range $k, $v := (default dict $base.annotations) -}}
{{- $_ := set $annotations $k $v -}}
{{- end -}}
{{- range $k, $v := (default dict $override.annotations) -}}
{{- $_ := set $annotations $k $v -}}
{{- end -}}
{{- $behavior := default dict $base.behavior -}}
{{- if hasKey $override "behavior" -}}
{{- $behavior = default dict $override.behavior -}}
{{- end }}
---
apiVersion: autoscaling/v2
kind: HorizontalPodAutoscaler
metadata:
  name: {{ .name }}
  labels:
    {{- include "eshu.labels" $root | nindent 4 }}
    app.kubernetes.io/component: {{ .component }}
    {{- if .laneName }}
    eshu.io/reducer-lane: {{ .laneName | quote }}
    {{- end }}
  {{- if gt (len $annotations) 0 }}
  annotations:
    {{- toYaml $annotations | nindent 4 }}
  {{- end }}
spec:
  scaleTargetRef:
    apiVersion: apps/v1
    kind: Deployment
    name: {{ .name }}
  minReplicas: {{ $min }}
  maxReplicas: {{ $max }}
  metrics:
    {{- if and (not (kindIs "invalid" $cpu)) (ne (toString $cpu) "") }}
    - type: Resource
      resource:
        name: cpu
        target:
          type: Utilization
          averageUtilization: {{ int $cpu }}
    {{- end }}
    {{- if and (not (kindIs "invalid" $mem)) (ne (toString $mem) "") }}
    - type: Resource
      resource:
        name: memory
        target:
          type: Utilization
          averageUtilization: {{ int $mem }}
    {{- end }}
  {{- if gt (len $behavior) 0 }}
  behavior:
    {{- toYaml $behavior | nindent 4 }}
  {{- end }}
{{- end -}}
{{- end -}}
