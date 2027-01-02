{{/*
Helpers for consolidating workflow-coordinator activation initContainers
(eshu-hq/eshu-deploy#62).

Per-worker Deployments keep their own seed-<instanceId> and
reconcile-<instanceId> initContainers unchanged. The coordinator instead
deduplicates seed images into seed-<hash12> initContainers targeting
<componentHome>/runtime/_images/<hash12>, then runs one reconcile-activations
initContainer from a ConfigMap script that hardlinks each activation's runtime
directory and preserves fail-closed grant -> install -> list-version-check ->
enable reconciliation.

Producer grants are deduplicated by (component, normalized version, kind,
scope) -- the grant identity in eshu core producer_grant.go, where there is
no instance in the key (eshu-hq/eshu-deploy#84). Version normalization trims
whitespace and prefixes "v" defensively to mirror core normalizeSemver (chart
validation also rejects leading "v" and whitespace). Each unique grant is
written once, before the first reconcile_activation call for its component
and version, attributed to the first activation that declares it. Two
activations that disagree on the schemaVersions set or on the effective
expiresIn duration (an unset expiresIn means 720h) for one key fail the
render instead of silently keeping one.
*/}}

{{- define "eshu.workflowCoordinatorReconcileConfigMapName" -}}
{{- printf "%s-workflow-coordinator-reconcile" (include "eshu.fullname" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "eshu.workflowCoordinatorReconcileConfigDir" -}}
/etc/eshu/workflow-coordinator-reconcile
{{- end -}}

{{- define "eshu.workflowCoordinatorSeedHash" -}}
{{- $seed := default (dict) .seed -}}
{{- $key := dict "image" $seed.image "command" (default (list "/collector" "seed") $seed.command) "pullPolicy" (default "IfNotPresent" $seed.pullPolicy) -}}
{{- $key | toJson | sha256sum | trunc 12 -}}
{{- end -}}

{{- define "eshu.workflowCoordinatorSeedDir" -}}
{{- printf "%s/runtime/_images/%s" (trimSuffix "/" .root.Values.componentExtensionCollector.componentHome) .hash -}}
{{- end -}}

{{- define "eshu.workflowCoordinatorReconcileScript" -}}
set -eu
eshu_cli="eshu-admin"
if ! command -v "${eshu_cli}" >/dev/null 2>&1; then
  eshu_cli="eshu"
fi

stage_activation() {
  instance_id="$1"
  seed_hash="$2"
  home_dir="${ESHU_COMPONENT_HOME%/}"
  seed_dir="${home_dir}/runtime/_images/${seed_hash}"
  runtime_dir="${home_dir}/runtime/${instance_id}"
  if [ ! -x "${seed_dir}/collector" ] || [ ! -s "${seed_dir}/manifest.yaml" ]; then
    printf '[reconcile-activations:%s] seed image did not write %s/collector and %s/manifest.yaml\n' "${instance_id}" "${seed_dir}" "${seed_dir}" >&2
    exit 1
  fi
  if ! mkdir -p "${runtime_dir}"; then
    printf '[reconcile-activations:%s] failed to create runtime directory %s\n' "${instance_id}" "${runtime_dir}" >&2
    exit 1
  fi
  for src in "${seed_dir}"/*; do
    [ -f "${src}" ] && [ ! -L "${src}" ] || continue
    base="${src##*/}"
    if ! rm -f "${runtime_dir}/${base}" || ! ln -f "${src}" "${runtime_dir}/${base}"; then
      printf '[reconcile-activations:%s] failed to hardlink %s into %s\n' "${instance_id}" "${src}" "${runtime_dir}" >&2
      exit 1
    fi
  done
  if [ ! -x "${runtime_dir}/collector" ] || [ ! -s "${runtime_dir}/manifest.yaml" ]; then
    printf '[reconcile-activations:%s] staged runtime missing %s/collector or %s/manifest.yaml\n' "${instance_id}" "${runtime_dir}" "${runtime_dir}" >&2
    exit 1
  fi
}

