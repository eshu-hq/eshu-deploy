{{/*
Symlink-safe initContainer staging helpers for resolutionEngine.rulePacks
(correlation-pack/v1 via ESHU_RULE_PACK_DIR) and resolutionEngine.plugins
(Tier-3 reducer-sdk/v1alpha1 plugins via ESHU_REDUCER_PLUGINS_DIR).

Why initContainer staging is mandatory: eshu-reducer opens ESHU_RULE_PACK_DIR
with os.OpenRoot and rejects symlinks via Lstat().Mode().IsRegular(). Mounting
a Kubernetes ConfigMap directly onto ESHU_RULE_PACK_DIR fails closed because
kubelet projects ConfigMap entries as symlinks through ..data/. The chart
instead mounts ConfigMaps only on staging initContainers that dereference
manifest.yaml and copy verified regular non-symlink bundle files into a
read-only emptyDir volume shared with the resolution-engine container.
*/}}

{{- define "eshu.rulePacksEnabled" -}}{{- $rp := default (dict) .Values.resolutionEngine.rulePacks -}}{{- if and .Values.resolutionEngine.enabled (default false $rp.enabled) -}}true{{- end -}}{{- end -}}
{{- define "eshu.reducerPluginsEnabled" -}}{{- $pl := default (dict) .Values.resolutionEngine.plugins -}}{{- if and .Values.resolutionEngine.enabled (default false $pl.enabled) -}}true{{- end -}}{{- end -}}
{{- define "eshu.rulePacksConfigMapName" -}}{{- printf "%s-rule-packs" (include "eshu.fullname" .) | trunc 63 | trimSuffix "-" -}}{{- end -}}
{{- define "eshu.reducerPluginsConfigMapName" -}}{{- printf "%s-reducer-plugins" (include "eshu.fullname" .) | trunc 63 | trimSuffix "-" -}}{{- end -}}
{{- define "eshu.rulePacksMountPath" -}}{{- trimSuffix "/" (default "/etc/eshu/rule-packs" (default (dict) .Values.resolutionEngine.rulePacks).mountPath) -}}{{- end -}}
{{- define "eshu.reducerPluginsMountPath" -}}{{- trimSuffix "/" (default "/var/lib/eshu/reducer-plugins" (default (dict) .Values.resolutionEngine.plugins).mountPath) -}}{{- end -}}

{{- define "eshu.rulePacksConfigDir" -}}/etc/eshu/rule-packs-config{{- end -}}
{{- define "eshu.rulePacksStagingDir" -}}/var/run/eshu/rule-packs-staging{{- end -}}
{{- define "eshu.reducerPluginsConfigDir" -}}/etc/eshu/reducer-plugins-config{{- end -}}
{{- define "eshu.reducerPluginsStagingDir" -}}/var/run/eshu/reducer-plugins-staging{{- end -}}

{{- define "eshu.rulePackBundleSeedHash" -}}
{{- $key := dict "image" .image "command" (default (list "/rulepack" "seed") .command) "pullPolicy" (default "IfNotPresent" .pullPolicy) -}}
{{- $key | toJson | sha256sum | trunc 12 -}}
{{- end -}}

{{- define "eshu.reducerPluginSeedHash" -}}
{{- $key := dict "image" .image "command" (default (list "/reducer-plugin" "seed") .command) "pullPolicy" (default "IfNotPresent" .pullPolicy) "resources" (default (dict) .resources) -}}
{{- $key | toJson | sha256sum | trunc 12 -}}
{{- end -}}

