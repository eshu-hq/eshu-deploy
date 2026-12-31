{{- define "eshu.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "eshu.fullname" -}}
{{- if .Values.fullnameOverride -}}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- $name := default .Chart.Name .Values.nameOverride -}}
{{- if contains $name .Release.Name -}}
{{- .Release.Name | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- printf "%s-%s" .Release.Name $name | trunc 63 | trimSuffix "-" -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{- define "eshu.labels" -}}
helm.sh/chart: {{ include "eshu.name" . }}-{{ .Chart.Version | replace "+" "_" }}
app.kubernetes.io/name: {{ include "eshu.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end -}}

{{- define "eshu.selectorLabels" -}}
app.kubernetes.io/name: {{ include "eshu.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end -}}

{{- define "eshu.apiFullname" -}}
{{- printf "%s-api" (include "eshu.fullname" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "eshu.mcpServerFullname" -}}
{{- printf "%s-mcp-server" (include "eshu.fullname" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "eshu.mcpServerCoreBaseURL" -}}
{{- $override := trim (toString (default "" .Values.mcpServer.coreBaseURL)) -}}
{{- if ne $override "" -}}
{{- $override -}}
{{- else if .Values.extractedApi.enabled -}}
{{- printf "http://%s:%d" (include "eshu.extractedApiFullname" .) (int .Values.extractedApi.port) -}}
{{- end -}}
{{- end -}}

{{- define "eshu.extractedApiFullname" -}}
{{- printf "%s-extracted-api" (include "eshu.fullname" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "eshu.coreImage" -}}
{{- $img := .Values.image -}}
{{- $digest := trim (toString (default "" $img.digest)) -}}
{{- if ne $digest "" -}}
{{- printf "%s@%s" $img.repository $digest -}}
{{- else -}}
{{- $tag := default .Chart.AppVersion $img.tag -}}
{{- printf "%s:%s" $img.repository $tag -}}
{{- end -}}
{{- end -}}

{{- define "eshu.schemaBootstrapPrecheckImage" -}}
{{- $img := .Values.schemaBootstrap.precheckImage -}}
{{- $digest := trim (toString (default "" $img.digest)) -}}
{{- if ne $digest "" -}}
{{- printf "%s@%s" $img.repository $digest -}}
{{- else -}}
{{- printf "%s:%s" $img.repository $img.tag -}}
{{- end -}}
{{- end -}}

{{- define "eshu.imagePullSecrets" -}}
{{- with .Values.imagePullSecrets }}
imagePullSecrets:
  {{- toYaml . | nindent 2 }}
{{- end }}
{{- end -}}

{{- define "eshu.extractedApiImage" -}}
{{- $image := .Values.extractedApi.image -}}
{{- printf "%s:%s" $image.repository $image.tag -}}
{{- with $image.digest }}@{{ . }}{{- end -}}
{{- end -}}

{{- define "eshu.ingesterFullname" -}}
{{- printf "%s-ingester" (include "eshu.fullname" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "eshu.ingesterGitSatelliteImage" -}}
{{- $gs := default dict .Values.ingester.gitSatellite -}}
{{- $image := default dict $gs.image -}}
{{- printf "%s:%s" (trim (default "" $image.repository)) (trim (default "" $image.tag)) -}}
{{- with (trim (default "" $image.digest)) }}@{{ . }}{{- end -}}
{{- end -}}

{{- define "eshu.ingesterGitSatelliteImageRef" -}}
{{- $gs := default dict .Values.ingester.gitSatellite -}}
{{- $image := default dict $gs.image -}}
{{- printf "%s@%s" (trim (default "" $image.repository)) (trim (default "" $image.digest)) -}}
{{- end -}}

{{- define "eshu.ingesterGitSatelliteDestDir" -}}
{{- $gs := default dict .Values.ingester.gitSatellite -}}
{{- $binaryPath := trim (default "" $gs.binaryPath) -}}
{{- if ne $binaryPath "" -}}
{{- dir $binaryPath -}}
{{- else -}}
/data/.eshu/collector-git
{{- end -}}
{{- end -}}

{{- define "eshu.resolutionEngineFullname" -}}
{{- printf "%s-resolution-engine" (include "eshu.fullname" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "eshu.resolutionEngineLaneFullname" -}}
{{- printf "%s-resolution-engine-%s" (include "eshu.fullname" .root) .lane.name | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "eshu.resolutionEngineMaintenanceFullname" -}}
{{- printf "%s-resolution-engine-maintenance" (include "eshu.fullname" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "eshu.workflowCoordinatorFullname" -}}
{{- printf "%s-workflow-coordinator" (include "eshu.fullname" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "eshu.schemaBootstrapFullname" -}}
{{- printf "%s-schema-bootstrap" (include "eshu.fullname" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "eshu.vulnerabilityIntelligenceCollectorFullname" -}}
{{- printf "%s-vulnerability-intelligence-collector" (include "eshu.fullname" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "eshu.apiMetricsServiceName" -}}
{{- printf "%s-api-metrics" (include "eshu.fullname" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "eshu.mcpServerMetricsServiceName" -}}
{{- printf "%s-mcp-server-metrics" (include "eshu.fullname" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "eshu.ingesterMetricsServiceName" -}}
{{- printf "%s-ingester-metrics" (include "eshu.fullname" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "eshu.resolutionEngineMetricsServiceName" -}}
{{- printf "%s-resolution-engine-metrics" (include "eshu.fullname" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "eshu.resolutionEngineLaneMetricsServiceName" -}}
{{- printf "%s-resolution-engine-%s-metrics" (include "eshu.fullname" .root) .lane.name | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "eshu.resolutionEngineMaintenanceMetricsServiceName" -}}
{{- printf "%s-resolution-engine-maintenance-metrics" (include "eshu.fullname" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "eshu.workflowCoordinatorMetricsServiceName" -}}
{{- printf "%s-workflow-coordinator-metrics" (include "eshu.fullname" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "eshu.vulnerabilityIntelligenceCollectorMetricsServiceName" -}}
{{- printf "%s-vulnerability-intelligence-collector-metrics" (include "eshu.fullname" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "eshu.apiSelectorLabels" -}}
{{- include "eshu.selectorLabels" . }}
app.kubernetes.io/component: api
{{- end -}}

{{- define "eshu.mcpServerSelectorLabels" -}}
{{- include "eshu.selectorLabels" . }}
app.kubernetes.io/component: mcp-server
{{- end -}}

{{- define "eshu.extractedApiSelectorLabels" -}}
{{- include "eshu.selectorLabels" . }}
app.kubernetes.io/component: extracted-api
{{- end -}}

{{- define "eshu.ingesterSelectorLabels" -}}
{{- include "eshu.selectorLabels" . }}
app.kubernetes.io/component: ingester
{{- end -}}

{{- define "eshu.resolutionEngineSelectorLabels" -}}
{{- include "eshu.selectorLabels" . }}
app.kubernetes.io/component: resolution-engine
{{- end -}}

{{- define "eshu.resolutionEngineLaneSelectorLabels" -}}
{{- include "eshu.selectorLabels" .root }}
app.kubernetes.io/component: resolution-engine
eshu.io/reducer-lane: {{ .lane.name | quote }}
{{- end -}}

{{- define "eshu.resolutionEngineMaintenanceSelectorLabels" -}}
{{- include "eshu.selectorLabels" . }}
app.kubernetes.io/component: resolution-engine
eshu.io/reducer-lane: "maintenance"
{{- end -}}

{{- define "eshu.workflowCoordinatorSelectorLabels" -}}
{{- include "eshu.selectorLabels" . }}
app.kubernetes.io/component: workflow-coordinator
{{- end -}}

{{- define "eshu.schemaBootstrapSelectorLabels" -}}
{{- include "eshu.selectorLabels" . }}
app.kubernetes.io/component: schema-bootstrap
{{- end -}}

{{- define "eshu.vulnerabilityIntelligenceCollectorSelectorLabels" -}}
{{- include "eshu.selectorLabels" . }}
app.kubernetes.io/component: vulnerability-intelligence-collector
{{- end -}}

{{- define "eshu.serviceAccountName" -}}
{{- if .Values.serviceAccount.create -}}
{{- default (include "eshu.fullname" .) .Values.serviceAccount.name -}}
{{- else -}}
{{- default "default" .Values.serviceAccount.name -}}
{{- end -}}
{{- end -}}

{{- define "eshu.dataClaimName" -}}
{{- if .Values.ingester.persistence.existingClaim -}}
{{- .Values.ingester.persistence.existingClaim -}}
{{- else -}}
{{- printf "%s-data" (include "eshu.fullname" .) -}}
{{- end -}}
{{- end -}}

{{- define "eshu.renderEnvMap" -}}
{{- range $key, $value := . }}
- name: {{ $key }}
  value: {{ $value | quote }}
{{- end }}
{{- end -}}

{{- define "eshu.renderEnvMaps" -}}
{{- $merged := dict -}}
{{- range $envMap := . }}
{{- if $envMap }}
{{- range $key, $value := $envMap }}
{{- $_ := set $merged $key $value }}
{{- end }}
{{- end }}
{{- end }}
{{- include "eshu.renderEnvMap" $merged }}
{{- end -}}

{{- define "eshu.envMapsSelectNornicDB" -}}
{{- $merged := dict -}}
{{- range $envMap := . -}}
{{- if $envMap -}}
{{- range $key, $value := $envMap -}}
{{- $_ := set $merged $key $value -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- if and (hasKey $merged "ESHU_GRAPH_BACKEND") (eq (lower (trim (toString (get $merged "ESHU_GRAPH_BACKEND")))) "nornicdb") -}}true{{- end -}}
{{- end -}}

{{- define "eshu.joinStringMap" -}}
{{- $map := . -}}
{{- $items := list -}}
{{- range $key := keys $map | sortAlpha -}}
{{- $items = append $items (printf "%s=%v" $key (index $map $key)) -}}
{{- end -}}
{{- join "," $items -}}
{{- end -}}

{{- define "eshu.renderOtelEnv" -}}
{{- if .Values.observability.otel.enabled }}
{{- $component := default "api" .component -}}
- name: ESHU_DEPLOYMENT_ENVIRONMENT
  value: {{ .Values.observability.environment | quote }}
- name: OTEL_SERVICE_NAME
  value: {{ printf "eshu-%s" $component | quote }}
- name: OTEL_EXPORTER_OTLP_ENDPOINT
  value: {{ .Values.observability.otel.endpoint | quote }}
- name: OTEL_EXPORTER_OTLP_PROTOCOL
  value: {{ .Values.observability.otel.protocol | quote }}
- name: OTEL_EXPORTER_OTLP_INSECURE
  value: {{ ternary "true" "false" .Values.observability.otel.insecure | quote }}
- name: OTEL_EXPORTER_OTLP_HEADERS
  value: {{ include "eshu.joinStringMap" .Values.observability.otel.headers | quote }}
- name: OTEL_TRACES_EXPORTER
  value: {{ .Values.observability.otel.tracesExporter | quote }}
- name: OTEL_METRICS_EXPORTER
  value: {{ .Values.observability.otel.metricsExporter | quote }}
- name: OTEL_LOGS_EXPORTER
  value: {{ .Values.observability.otel.logsExporter | quote }}
- name: OTEL_METRIC_EXPORT_INTERVAL
  value: {{ mul (int .Values.observability.otel.metricExportIntervalSeconds) 1000 | quote }}
- name: OTEL_RESOURCE_ATTRIBUTES
  value: {{ include "eshu.joinStringMap" .Values.observability.otel.resourceAttributes | quote }}
{{- end }}
{{- end -}}

{{- define "eshu.renderPrometheusEnv" -}}
{{- if .Values.observability.prometheus.enabled }}
- name: ESHU_PROMETHEUS_METRICS_ENABLED
  value: "true"
- name: ESHU_PROMETHEUS_METRICS_HOST
  value: {{ .Values.observability.prometheus.host | quote }}
- name: ESHU_PROMETHEUS_METRICS_PORT
  value: {{ .Values.observability.prometheus.port | quote }}
{{- end }}
{{- end -}}

{{- define "eshu.renderAuthSecretEncKeyEnv" -}}
{{- $auth := default dict .Values.auth -}}
{{- $dek := default dict $auth.secretEncKey -}}
{{- $secretName := trim (toString (default "" $dek.secretName)) -}}
{{- if ne $secretName "" -}}
- name: ESHU_AUTH_SECRET_ENC_KEY
  valueFrom:
    secretKeyRef:
      name: {{ $secretName | quote }}
      key: {{ trim (toString (default "" $dek.key)) | quote }}
{{- end -}}
{{- end -}}

{{- define "eshu.exposureBackendServiceName" -}}
{{- if eq .backend "mcp" -}}
{{- include "eshu.mcpServerFullname" .root -}}
{{- else if or (not .root.Values.api.enabled) .root.Values.api.headless -}}
{{- include "eshu.extractedApiFullname" .root -}}
{{- else -}}
{{- include "eshu.fullname" .root -}}
{{- end -}}
{{- end -}}

{{- define "eshu.exposureBackendServicePort" -}}
{{- if eq .backend "mcp" -}}
8080
{{- else if or (not .root.Values.api.enabled) .root.Values.api.headless -}}
{{- .root.Values.extractedApi.port -}}
{{- else -}}
{{- .root.Values.service.port -}}
{{- end -}}
{{- end -}}