run_grant() {
  instance_id="$1"
  shift
  status=0
  "${eshu_cli}" component grant "$@" || status=$?
  if [ "${status}" -ne 0 ]; then
    printf '[reconcile-activations:%s] %s component grant failed (exit %s)\n' "${instance_id}" "${eshu_cli}" "${status}" >&2
    exit "${status}"
  fi
}

reconcile_activation() {
  instance_id="$1"
  component_id="$2"
  component_version="$3"
  mode="$4"
  config_path="$5"
  runtime_dir="${ESHU_COMPONENT_HOME%/}/runtime/${instance_id}"

  status=0
  "${eshu_cli}" component install "${runtime_dir}/manifest.yaml" --component-home "${ESHU_COMPONENT_HOME}" --trust-mode allowlist --allow-id "${ALLOW_IDS}" --allow-publisher "${ALLOW_PUBLISHERS}" ${REVOKE_IDS:+--revoke-id "${REVOKE_IDS}"} ${REVOKE_PUBLISHERS:+--revoke-publisher "${REVOKE_PUBLISHERS}"} || status=$?
  if [ "${status}" -ne 0 ]; then
    printf '[reconcile-activations:%s] %s component install failed (exit %s)\n' "${instance_id}" "${eshu_cli}" "${status}" >&2
    exit "${status}"
  fi

  status=0
  raw="$("${eshu_cli}" component list --component-home "${ESHU_COMPONENT_HOME}" --json)" || status=$?
  if [ "${status}" -ne 0 ]; then
    printf '[reconcile-activations:%s] %s component list failed (exit %s)\n' "${instance_id}" "${eshu_cli}" "${status}" >&2
    exit "${status}"
  fi
  listed="$(printf '%s' "${raw}" | tr -d ' \n')"
  marker='{"id":"'
  rest="${listed}"
  found=""
  while :; do
    case "${rest}" in
      *"${marker}"*) ;;
      *) break ;;
    esac
    rest=${rest#*"${marker}"}
    entry=${rest%%"${marker}"*}
    case "${entry}" in
      "${component_id}\",\""*"\"version\":\"${component_version}\""*) found=1 ;;
    esac
  done
  if [ -z "${found}" ]; then
    printf '[reconcile-activations:%s] seeded manifest is not %s@%s; fix componentId/componentVersion or the seed image\n' "${instance_id}" "${component_id}" "${component_version}" >&2
    exit 1
  fi

  status=0
  out="$("${eshu_cli}" component enable "${component_id}" --component-home "${ESHU_COMPONENT_HOME}" --instance "${instance_id}" --mode "${mode}" --claims --config "${config_path}" 2>&1)" || status=$?
  printf '%s\n' "${out}"
  if [ "${status}" -ne 0 ]; then
    case "${out}" in
      *"activation \"${instance_id}\" is already enabled for component \"${component_id}\""*)
        printf '[reconcile-activations:%s] activation %s already enabled; continuing\n' "${instance_id}" "${instance_id}"
        ;;
      *)
        printf '[reconcile-activations:%s] %s component enable failed (exit %s)\n' "${instance_id}" "${eshu_cli}" "${status}" >&2
        exit "${status}"
        ;;
    esac
  fi
}
{{- /* First pass: collect each unique grant once per (component, normalized
       version) in first-seen order, and fail on conflicting fingerprints.
       The fingerprint canonicalizes schemaVersions as a sorted set because
       core authorizes by membership, and compares expiresIn by duration
       seconds (unset defaults to 720h) while emitting the first raw spelling. */}}
{{- $grantFingerprints := dict }}
{{- $grantsByComponent := dict }}
{{- range $activation := .Values.componentExtensionCollector.activations }}
{{- $normalizedVersion := printf "v%s" (trimPrefix "v" (trim (toString (default "" $activation.componentVersion)))) }}
{{- $componentKey := printf "%s|%s" (toString $activation.componentId) $normalizedVersion }}
{{- range $grant := default (list) $activation.grants }}
{{- $schemaVersions := list }}
{{- range $schemaVersion := default (list) $grant.schemaVersions }}
{{- $schemaVersions = append $schemaVersions (trim (toString $schemaVersion)) }}
{{- end }}
{{- $expiresIn := trim (toString (default "720h" $grant.expiresIn)) }}
{{- $expiresSeconds := include "eshu.validate.durationSeconds" $expiresIn }}
{{- $fingerprint := printf "schemaVersions=%s expiresInSeconds=%s" ($schemaVersions | uniq | sortAlpha | join ",") $expiresSeconds }}
{{- $display := printf "schemaVersions=%s expiresIn=%s" ($schemaVersions | uniq | sortAlpha | join ",") $expiresIn }}
{{- $grantKey := printf "%s|%s|%s" $componentKey (toString $grant.kind) (toString $grant.scope) }}
{{- if hasKey $grantFingerprints $grantKey }}
{{- $prev := get $grantFingerprints $grantKey }}
{{- if ne $prev.fingerprint $fingerprint }}
{{- fail (printf "componentExtensionCollector.activations: conflicting producer grant for component %q version %q kind %q scope %q: activation %q has %s but activation %q has %s; align schemaVersions and expiresIn for this (component, version, kind, scope) grant on every activation" $activation.componentId $normalizedVersion $grant.kind $grant.scope $activation.instanceId $display $prev.instanceId $prev.display) }}
{{- end }}
{{- else }}
{{- $_ := set $grantFingerprints $grantKey (dict "fingerprint" $fingerprint "display" $display "instanceId" $activation.instanceId) }}
{{- $entry := dict "instanceId" $activation.instanceId "componentVersion" $activation.componentVersion "kind" $grant.kind "schemaVersions" $grant.schemaVersions "scope" $grant.scope "expiresIn" $expiresIn }}
{{- $_ := set $grantsByComponent $componentKey (append (default (list) (get $grantsByComponent $componentKey)) $entry) }}
{{- end }}
{{- end }}
{{- end }}
{{- $grantedComponents := dict }}
{{- range $activation := .Values.componentExtensionCollector.activations }}
{{- $ctx := dict "root" $ "activation" $activation }}
{{- $hash := include "eshu.workflowCoordinatorSeedHash" $activation }}
{{- $normalizedVersion := printf "v%s" (trimPrefix "v" (trim (toString (default "" $activation.componentVersion)))) }}
{{- $componentKey := printf "%s|%s" (toString $activation.componentId) $normalizedVersion }}

