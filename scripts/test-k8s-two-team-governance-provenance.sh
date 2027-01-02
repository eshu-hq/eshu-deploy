#!/usr/bin/env bash
set -euo pipefail

# Behavioral tests for the Kubernetes governance provenance capture helper.
# The harness fakes cluster reads but exercises the production shell function.

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
helper="${repo_root}/scripts/lib/k8s-two-team-governance-provenance.sh"
driver="${repo_root}/scripts/run-k8s-two-team-governance-proof.sh"
expected_image="neo4j:2026-community@sha256:eabfbb042bdaca2fd5e1950db1329b22c794eee80f0eacc4e7a729d44b2e863f"
expected_image_id="docker-pullable://neo4j@sha256:e702d6b535d9d3ae01ee7b132ec87aa40e23d3f0ace82fbfc344e2048cb81960"

die() {
	printf 'test-k8s-two-team-governance-provenance: %s\n' "$*" >&2
	exit 1
}

[[ -f "${helper}" ]] || die "missing helper: ${helper}"
rg --quiet --fixed-strings 'command -v jq >/dev/null 2>&1 || die "jq is required"' "${driver}" \
	|| die "live driver does not require jq before provenance capture"
# shellcheck source=scripts/lib/k8s-two-team-governance-provenance.sh
. "${helper}"

tmp_root="$(mktemp -d)"
trap 'rm -rf "${tmp_root}"' EXIT

run_capture() (
	set -euo pipefail
	local configured_image="$1"
	local artifacts_dir="$2"
	local requested_image="${3:-${expected_image}}"
	local fail_publish="${4:-false}"
	local fail_read="${5:-}"
	local runtime_version="${6:-neo4j 2026.08.1}"

	die() {
		printf 'fake cluster: %s\n' "$*" >&2
		exit 1
	}
	kc() {
		local joined="$*"
		if [[ -n "${fail_read}" && "${joined}" == *"${fail_read}"* ]]; then
			return 1
		fi
		case "${joined}" in
			'get pods -l app.kubernetes.io/name=neo4j '*) printf 'neo4j-pod' ;;
			*'.spec.nodeName}'*) printf 'worker-a' ;;
			*'.spec.containers[?(@.name=="neo4j")].image}'*) printf '%s' "${configured_image}" ;;
			*'.status.containerStatuses[?(@.name=="neo4j")].imageID}'*) printf '%s' "${expected_image_id}" ;;
			'exec neo4j-pod -c neo4j -- neo4j version') printf '%s\n' "${runtime_version}" ;;
			*) return 1 ;;
		esac
	}
	kubectl() {
		local joined="$*"
		case "${joined}" in
			'get nodes '*) printf 'v1.34.8' ;;
			'get node worker-a '*) printf 'amd64' ;;
			*) return 1 ;;
		esac
	}
	mv() {
		if [[ "${fail_publish}" == true ]]; then
			return 1
		fi
		command mv "$@"
	}

	mkdir -p "${artifacts_dir}"
	capture_k8s_governance_provenance "${repo_root}" "${artifacts_dir}" "${requested_image}"
)

good_dir="${tmp_root}/good"
run_capture "${expected_image}" "${good_dir}" || die "matching Pod image was rejected"
rg --fixed-strings --quiet "\"backend_image\": \"${expected_image}\"" "${good_dir}/provenance.json" \
	|| die "provenance did not record the observed Pod image"
rg --fixed-strings --quiet '"backend": "neo4j"' "${good_dir}/provenance.json" \
	|| die "provenance did not record backend neo4j"

escaped_image=$'registry.example/neo4j:quote"-slash\\-line\ntwo'
escaped_dir="${tmp_root}/escaped"
run_capture "${escaped_image}" "${escaped_dir}" "${escaped_image}" \
	|| die "capture rejected an escapable configured image"
jq -e --arg expected "${escaped_image}" '.backend_image == $expected' \
	"${escaped_dir}/provenance.json" >/dev/null \
	|| die "provenance did not JSON-escape the configured image"

publish_failure_dir="${tmp_root}/publish-failure"
mkdir -p "${publish_failure_dir}"
printf '%s\n' sentinel >"${publish_failure_dir}/provenance.json"
if run_capture "${expected_image}" "${publish_failure_dir}" "${expected_image}" true \
	>/dev/null 2>&1; then
	die "capture accepted a failed atomic publish"
