#!/usr/bin/env bash
# Render the verbatim least-privilege Postgres role-grant SQL for eshu-api
# (pinned to eshu-hq/eshu-api@a996919e, minus retired public.aws_freshness_triggers) for out-of-band psql application.
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
sql_dir="${repo_root}/helm/eshu/files/api-role-grants"

audit_isolation=false
create_roles=false
read_role="eshu_api_read"
auth_role="eshu_api_auth_write"
admin_role="eshu_api_admin_write"
audit_role="eshu_api_audit_write"

usage() {
  cat <<'USAGE'
Usage: scripts/render-api-role-grants.sh [options]

Options:
  --audit-isolation         Render 4-role audit-isolation SQL (360 GRANTs, zero
                            excess audit privileges on writers) instead of the
                            default 3-role SQL (359 GRANTs).
  --create-roles            Prepend idempotent CREATE ROLE ... LOGIN blocks.
  --read-role NAME          Override read role identifier (default: eshu_api_read).
  --auth-write-role NAME    Override auth writer identifier (default: eshu_api_auth_write).
  --admin-write-role NAME   Override admin writer identifier (default: eshu_api_admin_write).
  --audit-write-role NAME   Override audit writer identifier (default: eshu_api_audit_write).
  -h, --help                Show this help.
USAGE
}

validate_ident() {
  local label="$1" value="$2"
  if [[ ! "${value}" =~ ^[a-z_][a-z0-9_]*$ ]]; then
    printf 'render-api-role-grants: invalid %s identifier %q (expected ^[a-z_][a-z0-9_]*$)\n' "${label}" "${value}" >&2
    exit 1
  fi
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --audit-isolation) audit_isolation=true; shift ;;
    --create-roles) create_roles=true; shift ;;
    --read-role) read_role="${2:?missing role}"; shift 2 ;;
    --auth-write-role) auth_role="${2:?missing role}"; shift 2 ;;
    --admin-write-role) admin_role="${2:?missing role}"; shift 2 ;;
    --audit-write-role) audit_role="${2:?missing role}"; shift 2 ;;
    -h|--help) usage; exit 0 ;;
    *) printf 'render-api-role-grants: unknown argument: %s\n' "$1" >&2; exit 1 ;;
  esac
done

validate_ident "read-role" "${read_role}"
validate_ident "auth-write-role" "${auth_role}"
validate_ident "admin-write-role" "${admin_role}"
validate_ident "audit-write-role" "${audit_role}"

if [[ "${read_role}" == "${auth_role}" || "${read_role}" == "${admin_role}" || "${read_role}" == "${audit_role}" || "${auth_role}" == "${admin_role}" || "${auth_role}" == "${audit_role}" || "${admin_role}" == "${audit_role}" ]]; then
  printf 'render-api-role-grants: role names must be distinct\n' >&2
  exit 1
fi

if [[ "${create_roles}" == true ]]; then
  roles=("${read_role}" "${auth_role}" "${admin_role}")
  if [[ "${audit_isolation}" == true ]]; then
    roles+=("${audit_role}")
  fi
  for r in "${roles[@]}"; do
    printf 'DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = '\''%s'\'') THEN CREATE ROLE "%s" LOGIN; END IF; END $$;\n' "${r}" "${r}"
  done
  printf '\n'
fi

files=(
  "${sql_dir}/eshu_api_read.sql"
  "${sql_dir}/eshu_api_auth_write.sql"
  "${sql_dir}/eshu_api_admin_write.sql"
)
if [[ "${audit_isolation}" == true ]]; then
  files+=("${sql_dir}/eshu_api_audit_write.sql")
else
  files+=("${sql_dir}/eshu_api_audit_folded.sql")
fi

{
  first=true
  for f in "${files[@]}"; do
    if [[ "${first}" == true ]]; then
      first=false
    else
      printf '\n'
    fi
    cat "${f}"
  done
} | sed \
  -e 's/-- Role: eshu_api_read/-- Role: __ESHU_ROLE_READ__/g' \
  -e 's/-- Role: eshu_api_auth_write/-- Role: __ESHU_ROLE_AUTH_WRITE__/g' \
  -e 's/-- Role: eshu_api_admin_write/-- Role: __ESHU_ROLE_ADMIN_WRITE__/g' \
  -e 's/-- Role: eshu_api_audit_write/-- Role: __ESHU_ROLE_AUDIT_WRITE__/g' \
  -e 's/"eshu_api_read"/"__ESHU_ROLE_READ__"/g' \
  -e 's/"eshu_api_auth_write"/"__ESHU_ROLE_AUTH_WRITE__"/g' \
  -e 's/"eshu_api_admin_write"/"__ESHU_ROLE_ADMIN_WRITE__"/g' \
  -e 's/"eshu_api_audit_write"/"__ESHU_ROLE_AUDIT_WRITE__"/g' \
  -e "s/__ESHU_ROLE_READ__/${read_role}/g" \
  -e "s/__ESHU_ROLE_AUTH_WRITE__/${auth_role}/g" \
  -e "s/__ESHU_ROLE_ADMIN_WRITE__/${admin_role}/g" \
  -e "s/__ESHU_ROLE_AUDIT_WRITE__/${audit_role}/g"