stage_activation {{ $activation.instanceId | squote }} {{ $hash | squote }}
{{- if not (hasKey $grantedComponents $componentKey) }}
{{- $_ := set $grantedComponents $componentKey true }}
{{- range $grant := default (list) (get $grantsByComponent $componentKey) }}
run_grant {{ $grant.instanceId | squote }} {{ $activation.componentId | squote }} --component-home "${ESHU_COMPONENT_HOME}" --version {{ $grant.componentVersion | squote }} --kind {{ $grant.kind | squote }}{{ range $version := $grant.schemaVersions }} --schema-version {{ $version | squote }}{{ end }} --scope {{ $grant.scope | squote }} --expires-in {{ $grant.expiresIn | squote }}
{{- end }}
{{- end }}
reconcile_activation {{ $activation.instanceId | squote }} {{ $activation.componentId | squote }} {{ $activation.componentVersion | squote }} {{ default "scheduled" $activation.mode | squote }} {{ include "eshu.componentActivationConfigPath" $ctx | squote }}
{{- end }}

status=0
"${eshu_cli}" component export-instances --component-home "${ESHU_COMPONENT_HOME}" --static-instances-env ESHU_COLLECTOR_INSTANCES_JSON --out /config/instances.json --trust-mode allowlist --allow-id "${ALLOW_IDS}" --allow-publisher "${ALLOW_PUBLISHERS}" ${REVOKE_IDS:+--revoke-id "${REVOKE_IDS}"} ${REVOKE_PUBLISHERS:+--revoke-publisher "${REVOKE_PUBLISHERS}"} || status=$?
if [ "${status}" -ne 0 ]; then
  printf '[reconcile-activations] %s component export-instances failed (exit %s)\n' "${eshu_cli}" "${status}" >&2
  exit "${status}"