fi
[[ "$(cat "${publish_failure_dir}/provenance.json")" == sentinel ]] \
	|| die "failed publish replaced the existing provenance artifact"
shopt -s nullglob
publish_temps=("${publish_failure_dir}"/.provenance.*)
shopt -u nullglob
((${#publish_temps[@]} == 0)) || die "failed publish left a hidden provenance temp file"

for case_name in tag-only wrong-digest missing-container; do
	case "${case_name}" in
		tag-only) configured_image='neo4j:2026-community' ;;
		wrong-digest) configured_image='neo4j:2026-community@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa' ;;
		missing-container) configured_image='' ;;
	esac
	case_dir="${tmp_root}/${case_name}"
	if run_capture "${configured_image}" "${case_dir}" >/dev/null 2>&1; then
		die "capture accepted ${case_name} Pod image"
	fi
	[[ ! -f "${case_dir}/provenance.json" ]] \
		|| die "capture wrote accepted provenance for ${case_name} Pod image"
done

read_failure_dir="${tmp_root}/read-failure"
read_failure_output=""
if read_failure_output="$(run_capture "${expected_image}" "${read_failure_dir}" \
	"${expected_image}" false 'get pod neo4j-pod' 2>&1)"; then
	die "capture accepted a failed Neo4j pod read"
fi
rg --fixed-strings --quiet 'fake cluster: cannot query Neo4j pod node assignment' \
	<<<"${read_failure_output}" \
	|| die "failed Neo4j pod read did not emit its bounded diagnostic"

wrong_version_dir="${tmp_root}/wrong-version"
wrong_version_output=""
if wrong_version_output="$(run_capture "${expected_image}" "${wrong_version_dir}" \
	"${expected_image}" false '' 'neo4j 0.0.0' 2>&1)"; then
	die "capture accepted a wrong Neo4j version string"
fi
rg --fixed-strings --quiet \
	"fake cluster: Neo4j runtime version is neo4j 0.0.0, want the pinned image's honest neo4j 2026.08.1 self-report" \
	<<<"${wrong_version_output}" \
	|| die "wrong Neo4j version did not emit its bounded diagnostic"
[[ ! -f "${wrong_version_dir}/provenance.json" ]] \
	|| die "capture wrote accepted provenance for a wrong Neo4j version"

# Render the production Neo4j manifests and pin the Kubernetes contract the
# live proof depends on: named Service ports and targetPorts, interpolated
# image and credentials, a probe timeout long enough for cypher-shell, valid
# YAML, and no NornicDB residue.
manifests="${repo_root}/scripts/k8s-two-team-governance-manifests.sh"
[[ -f "${manifests}" ]] || die "missing manifests helper: ${manifests}"
pg_password='test-pg-password'
neo4j_password='test-neo4j-password'
neo4j_image='example.invalid/neo4j:manifest-pin'
seed_image='example.invalid/eshu-gov-seed:test'
# shellcheck source=scripts/k8s-two-team-governance-manifests.sh
. "${manifests}"

neo4j_rendered="${tmp_root}/neo4j-manifest.yaml"
neo4j_manifest >"${neo4j_rendered}" || die "neo4j_manifest failed to render"
if rg --ignore-case --quiet 'nornicdb' "${neo4j_rendered}"; then
	die "rendered neo4j_manifest still mentions nornicdb"
fi
python3 - "${neo4j_rendered}" "${neo4j_image}" "${neo4j_password}" <<'PY' \
	|| die "rendered neo4j_manifest failed YAML or Kubernetes contract checks"
import sys
import yaml

path, expected_image, expected_password = sys.argv[1], sys.argv[2], sys.argv[3]
with open(path, encoding="utf-8") as handle:
    docs = [doc for doc in yaml.safe_load_all(handle) if doc]

if len(docs) != 2:
    raise SystemExit(f"expected Deployment+Service, got {len(docs)} documents")

