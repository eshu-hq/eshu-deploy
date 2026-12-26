{{- define "eshu.renderLokiCollectorEnv" -}}
- name: ESHU_COLLECTOR_INSTANCES_JSON
  value: {{ required "lokiCollector.collectorInstances must contain at least one instance when lokiCollector.enabled=true" .Values.lokiCollector.collectorInstances | toJson | quote }}
- name: ESHU_LOKI_COLLECTOR_INSTANCE_ID
  value: {{ .Values.lokiCollector.instanceId | quote }}
- name: ESHU_LOKI_COLLECTOR_OWNER_ID
  valueFrom:
    fieldRef:
      fieldPath: metadata.name
- name: ESHU_LOKI_COLLECTOR_POLL_INTERVAL
  value: {{ .Values.lokiCollector.pollInterval | quote }}
{{- with .Values.lokiCollector.claimLeaseTTL }}
- name: ESHU_LOKI_COLLECTOR_CLAIM_LEASE_TTL
  value: {{ . | quote }}
{{- end }}
{{- with .Values.lokiCollector.heartbeatInterval }}
- name: ESHU_LOKI_COLLECTOR_HEARTBEAT_INTERVAL
  value: {{ . | quote }}
{{- end }}
{{- with .Values.lokiCollector.extraEnv }}
{{ toYaml . }}
{{- end }}
{{- end -}}

{{- define "eshu.renderTempoCollectorEnv" -}}
- name: ESHU_COLLECTOR_INSTANCES_JSON
  value: {{ required "tempoCollector.collectorInstances must contain at least one instance when tempoCollector.enabled=true" .Values.tempoCollector.collectorInstances | toJson | quote }}
- name: ESHU_TEMPO_COLLECTOR_INSTANCE_ID
  value: {{ .Values.tempoCollector.instanceId | quote }}
- name: ESHU_TEMPO_COLLECTOR_OWNER_ID
  valueFrom:
    fieldRef:
      fieldPath: metadata.name
- name: ESHU_TEMPO_COLLECTOR_POLL_INTERVAL
  value: {{ .Values.tempoCollector.pollInterval | quote }}
{{- with .Values.tempoCollector.claimLeaseTTL }}
- name: ESHU_TEMPO_COLLECTOR_CLAIM_LEASE_TTL
  value: {{ . | quote }}
{{- end }}
{{- with .Values.tempoCollector.heartbeatInterval }}
- name: ESHU_TEMPO_COLLECTOR_HEARTBEAT_INTERVAL
  value: {{ . | quote }}
{{- end }}
{{- with .Values.tempoCollector.extraEnv }}
{{ toYaml . }}
{{- end }}
{{- end -}}

{{- define "eshu.renderVulnerabilityIntelligenceCollectorEnv" -}}
- name: ESHU_COLLECTOR_INSTANCES_JSON
  value: {{ required "vulnerabilityIntelligenceCollector.collectorInstances must contain at least one instance when vulnerabilityIntelligenceCollector.enabled=true" .Values.vulnerabilityIntelligenceCollector.collectorInstances | toJson | quote }}
- name: ESHU_VULNERABILITY_INTELLIGENCE_COLLECTOR_INSTANCE_ID
  value: {{ .Values.vulnerabilityIntelligenceCollector.instanceId | quote }}
- name: ESHU_VULNERABILITY_INTELLIGENCE_COLLECTOR_OWNER_ID
  valueFrom:
    fieldRef:
      fieldPath: metadata.name
- name: ESHU_VULNERABILITY_INTELLIGENCE_POLL_INTERVAL
  value: {{ .Values.vulnerabilityIntelligenceCollector.pollInterval | quote }}
{{- with .Values.vulnerabilityIntelligenceCollector.claimLeaseTTL }}
- name: ESHU_VULNERABILITY_INTELLIGENCE_CLAIM_LEASE_TTL
  value: {{ . | quote }}
{{- end }}
{{- with .Values.vulnerabilityIntelligenceCollector.heartbeatInterval }}
- name: ESHU_VULNERABILITY_INTELLIGENCE_HEARTBEAT_INTERVAL
  value: {{ . | quote }}
{{- end }}
{{- with .Values.vulnerabilityIntelligenceCollector.extraEnv }}
{{ toYaml . }}
{{- end }}
{{- end -}}
