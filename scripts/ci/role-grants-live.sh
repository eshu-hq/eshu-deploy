#!/usr/bin/env bash
# role-grants-live lane: apply rendered eshu-api role-grant SQL to a live
# PostgreSQL 18 server bootstrapped with Eshu's real production schema in
# 3-role, 4-role audit-isolation, and custom-role modes, verify exact GRANT
# counts (360 / 361), byte-for-byte Helm-vs-script parity (diff -u), idempotent
# re-application, and live pg_catalog privileges.
#
# Usage:
#   ESHU_ROLE_GRANTS_LIVE_DSN="postgres://eshu:pw@127.0.0.1:5432/postgres?sslmode=disable" \
#   ESHU_SCHEMA_BOOTSTRAP_CMD='ESHU_POSTGRES_DSN="$1" /path/to/eshu-corebootstrap -disposable' \
#     bash scripts/ci/role-grants-live.sh
#
# Required environment variables:
#   ESHU_ROLE_GRANTS_LIVE_DSN
#     PostgreSQL 18 superuser DSN used to create/drop scratch databases and roles.
#   ESHU_SCHEMA_BOOTSTRAP_CMD
#     Shell command executed (via `bash -c <cmd> _ <target_dsn>`) for each
#     scratch database with the target database DSN passed as $1,
#     ESHU_TARGET_DB_DSN, and ESHU_POSTGRES_DSN. Must bootstrap Eshu's real
#     schema (e.g., eshu's go/coreserve/internal/corebootstrap -disposable).
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "${repo_root}"

command -v helm >/dev/null 2>&1 || { printf 'role-grants-live: helm is required (see CONTRIBUTING.md)\n' >&2; exit 1; }
command -v psql >/dev/null 2>&1 || { printf 'role-grants-live: psql is required\n' >&2; exit 1; }
command -v python3 >/dev/null 2>&1 || { printf 'role-grants-live: python3 is required (see CONTRIBUTING.md)\n' >&2; exit 1; }
command -v diff >/dev/null 2>&1 || { printf 'role-grants-live: diff is required\n' >&2; exit 1; }

if [[ -z "${ESHU_ROLE_GRANTS_LIVE_DSN:-}" ]]; then
  cat >&2 <<'EOF'
role-grants-live: ESHU_ROLE_GRANTS_LIVE_DSN is required (PostgreSQL 18 superuser DSN).
Example with a throwaway container and eshu's corebootstrap:
  (cd /path/to/eshu/go/coreserve && CGO_ENABLED=1 GOWORK=off GOFLAGS=-mod=readonly go build -o /tmp/eshu-corebootstrap ./internal/corebootstrap)
  docker run -d --name eshu-pg18-grants -e POSTGRES_USER=eshu -e POSTGRES_PASSWORD=eshu -p 127.0.0.1:55432:5432 postgres:18-alpine
  ESHU_ROLE_GRANTS_LIVE_DSN="postgres://eshu:eshu@127.0.0.1:55432/postgres?sslmode=disable" \
    ESHU_SCHEMA_BOOTSTRAP_CMD='ESHU_POSTGRES_DSN="$1" /tmp/eshu-corebootstrap -disposable' \
    bash scripts/ci/role-grants-live.sh
  docker rm -f eshu-pg18-grants
EOF
  exit 1
fi

if [[ -z "${ESHU_SCHEMA_BOOTSTRAP_CMD:-}" ]]; then
  cat >&2 <<'EOF'
role-grants-live: ESHU_SCHEMA_BOOTSTRAP_CMD is required (no synthetic DDL fallback).
Build eshu's corebootstrap binary from eshu-hq/eshu (go/coreserve) and pass it
with -disposable so grants are verified against Eshu's real migration schema:
  (cd /path/to/eshu/go/coreserve && CGO_ENABLED=1 GOWORK=off GOFLAGS=-mod=readonly go build -o /tmp/eshu-corebootstrap ./internal/corebootstrap)
  ESHU_ROLE_GRANTS_LIVE_DSN="postgres://eshu:eshu@127.0.0.1:55432/postgres?sslmode=disable" \
    ESHU_SCHEMA_BOOTSTRAP_CMD='ESHU_POSTGRES_DSN="$1" /tmp/eshu-corebootstrap -disposable' \
    bash scripts/ci/role-grants-live.sh