deploy = next(
    (
        doc
        for doc in docs
        if doc.get("kind") == "Deployment" and doc.get("metadata", {}).get("name") == "neo4j"
    ),
    None,
)
svc = next(
    (
        doc
        for doc in docs
        if doc.get("kind") == "Service" and doc.get("metadata", {}).get("name") == "neo4j"
    ),
    None,
)
if deploy is None or svc is None:
    raise SystemExit("rendered neo4j_manifest missing Deployment/neo4j or Service/neo4j")

container = deploy["spec"]["template"]["spec"]["containers"][0]
if container.get("image") != expected_image:
    raise SystemExit(
        f"Deployment image {container.get('image')!r} != interpolated {expected_image!r}"
    )

timeout = (container.get("readinessProbe") or {}).get("timeoutSeconds")
if timeout != 10:
    raise SystemExit(f"readinessProbe.timeoutSeconds is {timeout!r}, want 10")

env = {
    item.get("name"): item.get("value")
    for item in container.get("env", [])
    if "value" in item
}
want_auth = f"neo4j/{expected_password}"
if env.get("NEO4J_AUTH") != want_auth:
    raise SystemExit(
        f"Deployment NEO4J_AUTH {env.get('NEO4J_AUTH')!r} != {want_auth!r}"
    )

probe_cmd = ((container.get("readinessProbe") or {}).get("exec") or {}).get("command") or []
if expected_password not in probe_cmd:
    raise SystemExit(
        f"readinessProbe command {probe_cmd!r} does not carry the Neo4j password"
    )

ports = svc.get("spec", {}).get("ports", [])
named = {(port.get("name"), port.get("port")) for port in ports}
targets = {(port.get("name"), port.get("targetPort")) for port in ports}
if ("bolt", 7687) not in named:
    raise SystemExit(f"Service/neo4j missing name: bolt on port 7687; got {sorted(named)}")
if ("http", 7474) not in named:
    raise SystemExit(f"Service/neo4j missing name: http on port 7474; got {sorted(named)}")
if ("bolt", 7687) not in targets:
    raise SystemExit(f"Service/neo4j missing bolt targetPort 7687; got {sorted(targets)}")
if ("http", 7474) not in targets:
    raise SystemExit(f"Service/neo4j missing http targetPort 7474; got {sorted(targets)}")
if any(not port.get("name") for port in ports):
    raise SystemExit("Service/neo4j has an unnamed port")
PY

seed_rendered="${tmp_root}/seed-job-manifest.yaml"
seed_job_manifest >"${seed_rendered}" || die "seed_job_manifest failed to render"
if rg --ignore-case --quiet 'nornicdb' "${seed_rendered}"; then
	die "rendered seed_job_manifest still mentions nornicdb"
fi
python3 - "${seed_rendered}" "${neo4j_password}" <<'PY' \
	|| die "rendered seed_job_manifest failed YAML or Neo4j contract checks"
import sys
import yaml

path, expected_password = sys.argv[1], sys.argv[2]
with open(path, encoding="utf-8") as handle:
    docs = [doc for doc in yaml.safe_load_all(handle) if doc]

if len(docs) != 1 or docs[0].get("kind") != "Job":
    raise SystemExit(f"expected one Job document, got {len(docs)} documents")

container = docs[0]["spec"]["template"]["spec"]["containers"][0]
env = {
    item.get("name"): item.get("value")
    for item in container.get("env", [])
    if "value" in item
}
want = {
    "ESHU_GRAPH_BACKEND": "neo4j",
    "DEFAULT_DATABASE": "neo4j",
    "NEO4J_DATABASE": "neo4j",
    "NEO4J_URI": "bolt://neo4j:7687",
    "NEO4J_PASSWORD": expected_password,
}
for key, value in want.items():
    if env.get(key) != value:
        raise SystemExit(f"seed Job {key} {env.get(key)!r} != {value!r}")
PY

verifier="${repo_root}/scripts/verify-k8s-two-team-governance-proof.sh"
[[ -f "${verifier}" ]] || die "missing verifier: ${verifier}"
amd64_digest='sha256:e702d6b535d9d3ae01ee7b132ec87aa40e23d3f0ace82fbfc344e2048cb81960'

