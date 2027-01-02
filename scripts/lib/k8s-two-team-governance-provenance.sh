#!/usr/bin/env bash
# SPDX-License-Identifier: MIT
# Copyright (c) 2025-2026 eshu-hq

# capture_k8s_governance_provenance records the configured Neo4j index, the
# node platform, the raw image identity reported by the Pod runtime, and the
# binary-reported version. Kubernetes runtimes may report either the configured
# multi-architecture index or the selected platform child. The caller supplies
# kc() and die() in the current shell.
capture_k8s_governance_provenance() {
	local repo_root="$1"
	local artifacts_dir="$2"
	local neo4j_image="$3"
	local eshu_commit k8s_version neo4j_pod neo4j_node neo4j_arch
	local neo4j_configured_image neo4j_runtime_image_id neo4j_version
	local provenance_file provenance_tmp

	eshu_commit="$(git -C "${repo_root}" rev-parse --short HEAD 2>/dev/null || echo unknown)"
	k8s_version="$(kubectl get nodes -o jsonpath='{.items[0].status.nodeInfo.kubeletVersion}' 2>/dev/null | rg -o '^v[0-9][^[:space:]]*' | head -1 || echo unknown)"
	[[ -n "${k8s_version}" ]] || k8s_version="unknown"
	neo4j_pod="$(kc get pods -l app.kubernetes.io/name=neo4j -o jsonpath='{.items[0].metadata.name}')" \
		|| die "cannot query the running Neo4j pod"
	[[ -n "${neo4j_pod}" ]] || die "cannot resolve the running Neo4j pod"
	neo4j_node="$(kc get pod "${neo4j_pod}" -o jsonpath='{.spec.nodeName}')" \
		|| die "cannot query Neo4j pod node assignment"
	[[ -n "${neo4j_node}" ]] || die "Neo4j pod has no assigned node"
	neo4j_arch="$(kubectl get node "${neo4j_node}" -o jsonpath='{.status.nodeInfo.architecture}')" \
		|| die "cannot query Neo4j node architecture"
	[[ -n "${neo4j_arch}" ]] || die "cannot resolve Neo4j node architecture"
	neo4j_configured_image="$(kc get pod "${neo4j_pod}" -o jsonpath='{.spec.containers[?(@.name=="neo4j")].image}')" \
		|| die "cannot query Neo4j configured image"
	[[ -n "${neo4j_configured_image}" ]] || die "Neo4j pod has no configured container image"
	[[ "${neo4j_configured_image}" == "${neo4j_image}" ]] \
		|| die "Neo4j pod image is ${neo4j_configured_image}, want ${neo4j_image}"
	neo4j_runtime_image_id="$(kc get pod "${neo4j_pod}" -o jsonpath='{.status.containerStatuses[?(@.name=="neo4j")].imageID}')" \
		|| die "cannot query Neo4j runtime imageID"
	[[ -n "${neo4j_runtime_image_id}" ]] || die "Neo4j pod has no runtime imageID"
	neo4j_version="$(kc exec "${neo4j_pod}" -c neo4j -- neo4j version 2>/dev/null | tr -d '\r' | tail -1)" \
		|| die "cannot query Neo4j runtime version"
	# The pinned neo4j:2026-community image self-reports "neo4j 2026.08.1".
	# The caller separately records the immutable index digest; preserve the
	# binary's actual self-report here rather than claiming metadata it does
	# not expose.
	[[ "${neo4j_version}" == "neo4j 2026.08.1" ]] \
		|| die "Neo4j runtime version is ${neo4j_version:-missing}, want the pinned image's honest neo4j 2026.08.1 self-report"

	provenance_file="${artifacts_dir}/provenance.json"
	provenance_tmp="$(mktemp "${artifacts_dir}/.provenance.XXXXXX")"
	if ! jq -n \
		--arg eshu_commit "${eshu_commit}" \
		--arg backend_image "${neo4j_configured_image}" \
		--arg backend_platform "linux/${neo4j_arch}" \
		--arg backend_runtime_image_id "${neo4j_runtime_image_id}" \
		--arg backend_version "${neo4j_version}" \
		--arg kubernetes_version "${k8s_version}" \
		'{
			eshu_commit: $eshu_commit,
			backend: "neo4j",
			backend_image: $backend_image,
			backend_platform: $backend_platform,
			backend_runtime_image_id: $backend_runtime_image_id,
			backend_version: $backend_version,
			backend_source_revision: "unavailable",
			platform: "kubernetes",
			kubernetes_version: $kubernetes_version,
			registry_token_count: 3,
			metrics_handle: ":9464/metrics",
			counts_and_states_only: true
		}' >"${provenance_tmp}"; then
		rm -f "${provenance_tmp}"
		die "cannot serialize Kubernetes provenance"
	fi
	if ! mv "${provenance_tmp}" "${provenance_file}"; then
		rm -f "${provenance_tmp}"
		die "cannot publish Kubernetes provenance"
	fi
}