EOF
  exit 1
fi

admin_dsn="${ESHU_ROLE_GRANTS_LIVE_DSN}"
chart="helm/eshu"
tmp_dir="$(mktemp -d)"

scratch_dbs=(
  "role_grants_3role"
  "role_grants_4role"
  "role_grants_custom"
)
scratch_roles=(
  "eshu_api_read"
  "eshu_api_auth_write"
  "eshu_api_admin_write"
  "eshu_api_audit_write"
  "cust_read"
  "cust_auth"
  "cust_admin"
  "cust_audit"
)

cleanup() {
  local db role
  for db in "${scratch_dbs[@]}"; do
    PGOPTIONS="-c client_min_messages=warning" psql "${admin_dsn}" -v ON_ERROR_STOP=1 -q \
      -c "DROP DATABASE IF EXISTS \"${db}\" WITH (FORCE);" >/dev/null 2>&1 || true
  done
  for role in "${scratch_roles[@]}"; do
    PGOPTIONS="-c client_min_messages=warning" psql "${admin_dsn}" -v ON_ERROR_STOP=1 -q \
      -c "DROP ROLE IF EXISTS \"${role}\";" >/dev/null 2>&1 || true
  done
  rm -rf "${tmp_dir}"
}
trap cleanup EXIT

db_dsn_for() {
  local base_dsn="$1" db_name="$2"
  python3 - "${base_dsn}" "${db_name}" <<'PY'
import sys
from urllib.parse import urlsplit, urlunsplit

parts = urlsplit(sys.argv[1])
print(urlunsplit((parts.scheme, parts.netloc, "/" + sys.argv[2], parts.query, parts.fragment)))
PY
}

# Render helm chart and extract ConfigMap/eshu-api-role-grants data["grants.sql"]
# using Python stdlib only (no third-party PyYAML dependency in CI).
render_configmap_sql() {
  local out_file="$1"
  shift
  local rendered="${tmp_dir}/rendered.yaml"
  helm template eshu "${chart}" --namespace eshu "$@" > "${rendered}"
  python3 - "${rendered}" "${out_file}" <<'PY'
import sys

rendered_path, out_path = sys.argv[1], sys.argv[2]
with open(rendered_path, encoding="utf-8") as fh:
    raw = fh.read()

docs = raw.split("\n---\n")
found_sql = None
for doc in docs:
    lines = doc.splitlines()
    is_cm = any(line.strip() == "kind: ConfigMap" for line in lines)
    is_target = any(line.strip() == "name: eshu-api-role-grants" for line in lines)
    if not (is_cm and is_target):
        continue
    in_data = False
    block_indent = None
    chomp = ""
    sql_lines = []
    for line in lines:
        if not in_data:
            if line == "data:":
                in_data = True
            continue
        if block_indent is None:
            stripped = line.lstrip(" ")
            if stripped.startswith("grants.sql:"):
                header_val = stripped.split(":", 1)[1].strip()
                if not header_val.startswith("|"):
                    raise SystemExit(f"expected block scalar for grants.sql, got: {header_val!r}")
                chomp = header_val[1:]
                block_indent = -1
            continue
        if line and not line.startswith(" "):
            break
        if block_indent == -1:
            if line.strip() == "":
                sql_lines.append("")
                continue
            block_indent = len(line) - len(line.lstrip(" "))
        if len(line) < block_indent:
            if line.strip() == "":
                sql_lines.append("")
                continue
            break
        sql_lines.append(line[block_indent:])
    if chomp != "+":
        while sql_lines and sql_lines[-1] == "":
            sql_lines.pop()
    found_sql = "\n".join(sql_lines) + "\n"
    break

if not found_sql or "GRANT " not in found_sql:
    raise SystemExit("failed to extract non-empty grants.sql from ConfigMap/eshu-api-role-grants")

with open(out_path, "w", encoding="utf-8") as out:
    out.write(found_sql)
PY
}

