# Pinned specs

## `telemetry-registry.v1.json`

Verbatim snapshot of `specs/telemetry-registry.v1.json` from
[eshu-hq/eshu](https://github.com/eshu-hq/eshu) at commit
`9fc34157ee1cd4f579d550c041aebe058dfbc296`. Do not hand-edit it.

`scripts/verify-dashboard-metrics.sh` validates every `eshu_dp_*` metric
referenced by the Grafana dashboards in `grafana/dashboards/` against this
snapshot, and fails closed when the snapshot is missing.

To update it, copy the file from a newer `eshu` commit, record that commit
here and in [the telemetry reference](../docs/reference/telemetry.md), then
run `bash scripts/verify-dashboard-metrics.sh` and fix any dashboard metric
the newer registry no longer carries.
