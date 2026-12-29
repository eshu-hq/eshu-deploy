# AGENTS.md — eshu-deploy

Deployment assets for Eshu: the Helm chart (`helm/eshu`), Compose stacks
(`compose/`), GitOps examples (`gitops/`), Grafana dashboards (`grafana/`),
alert/collector assets (`observability/`), pinned cross-repo snapshots
(`specs/`), and the docs in `docs/`. The Eshu programs themselves live in
[eshu-hq/eshu](https://github.com/eshu-hq/eshu); there is no application
code here, and never commit secrets.

## Working rules

- Read the local docs and the touched templates/tests before editing. The
  Go contract suite under `go/internal/runtime/` pins rendered chart and
  Compose behavior; a template change usually needs a matching test there.
- Any `helm/eshu` content change bumps `version:` in
  `helm/eshu/Chart.yaml` in the same change (published chart versions are
  immutable) and updates the version pins that quote it (`README.md`,
  `docs/getting-started/README.md`, `docs/kubernetes/helm-quickstart.md`,
  `docs/compatibility-matrix.md`).
- Keep files under 500 lines; split templates/tests by concern instead of
  growing one file past the cap (the Go lane enforces this for `.go`).
- `specs/telemetry-registry.v1.json` is a verbatim pinned snapshot from
  `eshu` (see `specs/README.md`). Update it only by copying a newer `eshu`
  commit and recording the new commit in `specs/README.md` and
  `docs/reference/telemetry.md`. Never hand-edit it, and never weaken
  `scripts/verify-dashboard-metrics.sh` to make dashboard drift pass.

## Verification

Run `make ci` before pushing: it runs the same lane bodies as CI
(`scripts/ci/lint.sh`, `charts.sh`, `compose.sh`, `manifests.sh`, `go.sh`).
Targeted checks while iterating:

```bash
helm lint helm/eshu && helm template eshu helm/eshu --namespace eshu >/dev/null
docker compose -f compose/docker-compose.yaml -f compose/docker-compose.telemetry.yml config -q
bash scripts/verify-dashboard-metrics.sh
go test ./go/internal/runtime/ -run '<TestName>' -count=1
```

CI is path-aware (see `CONTRIBUTING.md`): only lanes a change can affect
run, and `ci-complete` is the required context. Do not add gates that pass
vacuously when their inputs are missing; fail closed or skip only with the
reason stated next to the check.