assert_grant_count() {
  local sql_file="$1" expected="$2" label="$3"
  local actual
  actual="$(awk '/^GRANT / {c++} END {print c+0}' "${sql_file}")"
  if [[ "${actual}" -ne "${expected}" ]]; then
    printf 'role-grants-live: FAIL (%s): expected %s GRANT statements, got %s\n' \
      "${label}" "${expected}" "${actual}" >&2
    exit 1
  fi
}

assert_sql_parity() {
  local helm_sql="$1" script_sql="$2" label="$3"
  if ! diff -u "${helm_sql}" "${script_sql}"; then
    printf 'role-grants-live: FAIL (%s): Helm ConfigMap grants.sql diverged from scripts/render-api-role-grants.sh\n' \
      "${label}" >&2
    exit 1
  fi
}

prepare_scratch_db() {
  local db_name="$1"
  local target_dsn mig_count
  PGOPTIONS="-c client_min_messages=warning" psql "${admin_dsn}" -v ON_ERROR_STOP=1 -q \
    -c "DROP DATABASE IF EXISTS \"${db_name}\" WITH (FORCE);"
  psql "${admin_dsn}" -v ON_ERROR_STOP=1 -q \
    -c "CREATE DATABASE \"${db_name}\";"
  target_dsn="$(db_dsn_for "${admin_dsn}" "${db_name}")"
  ESHU_TARGET_DB_DSN="${target_dsn}" \
    ESHU_POSTGRES_DSN="${target_dsn}" \
    bash -c "${ESHU_SCHEMA_BOOTSTRAP_CMD}" _ "${target_dsn}"
  mig_count="$(psql "${target_dsn}" -v ON_ERROR_STOP=1 -tAc \
    "SELECT count(*) FROM public.eshu_schema_migrations;")"
  if [[ -z "${mig_count}" || "${mig_count}" -le 0 ]]; then
    printf 'role-grants-live: FAIL (%s): public.eshu_schema_migrations has %s rows after bootstrap\n' \
      "${db_name}" "${mig_count:-0}" >&2
    exit 1
  fi
  printf 'role-grants-live: bootstrapped %s (%s migrations)\n' "${db_name}" "${mig_count}"
}

printf 'role-grants-live: %s\n' "$(helm version --short)"
printf 'role-grants-live: %s\n' "$(psql --version)"
pg_version="$(psql "${admin_dsn}" -v ON_ERROR_STOP=1 -tAc "SELECT version();")"
printf 'role-grants-live: server %s\n' "${pg_version}"

# Reset any leftover scratch roles from an aborted prior run before testing.
for role in "${scratch_roles[@]}"; do
  PGOPTIONS="-c client_min_messages=warning" psql "${admin_dsn}" -v ON_ERROR_STOP=1 -q \
    -c "DROP ROLE IF EXISTS \"${role}\";"
done

# ---------------------------------------------------------------------------
# 1. 3-role default mode (folded governance_audit_events grants; 360 GRANTs)
# ---------------------------------------------------------------------------
printf 'role-grants-live: [1/3] 3-role mode (role_grants_3role)\n'
prepare_scratch_db "role_grants_3role"
dsn_3role="$(db_dsn_for "${admin_dsn}" "role_grants_3role")"
sql_3role="${tmp_dir}/grants-3role.sql"
script_3role="${tmp_dir}/script-3role.sql"
render_configmap_sql "${sql_3role}" \
  --set extractedApi.roleGrants.enabled=true \
  --set extractedApi.roleGrants.createRoles=true
bash scripts/render-api-role-grants.sh --create-roles > "${script_3role}"

assert_grant_count "${sql_3role}" 360 "3-role helm"
assert_grant_count "${script_3role}" 360 "3-role script"
assert_sql_parity "${sql_3role}" "${script_3role}" "3-role"

psql "${dsn_3role}" -v ON_ERROR_STOP=1 -q -f "${sql_3role}"
psql "${dsn_3role}" -v ON_ERROR_STOP=1 -q -f "${sql_3role}"
psql "${dsn_3role}" -v ON_ERROR_STOP=1 -q -f "${script_3role}"