fi
{{- end -}}

{{- define "eshu.workflowCoordinatorReconcileChecksum" -}}
{{- printf "%s\n" (include "eshu.workflowCoordinatorReconcileScript" . | trimSuffix "\n") | sha256sum -}}
{{- end -}}

{{- define "eshu.workflowCoordinatorActivationInitContainers" -}}
{{- $root := . -}}
{{- $seen := dict -}}
{{- range $activation := $root.Values.componentExtensionCollector.activations }}
{{- $seed := default (dict) $activation.seed }}
{{- $hash := include "eshu.workflowCoordinatorSeedHash" $activation }}
{{- if not (hasKey $seen $hash) }}
{{- $_ := set $seen $hash true }}
- name: seed-{{ $hash }}
  image: {{ $seed.image | quote }}
  imagePullPolicy: {{ default "IfNotPresent" $seed.pullPolicy }}
  command:
    {{- range $arg := default (list "/collector" "seed") $seed.command }}
    - {{ $arg | quote }}
    {{- end }}
    - --dest
    - {{ include "eshu.workflowCoordinatorSeedDir" (dict "root" $root "hash" $hash) | quote }}
    - --image-ref
    - {{ $seed.image | quote }}
  securityContext:
    {{- toYaml $root.Values.initContainerSecurityContext | nindent 4 }}
  volumeMounts:
    - name: component-home
      mountPath: {{ $root.Values.componentExtensionCollector.componentHome | quote }}
{{- end }}
{{- end }}
- name: reconcile-activations
  image: "{{ include "eshu.coreImage" $root }}"
  imagePullPolicy: {{ $root.Values.image.pullPolicy }}
  command:
    - sh
    - {{ printf "%s/reconcile.sh" (include "eshu.workflowCoordinatorReconcileConfigDir" $root) | quote }}
  env:
    - name: ESHU_HOME
      value: /tmp/.eshu
    - name: HOME
      value: /tmp
    - name: ESHU_COMPONENT_HOME
      value: {{ $root.Values.componentExtensionCollector.componentHome | quote }}
    - name: ESHU_COLLECTOR_INSTANCES_JSON
      value: {{ toJson $root.Values.workflowCoordinator.collectorInstances | quote }}
    - name: ALLOW_IDS
      value: {{ include "eshu.componentCSVList" $root.Values.componentExtensionCollector.allowIds | quote }}
    - name: ALLOW_PUBLISHERS
      value: {{ include "eshu.componentCSVList" $root.Values.componentExtensionCollector.allowPublishers | quote }}
    - name: REVOKE_IDS
      value: {{ include "eshu.componentCSVList" $root.Values.componentExtensionCollector.revokeIds | quote }}
    - name: REVOKE_PUBLISHERS
      value: {{ include "eshu.componentCSVList" $root.Values.componentExtensionCollector.revokePublishers | quote }}
    {{- with $root.Values.componentExtensionCollector.coreVersion }}
    {{- /* eshu component install checks compatibleCore against this; without it a
           main-branch image checks its commit SHA and refuses every install (#9090). */}}
    - name: ESHU_COMPONENT_CORE_VERSION
      value: {{ . | quote }}
    {{- end }}
  securityContext:
    {{- toYaml $root.Values.initContainerSecurityContext | nindent 4 }}
  volumeMounts:
    - name: tmp
      mountPath: /tmp
    - name: workflow-coordinator-config
      mountPath: /config
    - name: component-home
      mountPath: {{ $root.Values.componentExtensionCollector.componentHome | quote }}
    - name: component-activations
      mountPath: {{ include "eshu.componentActivationConfigDir" $root | quote }}
      readOnly: true
    - name: workflow-coordinator-reconcile
      mountPath: {{ include "eshu.workflowCoordinatorReconcileConfigDir" $root | quote }}
      readOnly: true
{{- end -}}
