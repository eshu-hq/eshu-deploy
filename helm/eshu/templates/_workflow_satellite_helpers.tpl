{{/*
Extracted eshu-workflow satellite (claim-plane + workflow-coordinator) and
core derived-planner helpers and render-time validation
(Refs eshu-hq/eshu-deploy#98, eshu-hq/eshu#13287, eshu-hq/eshu#13294).
*/}}

{{- define "eshu.workflowCoordinatorImage" -}}
{{- $wc := default dict .Values.workflowCoordinator -}}
{{- $image := default dict $wc.image -}}
{{- printf "%s:%s" (trim (default "" $image.repository)) (trim (default "" $image.tag)) -}}
{{- with $image.digest }}@{{ . }}{{- end -}}
{{- end -}}

{{- define "eshu.workflowCoordinatorInstancesConfigMapName" -}}
{{- printf "%s-workflow-coordinator-instances" (include "eshu.fullname" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{/*
Renders workflowCoordinator.collectorInstances as a JSON array matching
workflowv1.DesiredCollectorInstance: any non-string configuration object is
encoded as a compact JSON string, and null configuration is omitted.
*/}}
{{- define "eshu.workflowCoordinatorInstancesJSON" -}}
{{- $out := list -}}
{{- range $raw := default (list) .Values.workflowCoordinator.collectorInstances -}}
{{- $item := deepCopy $raw -}}
{{- if hasKey $item "configuration" -}}
{{- $cfg := get $item "configuration" -}}
{{- if kindIs "invalid" $cfg -}}
{{- $_ := unset $item "configuration" -}}
{{- else if not (kindIs "string" $cfg) -}}
{{- $_ := set $item "configuration" (toJson $cfg) -}}
{{- end -}}
{{- end -}}
{{- $out = append $out $item -}}
{{- end -}}
{{- toJson $out -}}
{{- end -}}

{{- define "eshu.workflowCoordinatorInstancesChecksum" -}}
{{- include "eshu.workflowCoordinatorInstancesJSON" . | sha256sum -}}
{{- end -}}

{{- define "eshu.workflowClaimPlaneFullname" -}}
{{- printf "%s-workflow-claim-plane" (include "eshu.fullname" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "eshu.workflowClaimPlaneSelectorLabels" -}}
{{- include "eshu.selectorLabels" . }}
app.kubernetes.io/component: workflow-claim-plane
{{- end -}}

{{- define "eshu.workflowClaimPlaneImage" -}}
{{- $cp := default dict .Values.workflowClaimPlane -}}
{{- $image := default dict $cp.image -}}
{{- printf "%s:%s" (trim (default "" $image.repository)) (trim (default "" $image.tag)) -}}
{{- with $image.digest }}@{{ . }}{{- end -}}
{{- end -}}

{{/*
Resolves the active workflow claim-plane base URL.
Priority:
  1. workflowCoordinator.claimPlaneURL (explicit operator override)
  2. In-chart workflow-claim-plane Service URL ONLY when workflowClaimPlane.enabled=true.
Empty when neither an external claimPlaneURL nor in-chart workflowClaimPlane is enabled.
*/}}
{{- define "eshu.workflowClaimPlaneURL" -}}
{{- $wc := default dict .Values.workflowCoordinator -}}
{{- $cp := default dict .Values.workflowClaimPlane -}}
{{- $override := trim (default "" $wc.claimPlaneURL) -}}
{{- if ne $override "" -}}
{{- $override -}}
{{- else if $cp.enabled -}}
{{- printf "http://%s:%d" (include "eshu.workflowClaimPlaneFullname" .) (int (default 8080 $cp.port)) -}}
{{- end -}}
{{- end -}}

{{- define "eshu.renderClaimPlaneURLEnv" -}}
{{- $url := include "eshu.workflowClaimPlaneURL" . -}}
{{- if ne $url "" }}
- name: ESHU_WORKFLOW_CLAIM_PLANE_URL
  value: {{ $url | quote }}
{{- end -}}
{{- end -}}

{{/*
Renders claim-plane cutover env vars for collector-component-extension workers
whose producer ID and version are statically pinned in values.
*/}}
{{- define "eshu.renderComponentExtensionCutoverEnv" -}}
{{- $url := include "eshu.workflowClaimPlaneURL" .root -}}
{{- if and (ne $url "") .componentId .componentVersion }}
- name: ESHU_WORKFLOW_CLAIM_PLANE_URL
  value: {{ $url | quote }}
- name: ESHU_EXTENSIONHOST_CUTOVER_ENABLED
  value: "true"
- name: ESHU_EXTENSIONHOST_CUTOVER_PRODUCER_ID
  value: {{ .componentId | quote }}
- name: ESHU_EXTENSIONHOST_CUTOVER_PRODUCER_VERSION
  value: {{ .componentVersion | quote }}
{{- end -}}
{{- end -}}

{{- define "eshu.derivedPlannerFullname" -}}
{{- printf "%s-derived-planner" (include "eshu.fullname" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "eshu.derivedPlannerMetricsServiceName" -}}
{{- printf "%s-derived-planner-metrics" (include "eshu.fullname" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "eshu.derivedPlannerSelectorLabels" -}}
{{- include "eshu.selectorLabels" . }}
app.kubernetes.io/component: derived-planner
{{- end -}}

{{- define "eshu.derivedPlannerClaimPlaneURL" -}}
{{- $dp := default dict .Values.derivedPlanner -}}
{{- $override := trim (default "" $dp.claimPlaneURL) -}}
{{- if ne $override "" -}}
{{- $override -}}
{{- else -}}
{{- include "eshu.workflowClaimPlaneURL" . -}}
{{- end -}}
{{- end -}}

{{- define "eshu.validate.workflowSatellite" -}}
{{- $wc := default dict .Values.workflowCoordinator -}}
{{- $cp := default dict .Values.workflowClaimPlane -}}
{{- $globalEnv := default dict .Values.env -}}
{{- $claimPlaneURL := include "eshu.workflowClaimPlaneURL" . -}}
{{- if $wc.enabled -}}
{{- $wcImage := default dict $wc.image -}}
{{- if eq (trim (default "" $wcImage.repository)) "" -}}
{{- fail "workflowCoordinator.image.repository is required when workflowCoordinator.enabled=true" -}}
{{- end -}}
{{- if eq (trim (default "" $wcImage.tag)) "" -}}
{{- fail "workflowCoordinator.image.tag is required when workflowCoordinator.enabled=true" -}}
{{- end -}}
{{- if eq $claimPlaneURL "" -}}
{{- fail "workflowCoordinator.enabled=true requires either workflowClaimPlane.enabled=true or a non-empty workflowCoordinator.claimPlaneURL" -}}
{{- end -}}
{{- end -}}
{{- if $cp.enabled -}}
{{- $cpImage := default dict $cp.image -}}
{{- if eq (trim (default "" $cpImage.repository)) "" -}}
{{- fail "workflowClaimPlane.image.repository is required when workflowClaimPlane.enabled=true" -}}
{{- end -}}
{{- if eq (trim (default "" $cpImage.tag)) "" -}}
{{- fail "workflowClaimPlane.image.tag is required when workflowClaimPlane.enabled=true" -}}
{{- end -}}
{{- $dbURL := trim (default "" $cp.databaseURL) -}}
{{- $secretName := trim (default "" $cp.secretName) -}}
{{- if and (ne $dbURL "") (ne $secretName "") -}}
{{- fail "workflowClaimPlane.databaseURL and workflowClaimPlane.secretName cannot both be set" -}}
{{- end -}}
{{- if and (eq $dbURL "") (eq $secretName "") -}}
{{- fail "workflowClaimPlane requires either workflowClaimPlane.databaseURL or workflowClaimPlane.secretName when workflowClaimPlane.enabled=true (dedicated Postgres database per ADR-0001)" -}}
{{- end -}}
{{- if and (ne $secretName "") (eq (trim (default "database-url" $cp.secretKey)) "") -}}
{{- fail "workflowClaimPlane.secretKey is required when workflowClaimPlane.secretName is set" -}}
{{- end -}}
{{- end -}}
{{- if and .Values.componentExtensionCollector.enabled (not (include "eshu.componentActivationsMode" .)) (ne $claimPlaneURL "") -}}
{{- $cutover := default dict .Values.componentExtensionCollector.cutover -}}
{{- if or (not (default false $cutover.enabled)) (eq (trim (default "" $cutover.producerId)) "") (eq (trim (default "" $cutover.producerVersion)) "") -}}
{{- fail "componentExtensionCollector.enabled=true (legacy single-worker mode) with an active workflow claim plane requires componentExtensionCollector.cutover.enabled=true, cutover.producerId, and cutover.producerVersion (or migrate to componentExtensionCollector.activations)" -}}
{{- end -}}
{{- end -}}
{{- if and (ne $claimPlaneURL "") (hasKey $globalEnv "ESHU_WORKFLOW_CLAIM_PLANE_URL") -}}
{{- fail "ESHU_WORKFLOW_CLAIM_PLANE_URL is managed by workflowCoordinator.claimPlaneURL / workflowClaimPlane; remove it from env" -}}
{{- end -}}
{{- $dp := default dict .Values.derivedPlanner -}}
{{- if $dp.enabled -}}
{{- if eq (include "eshu.derivedPlannerClaimPlaneURL" .) "" -}}
{{- fail "derivedPlanner requires derivedPlanner.claimPlaneURL, workflowCoordinator.claimPlaneURL, or workflowClaimPlane.enabled=true" -}}
{{- end -}}
{{- $dpEnv := default dict $dp.env -}}
{{- range $forbidden := list "ESHU_WORKFLOW_COORDINATOR_TENANT_BOUNDARY_JSON" "ESHU_HOSTED_COLLECTOR_EGRESS_POLICY_JSON" "ESHU_HOSTED_EXTENSION_EGRESS_POLICY_JSON" -}}
{{- if or (and (hasKey $globalEnv $forbidden) (ne (trim (toString (get $globalEnv $forbidden))) "")) (and (hasKey $dpEnv $forbidden) (ne (trim (toString (get $dpEnv $forbidden))) "")) -}}
{{- fail (printf "%s is not supported on derivedPlanner (self-hosted Phase 1 fails closed on hosted tenant/egress env vars)" $forbidden) -}}
{{- end -}}
{{- range $entry := default (list) $dp.extraEnv -}}
{{- if eq (toString (get (default dict $entry) "name")) $forbidden -}}
{{- fail (printf "%s is not supported on derivedPlanner (self-hosted Phase 1 fails closed on hosted tenant/egress env vars)" $forbidden) -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- if hasKey $dpEnv "ESHU_WORKFLOW_CLAIM_PLANE_URL" -}}
{{- fail "ESHU_WORKFLOW_CLAIM_PLANE_URL is managed by derivedPlanner.claimPlaneURL / workflowCoordinator.claimPlaneURL; remove it from derivedPlanner.env" -}}
{{- end -}}
{{- if eq (lower (trim (toString (get $dpEnv "ESHU_GRAPH_BACKEND")))) "nornicdb" -}}
{{- fail "derivedPlanner does not connect to a graph backend; remove ESHU_GRAPH_BACKEND=nornicdb from derivedPlanner.env" -}}
{{- end -}}
{{- range $entry := default (list) $dp.extraEnv -}}
{{- if eq (toString (get (default dict $entry) "name")) "ESHU_WORKFLOW_CLAIM_PLANE_URL" -}}
{{- fail "ESHU_WORKFLOW_CLAIM_PLANE_URL is managed by derivedPlanner.claimPlaneURL / workflowCoordinator.claimPlaneURL; remove it from derivedPlanner.extraEnv" -}}
{{- end -}}
{{- if and (eq (toString (get (default dict $entry) "name")) "ESHU_GRAPH_BACKEND") (eq (lower (trim (toString (get (default dict $entry) "value")))) "nornicdb") -}}
{{- fail "derivedPlanner does not connect to a graph backend; remove ESHU_GRAPH_BACKEND=nornicdb from derivedPlanner.extraEnv" -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- end -}}