psql "${dsn_3role}" -v ON_ERROR_STOP=1 -q <<'SQL'
DO $$
DECLARE
  write_table_grants integer;
  write_col_grants integer;
BEGIN
  -- eshu_api_read: SELECT on granted tables, zero write privileges anywhere in public/eshu_security.
  IF NOT has_any_column_privilege('eshu_api_read', 'public.ingestion_scopes', 'SELECT') THEN
    RAISE EXCEPTION '3-role: eshu_api_read missing SELECT on public.ingestion_scopes';
  END IF;
  IF NOT has_any_column_privilege('eshu_api_read', 'public.repository_refs', 'SELECT') THEN
    RAISE EXCEPTION '3-role: eshu_api_read missing SELECT on public.repository_refs';
  END IF;
  IF NOT has_any_column_privilege('eshu_api_read', 'public.fact_records', 'SELECT') THEN
    RAISE EXCEPTION '3-role: eshu_api_read missing SELECT on public.fact_records';
  END IF;
  IF NOT has_any_column_privilege('eshu_api_read', 'eshu_security.role_policy_state', 'SELECT') THEN
    RAISE EXCEPTION '3-role: eshu_api_read missing SELECT on eshu_security.role_policy_state';
  END IF;

  SELECT count(*) INTO write_table_grants
  FROM information_schema.role_table_grants
  WHERE grantee = 'eshu_api_read'
    AND table_schema IN ('public', 'eshu_security')
    AND privilege_type IN ('INSERT', 'UPDATE', 'DELETE', 'TRUNCATE');
  IF write_table_grants <> 0 THEN
    RAISE EXCEPTION '3-role: eshu_api_read has % unexpected table-level write grants', write_table_grants;
  END IF;

  SELECT count(*) INTO write_col_grants
  FROM pg_catalog.pg_class c
  JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
  WHERE n.nspname IN ('public', 'eshu_security')
    AND c.relkind IN ('r', 'p')
    AND (
      has_table_privilege('eshu_api_read', c.oid, 'INSERT')
      OR has_table_privilege('eshu_api_read', c.oid, 'UPDATE')
      OR has_table_privilege('eshu_api_read', c.oid, 'DELETE')
      OR has_table_privilege('eshu_api_read', c.oid, 'TRUNCATE')
      OR has_any_column_privilege('eshu_api_read', c.oid, 'INSERT')
      OR has_any_column_privilege('eshu_api_read', c.oid, 'UPDATE')
    );
  IF write_col_grants <> 0 THEN
    RAISE EXCEPTION '3-role: eshu_api_read has write privilege on % table(s)', write_col_grants;
  END IF;

  -- eshu_api_auth_write: INSERT on governance_audit_events, zero UPDATE/DELETE/TRUNCATE.
  IF NOT has_column_privilege('eshu_api_auth_write', 'public.governance_audit_events', 'event_id', 'INSERT') THEN
    RAISE EXCEPTION '3-role: eshu_api_auth_write missing INSERT on governance_audit_events';
  END IF;
  IF has_table_privilege('eshu_api_auth_write', 'public.governance_audit_events', 'UPDATE')
     OR has_any_column_privilege('eshu_api_auth_write', 'public.governance_audit_events', 'UPDATE')
     OR has_table_privilege('eshu_api_auth_write', 'public.governance_audit_events', 'DELETE')
     OR has_table_privilege('eshu_api_auth_write', 'public.governance_audit_events', 'TRUNCATE') THEN
    RAISE EXCEPTION '3-role: eshu_api_auth_write has forbidden UPDATE/DELETE/TRUNCATE on governance_audit_events';
  END IF;

  -- eshu_api_admin_write: INSERT and SELECT(event_id) on governance_audit_events, zero UPDATE/DELETE/TRUNCATE.
  IF NOT has_column_privilege('eshu_api_admin_write', 'public.governance_audit_events', 'event_id', 'INSERT') THEN
    RAISE EXCEPTION '3-role: eshu_api_admin_write missing INSERT on governance_audit_events';
  END IF;
  IF NOT has_column_privilege('eshu_api_admin_write', 'public.governance_audit_events', 'event_id', 'SELECT') THEN
    RAISE EXCEPTION '3-role: eshu_api_admin_write missing SELECT(event_id) on governance_audit_events';
  END IF;
  IF has_table_privilege('eshu_api_admin_write', 'public.governance_audit_events', 'UPDATE')
     OR has_any_column_privilege('eshu_api_admin_write', 'public.governance_audit_events', 'UPDATE')
     OR has_table_privilege('eshu_api_admin_write', 'public.governance_audit_events', 'DELETE')
     OR has_table_privilege('eshu_api_admin_write', 'public.governance_audit_events', 'TRUNCATE') THEN
    RAISE EXCEPTION '3-role: eshu_api_admin_write has forbidden UPDATE/DELETE/TRUNCATE on governance_audit_events';
  END IF;
