#!/usr/bin/env bash
# compose lane: docker compose config validation per Compose file.
#
# Each case mirrors a documented invocation (docs/run-locally/docker-compose.md
# and the file headers): standalone stacks validate alone, overlays validate
# combined with the base they layer on, and remote E2E entrypoints validate
# with the example env file. Standalone validation of an overlay is
# meaningless by design (it is a partial service set), so overlays appear only
# in their documented combos. Fragment overlays with a documented base combo
# (such as compose/fragments/docker-compose.rule-packs.yaml) are validated
# below; remaining standalone fragments are syntax-checked by yamllint in the
# lint lane.
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "${repo_root}"

# The e2e stack's `extends:` entries anchor at the checkout so the same file
# renders from any project directory (eshu CI drives it with its own root).
export ESHU_DEPLOY_CHECKOUT="${ESHU_DEPLOY_CHECKOUT:-${repo_root}}"

command -v docker >/dev/null 2>&1 || { printf 'compose: docker is required (see CONTRIBUTING.md)\n' >&2; exit 1; }
command -v python3 >/dev/null 2>&1 || { printf 'compose: python3 is required (see CONTRIBUTING.md)\n' >&2; exit 1; }

check() {
  printf 'compose: docker compose %s config\n' "$*"
  docker compose "$@" config -q
}

# Standalone stacks.
check -f compose/docker-compose.yaml
check -f compose/docker-compose.neo4j.yml
check -f compose/docker-compose.live-backend-neo4j.yml
check -f compose/docker-compose.demo.yaml
check -f compose/docker-compose.demo.corpus.yaml
check -f compose/docker-compose.e2e.yaml

# Documented overlays on their bases.
ESHU_RULE_PACK_HOST_DIR="${repo_root}/helm/eshu/ci" \
  check -f compose/docker-compose.yaml -f compose/fragments/docker-compose.rule-packs.yaml
ESHU_COLLECTOR_PACK_HOST_DIR="${repo_root}/helm/eshu/ci" \
  check -f compose/docker-compose.yaml -f compose/fragments/docker-compose.collector-http.yaml \
  --profile component-extension-collector
check -f compose/docker-compose.e2e.yaml -f compose/docker-compose.e2e.mutation.yaml
check -f compose/docker-compose.yaml -f compose/docker-compose.telemetry.yml
check -f compose/docker-compose.neo4j.yml -f compose/docker-compose.telemetry.yml
check -f compose/docker-compose.yaml -f compose/docker-compose.tier2-tfstate.yaml
check -f compose/docker-compose.yaml -f compose/docker-compose.tier2-tfstate-v25.yaml
check -f compose/docker-compose.yaml -f compose/docker-compose.read-api-latency-gate.yaml
check -f compose/docker-compose.neo4j.yml -f compose/docker-compose.read-api-latency-gate.yaml

# Remote E2E entrypoint and its opt-in overlays (example env file only).
check --env-file .env.remote-e2e.example -f compose/docker-compose.remote-e2e.yaml
check --env-file .env.remote-e2e.example -f compose/docker-compose.remote-e2e.yaml \
  -f compose/docker-compose.remote-e2e.observability.yaml
check --env-file .env.remote-e2e.example -f compose/docker-compose.remote-e2e.yaml \
  -f compose/docker-compose.remote-e2e.pprof.yaml
check --env-file .env.remote-e2e.example -f compose/docker-compose.remote-e2e.yaml \
  -f compose/docker-compose.remote-e2e.observability.yaml \
  -f compose/docker-compose.remote-e2e.observability.pprof.yaml

# Regression checks for overlay bind-mount and source-root resolution (#95).
tmp_eshu_root="$(mktemp -d)"
trap 'rm -rf "${tmp_eshu_root}"' EXIT

