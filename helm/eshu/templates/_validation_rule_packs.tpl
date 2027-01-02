{{/*
Fail-closed validation for resolutionEngine.rulePacks and
resolutionEngine.plugins (mirroring _validation_component_activations.tpl).

Every value interpolated into initContainer scripts, ConfigMaps, or file paths
is strictly validated here so Helm render fails closed on unpinned images,
secret-like ConfigMap keys or credential values, missing allowIds membership,
invalid mount/file paths, env collisions, or conflicting ReducerGrant entries.
*/}}

{{- define "eshu.validate.rulePackDigestImagePattern" -}}
^[a-z0-9][A-Za-z0-9._-]*(:[0-9]+(/[A-Za-z0-9._-]+)+|(/[A-Za-z0-9._-]+)*)@sha256:[a-f0-9]{64}$
{{- end -}}

{{- define "eshu.validate.rulePackCredentialValuePattern" -}}
(^(ghp_|gho_|ghs_|ghr_|github_pat_|glpat-|npm_|pypi-|xox[abprs]-|AKIA[0-9A-Z]{16}|sk-[A-Za-z0-9]{20}|-----BEGIN )|://[^:@/[:space:]]*:[^@/[:space:]]+@)
{{- end -}}

{{- define "eshu.validate.rulePackNoSecrets" -}}
{{- $path := .path -}}
{{- $value := .value -}}
{{- if kindIs "map" $value -}}
{{- range $key, $child := $value -}}
{{- $ks := toString $key -}}
{{- if and (regexMatch "(?i)(password|passwd|secret|token|api[-_]?key|credential|private[-_]?key|authorization|bearer|dsn|connection[-_]?string)" $ks) (not (regexMatch "(?i)(_env|env|_env_name|envname)$" $ks)) -}}
{{- fail (printf "%s.%s looks like a credential; rule pack and plugin configs are stored in a ConfigMap, so pass secrets through extraEnv secretKeyRef and put only the env var NAME in config" $path $ks) -}}
{{- end -}}
{{- include "eshu.validate.rulePackNoSecrets" (dict "path" (printf "%s.%s" $path $ks) "value" $child) -}}
{{- end -}}
{{- else if kindIs "slice" $value -}}
{{- range $index, $child := $value -}}
{{- include "eshu.validate.rulePackNoSecrets" (dict "path" (printf "%s[%d]" $path $index) "value" $child) -}}
{{- end -}}
{{- else if kindIs "string" $value -}}
{{- if regexMatch (include "eshu.validate.rulePackCredentialValuePattern" .) (trim $value) -}}
{{- fail (printf "%s holds a credential-shaped value; rule pack and plugin configs are stored in a ConfigMap, so pass secrets through extraEnv secretKeyRef" $path) -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{- define "eshu.validate.rulePackMountPath" -}}
{{- $path := trim (toString .path) -}}
{{- $field := .field -}}
{{- if not (regexMatch "^/[A-Za-z0-9._/-]+$" $path) -}}
{{- fail (printf "%s %q must be a clean absolute path" $field $path) -}}
{{- end -}}
{{- $trimmed := trimSuffix "/" $path -}}
{{- $segs := splitList "/" (trimPrefix "/" $trimmed) -}}
{{- if or (eq $trimmed "") (has "." $segs) (has ".." $segs) (contains "//" $path) -}}
{{- fail (printf "%s %q cannot be /, contain . or .. segments, or contain //" $field $path) -}}
{{- end -}}
{{- range $reserved := list "/tmp" "/usr" "/bin" "/sbin" "/lib" "/proc" "/dev" "/sys" "/etc/eshu/rule-packs-config" "/etc/eshu/reducer-plugins-config" "/var/run/eshu" -}}
{{- if or (eq $trimmed $reserved) (hasPrefix (printf "%s/" $reserved) $trimmed) (hasPrefix (printf "%s/" $trimmed) $reserved) -}}
{{- fail (printf "%s %q conflicts with reserved system or chart path %s" $field $path $reserved) -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{- define "eshu.validate.rulePackTrustPolicy" -}}
{{- $tp := default (dict) .trustPolicy -}}
{{- $field := .field -}}
{{- $mode := default "allowlist" $tp.mode -}}
{{- if ne $mode "allowlist" -}}
{{- fail (printf "%s.mode %q must be allowlist" $field $mode) -}}
{{- end -}}
{{- $allowIds := default (list) $tp.allowIds -}}
{{- if eq (len $allowIds) 0 -}}
{{- fail (printf "%s.allowIds must list at least one allowed ID" $field) -}}
{{- end -}}
{{- range $i, $id := $allowIds -}}
{{- if not (regexMatch "^[a-z][a-z0-9._-]*$" (toString $id)) -}}
{{- fail (printf "%s.allowIds[%d] %q must be a valid lowercase component ID" $field $i (toString $id)) -}}
{{- end -}}
{{- end -}}
{{- $allowPublishers := default (list) $tp.allowPublishers -}}
{{- if eq (len $allowPublishers) 0 -}}
{{- fail (printf "%s.allowPublishers must list at least one allowed publisher" $field) -}}
{{- end -}}
{{- range $i, $pub := $allowPublishers -}}
{{- if not (regexMatch "^[A-Za-z0-9._-]+$" (toString $pub)) -}}
{{- fail (printf "%s.allowPublishers[%d] %q must be a valid publisher identifier" $field $i (toString $pub)) -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{- define "eshu.validate.reducerGrantsList" -}}
{{- $grants := default (list) .grants -}}
{{- $field := .field -}}
{{- $allowIds := default (list) .allowIds -}}
{{- $revokeIds := default (list) .revokeIds -}}
{{- $knownProducers := default (dict) .knownProducers -}}
{{- $domainsByProducer := default (dict) .domainsByProducer -}}
{{- $seen := .seen -}}
{{- range $gi, $grant := $grants -}}
{{- $at := printf "%s[%d]" $field $gi -}}
{{- $pid := toString (default "" $grant.producerId) -}}
{{- if not (regexMatch "^[a-z][a-z0-9._-]*$" $pid) -}}
{{- fail (printf "%s.producerId %q must be a valid lowercase producer ID" $at $pid) -}}
{{- end -}}
{{- if not (has $pid $allowIds) -}}
{{- fail (printf "%s.producerId %q must be listed in trustPolicy.allowIds" $at $pid) -}}
{{- end -}}
{{- if has $pid $revokeIds -}}
{{- fail (printf "%s.producerId %q is listed in trustPolicy.revokeIds" $at $pid) -}}
{{- end -}}
{{- if and (gt (len $knownProducers) 0) (not (hasKey $knownProducers $pid)) -}}
{{- fail (printf "%s.producerId %q does not match any declared bundle or plugin ID" $at $pid) -}}
{{- end -}}
{{- $ver := toString (default "" $grant.version) -}}
{{- if not (regexMatch "^[0-9]+\\.[0-9]+\\.[0-9]+$" $ver) -}}
{{- fail (printf "%s.version %q must be major.minor.patch without a leading v" $at $ver) -}}
{{- end -}}
{{- if and (hasKey $knownProducers $pid) (ne (get $knownProducers $pid) $ver) -}}
{{- fail (printf "%s.version %q does not match declared version %q for %s" $at $ver (get $knownProducers $pid) $pid) -}}
{{- end -}}
{{- $surface := toString (default "" $grant.surface) -}}
{{- if not (has $surface (list "label" "edge_type" "finding_kind")) -}}
{{- fail (printf "%s.surface %q must be one of label, edge_type, or finding_kind" $at $surface) -}}
{{- end -}}
{{- $name := toString (default "" $grant.name) -}}
{{- if not (regexMatch "^[A-Za-z0-9_.:-]+$" $name) -}}
{{- fail (printf "%s.name %q is required" $at $name) -}}
{{- end -}}
{{- $domain := toString (default "" $grant.domain) -}}
{{- if not (regexMatch "^[a-z][a-z0-9_]*$" $domain) -}}
{{- fail (printf "%s.domain %q must be a lowercase domain identifier starting with a letter" $at $domain) -}}
{{- end -}}
{{- if hasKey $domainsByProducer $pid -}}
{{- if not (has $domain (get $domainsByProducer $pid)) -}}
{{- fail (printf "%s.domain %q does not match any declared domain for producer %s" $at $domain $pid) -}}
{{- end -}}
{{- end -}}
{{- $scope := toString (default "" $grant.scope) -}}
{{- if not (regexMatch "^[A-Za-z0-9._:-]+$" $scope) -}}
{{- fail (printf "%s.scope %q is required" $at $scope) -}}
{{- end -}}
{{- $expiresIn := toString (default "720h" $grant.expiresIn) -}}
{{- if not (regexMatch "^[1-9][0-9]*(h|m|s)([0-9]+(h|m|s))*$" $expiresIn) -}}
{{- fail (printf "%s.expiresIn %q must be a positive Go duration such as 720h" $at $expiresIn) -}}
{{- end -}}
{{- $revoked := default false $grant.revoked -}}
{{- $key := printf "%s|%s|%s|%s|%s|%s" $pid $ver $surface $name $domain $scope -}}
{{- $sig := printf "%s|%t" $expiresIn $revoked -}}
{{- if hasKey $seen $key -}}
{{- $prev := get $seen $key -}}
{{- if ne $prev.sig $sig -}}
{{- fail (printf "conflicting ReducerGrant declarations for (%s, %s, %s, %s, %s, %s): %s sets (expiresIn=%s, revoked=%t) while %s sets (%s)" $pid $ver $surface $name $domain $scope $at $expiresIn $revoked $prev.at $prev.desc) -}}
{{- end -}}
{{- else -}}
{{- $_ := set $seen $key (dict "sig" $sig "at" $at "desc" (printf "expiresIn=%s, revoked=%t" $expiresIn $revoked)) -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{- define "eshu.validate.rulePacks" -}}
{{- $rp := default (dict) .Values.resolutionEngine.rulePacks -}}
{{- if default false $rp.enabled -}}
{{- if not .Values.resolutionEngine.enabled -}}
{{- fail "resolutionEngine.rulePacks.enabled=true requires resolutionEngine.enabled=true" -}}
{{- end -}}
{{- include "eshu.validate.rulePackMountPath" (dict "path" (default "/etc/eshu/rule-packs" $rp.mountPath) "field" "resolutionEngine.rulePacks.mountPath") -}}
{{- $rawEnvMaps := list (default (dict) .Values.env) (default (dict) .Values.resolutionEngine.env) -}}
{{- range $lane := default (list) .Values.resolutionEngine.lanes -}}
{{- $rawEnvMaps = append $rawEnvMaps (default (dict) $lane.env) -}}
{{- end -}}
{{- $maint := default (dict) .Values.resolutionEngine.maintenance -}}
{{- if default false $maint.enabled -}}
{{- $rawEnvMaps = append $rawEnvMaps (default (dict) $maint.env) -}}
{{- end -}}
{{- range $envMap := $rawEnvMaps -}}
{{- if hasKey $envMap "ESHU_RULE_PACK_DIR" -}}
{{- fail "ESHU_RULE_PACK_DIR must not be set in raw env maps when resolutionEngine.rulePacks.enabled=true; configure resolutionEngine.rulePacks.mountPath instead" -}}
{{- end -}}
{{- end -}}
{{- $tp := default (dict) $rp.trustPolicy -}}
{{- include "eshu.validate.rulePackTrustPolicy" (dict "trustPolicy" $tp "field" "resolutionEngine.rulePacks.trustPolicy") -}}
{{- $allowIds := default (list) $tp.allowIds -}}
{{- $allowPublishers := default (list) $tp.allowPublishers -}}
{{- $revokeIds := default (list) $tp.revokeIds -}}
{{- $revokePublishers := default (list) $tp.revokePublishers -}}
{{- $bundles := default (list) $rp.bundles -}}
{{- if eq (len $bundles) 0 -}}
{{- fail "resolutionEngine.rulePacks.bundles must contain at least one bundle when resolutionEngine.rulePacks.enabled=true" -}}
{{- end -}}
{{- $declaredLanes := list -}}
{{- range $lane := default (list) .Values.resolutionEngine.lanes -}}
{{- $declaredLanes = append $declaredLanes (toString $lane.name) -}}
{{- end -}}
{{- $canonicalLanes := list "reducer-vuln-impact" "reducer-code-search" "reducer-cloud-infra" "reducer-correlation" -}}
{{- $seenBundleIDs := dict -}}
{{- $domainsByBundle := dict -}}
{{- $seenFiles := dict -}}
{{- $seenDomains := dict -}}
{{- $imgPattern := include "eshu.validate.rulePackDigestImagePattern" . -}}
{{- range $bi, $bundle := $bundles -}}
{{- $bat := printf "resolutionEngine.rulePacks.bundles[%d]" $bi -}}
{{- $bid := toString (default "" $bundle.id) -}}
{{- if not (regexMatch "^[a-z][a-z0-9._-]*$" $bid) -}}
{{- fail (printf "%s.id %q must be a valid lowercase bundle ID" $bat $bid) -}}
{{- end -}}
{{- if hasKey $seenBundleIDs $bid -}}
{{- fail (printf "%s.id %q is declared more than once" $bat $bid) -}}
{{- end -}}
{{- if not (has $bid $allowIds) -}}
{{- fail (printf "%s.id %q must be listed in resolutionEngine.rulePacks.trustPolicy.allowIds" $bat $bid) -}}
{{- end -}}
{{- if has $bid $revokeIds -}}
{{- fail (printf "%s.id %q is listed in resolutionEngine.rulePacks.trustPolicy.revokeIds" $bat $bid) -}}
{{- end -}}
{{- $pub := toString (default "" $bundle.publisher) -}}
{{- if not (has $pub $allowPublishers) -}}
{{- fail (printf "%s.publisher %q must be listed in resolutionEngine.rulePacks.trustPolicy.allowPublishers" $bat $pub) -}}
{{- end -}}
{{- if has $pub $revokePublishers -}}
{{- fail (printf "%s.publisher %q is listed in resolutionEngine.rulePacks.trustPolicy.revokePublishers" $bat $pub) -}}
{{- end -}}
{{- $ver := toString (default "" $bundle.version) -}}
{{- if not (regexMatch "^[0-9]+\\.[0-9]+\\.[0-9]+$" $ver) -}}
{{- fail (printf "%s.version %q must be major.minor.patch without a leading v" $bat $ver) -}}
{{- end -}}
{{- $_ := set $seenBundleIDs $bid $ver -}}
{{- $image := toString (default "" $bundle.image) -}}
{{- if not (regexMatch $imgPattern $image) -}}
{{- fail (printf "%s.image %q must be pinned by digest only (repository@sha256:<64 hex>); tags are not accepted" $bat $image) -}}
{{- end -}}
{{- if hasKey $bundle "pullPolicy" -}}
{{- if not (has (toString $bundle.pullPolicy) (list "Always" "IfNotPresent" "Never")) -}}
{{- fail (printf "%s.pullPolicy %q must be Always, IfNotPresent, or Never" $bat (toString $bundle.pullPolicy)) -}}
{{- end -}}
{{- end -}}
{{- range $arg := default (list) $bundle.command -}}
{{- if not (regexMatch "^[A-Za-z0-9._/:=@-]+$" (toString $arg)) -}}
{{- fail (printf "%s.command entries may only contain letters, digits, and ._/:=@-" $bat) -}}
{{- end -}}
{{- end -}}
{{- include "eshu.validate.rulePackNoSecrets" (dict "path" (printf "%s.config" $bat) "value" (default (dict) $bundle.config)) -}}
{{- $packs := default (list) $bundle.packs -}}
{{- if eq (len $packs) 0 -}}
{{- fail (printf "%s.packs must contain at least one pack entry" $bat) -}}
{{- end -}}
{{- $bundleDomains := list -}}
{{- range $pi, $pack := $packs -}}
{{- $pat := printf "%s.packs[%d]" $bat $pi -}}
{{- $file := toString (default "" $pack.file) -}}
{{- $fileSegs := splitList "/" $file -}}
{{- if or (not (regexMatch "^[A-Za-z0-9._-]+(/[A-Za-z0-9._-]+)*$" $file)) (has "." $fileSegs) (has ".." $fileSegs) (eq $file "manifest.yaml") -}}
{{- fail (printf "%s.file %q must be a clean relative path other than manifest.yaml" $pat $file) -}}
{{- end -}}
{{- if hasKey $seenFiles $file -}}
{{- fail (printf "%s.file %q collides with %s" $pat $file (get $seenFiles $file)) -}}
{{- end -}}
{{- $_ := set $seenFiles $file $pat -}}
{{- $digest := toString (default "" $pack.digest) -}}
{{- if not (regexMatch "^sha256:[a-f0-9]{64}$" $digest) -}}
{{- fail (printf "%s.digest %q must be sha256:<64 lowercase hex>" $pat $digest) -}}
{{- end -}}
{{- $domain := toString (default "" $pack.domain) -}}
{{- if not (regexMatch "^[a-z][a-z0-9_]*$" $domain) -}}
{{- fail (printf "%s.domain %q must be a lowercase domain identifier starting with a letter" $pat $domain) -}}
{{- end -}}
{{- if hasKey $seenDomains $domain -}}
{{- fail (printf "%s.domain %q collides with %s" $pat $domain (get $seenDomains $domain)) -}}
{{- end -}}
{{- $_ := set $seenDomains $domain $pat -}}
{{- $bundleDomains = append $bundleDomains $domain -}}
{{- $lane := toString (default "" $pack.workerLane) -}}
{{- if not (regexMatch "^[a-z0-9]([-a-z0-9]*[a-z0-9])?$" $lane) -}}
{{- fail (printf "%s.workerLane %q must be a valid DNS label" $pat $lane) -}}
{{- end -}}
{{- if gt (len $declaredLanes) 0 -}}
{{- if not (has $lane $declaredLanes) -}}
{{- fail (printf "%s.workerLane %q does not match any declared resolutionEngine.lanes entry" $pat $lane) -}}
{{- end -}}
{{- else if not (has $lane $canonicalLanes) -}}
{{- fail (printf "%s.workerLane %q must be one of the canonical lanes (%s)" $pat $lane (join ", " $canonicalLanes)) -}}
{{- end -}}
{{- $rks := trim (toString (default "" $pack.readinessKeyspace)) -}}
{{- $rph := trim (toString (default "" $pack.readinessPhase)) -}}
{{- if ne (eq $rks "") (eq $rph "") -}}
{{- fail (printf "%s readinessKeyspace and readinessPhase must be set together" $pat) -}}
{{- end -}}
{{- if and (ne $rph "") (ne $rph "canonical_nodes_committed") -}}
{{- fail (printf "%s.readinessPhase %q must be canonical_nodes_committed" $pat $rph) -}}
{{- end -}}
{{- if and (gt (len (default (list) $pack.readinessEntityKeyPrefixes)) 0) (eq $rks "") -}}
{{- fail (printf "%s.readinessEntityKeyPrefixes requires readinessKeyspace and readinessPhase" $pat) -}}
{{- end -}}
{{- $pks := trim (toString (default "" $pack.publishKeyspace)) -}}
{{- $pph := trim (toString (default "" $pack.publishPhase)) -}}
{{- if ne (eq $pks "") (eq $pph "") -}}
{{- fail (printf "%s publishKeyspace and publishPhase must be set together" $pat) -}}
{{- end -}}
{{- $pg := default (dict) $pack.grants -}}
{{- if and (eq (len (default (list) $pg.nodeLabels)) 0) (eq (len (default (list) $pg.labels)) 0) (eq (len (default (list) $pg.edgeTypes)) 0) -}}
{{- fail (printf "%s.grants must declare at least one nodeLabels, labels, or edgeTypes entry" $pat) -}}
{{- end -}}
{{- end -}}
{{- $_ := set $domainsByBundle $bid $bundleDomains -}}
{{- end -}}
{{- $seenGrants := dict -}}
{{- include "eshu.validate.reducerGrantsList" (dict "grants" (default (list) $rp.grants) "field" "resolutionEngine.rulePacks.grants" "allowIds" $allowIds "revokeIds" $revokeIds "knownProducers" $seenBundleIDs "domainsByProducer" $domainsByBundle "seen" $seenGrants) -}}
{{- end -}}
{{- end -}}

{{- define "eshu.validate.reducerPlugins" -}}
{{- $pl := default (dict) .Values.resolutionEngine.plugins -}}
{{- if default false $pl.enabled -}}
{{- if not .Values.resolutionEngine.enabled -}}
{{- fail "resolutionEngine.plugins.enabled=true requires resolutionEngine.enabled=true" -}}
{{- end -}}
{{- $mountPath := trimSuffix "/" (default "/var/lib/eshu/reducer-plugins" $pl.mountPath) -}}
{{- include "eshu.validate.rulePackMountPath" (dict "path" $mountPath "field" "resolutionEngine.plugins.mountPath") -}}
{{- $rp := default (dict) .Values.resolutionEngine.rulePacks -}}
{{- if default false $rp.enabled -}}
{{- $rpMount := include "eshu.rulePacksMountPath" . -}}
{{- if or (eq $mountPath $rpMount) (hasPrefix (printf "%s/" $rpMount) $mountPath) (hasPrefix (printf "%s/" $mountPath) $rpMount) -}}
{{- fail (printf "resolutionEngine.plugins.mountPath %q must not equal or overlap resolutionEngine.rulePacks.mountPath %q" $mountPath $rpMount) -}}
{{- end -}}
{{- end -}}
{{- $rawEnvMaps := list (default (dict) .Values.env) (default (dict) .Values.resolutionEngine.env) -}}
{{- $declaredLanes := list -}}
{{- range $lane := default (list) .Values.resolutionEngine.lanes -}}
{{- $declaredLanes = append $declaredLanes (toString $lane.name) -}}
{{- $rawEnvMaps = append $rawEnvMaps (default (dict) $lane.env) -}}
{{- end -}}
{{- $maint := default (dict) .Values.resolutionEngine.maintenance -}}
{{- if default false $maint.enabled -}}
{{- $rawEnvMaps = append $rawEnvMaps (default (dict) $maint.env) -}}
{{- end -}}
{{- $occupiedEnv := dict -}}
{{- range $envMap := $rawEnvMaps -}}
{{- if hasKey $envMap "ESHU_REDUCER_PLUGINS_DIR" -}}
{{- fail "ESHU_REDUCER_PLUGINS_DIR must not be set in raw env maps when resolutionEngine.plugins.enabled=true; configure resolutionEngine.plugins.mountPath instead" -}}
{{- end -}}
{{- range $ek, $_ := $envMap -}}
{{- $_ := set $occupiedEnv (toString $ek) true -}}
{{- end -}}
{{- end -}}
{{- $reservedEnv := list "ESHU_RULE_PACK_DIR" "ESHU_REDUCER_PLUGINS_DIR" "ESHU_GRAPH_BACKEND" "ESHU_GENERATION_RETENTION_ENABLED" "ESHU_PRODUCER_ACTIVATION_CONSUMER_ENABLED" "ESHU_REDUCER_CLAIM_DOMAIN" "ESHU_REDUCER_CLAIM_DOMAINS" "ESHU_REDUCER_WORKERS" "ESHU_REDUCER_MAINTENANCE_ENABLED" "ESHU_SUPPLY_CHAIN_IMPACT_WINNERS_ENABLED" "ESHU_ADVISORY_CATALOG_ROLLUP_ENABLED" "ESHU_SECRET_LINES_REPAIR_ENABLED" "ESHU_HOME" "HOME" "PYTHONUNBUFFERED" "ESHU_POSTGRES_DSN" "ESHU_CONTENT_STORE_DSN" "ESHU_DEPLOYMENT_ENVIRONMENT" -}}
{{- $reservedPrefixes := list "NEO4J_" "ESHU_NEO4J_" "ESHU_POSTGRES_" "OTEL_" "ESHU_OTEL_" "ESHU_PROMETHEUS_" "ESHU_SSM_HOST_MAX_" -}}
{{- $tp := default (dict) $pl.trustPolicy -}}
{{- include "eshu.validate.rulePackTrustPolicy" (dict "trustPolicy" $tp "field" "resolutionEngine.plugins.trustPolicy") -}}
{{- $allowIds := default (list) $tp.allowIds -}}
{{- $allowPublishers := default (list) $tp.allowPublishers -}}
{{- $revokeIds := default (list) $tp.revokeIds -}}
{{- $revokePublishers := default (list) $tp.revokePublishers -}}
{{- $items := default (list) $pl.items -}}
{{- if eq (len $items) 0 -}}
{{- fail "resolutionEngine.plugins.items must contain at least one plugin when resolutionEngine.plugins.enabled=true" -}}
{{- end -}}
{{- $rulePackBundleIDs := dict -}}
{{- $rulePackDomains := dict -}}
{{- if default false $rp.enabled -}}
{{- range $bundle := default (list) $rp.bundles -}}
{{- $_ := set $rulePackBundleIDs (toString $bundle.id) true -}}
{{- range $pack := default (list) $bundle.packs -}}
{{- $_ := set $rulePackDomains (toString $pack.domain) true -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- $seenIDs := dict -}}
{{- $domainsByPlugin := dict -}}
{{- $seenDomains := dict -}}
{{- $seenEnvNames := dict -}}
{{- $imgPattern := include "eshu.validate.rulePackDigestImagePattern" . -}}
{{- range $ii, $item := $items -}}
{{- $iat := printf "resolutionEngine.plugins.items[%d]" $ii -}}
{{- $pid := toString (default "" $item.id) -}}
{{- if not (regexMatch "^[a-z][a-z0-9._-]*$" $pid) -}}
{{- fail (printf "%s.id %q must be a valid lowercase plugin ID" $iat $pid) -}}
{{- end -}}
{{- if hasKey $seenIDs $pid -}}
{{- fail (printf "%s.id %q is declared more than once" $iat $pid) -}}
{{- end -}}
{{- if hasKey $rulePackBundleIDs $pid -}}
{{- fail (printf "%s.id %q collides with a declared rulePacks bundle ID" $iat $pid) -}}
{{- end -}}
{{- if not (has $pid $allowIds) -}}
{{- fail (printf "%s.id %q must be listed in resolutionEngine.plugins.trustPolicy.allowIds" $iat $pid) -}}
{{- end -}}
{{- if has $pid $revokeIds -}}
{{- fail (printf "%s.id %q is listed in resolutionEngine.plugins.trustPolicy.revokeIds" $iat $pid) -}}
{{- end -}}
{{- $pub := toString (default "" $item.publisher) -}}
{{- if not (has $pub $allowPublishers) -}}
{{- fail (printf "%s.publisher %q must be listed in resolutionEngine.plugins.trustPolicy.allowPublishers" $iat $pub) -}}
{{- end -}}
{{- if has $pub $revokePublishers -}}
{{- fail (printf "%s.publisher %q is listed in resolutionEngine.plugins.trustPolicy.revokePublishers" $iat $pub) -}}
{{- end -}}
{{- $ver := toString (default "" $item.version) -}}
{{- if not (regexMatch "^[0-9]+\\.[0-9]+\\.[0-9]+$" $ver) -}}
{{- fail (printf "%s.version %q must be major.minor.patch without a leading v" $iat $ver) -}}
{{- end -}}
{{- $_ := set $seenIDs $pid $ver -}}
{{- $image := toString (default "" $item.image) -}}
{{- if not (regexMatch $imgPattern $image) -}}
{{- fail (printf "%s.image %q must be pinned by digest only (repository@sha256:<64 hex>); tags are not accepted" $iat $image) -}}
{{- end -}}
{{- if hasKey $item "pullPolicy" -}}
{{- if not (has (toString $item.pullPolicy) (list "Always" "IfNotPresent" "Never")) -}}
{{- fail (printf "%s.pullPolicy %q must be Always, IfNotPresent, or Never" $iat (toString $item.pullPolicy)) -}}
{{- end -}}
{{- end -}}
{{- range $arg := default (list) $item.command -}}
{{- if not (regexMatch "^[A-Za-z0-9._/:=@-]+$" (toString $arg)) -}}
{{- fail (printf "%s.command entries may only contain letters, digits, and ._/:=@-" $iat) -}}
{{- end -}}
{{- end -}}
{{- $binName := toString (default "plugin" $item.binaryName) -}}
{{- if or (not (regexMatch "^[A-Za-z0-9._-]+$" $binName)) (contains ".." $binName) (eq $binName "manifest.yaml") -}}
{{- fail (printf "%s.binaryName %q must be a clean filename other than manifest.yaml" $iat $binName) -}}
{{- end -}}
{{- $domains := default (list) $item.domains -}}
{{- if eq (len $domains) 0 -}}
{{- fail (printf "%s.domains must list at least one domain" $iat) -}}
{{- end -}}
{{- $pluginDomains := list -}}
{{- range $di, $dom := $domains -}}
{{- $d := toString $dom -}}
{{- if not (regexMatch "^[a-z][a-z0-9_]*$" $d) -}}
{{- fail (printf "%s.domains[%d] %q must be a lowercase domain identifier starting with a letter" $iat $di $d) -}}
{{- end -}}
{{- if hasKey $rulePackDomains $d -}}
{{- fail (printf "%s.domains[%d] %q collides with a declared rulePack domain" $iat $di $d) -}}
{{- end -}}
{{- if hasKey $seenDomains $d -}}
{{- fail (printf "%s.domains[%d] %q collides with %s" $iat $di $d (get $seenDomains $d)) -}}
{{- end -}}
{{- $_ := set $seenDomains $d (printf "%s.domains[%d]" $iat $di) -}}
{{- $pluginDomains = append $pluginDomains $d -}}
{{- end -}}
{{- $_ := set $domainsByPlugin $pid $pluginDomains -}}
{{- $wlane := trim (toString (default "" $item.workerLane)) -}}
{{- if gt (len $declaredLanes) 0 -}}
{{- if or (eq $wlane "") (not (has $wlane $declaredLanes)) -}}
{{- fail (printf "%s.workerLane %q must match a declared resolutionEngine.lanes entry in lane mode" $iat $wlane) -}}
{{- end -}}
{{- end -}}
{{- include "eshu.validate.rulePackNoSecrets" (dict "path" (printf "%s.config" $iat) "value" (default (dict) $item.config)) -}}
{{- include "eshu.validate.rulePackNoSecrets" (dict "path" (printf "%s.env" $iat) "value" (default (dict) $item.env)) -}}
{{- range $k, $_ := default (dict) $item.env -}}
{{- $ks := toString $k -}}
{{- $prefixBlocked := false -}}
{{- range $pfx := $reservedPrefixes -}}{{- if hasPrefix $pfx $ks -}}{{- $prefixBlocked = true -}}{{- end -}}{{- end -}}
{{- if or (has $ks $reservedEnv) $prefixBlocked (hasKey $occupiedEnv $ks) -}}
{{- fail (printf "%s.env.%s must not override chart-managed or existing env var %s" $iat $ks $ks) -}}
{{- end -}}
{{- if hasKey $seenEnvNames $ks -}}
{{- fail (printf "%s.env.%s duplicates env var declared by %s" $iat $ks (get $seenEnvNames $ks)) -}}
{{- end -}}
{{- $_ := set $seenEnvNames $ks $iat -}}
{{- end -}}
{{- range $ei, $ev := default (list) $item.extraEnv -}}
{{- $evName := toString (default "" $ev.name) -}}
{{- $evPrefixBlocked := false -}}
{{- range $pfx := $reservedPrefixes -}}{{- if hasPrefix $pfx $evName -}}{{- $evPrefixBlocked = true -}}{{- end -}}{{- end -}}
{{- if or (has $evName $reservedEnv) $evPrefixBlocked (hasKey $occupiedEnv $evName) -}}
{{- fail (printf "%s.extraEnv[%d] (%s) must not override chart-managed or existing env var %s" $iat $ei $evName $evName) -}}
{{- end -}}
{{- if hasKey $seenEnvNames $evName -}}
{{- fail (printf "%s.extraEnv[%d] (%s) duplicates env var declared by %s" $iat $ei $evName (get $seenEnvNames $evName)) -}}
{{- end -}}
{{- $_ := set $seenEnvNames $evName (printf "%s.extraEnv[%d]" $iat $ei) -}}
{{- if hasKey $ev "value" -}}
{{- if regexMatch "(?i)(password|passwd|secret|token|api[-_]?key|credential|private[-_]?key|authorization|bearer|dsn|connection[-_]?string)" $evName -}}
{{- fail (printf "%s.extraEnv[%d] (%s) must use valueFrom (secretKeyRef) instead of a literal value" $iat $ei $evName) -}}
{{- end -}}
{{- include "eshu.validate.rulePackNoSecrets" (dict "path" (printf "%s.extraEnv[%d].value" $iat $ei) "value" (toString $ev.value)) -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- $seenGrants := dict -}}
{{- include "eshu.validate.reducerGrantsList" (dict "grants" (default (list) $pl.grants) "field" "resolutionEngine.plugins.grants" "allowIds" $allowIds "revokeIds" $revokeIds "knownProducers" $seenIDs "domainsByProducer" $domainsByPlugin "seen" $seenGrants) -}}
{{- range $ii, $item := $items -}}
{{- $iat := printf "resolutionEngine.plugins.items[%d].grants" $ii -}}
{{- include "eshu.validate.reducerGrantsList" (dict "grants" (default (list) $item.grants) "field" $iat "allowIds" $allowIds "revokeIds" $revokeIds "knownProducers" (dict (toString $item.id) (toString $item.version)) "domainsByProducer" $domainsByPlugin "seen" $seenGrants) -}}
{{- end -}}
{{- end -}}
{{- end -}}