END $$;
SQL
printf 'role-grants-live: [1/3] 3-role mode passed (360 GRANTs + diff -u parity + applied x2 + pg_catalog assertions)\n'

# ---------------------------------------------------------------------------
# 2. 4-role audit-isolated mode (361 GRANTs)
# ---------------------------------------------------------------------------
printf 'role-grants-live: [2/3] 4-role audit-isolated mode (role_grants_4role)\n'
prepare_scratch_db "role_grants_4role"
dsn_4role="$(db_dsn_for "${admin_dsn}" "role_grants_4role")"
sql_4role="${tmp_dir}/grants-4role.sql"
script_4role="${tmp_dir}/script-4role.sql"
render_configmap_sql "${sql_4role}" \
  --set extractedApi.roleGrants.enabled=true \
  --set extractedApi.roleGrants.createRoles=true \
  --set extractedApi.postgres.secretName=eshu-api-postgres \
  --set extractedApi.drain.budgetSeconds=390 \
  --set extractedApi.postgres.auditWrite.enabled=true
bash scripts/render-api-role-grants.sh --create-roles --audit-isolation > "${script_4role}"

assert_grant_count "${sql_4role}" 361 "4-role helm"
assert_grant_count "${script_4role}" 361 "4-role script"
assert_sql_parity "${sql_4role}" "${script_4role}" "4-role"

psql "${dsn_4role}" -v ON_ERROR_STOP=1 -q -f "${sql_4role}"
psql "${dsn_4role}" -v ON_ERROR_STOP=1 -q -f "${sql_4role}"
psql "${dsn_4role}" -v ON_ERROR_STOP=1 -q -f "${script_4role}"

psql "${dsn_4role}" -v ON_ERROR_STOP=1 -q <<'SQL'
DO $$
DECLARE
  priv text;
