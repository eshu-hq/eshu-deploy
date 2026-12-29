#!/usr/bin/env bash
#
# verify-dashboard-metrics.sh — cross-reference every eshu_dp_* metric name
# referenced in Grafana dashboard JSONs against the canonical metric
# registry. In this standalone repo the registry is the pinned snapshot at
# specs/telemetry-registry.v1.json (see specs/README.md for its source
# commit and update workflow); in a full eshu checkout the Go telemetry
# package at go/internal/telemetry/ is used instead when no snapshot is
# present. The check fails closed when neither source exists.
#
# Direction: dashboard → registry only. This gate catches a panel referencing
# a non-existent metric; it intentionally does NOT require every registered
# metric to appear on a dashboard, because not every metric needs a panel.
# A future reader should not expect registry → dashboard coverage here.
#
# Assumption: all metric names in the telemetry package are registered with
# string literals. A metric registered via a constructed (non-literal) name
# would read as an orphan if a dashboard referenced it. This is not the case
# today but is worth noting for future maintainers.
#
# Exit 0 when every dashboard metric resolves to a registered instrument;
# exit non-zero when orphan metrics are found.
#
# Flags:
#   --dashboard PATH   check a single dashboard JSON
#   --table            output a markdown coverage table instead of a pass/fail check
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

instruments_dir="${repo_root}/go/internal/telemetry"
registry_file="${repo_root}/specs/telemetry-registry.v1.json"
dashboards_dir_deploy="${repo_root}/grafana/dashboards"
dashboards_dir_docs="${repo_root}/docs/dashboards"
dashboards_dir_obs="${repo_root}/docs/public/observability/dashboards"

single_dashboard=""
table_mode=0

while [ $# -gt 0 ]; do
  case "$1" in
    --dashboard)
      if [ $# -lt 2 ]; then
        printf 'verify-dashboard-metrics: --dashboard requires a path argument\n' >&2
        exit 2
      fi
      single_dashboard="$2"
      shift 2
      ;;
    --table)
      table_mode=1
      shift
      ;;
    *)
      printf 'verify-dashboard-metrics: unknown flag %s\n' "$1" >&2
      exit 2
      ;;
  esac
done

# grep extraction below distinguishes "no match" (exit 1) from errors
# (exit >1). Fail closed up front if grep itself is missing (exit 127
# would otherwise read as an empty metric list).
command -v grep >/dev/null 2>&1 || { printf 'verify-dashboard-metrics: grep is required\n' >&2; exit 1; }

# Collect dashboard JSON files.
dashboard_files_tmp="$(mktemp)"
metrics_dashboard_tmp="$(mktemp)"
instruments_metrics_tmp="$(mktemp)"
validate_tmp="$(mktemp)"
go_files_tmp="$(mktemp)"
extract_tmp="$(mktemp)"
trap 'rm -f "${dashboard_files_tmp}" "${metrics_dashboard_tmp}" "${instruments_metrics_tmp}" "${validate_tmp}" "${go_files_tmp}" "${extract_tmp}"' EXIT

if [ -n "${single_dashboard}" ]; then
  if [ ! -f "${single_dashboard}" ]; then
    printf 'verify-dashboard-metrics: dashboard file not found: %s\n' "${single_dashboard}" >&2
    exit 1
  fi
  printf '%s\n' "${single_dashboard}" >"${dashboard_files_tmp}"