write_verify_sidecars() {
	local dest="$1"
	printf '%s\n' \
		'{"tenant":"admin","repository_count":2,"team_a_repo":"repository:team-a","team_b_repo":"repository:team-b"}' \
		>"${dest}/admin.json"
	printf '%s\n' \
		'{"own_repo":"repository:team-a","other_repo":"repository:team-b","api_repository_count":1,"api_own_repo_present":"true","api_own_repo_selector_status":200,"api_own_repo_selector_repository_id":"repository:team-a","api_other_repo_present":"false","api_other_repo_selector_status":403,"mcp_repository_count":1,"mcp_own_repo_present":"true","mcp_own_repo_selector_status":200,"mcp_own_repo_selector_repository_id":"repository:team-a","mcp_other_repo_present":"false","mcp_other_repo_selector_status":403}' \
		>"${dest}/team-a.json"
	printf '%s\n' \
		'{"own_repo":"repository:team-b","other_repo":"repository:team-a","api_repository_count":1,"api_own_repo_present":"true","api_own_repo_selector_status":200,"api_own_repo_selector_repository_id":"repository:team-b","api_other_repo_present":"false","api_other_repo_selector_status":404,"mcp_repository_count":1,"mcp_own_repo_present":"true","mcp_own_repo_selector_status":200,"mcp_own_repo_selector_repository_id":"repository:team-b","mcp_other_repo_present":"false","mcp_other_repo_selector_status":404}' \
		>"${dest}/team-b.json"
	printf '%s\n' '{"api_status":401,"mcp_status":401}' >"${dest}/unauth.json"
	printf '%s\n' \
		'{"applied_count":2,"api_policy_applied":"true","mcp_policy_applied":"true","egress_mode":"restricted"}' \
		>"${dest}/network-policy.json"
}

# Capture records git rev-parse, which becomes "unknown" outside a checkout.
# Pin a fixture commit so the verifier sub-tests stay hermetic.
good_verify_dir="${tmp_root}/verify-good"
mkdir -p "${good_verify_dir}"
jq '.eshu_commit = "abc1234"' "${good_dir}/provenance.json" \
	>"${good_verify_dir}/provenance.json"
write_verify_sidecars "${good_verify_dir}"
bash "${verifier}" --artifacts "${good_verify_dir}" >/dev/null \
	|| die "verifier rejected matching linux/amd64 provenance"

cross_platform_dir="${tmp_root}/verify-cross-platform"
mkdir -p "${cross_platform_dir}"
jq --arg image_id "docker-pullable://neo4j@${amd64_digest}" \
	'.eshu_commit = "abc1234" | .backend_platform = "linux/arm64" | .backend_runtime_image_id = $image_id' \
	"${good_dir}/provenance.json" >"${cross_platform_dir}/provenance.json"
write_verify_sidecars "${cross_platform_dir}"
cross_platform_output=""
if cross_platform_output="$(bash "${verifier}" --artifacts "${cross_platform_dir}" 2>&1)"; then
	die "verifier accepted linux/arm64 paired with the amd64 digest"
fi
rg --fixed-strings --quiet \
	"provenance backend_runtime_image_id 'docker-pullable://neo4j@${amd64_digest}' does not match the linux/arm64 or index digest" \
	<<<"${cross_platform_output}" \
	|| die "cross-platform verifier rejection did not name the linux/arm64 digest mismatch"

spoof_dir="${tmp_root}/verify-spoof"
mkdir -p "${spoof_dir}"
jq --arg image_id "docker-pullable://evilneo4j@${amd64_digest}" \
	'.eshu_commit = "abc1234" | .backend_runtime_image_id = $image_id' \
	"${good_dir}/provenance.json" >"${spoof_dir}/provenance.json"
write_verify_sidecars "${spoof_dir}"
spoof_output=""
if spoof_output="$(bash "${verifier}" --artifacts "${spoof_dir}" 2>&1)"; then
	die "verifier accepted suffix-spoofed docker-pullable://evilneo4j image id"
fi
rg --fixed-strings --quiet \
	"provenance backend_runtime_image_id 'docker-pullable://evilneo4j@${amd64_digest}' is not the expected repository" \
	<<<"${spoof_output}" \
	|| die "spoofed image-id verifier rejection did not name the unexpected repository"

printf 'Kubernetes governance provenance capture self-test passed\n'