BEGIN
  -- eshu_api_auth_write: zero write/DDL privileges on governance_audit_events
  -- (retains its censused 14-column SELECT read grant from eshu_api_auth_write.sql).
  FOREACH priv IN ARRAY ARRAY['INSERT', 'UPDATE', 'DELETE', 'TRUNCATE', 'REFERENCES', 'TRIGGER'] LOOP
    IF has_table_privilege('eshu_api_auth_write', 'public.governance_audit_events', priv) THEN
      RAISE EXCEPTION '4-role: eshu_api_auth_write has forbidden table privilege % on governance_audit_events', priv;
    END IF;
  END LOOP;
  FOREACH priv IN ARRAY ARRAY['INSERT', 'UPDATE', 'REFERENCES'] LOOP
    IF has_any_column_privilege('eshu_api_auth_write', 'public.governance_audit_events', priv) THEN
      RAISE EXCEPTION '4-role: eshu_api_auth_write has forbidden column privilege % on governance_audit_events', priv;
    END IF;
  END LOOP;

  -- eshu_api_admin_write: zero privileges of ANY kind (table or column) on governance_audit_events.
  FOREACH priv IN ARRAY ARRAY['SELECT', 'INSERT', 'UPDATE', 'DELETE', 'TRUNCATE', 'REFERENCES', 'TRIGGER'] LOOP
    IF has_table_privilege('eshu_api_admin_write', 'public.governance_audit_events', priv) THEN
      RAISE EXCEPTION '4-role: eshu_api_admin_write has forbidden table privilege % on governance_audit_events', priv;
    END IF;
  END LOOP;
  FOREACH priv IN ARRAY ARRAY['SELECT', 'INSERT', 'UPDATE', 'REFERENCES'] LOOP
    IF has_any_column_privilege('eshu_api_admin_write', 'public.governance_audit_events', priv) THEN
      RAISE EXCEPTION '4-role: eshu_api_admin_write has forbidden column privilege % on governance_audit_events', priv;
    END IF;
  END LOOP;

  -- eshu_api_audit_write: INSERT and SELECT(event_id) on governance_audit_events, zero UPDATE/DELETE/TRUNCATE.
  IF NOT has_column_privilege('eshu_api_audit_write', 'public.governance_audit_events', 'event_id', 'INSERT') THEN
    RAISE EXCEPTION '4-role: eshu_api_audit_write missing INSERT on governance_audit_events';
  END IF;
  IF NOT has_column_privilege('eshu_api_audit_write', 'public.governance_audit_events', 'event_id', 'SELECT') THEN
    RAISE EXCEPTION '4-role: eshu_api_audit_write missing SELECT(event_id) on governance_audit_events';
  END IF;
  IF has_table_privilege('eshu_api_audit_write', 'public.governance_audit_events', 'UPDATE')
     OR has_any_column_privilege('eshu_api_audit_write', 'public.governance_audit_events', 'UPDATE')
     OR has_table_privilege('eshu_api_audit_write', 'public.governance_audit_events', 'DELETE')
     OR has_table_privilege('eshu_api_audit_write', 'public.governance_audit_events', 'TRUNCATE') THEN
    RAISE EXCEPTION '4-role: eshu_api_audit_write has forbidden UPDATE/DELETE/TRUNCATE on governance_audit_events';
  END IF;
END $$;
SQL
printf 'role-grants-live: [2/3] 4-role mode passed (361 GRANTs + diff -u parity + applied x2 + pg_catalog assertions)\n'

# ---------------------------------------------------------------------------
# 3. Custom role names + 4-role audit-isolation mode (361 GRANTs)
# ---------------------------------------------------------------------------
printf 'role-grants-live: [3/3] custom-role mode (role_grants_custom)\n'
prepare_scratch_db "role_grants_custom"
dsn_custom="$(db_dsn_for "${admin_dsn}" "role_grants_custom")"
sql_custom="${tmp_dir}/grants-custom.sql"
script_custom="${tmp_dir}/script-custom.sql"
render_configmap_sql "${sql_custom}" \
  --set extractedApi.roleGrants.enabled=true \
  --set extractedApi.roleGrants.createRoles=true \
  --set extractedApi.postgres.secretName=eshu-api-postgres \
  --set extractedApi.drain.budgetSeconds=390 \
  --set extractedApi.postgres.auditWrite.enabled=true \
  --set extractedApi.roleGrants.roles.read=cust_read \
  --set extractedApi.roleGrants.roles.authWrite=cust_auth \
  --set extractedApi.roleGrants.roles.adminWrite=cust_admin \
  --set extractedApi.roleGrants.roles.auditWrite=cust_audit
bash scripts/render-api-role-grants.sh \
  --create-roles \
  --audit-isolation \
  --read-role cust_read \
  --auth-write-role cust_auth \
  --admin-write-role cust_admin \
  --audit-write-role cust_audit > "${script_custom}"

assert_grant_count "${sql_custom}" 361 "custom 4-role helm"
assert_grant_count "${script_custom}" 361 "custom 4-role script"
assert_sql_parity "${sql_custom}" "${script_custom}" "custom 4-role"

psql "${dsn_custom}" -v ON_ERROR_STOP=1 -q -f "${sql_custom}"
psql "${dsn_custom}" -v ON_ERROR_STOP=1 -q -f "${sql_custom}"
psql "${dsn_custom}" -v ON_ERROR_STOP=1 -q -f "${script_custom}"

psql "${dsn_custom}" -v ON_ERROR_STOP=1 -q <<'SQL'
DO $$
DECLARE
  priv text;
  write_cnt integer;