{{/*
Canonical rule-pack-manifest/v1 YAML consumed by eshu-reducer LoadExternal.
*/}}
{{- define "eshu.rulePacksManifestYAML" -}}
{{- $rp := default (dict) .Values.resolutionEngine.rulePacks -}}
{{- $entries := list -}}
{{- range $bundle := default (list) $rp.bundles -}}
{{- range $pack := default (list) $bundle.packs -}}
{{- $g := default (dict) $pack.grants -}}
{{- $grants := dict -}}
{{- with $g.nodeLabels }}{{- $_ := set $grants "node_labels" . -}}{{- end -}}
{{- with $g.labels }}{{- $_ := set $grants "labels" . -}}{{- end -}}
{{- with $g.edgeTypes }}{{- $_ := set $grants "edge_types" . -}}{{- end -}}
{{- $entry := dict "file" $pack.file "digest" $pack.digest "domain" $pack.domain "worker_lane" $pack.workerLane "grants" $grants -}}
{{- with $pack.readinessKeyspace }}{{- $_ := set $entry "readiness_keyspace" . -}}{{- end -}}
{{- with $pack.readinessPhase }}{{- $_ := set $entry "readiness_phase" . -}}{{- end -}}
{{- with $pack.readinessEntityKeyPrefixes }}{{- $_ := set $entry "readiness_entity_key_prefixes" . -}}{{- end -}}
{{- with $pack.provenancePrefix }}{{- $_ := set $entry "provenance_prefix" . -}}{{- end -}}
{{- with $pack.evidenceSource }}{{- $_ := set $entry "evidence_source" . -}}{{- end -}}
{{- with $pack.publishKeyspace }}{{- $_ := set $entry "publish_keyspace" . -}}{{- end -}}
{{- with $pack.publishPhase }}{{- $_ := set $entry "publish_phase" . -}}{{- end -}}
{{- if hasKey $pack "retractNodes" }}{{- $_ := set $entry "retract_nodes" $pack.retractNodes -}}{{- end -}}
{{- if hasKey $pack "requireEdgeEndpoints" }}{{- $_ := set $entry "require_edge_endpoints" $pack.requireEdgeEndpoints -}}{{- end -}}
{{- if $pack.edges -}}
{{- $edges := dict -}}
{{- range $edgeType, $binding := $pack.edges -}}
{{- $b := dict "source_label" $binding.sourceLabel "target_label" $binding.targetLabel -}}
{{- with $binding.sourceKey }}{{- $_ := set $b "source_key" . -}}{{- end -}}
{{- with $binding.sourceKeys }}{{- $_ := set $b "source_keys" . -}}{{- end -}}
{{- with $binding.targetKey }}{{- $_ := set $b "target_key" . -}}{{- end -}}
{{- with $binding.targetKeys }}{{- $_ := set $b "target_keys" . -}}{{- end -}}
{{- if hasKey $binding "preserveForeignTargetOwner" }}{{- $_ := set $b "preserve_foreign_target_owner" $binding.preserveForeignTargetOwner -}}{{- end -}}
{{- $_ := set $edges $edgeType $b -}}
{{- end -}}
{{- $_ := set $entry "edges" $edges -}}
{{- end -}}
{{- with $pack.propertyTypes }}{{- $_ := set $entry "property_types" . -}}{{- end -}}
{{- $entries = append $entries $entry -}}
{{- end -}}
{{- end -}}
{{- $doc := dict "api_version" "rule-pack-manifest/v1" "packs" $entries -}}
{{- toYaml $doc -}}
{{- end -}}

{{/*
Canonical deduplicated JSON array of ReducerGrant records.
Input: list of grant maps.
*/}}
{{- define "eshu.renderReducerGrantsJSON" -}}
{{- $seen := dict -}}
{{- $out := list -}}
{{- range $grant := default (list) . -}}
{{- $expiresIn := default "720h" $grant.expiresIn -}}
{{- $revoked := default false $grant.revoked -}}
{{- $key := printf "%s|%s|%s|%s|%s|%s" $grant.producerId $grant.version $grant.surface $grant.name $grant.domain $grant.scope -}}
{{- if not (hasKey $seen $key) -}}
{{- $_ := set $seen $key true -}}
{{- $out = append $out (dict "producer_id" $grant.producerId "version" $grant.version "surface" $grant.surface "name" $grant.name "domain" $grant.domain "scope" $grant.scope "expires_in" $expiresIn "revoked" $revoked) -}}
{{- end -}}
{{- end -}}
{{- toJson $out -}}
{{- end -}}

