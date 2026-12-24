# eshu-deploy local checks

# `make ci` runs the same lane bodies the PR gates run
# (.github/workflows/ci.yml calls these scripts, so local and CI judge with
# the same validators). Run it before pushing; CI must never be the first
# test of an unproven change.
#
# Required local tools (CONTRIBUTING.md): python3 with yamllint, shellcheck,
# helm, docker, kubectl is bootstrapped. Pinned downloads (actionlint,
# kubeconform, kubectl) land in .tools/ (gitignored) on first run.

.PHONY: ci ci-lint ci-charts ci-compose ci-manifests ci-go ci-role-grants-live help

ci: ci-lint ci-charts ci-compose ci-manifests ci-go ## Run all PR lanes locally.

ci-lint: ## YAML lint/format, actionlint, shellcheck.
	bash scripts/ci/lint.sh

ci-charts: ## helm lint + template render checks.
	bash scripts/ci/charts.sh

ci-compose: ## docker compose config per documented invocation.
	bash scripts/ci/compose.sh

ci-manifests: ## kustomize builds + helm renders + pinned-schema kubeconform.
	bash scripts/ci/manifests.sh

ci-go: ## gofumpt, golangci-lint, 500-line cap, vet, tidy, govulncheck, Go suite with -race (pinned toolchain).
	bash scripts/ci/go.sh

# Requires ESHU_ROLE_GRANTS_LIVE_DSN pointing at a live PostgreSQL 18 superuser
# instance (e.g. a throwaway `postgres:18-alpine` Docker container).
ci-role-grants-live: ## live PostgreSQL 18 apply + idempotency + pg_catalog proof for role-grant SQL.
	bash scripts/ci/role-grants-live.sh

help: ## List targets.
	@grep -E '^[a-z-]+: ## ' $(MAKEFILE_LIST) | sort | awk -F ': ## ' '{printf "%-20s %s\n", $$1, $$2}'