BEGIN
  IF NOT has_any_column_privilege('cust_read', 'public.ingestion_scopes', 'SELECT') THEN
    RAISE EXCEPTION 'custom: cust_read missing SELECT on public.ingestion_scopes';
  END IF;
  IF NOT has_any_column_privilege('cust_read', 'public.fact_records', 'SELECT') THEN
    RAISE EXCEPTION 'custom: cust_read missing SELECT on public.fact_records';
  END IF;
  SELECT count(*) INTO write_cnt
  FROM pg_catalog.pg_class c
  JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
  WHERE n.nspname IN ('public', 'eshu_security')
    AND c.relkind IN ('r', 'p')
    AND (
      has_table_privilege('cust_read', c.oid, 'INSERT')
      OR has_table_privilege('cust_read', c.oid, 'UPDATE')
      OR has_table_privilege('cust_read', c.oid, 'DELETE')
      OR has_table_privilege('cust_read', c.oid, 'TRUNCATE')
      OR has_any_column_privilege('cust_read', c.oid, 'INSERT')
      OR has_any_column_privilege('cust_read', c.oid, 'UPDATE')
    );
  IF write_cnt <> 0 THEN
    RAISE EXCEPTION 'custom: cust_read has write privilege on % table(s)', write_cnt;
  END IF;

  IF NOT has_column_privilege('cust_audit', 'public.governance_audit_events', 'event_id', 'INSERT') THEN
    RAISE EXCEPTION 'custom: cust_audit missing INSERT on governance_audit_events';
  END IF;
  IF NOT has_column_privilege('cust_audit', 'public.governance_audit_events', 'event_id', 'SELECT') THEN
    RAISE EXCEPTION 'custom: cust_audit missing SELECT(event_id) on governance_audit_events';
  END IF;
  IF has_table_privilege('cust_audit', 'public.governance_audit_events', 'UPDATE')
     OR has_any_column_privilege('cust_audit', 'public.governance_audit_events', 'UPDATE')
     OR has_table_privilege('cust_audit', 'public.governance_audit_events', 'DELETE')
     OR has_table_privilege('cust_audit', 'public.governance_audit_events', 'TRUNCATE') THEN
    RAISE EXCEPTION 'custom: cust_audit has forbidden UPDATE/DELETE/TRUNCATE on governance_audit_events';
  END IF;

  FOREACH priv IN ARRAY ARRAY['INSERT', 'UPDATE', 'DELETE', 'TRUNCATE', 'REFERENCES', 'TRIGGER'] LOOP
    IF has_table_privilege('cust_auth', 'public.governance_audit_events', priv) THEN
      RAISE EXCEPTION 'custom: cust_auth has forbidden table privilege % on governance_audit_events', priv;
    END IF;
  END LOOP;
  FOREACH priv IN ARRAY ARRAY['INSERT', 'UPDATE', 'REFERENCES'] LOOP
    IF has_any_column_privilege('cust_auth', 'public.governance_audit_events', priv) THEN
      RAISE EXCEPTION 'custom: cust_auth has forbidden column privilege % on governance_audit_events', priv;
    END IF;
  END LOOP;

  FOREACH priv IN ARRAY ARRAY['SELECT', 'INSERT', 'UPDATE', 'DELETE', 'TRUNCATE', 'REFERENCES', 'TRIGGER'] LOOP
    IF has_table_privilege('cust_admin', 'public.governance_audit_events', priv) THEN
      RAISE EXCEPTION 'custom: cust_admin has forbidden table privilege % on governance_audit_events', priv;
    END IF;
  END LOOP;
  FOREACH priv IN ARRAY ARRAY['SELECT', 'INSERT', 'UPDATE', 'REFERENCES'] LOOP
    IF has_any_column_privilege('cust_admin', 'public.governance_audit_events', priv) THEN
      RAISE EXCEPTION 'custom: cust_admin has forbidden column privilege % on governance_audit_events', priv;
    END IF;
  END LOOP;
END $$;
SQL
printf 'role-grants-live: [3/3] custom-role mode passed (361 GRANTs + diff -u parity + applied x2 + pg_catalog assertions)\n'

printf 'role-grants-live: pass\n'
