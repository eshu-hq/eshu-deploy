{{/*
Render-time guards for resolutionEngine worker lanes and the dedicated
singleton maintenance Deployment (Refs eshu-hq/eshu#11939).

When resolutionEngine.maintenance.enabled=true:
- maintenance.replicas must stay <= 1 (singleton invariant enforced in both
  values.schema.json and here).
- resolutionEngine.lanes must be non-empty so domains remain claimed; no
  worker lane may reuse the reserved name "maintenance".
- maintenance pins ESHU_REDUCER_WORKERS="0", ESHU_REDUCER_MAINTENANCE_ENABLED="true",
  and leaves claim domains unset; conflicting overrides in env,
  resolutionEngine.env, or maintenance.env fail closed.
- worker lanes pin all five maintenance loop toggles (including
  ESHU_PRODUCER_ACTIVATION_CONSUMER_ENABLED) to "false"; conflicting
  overrides in env, resolutionEngine.env, or lanes[].env fail closed.
*/}}
{{- define "eshu.validate.resolutionEngine" -}}
{{- if .Values.resolutionEngine.enabled -}}
{{- $lanes := default (list) .Values.resolutionEngine.lanes -}}
{{- $globalEnv := default (dict) .Values.env -}}
{{- $reEnv := default (dict) .Values.resolutionEngine.env -}}
{{- $maintenance := default (dict) .Values.resolutionEngine.maintenance -}}
{{- $maintenanceEnabled := default false $maintenance.enabled -}}
{{- $maintenanceEnv := default (dict) $maintenance.env -}}
{{- if hasKey $globalEnv "ESHU_PRODUCER_ACTIVATION_CONSUMER_ENABLED" -}}
{{- fail "env.ESHU_PRODUCER_ACTIVATION_CONSUMER_ENABLED cannot be set; use resolutionEngine.producerActivationConsumerEnabled" -}}
{{- end -}}
{{- if hasKey $reEnv "ESHU_PRODUCER_ACTIVATION_CONSUMER_ENABLED" -}}
{{- fail "resolutionEngine.env.ESHU_PRODUCER_ACTIVATION_CONSUMER_ENABLED cannot be set; use resolutionEngine.producerActivationConsumerEnabled" -}}
{{- end -}}
{{- if and $maintenanceEnabled (hasKey $maintenanceEnv "ESHU_PRODUCER_ACTIVATION_CONSUMER_ENABLED") -}}
{{- fail "resolutionEngine.maintenance.env.ESHU_PRODUCER_ACTIVATION_CONSUMER_ENABLED cannot be set; use resolutionEngine.producerActivationConsumerEnabled" -}}
{{- end -}}
{{- range $lane := $lanes -}}
{{- $laneEnv := default (dict) $lane.env -}}
{{- if hasKey $laneEnv "ESHU_PRODUCER_ACTIVATION_CONSUMER_ENABLED" -}}
{{- fail (printf "resolutionEngine.lanes[%q].env.ESHU_PRODUCER_ACTIVATION_CONSUMER_ENABLED cannot be set; use resolutionEngine.producerActivationConsumerEnabled" $lane.name) -}}
{{- end -}}
{{- end -}}
{{- if gt (len $lanes) 0 -}}
{{- if or (hasKey $globalEnv "ESHU_REDUCER_CLAIM_DOMAIN") (hasKey $globalEnv "ESHU_REDUCER_CLAIM_DOMAINS") -}}
{{- fail "resolutionEngine.lanes cannot be combined with env.ESHU_REDUCER_CLAIM_DOMAIN or env.ESHU_REDUCER_CLAIM_DOMAINS; set domains on each lane" -}}
{{- end -}}
{{- if or (hasKey $reEnv "ESHU_REDUCER_CLAIM_DOMAIN") (hasKey $reEnv "ESHU_REDUCER_CLAIM_DOMAINS") -}}
{{- fail "resolutionEngine.lanes cannot be combined with resolutionEngine.env.ESHU_REDUCER_CLAIM_DOMAIN or resolutionEngine.env.ESHU_REDUCER_CLAIM_DOMAINS; set domains on each lane" -}}
{{- end -}}
{{- $seenLaneNames := dict -}}
{{- range $lane := $lanes -}}
{{- if hasKey $seenLaneNames $lane.name -}}
{{- fail (printf "resolutionEngine.lanes contains duplicate lane name %q" $lane.name) -}}
{{- end -}}
{{- $_ := set $seenLaneNames $lane.name true -}}
{{- $laneEnv := default (dict) $lane.env -}}
{{- if or (hasKey $laneEnv "ESHU_REDUCER_CLAIM_DOMAIN") (hasKey $laneEnv "ESHU_REDUCER_CLAIM_DOMAINS") -}}
{{- fail (printf "resolutionEngine.lanes[%q].env cannot set ESHU_REDUCER_CLAIM_DOMAIN or ESHU_REDUCER_CLAIM_DOMAINS; set domains on lane.domains" $lane.name) -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- if $maintenanceEnabled -}}
{{- $maintenanceReplicas := 1 -}}
{{- if and (hasKey $maintenance "replicas") (not (kindIs "invalid" $maintenance.replicas)) -}}
{{- $maintenanceReplicas = int $maintenance.replicas -}}
{{- end -}}
{{- if gt $maintenanceReplicas 1 -}}
{{- fail (printf "resolutionEngine.maintenance.replicas=%d exceeds singleton maximum 1; maintenance loops must run on at most one replica" $maintenanceReplicas) -}}
{{- end -}}
{{- if eq (len $lanes) 0 -}}
{{- fail "resolutionEngine.maintenance.enabled=true requires at least one worker lane in resolutionEngine.lanes so reducer domains remain claimed" -}}
{{- end -}}
{{- range $lane := $lanes -}}
{{- if eq $lane.name "maintenance" -}}
{{- fail "resolutionEngine.lanes cannot use reserved name \"maintenance\" when resolutionEngine.maintenance.enabled=true" -}}
{{- end -}}
{{- end -}}
{{- range $key := list "ESHU_REDUCER_WORKERS" "ESHU_REDUCER_CLAIM_DOMAIN" "ESHU_REDUCER_CLAIM_DOMAINS" -}}
{{- if hasKey $globalEnv $key -}}
{{- fail (printf "env.%s cannot be set when resolutionEngine.maintenance.enabled=true; maintenance pins ESHU_REDUCER_WORKERS=0 with no claim domains (set worker concurrency per lane under resolutionEngine.lanes[].env)" $key) -}}
{{- end -}}
{{- if hasKey $reEnv $key -}}
{{- fail (printf "resolutionEngine.env.%s cannot be set when resolutionEngine.maintenance.enabled=true; maintenance pins ESHU_REDUCER_WORKERS=0 with no claim domains (set worker concurrency per lane under resolutionEngine.lanes[].env)" $key) -}}
{{- end -}}
{{- if hasKey $maintenanceEnv $key -}}
{{- fail (printf "resolutionEngine.maintenance.env.%s cannot be set when resolutionEngine.maintenance.enabled=true; maintenance pins ESHU_REDUCER_WORKERS=0 with no claim domains" $key) -}}
{{- end -}}
{{- end -}}
{{- $maintenanceLoopKeys := list "ESHU_REDUCER_MAINTENANCE_ENABLED" "ESHU_SUPPLY_CHAIN_IMPACT_WINNERS_ENABLED" "ESHU_ADVISORY_CATALOG_ROLLUP_ENABLED" "ESHU_SECRET_LINES_REPAIR_ENABLED" -}}
{{- range $key := $maintenanceLoopKeys -}}
{{- if hasKey $globalEnv $key -}}
{{- fail (printf "env.%s cannot be set when resolutionEngine.maintenance.enabled=true; worker lanes disable maintenance loops and the maintenance Deployment owns them" $key) -}}
{{- end -}}
{{- if hasKey $reEnv $key -}}
{{- fail (printf "resolutionEngine.env.%s cannot be set when resolutionEngine.maintenance.enabled=true; worker lanes disable maintenance loops and the maintenance Deployment owns them" $key) -}}
{{- end -}}
{{- if hasKey $maintenanceEnv $key -}}
{{- fail (printf "resolutionEngine.maintenance.env.%s cannot be overridden when resolutionEngine.maintenance.enabled=true; the maintenance Deployment always runs with %s=true" $key $key) -}}
{{- end -}}
{{- end -}}
{{- range $lane := $lanes -}}
{{- $laneEnv := default (dict) $lane.env -}}
{{- range $key := $maintenanceLoopKeys -}}
{{- if hasKey $laneEnv $key -}}
{{- fail (printf "resolutionEngine.lanes[%q].env.%s cannot be set when resolutionEngine.maintenance.enabled=true; worker lanes must keep maintenance loops disabled" $lane.name $key) -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- end -}}