verify_overlay_mounts() {
  local label="$1"
  local check_otel="$2"
  local check_roles="$3"
  local check_eshu_root="$4"
  shift 4

  printf 'compose: verify overlay mounts (%s)\n' "${label}"
  local rendered_json="${tmp_eshu_root}/rendered.json"
  "$@" config --format json >"${rendered_json}"
  python3 - \
    "${rendered_json}" "${label}" "${repo_root}" "${check_otel}" "${check_roles}" "${check_eshu_root}" <<'PY'
import json
import os
import sys

rendered_path, label, repo_root, check_otel, check_roles, eshu_root = sys.argv[1:7]
with open(rendered_path, encoding="utf-8") as fh:
    doc = json.load(fh)
services = doc.get("services") or {}


def canon(path: str) -> str:
    return os.path.realpath(path)


def find_bind(svc_name: str, target: str) -> str:
    svc = services.get(svc_name)
    if not isinstance(svc, dict):
        raise SystemExit(f"{label}: missing service {svc_name}")
    for vol in svc.get("volumes") or []:
        if isinstance(vol, dict) and vol.get("target") == target:
            if vol.get("type") != "bind":
                raise SystemExit(f"{label}: {svc_name} {target} type={vol.get('type')!r}, want 'bind'")
            source = vol.get("source") or ""
            if not source:
                raise SystemExit(f"{label}: {svc_name} {target} has empty source")
            return source
    raise SystemExit(f"{label}: {svc_name} missing bind mount for {target}")


if check_otel == "yes":
    want_otel = canon(os.path.join(repo_root, "observability", "otel-collector-config.yaml"))
    got_otel = find_bind("otel-collector", "/etc/otelcol-contrib/config.yaml")
    if canon(got_otel) != want_otel or not os.path.isfile(got_otel):
        raise SystemExit(f"{label}: otel-collector config mount {got_otel!r} != {want_otel!r} (or not a file)")

if check_roles == "yes":
    want_roles = canon(os.path.join(repo_root, "helm", "eshu", "files", "api-role-grants"))
    got_roles = find_bind("db-api-roles", "/sql")
    if canon(got_roles) != want_roles or not os.path.isdir(got_roles):
        raise SystemExit(f"{label}: db-api-roles /sql mount {got_roles!r} != {want_roles!r} (or not a dir)")

if eshu_root:
    want_root = canon(eshu_root)
    want_fixtures = canon(os.path.join(eshu_root, "tests", "fixtures", "ecosystems"))
    build_count = 0
    app_src_count = 0
    fixtures_count = 0
    for svc_name, svc in services.items():
        if not isinstance(svc, dict):
            continue
        build = svc.get("build")
        if isinstance(build, dict) and build.get("context"):
            build_count += 1
            got_ctx = canon(build["context"])
            if got_ctx != want_root:
                raise SystemExit(f"{label}: {svc_name} build.context={got_ctx!r}, want {want_root!r}")
        for vol in svc.get("volumes") or []:
            if not isinstance(vol, dict):
                continue
            target = vol.get("target")
            source = vol.get("source") or ""
            if target == "/app-src":
                app_src_count += 1
                if canon(source) != want_root:
                    raise SystemExit(f"{label}: {svc_name} /app-src={source!r}, want {want_root!r}")
            elif target == "/fixtures":
                fixtures_count += 1
                if canon(source) != want_fixtures:
                    raise SystemExit(f"{label}: {svc_name} /fixtures={source!r}, want {want_fixtures!r}")
    if build_count == 0 or app_src_count == 0 or fixtures_count == 0:
        raise SystemExit(
            f"{label}: unexpected neo4j source path counts "
            f"build={build_count} app_src={app_src_count} fixtures={fixtures_count}"
        )
PY
}

verify_overlay_mounts \
  "default+telemetry default checkout" "yes" "yes" "" \
  env -u ESHU_DEPLOY_CHECKOUT -u ESHU_REPO_ROOT -u ESHU_FILESYSTEM_HOST_ROOT \
  docker compose -f compose/docker-compose.yaml -f compose/docker-compose.telemetry.yml

verify_overlay_mounts \
  "default+telemetry project-directory" "yes" "yes" "" \
  env -u ESHU_REPO_ROOT -u ESHU_FILESYSTEM_HOST_ROOT ESHU_DEPLOY_CHECKOUT="${repo_root}" \
  docker compose --project-directory "${tmp_eshu_root}" \
  -f compose/docker-compose.yaml -f compose/docker-compose.telemetry.yml

verify_overlay_mounts \
  "neo4j+telemetry ESHU_REPO_ROOT without project-directory" "yes" "yes" "${tmp_eshu_root}" \
  env -u ESHU_DEPLOY_CHECKOUT -u ESHU_FILESYSTEM_HOST_ROOT ESHU_REPO_ROOT="${tmp_eshu_root}" \
  docker compose -f compose/docker-compose.neo4j.yml -f compose/docker-compose.telemetry.yml

verify_overlay_mounts \
  "neo4j+telemetry project-directory + ESHU_DEPLOY_CHECKOUT" "yes" "yes" "${tmp_eshu_root}" \
  env -u ESHU_REPO_ROOT -u ESHU_FILESYSTEM_HOST_ROOT ESHU_DEPLOY_CHECKOUT="${repo_root}" \
  docker compose --project-directory "${tmp_eshu_root}" \
  -f compose/docker-compose.neo4j.yml -f compose/docker-compose.telemetry.yml

verify_overlay_mounts \
  "standalone neo4j ESHU_REPO_ROOT without project-directory" "no" "yes" "${tmp_eshu_root}" \
  env -u ESHU_DEPLOY_CHECKOUT -u ESHU_FILESYSTEM_HOST_ROOT ESHU_REPO_ROOT="${tmp_eshu_root}" \
  docker compose -f compose/docker-compose.neo4j.yml

if [ "${ESHU_COMPOSE_IN_SELF_TEST:-0}" != "1" ]; then
  ESHU_COMPOSE_IN_SELF_TEST=1 bash "${repo_root}/scripts/ci/compose_test.sh"
fi

printf 'compose: pass\n'