{{- define "eshu.rulePacksGrantsJSON" -}}
{{- $rp := default (dict) .Values.resolutionEngine.rulePacks -}}
{{- include "eshu.renderReducerGrantsJSON" (default (list) $rp.grants) -}}
{{- end -}}

{{- define "eshu.reducerPluginsGrantsJSON" -}}
{{- $pl := default (dict) .Values.resolutionEngine.plugins -}}
{{- $all := default (list) $pl.grants -}}
{{- range $item := default (list) $pl.items -}}
{{- range $g := default (list) $item.grants -}}
{{- $all = append $all $g -}}
{{- end -}}
{{- end -}}
{{- include "eshu.renderReducerGrantsJSON" $all -}}
{{- end -}}

{{- define "eshu.reducerPluginsManifestYAML" -}}
{{- $pl := default (dict) .Values.resolutionEngine.plugins -}}
{{- $items := list -}}
{{- range $item := default (list) $pl.items -}}
{{- $entry := dict "id" $item.id "publisher" $item.publisher "version" $item.version "image" $item.image "binary_name" (default "plugin" $item.binaryName) "domains" $item.domains -}}
{{- with $item.config }}{{- $_ := set $entry "config" . -}}{{- end -}}
{{- $items = append $items $entry -}}
{{- end -}}
{{- $doc := dict "api_version" "reducer-plugins-manifest/v1alpha1" "plugins" $items -}}
{{- toYaml $doc -}}
{{- end -}}

{{/*
POSIX /bin/sh initContainer staging script for rule packs.
Dereferences the ConfigMap manifest.yaml symlink into a regular file and copies
each verified non-symlink regular pack file into the target emptyDir, then
sweeps the target directory to prove zero symlinks remain.
*/}}
{{- define "eshu.rulePacksStageScript" -}}
{{- $rp := default (dict) .Values.resolutionEngine.rulePacks -}}
set -eu

check_no_symlink_components() (
  base="$1"
  rel="$2"
  cur="${base}"
  IFS='/'
  for part in ${rel}; do
    [ -n "${part}" ] || continue
    cur="${cur}/${part}"
    if [ -L "${cur}" ]; then
      printf '[stage-rule-packs] refusing symlink component %s\n' "${cur}" >&2
      exit 1
    fi
  done
)