{{/*
Effective ESHU_REDUCER_CLAIM_DOMAINS list for one worker lane in 4+1 mode:
combines $lane.domains with any enabled rulePacks pack domains and enabled
plugins item domains assigned to $lane.name, deduplicated in order.
*/}}
{{- define "eshu.resolutionEngineLaneClaimDomains" -}}
{{- $root := .root -}}
{{- $lane := .lane -}}
{{- $laneName := toString $lane.name -}}
{{- $domains := list -}}
{{- $seen := dict -}}
{{- range $d := default (list) $lane.domains -}}
{{- $ds := toString $d -}}
{{- if not (hasKey $seen $ds) -}}
{{- $_ := set $seen $ds true -}}
{{- $domains = append $domains $ds -}}
{{- end -}}
{{- end -}}
{{- if eq (include "eshu.rulePacksEnabled" $root) "true" -}}
{{- range $bundle := default (list) $root.Values.resolutionEngine.rulePacks.bundles -}}
{{- range $pack := default (list) $bundle.packs -}}
{{- if eq (toString $pack.workerLane) $laneName -}}
{{- $ds := toString $pack.domain -}}
{{- if not (hasKey $seen $ds) -}}
{{- $_ := set $seen $ds true -}}
{{- $domains = append $domains $ds -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- if eq (include "eshu.reducerPluginsEnabled" $root) "true" -}}
{{- range $item := default (list) $root.Values.resolutionEngine.plugins.items -}}
{{- if eq (toString (default "" $item.workerLane)) $laneName -}}
{{- range $d := default (list) $item.domains -}}
{{- $ds := toString $d -}}
{{- if not (hasKey $seen $ds) -}}
{{- $_ := set $seen $ds true -}}
{{- $domains = append $domains $ds -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- join "," $domains -}}
{{- end -}}