else
  for dir in "${dashboards_dir_deploy}" "${dashboards_dir_docs}" "${dashboards_dir_obs}"; do
    if [ -d "${dir}" ]; then
      ls "${dir}"/*.json 2>/dev/null >>"${dashboard_files_tmp}" || true
    fi
  done
fi

if [ ! -s "${dashboard_files_tmp}" ]; then
  printf 'verify-dashboard-metrics: no dashboard JSON files found\n' >&2
  exit 0
fi

# Extract every eshu_dp_* metric reference from every dashboard JSON.  We record
# the file path alongside the metric name so --table mode can attribute orphans.
# grep -o prints only the matched names; we capture filenames per-file. A
# dashboard with no eshu_dp_* names is legitimate (grep exit 1); any other
# grep failure (exit >1, e.g. a missing tool) fails closed instead of
# silently reading as "no metrics found".
: >"${metrics_dashboard_tmp}"
while IFS= read -r df; do
  [ -n "${df}" ] || continue
  grep_status=0
  grep -Eo 'eshu_dp_[a-zA-Z0-9_]+' -- "${df}" >"${extract_tmp}" || grep_status=$?
  if [ "${grep_status}" -gt 1 ]; then
    printf 'verify-dashboard-metrics: metric extraction failed for %s (grep exit %d)\n' "${df}" "${grep_status}" >&2
    exit 1
  fi
  sed "s|^|${df} |" "${extract_tmp}" >>"${metrics_dashboard_tmp}"
done <"${dashboard_files_tmp}"

sort -u -o "${metrics_dashboard_tmp}" "${metrics_dashboard_tmp}"

if [ ! -s "${metrics_dashboard_tmp}" ]; then
  printf 'verify-dashboard-metrics: no eshu_dp_* metrics found in dashboard JSONs\n'
  exit 0
fi

if [ ! -f "${registry_file}" ] && [ ! -d "${instruments_dir}" ]; then
  # Fail closed: without the pinned snapshot (standalone eshu-deploy) or a
  # Go telemetry package (full eshu checkout) there is no registry to judge
  # dashboard metrics against, and silently passing hid real drift (#125).
  printf 'verify-dashboard-metrics: metric registry missing: %s\n' "${registry_file}" >&2
  printf 'verify-dashboard-metrics: restore the pinned snapshot (see specs/README.md) or run inside an eshu checkout\n' >&2
  exit 1
fi

registry_source="${registry_file}"
if [ -f "${registry_file}" ]; then
  # Pinned snapshot: every metric name listed anywhere in the registry JSON
  # (data_plane_metrics, runtime_metrics, and any future v1 list) counts as
  # registered. Names are collected generically so a new list in the
  # snapshot cannot silently orphan the dashboards that reference it.
  command -v python3 >/dev/null 2>&1 || { printf 'verify-dashboard-metrics: python3 is required to read %s\n' "${registry_file}" >&2; exit 1; }
  python3 - "${registry_file}" >"${instruments_metrics_tmp}" <<'PY'
import json
import sys

with open(sys.argv[1], encoding="utf-8") as fh:
    registry = json.load(fh)

names = set()


def collect(node):
    if isinstance(node, list):
        for item in node:
            collect(item)
    elif isinstance(node, dict):
        for value in node.values():
            collect(value)
    elif isinstance(node, str) and node.startswith("eshu_"):
        names.add(node)


collect(registry)
for name in sorted(names):
    print(name)
PY
else
  registry_source="${instruments_dir}"
  # instruments_metrics_tmp: every eshu_dp_* name registered anywhere in the
  # telemetry package (instruments.go plus per-metric registration files).
  # python3 does the extraction so \s can match across newlines between the
  # constructor open paren and the metric name. Test files are excluded: their
  # literals are fixtures, not registrations. Full-line comments are stripped
  # per file before extraction so a constructor-shaped literal in a doc-comment
  # usage example does not count as a registration (false-green). Inline
  # trailing comments are NOT stripped: that needs a Go-aware strip, and no
  # such instance exists today.
  command -v python3 >/dev/null 2>&1 || { printf 'verify-dashboard-metrics: python3 is required to read %s\n' "${instruments_dir}" >&2; exit 1; }
  find "${instruments_dir}" -type f -name '*.go' ! -name '*_test.go' | sort >"${go_files_tmp}"
  python3 - "${go_files_tmp}" >"${instruments_metrics_tmp}" <<'PY'
import re
import sys

constructor = re.compile(
    r'\.(?:Int64|Float64)(?:Counter|Histogram|UpDownCounter|Gauge'
    r'|ObservableGauge|ObservableCounter|ObservableUpDownCounter)'
    r'\(\s*"([a-zA-Z0-9_]+)"'
)
comment_line = re.compile(r'^\s*(//|\*|/\*)')

names = set()
with open(sys.argv[1], encoding="utf-8") as fh:
    go_files = [line.strip() for line in fh if line.strip()]
for go_file in go_files:
    with open(go_file, encoding="utf-8") as fh:
        text = "\n".join(
            line for line in fh.read().splitlines()
            if not comment_line.match(line)
        )
    for name in constructor.findall(text):
        if name.startswith("eshu_dp_"):
            names.add(name)
for name in sorted(names):
    print(name)
PY
fi

if [ ! -s "${instruments_metrics_tmp}" ]; then
  printf 'verify-dashboard-metrics: no eshu_dp_* metrics found in %s\n' "${registry_source}" >&2
  exit 1
fi

# is_registered <name> returns 0 when the metric (or its _bucket/_count/_sum
# -stripped base) appears in the telemetry package, 1 otherwise.
is_registered() {
  local name="$1"
  local base
  grep -qxF -- "${name}" "${instruments_metrics_tmp}" && return 0
  base="${name%_bucket}"
  [ "${base}" != "${name}" ] && grep -qxF -- "${base}" "${instruments_metrics_tmp}" && return 0
  base="${name%_count}"
  [ "${base}" != "${name}" ] && grep -qxF -- "${base}" "${instruments_metrics_tmp}" && return 0
  base="${name%_sum}"
  [ "${base}" != "${name}" ] && grep -qxF -- "${base}" "${instruments_metrics_tmp}" && return 0
  return 1
}

# Build a validated list: file metric status.
: >"${validate_tmp}"
while IFS=' ' read -r file metric; do
  [ -n "${metric}" ] || continue
  if is_registered "${metric}"; then
    printf '%s %s ok\n' "${file}" "${metric}" >>"${validate_tmp}"
  else
    printf '%s %s orphan\n' "${file}" "${metric}" >>"${validate_tmp}"
  fi
done <"${metrics_dashboard_tmp}"

# --- table mode: emit a markdown coverage table ------------------------------
if [ "${table_mode}" -eq 1 ]; then
  printf '| Dashboard | Metric | Found in telemetry package | Status |\n'
  printf '| --- | --- | --- | --- |\n'
  while IFS=' ' read -r file metric status; do
    dash="$(basename "${file}")"
    if [ "${status}" = "ok" ]; then
      printf '| %s | `%s` | yes | ok |\n' "${dash}" "${metric}"
    else
      printf '| %s | `%s` | no | <strong>ORPHAN</strong> |\n' "${dash}" "${metric}"
    fi
  done <"${validate_tmp}"
  exit 0
fi

# --- pass / fail check mode --------------------------------------------------
orphan_count="$(awk '$NF == "orphan" { count++ } END { print count + 0 }' "${validate_tmp}")"

if [ "${orphan_count}" -eq 0 ]; then
  count="$(wc -l <"${validate_tmp}" | tr -d ' ')"
  printf 'verify-dashboard-metrics: %d dashboard metrics checked, 0 orphans\n' "${count}"
  exit 0
fi

# Build a report for stderr.
{
  printf 'verify-dashboard-metrics: %d orphan dashboard metric(s) detected\n' "${orphan_count}"
  printf '\nThe following dashboard metrics are not registered in %s:\n\n' "${registry_source}"
  grep ' orphan$' -- "${validate_tmp}" | while IFS=' ' read -r file metric _; do
    printf '  %s → %s\n' "$(basename "${file}")" "${metric}"
  done
  printf '\nFix: register the missing metric in the registry source (%s), refresh the\n' "${registry_source}"
  printf '     pinned snapshot, or remove the orphan reference from the dashboard.\n'
} >&2
exit 1