walk_no_symlinks() (
  dir="$1"
  for entry in "${dir}"/* "${dir}"/.[!.]* "${dir}"/..?*; do
    [ -e "${entry}" ] || [ -L "${entry}" ] || continue
    if [ -L "${entry}" ]; then
      printf '[stage-rule-packs] staged output contains forbidden symlink %s\n' "${entry}" >&2
      exit 1
    fi
    if [ -d "${entry}" ]; then
      walk_no_symlinks "${entry}"
    elif [ ! -f "${entry}" ]; then
      printf '[stage-rule-packs] staged output contains non-regular file %s\n' "${entry}" >&2
      exit 1
    fi
  done
)

stage_pack_file() (
  bundle_hash="$1"
  rel_path="$2"
  src_root="${RULE_PACKS_STAGING_DIR%/}/${bundle_hash}"
  src="${src_root}/${rel_path}"
  dst="${RULE_PACKS_TARGET_DIR%/}/${rel_path}"

  if [ -L "${src_root}" ]; then
    printf '[stage-rule-packs] refusing symlink bundle root %s\n' "${src_root}" >&2
    exit 1
  fi
  check_no_symlink_components "${src_root}" "${rel_path}"
  if [ ! -f "${src}" ] || [ -L "${src}" ] || [ ! -s "${src}" ]; then
    printf '[stage-rule-packs] missing, empty, or non-regular pack file %s\n' "${src}" >&2
    exit 1
  fi
  dst_dir="$(dirname "${dst}")"
  mkdir -p "${dst_dir}"
  rm -f "${dst}"
  cat "${src}" > "${dst}"
  chmod 0444 "${dst}"
  if [ ! -f "${dst}" ] || [ -L "${dst}" ] || [ ! -s "${dst}" ]; then
    printf '[stage-rule-packs] failed to materialize regular file %s\n' "${dst}" >&2
    exit 1
  fi
)

mkdir -p "${RULE_PACKS_TARGET_DIR}"
rm -rf "${RULE_PACKS_TARGET_DIR:?}"/* "${RULE_PACKS_TARGET_DIR:?}"/.[!.]* "${RULE_PACKS_TARGET_DIR:?}"/..?*
manifest_src="${RULE_PACKS_CONFIG_DIR%/}/manifest.yaml"
manifest_dst="${RULE_PACKS_TARGET_DIR%/}/manifest.yaml"
if [ ! -r "${manifest_src}" ] || [ ! -s "${manifest_src}" ]; then
  printf '[stage-rule-packs] missing or unreadable ConfigMap manifest %s\n' "${manifest_src}" >&2
  exit 1
fi
rm -f "${manifest_dst}"
cat "${manifest_src}" > "${manifest_dst}"
chmod 0444 "${manifest_dst}"
if [ ! -f "${manifest_dst}" ] || [ -L "${manifest_dst}" ] || [ ! -s "${manifest_dst}" ]; then
  printf '[stage-rule-packs] manifest.yaml is not a regular non-symlink file: %s\n' "${manifest_dst}" >&2
  exit 1
fi

{{- range $bundle := default (list) $rp.bundles }}
{{- $hash := include "eshu.rulePackBundleSeedHash" $bundle }}
{{- range $pack := default (list) $bundle.packs }}
stage_pack_file {{ $hash | squote }} {{ $pack.file | squote }}
{{- end }}
{{- end }}

walk_no_symlinks "${RULE_PACKS_TARGET_DIR%/}"
{{- end -}}

{{/*
POSIX /bin/sh initContainer staging script for Tier-3 reducer plugins.
*/}}
{{- define "eshu.reducerPluginsStageScript" -}}
{{- $pl := default (dict) .Values.resolutionEngine.plugins -}}
set -eu

walk_no_symlinks() (
  dir="$1"
  for entry in "${dir}"/* "${dir}"/.[!.]* "${dir}"/..?*; do
    [ -e "${entry}" ] || [ -L "${entry}" ] || continue
    if [ -L "${entry}" ]; then
      printf '[stage-reducer-plugins] staged output contains forbidden symlink %s\n' "${entry}" >&2
      exit 1
    fi
    if [ -d "${entry}" ]; then
      walk_no_symlinks "${entry}"
    elif [ ! -f "${entry}" ]; then
      printf '[stage-reducer-plugins] staged output contains non-regular file %s\n' "${entry}" >&2
      exit 1
    fi
  done
)

stage_plugin() (
  plugin_hash="$1"
  plugin_id="$2"
  binary_name="$3"
  src_dir="${REDUCER_PLUGINS_STAGING_DIR%/}/${plugin_hash}"
  dst_dir="${REDUCER_PLUGINS_TARGET_DIR%/}/${plugin_id}"

  if [ -L "${src_dir}" ]; then
    printf '[stage-reducer-plugins] refusing symlink plugin root %s\n' "${src_dir}" >&2
    exit 1
  fi
  for name in "${binary_name}" "manifest.yaml"; do
    src="${src_dir}/${name}"
    if [ ! -f "${src}" ] || [ -L "${src}" ] || [ ! -s "${src}" ]; then
      printf '[stage-reducer-plugins] missing, empty, or non-regular artifact %s\n' "${src}" >&2
      exit 1
    fi
  done

  mkdir -p "${dst_dir}"
  rm -f "${dst_dir}/${binary_name}" "${dst_dir}/manifest.yaml"
  cat "${src_dir}/${binary_name}" > "${dst_dir}/${binary_name}"
  chmod 0555 "${dst_dir}/${binary_name}"
  cat "${src_dir}/manifest.yaml" > "${dst_dir}/manifest.yaml"
  chmod 0444 "${dst_dir}/manifest.yaml"
)

mkdir -p "${REDUCER_PLUGINS_TARGET_DIR}"
rm -rf "${REDUCER_PLUGINS_TARGET_DIR:?}"/* "${REDUCER_PLUGINS_TARGET_DIR:?}"/.[!.]* "${REDUCER_PLUGINS_TARGET_DIR:?}"/..?*
for cfg in plugins-manifest.yaml reducer-grants.json trust-policy.json; do
  src="${REDUCER_PLUGINS_CONFIG_DIR%/}/${cfg}"
  dst="${REDUCER_PLUGINS_TARGET_DIR%/}/${cfg}"
  if [ ! -r "${src}" ] || [ ! -s "${src}" ]; then
    printf '[stage-reducer-plugins] missing ConfigMap file %s\n' "${src}" >&2
    exit 1
  fi
  rm -f "${dst}"
  cat "${src}" > "${dst}"
  chmod 0444 "${dst}"
done

{{- range $item := default (list) $pl.items }}
{{- $hash := include "eshu.reducerPluginSeedHash" $item }}
stage_plugin {{ $hash | squote }} {{ $item.id | squote }} {{ (default "plugin" $item.binaryName) | squote }}
{{- end }}

walk_no_symlinks "${REDUCER_PLUGINS_TARGET_DIR%/}"
{{- end -}}

{{- define "eshu.rulePacksBundleConfigsJSON" -}}
{{- $rp := default (dict) .Values.resolutionEngine.rulePacks -}}
{{- $out := dict -}}
{{- range $bundle := default (list) $rp.bundles -}}
{{- if gt (len (default (dict) $bundle.config)) 0 -}}
{{- $_ := set $out (toString $bundle.id) $bundle.config -}}
{{- end -}}
{{- end -}}
{{- toJson $out -}}
{{- end -}}

{{- define "eshu.rulePacksChecksum" -}}
{{- $rp := default (dict) .Values.resolutionEngine.rulePacks -}}
{{- $payload := printf "%s\n---\n%s\n---\n%s\n---\n%s\n---\n%s" (include "eshu.rulePacksManifestYAML" .) (include "eshu.rulePacksGrantsJSON" .) (include "eshu.rulePacksBundleConfigsJSON" .) (toJson (default (dict) $rp.trustPolicy)) (include "eshu.rulePacksStageScript" .) -}}
{{- $payload | sha256sum -}}
{{- end -}}

{{- define "eshu.reducerPluginsChecksum" -}}
{{- $pl := default (dict) .Values.resolutionEngine.plugins -}}
{{- $payload := printf "%s\n---\n%s\n---\n%s\n---\n%s" (include "eshu.reducerPluginsManifestYAML" .) (include "eshu.reducerPluginsGrantsJSON" .) (toJson (default (dict) $pl.trustPolicy)) (include "eshu.reducerPluginsStageScript" .) -}}
{{- $payload | sha256sum -}}
{{- end -}}

{{- define "eshu.resolutionEnginePodAnnotations" -}}
{{- $rpOn := eq (include "eshu.rulePacksEnabled" .) "true" -}}
{{- $plOn := eq (include "eshu.reducerPluginsEnabled" .) "true" -}}
{{- if or .Values.podAnnotations $rpOn $plOn }}
annotations:
  {{- if $rpOn }}
  checksum/rule-packs: {{ include "eshu.rulePacksChecksum" . | quote }}
  {{- end }}
  {{- if $plOn }}
  checksum/reducer-plugins: {{ include "eshu.reducerPluginsChecksum" . | quote }}
  {{- end }}
  {{- with .Values.podAnnotations }}
  {{- toYaml . | nindent 2 }}
  {{- end }}
{{- end -}}
{{- end -}}

{{- define "eshu.resolutionEngineInitContainers" -}}
{{- $root := . -}}
{{- $rpOn := eq (include "eshu.rulePacksEnabled" $root) "true" -}}
{{- $plOn := eq (include "eshu.reducerPluginsEnabled" $root) "true" -}}
{{- if or $rpOn $plOn }}
initContainers:
  {{- if $rpOn }}
  {{- $rp := default (dict) $root.Values.resolutionEngine.rulePacks }}
  {{- $seen := dict }}
  {{- range $bundle := default (list) $rp.bundles }}
  {{- $hash := include "eshu.rulePackBundleSeedHash" $bundle }}
  {{- if not (hasKey $seen $hash) }}
  {{- $_ := set $seen $hash true }}
  - name: seed-rulepack-{{ $hash }}
    image: {{ $bundle.image | quote }}
    imagePullPolicy: {{ default "IfNotPresent" $bundle.pullPolicy }}
    command:
      {{- range $arg := default (list "/rulepack" "seed") $bundle.command }}
      - {{ $arg | quote }}
      {{- end }}
      - --dest
      - {{ printf "%s/%s" (include "eshu.rulePacksStagingDir" $root) $hash | quote }}
      - --image-ref
      - {{ $bundle.image | quote }}
    securityContext:
      {{- toYaml $root.Values.initContainerSecurityContext | nindent 6 }}
    volumeMounts:
      - name: rule-packs-staging
        mountPath: {{ include "eshu.rulePacksStagingDir" $root | quote }}
  {{- end }}
  {{- end }}
  - name: stage-rule-packs
    image: "{{ include "eshu.coreImage" $root }}"
    imagePullPolicy: {{ $root.Values.image.pullPolicy }}
    command:
      - sh
      - {{ printf "%s/stage-rule-packs.sh" (include "eshu.rulePacksConfigDir" $root) | quote }}
    env:
      - name: RULE_PACKS_CONFIG_DIR
        value: {{ include "eshu.rulePacksConfigDir" $root | quote }}
      - name: RULE_PACKS_STAGING_DIR
        value: {{ include "eshu.rulePacksStagingDir" $root | quote }}
      - name: RULE_PACKS_TARGET_DIR
        value: {{ include "eshu.rulePacksMountPath" $root | quote }}
    securityContext:
      {{- toYaml $root.Values.initContainerSecurityContext | nindent 6 }}
    volumeMounts:
      - name: rule-packs-config
        mountPath: {{ include "eshu.rulePacksConfigDir" $root | quote }}
        readOnly: true
      - name: rule-packs-staging
        mountPath: {{ include "eshu.rulePacksStagingDir" $root | quote }}
        readOnly: true
      - name: rule-packs
        mountPath: {{ include "eshu.rulePacksMountPath" $root | quote }}
  {{- end }}
  {{- if $plOn }}
  {{- $pl := default (dict) $root.Values.resolutionEngine.plugins }}
  {{- $seenPlugins := dict }}
  {{- range $item := default (list) $pl.items }}
  {{- $hash := include "eshu.reducerPluginSeedHash" $item }}
  {{- if not (hasKey $seenPlugins $hash) }}
  {{- $_ := set $seenPlugins $hash true }}
  - name: seed-plugin-{{ $hash }}
    image: {{ $item.image | quote }}
    imagePullPolicy: {{ default "IfNotPresent" $item.pullPolicy }}
    command:
      {{- range $arg := default (list "/reducer-plugin" "seed") $item.command }}
      - {{ $arg | quote }}
      {{- end }}
      - --dest
      - {{ printf "%s/%s" (include "eshu.reducerPluginsStagingDir" $root) $hash | quote }}
      - --image-ref
      - {{ $item.image | quote }}
    securityContext:
      {{- toYaml $root.Values.initContainerSecurityContext | nindent 6 }}
    {{- with $item.resources }}
    resources:
      {{- toYaml . | nindent 6 }}
    {{- end }}
    volumeMounts:
      - name: reducer-plugins-staging
        mountPath: {{ include "eshu.reducerPluginsStagingDir" $root | quote }}
  {{- end }}
  {{- end }}
  - name: stage-reducer-plugins
    image: "{{ include "eshu.coreImage" $root }}"
    imagePullPolicy: {{ $root.Values.image.pullPolicy }}
    command:
      - sh
      - {{ printf "%s/stage-reducer-plugins.sh" (include "eshu.reducerPluginsConfigDir" $root) | quote }}
    env:
      - name: REDUCER_PLUGINS_CONFIG_DIR
        value: {{ include "eshu.reducerPluginsConfigDir" $root | quote }}
      - name: REDUCER_PLUGINS_STAGING_DIR
        value: {{ include "eshu.reducerPluginsStagingDir" $root | quote }}
      - name: REDUCER_PLUGINS_TARGET_DIR
        value: {{ include "eshu.reducerPluginsMountPath" $root | quote }}
    securityContext:
      {{- toYaml $root.Values.initContainerSecurityContext | nindent 6 }}
    volumeMounts:
      - name: reducer-plugins-config
        mountPath: {{ include "eshu.reducerPluginsConfigDir" $root | quote }}
        readOnly: true
      - name: reducer-plugins-staging
        mountPath: {{ include "eshu.reducerPluginsStagingDir" $root | quote }}
        readOnly: true
      - name: reducer-plugins
        mountPath: {{ include "eshu.reducerPluginsMountPath" $root | quote }}
  {{- end }}
{{- end -}}
{{- end -}}

{{- define "eshu.renderRulePacksAndPluginsEnv" -}}
{{- if eq (include "eshu.rulePacksEnabled" .) "true" }}
- name: ESHU_RULE_PACK_DIR
  value: {{ include "eshu.rulePacksMountPath" . | quote }}
{{- end }}
{{- if eq (include "eshu.reducerPluginsEnabled" .) "true" }}
- name: ESHU_REDUCER_PLUGINS_DIR
  value: {{ include "eshu.reducerPluginsMountPath" . | quote }}
{{- range $item := default (list) .Values.resolutionEngine.plugins.items }}
{{- with $item.env }}
{{- include "eshu.renderEnvMap" . }}
{{- end }}
{{- with $item.extraEnv }}
{{ toYaml . }}
{{- end }}
{{- end }}
{{- end }}
{{- end -}}

{{- define "eshu.resolutionEngineRulePacksAndPluginsVolumeMounts" -}}
{{- if eq (include "eshu.rulePacksEnabled" .) "true" }}
- name: rule-packs
  mountPath: {{ include "eshu.rulePacksMountPath" . | quote }}
  readOnly: true
{{- end }}
{{- if eq (include "eshu.reducerPluginsEnabled" .) "true" }}
- name: reducer-plugins
  mountPath: {{ include "eshu.reducerPluginsMountPath" . | quote }}
  readOnly: true
{{- end }}
{{- end -}}

{{- define "eshu.resolutionEngineRulePacksAndPluginsVolumes" -}}
{{- if eq (include "eshu.rulePacksEnabled" .) "true" }}
- name: rule-packs
  emptyDir: {}
- name: rule-packs-staging
  emptyDir: {}
- name: rule-packs-config
  configMap:
    name: {{ include "eshu.rulePacksConfigMapName" . }}
{{- end }}
{{- if eq (include "eshu.reducerPluginsEnabled" .) "true" }}
- name: reducer-plugins
  emptyDir: {}
- name: reducer-plugins-staging
  emptyDir: {}
- name: reducer-plugins-config
  configMap:
    name: {{ include "eshu.reducerPluginsConfigMapName" . }}
{{- end }}
{{- end -}}
