# eshu-deploy local checks

# `make ci` runs every static PR lane (`ci-lint`, `ci-charts`, `ci-compose`,
# `ci-manifests`, `ci-go`) using the same lane scripts `.github/workflows/ci.yml`
# runs. Run it before pushing; CI must never be the first test of an unproven
# change. The DSN-gated live PostgreSQL 18 lane (`ci-role-grants-live`) runs
# separately against a throwaway container (see CONTRIBUTING.md).
#
# Required local tools (CONTRIBUTING.md): python3 with yamllint, shellcheck,
# helm, docker, kubectl is bootstrapped. Pinned downloads (actionlint,
# kubeconform, kubectl) land in .tools/ (gitignored) on first run.

.PHONY: ci ci-lint ci-charts ci-compose ci-manifests ci-go ci-role-grants-live help

ci: ci-lint ci-charts ci-compose ci-manifests ci-go ## Run all static PR lanes locally (excludes DSN-gated ci-role-grants-live).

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

# Separate DSN-gated lane (not part of `make ci`): requires
# ESHU_ROLE_GRANTS_LIVE_DSN pointing at a live PostgreSQL 18 superuser instance
# (e.g. a throwaway `postgres:18-alpine` Docker container) and
# ESHU_SCHEMA_BOOTSTRAP_CMD pointing at Eshu's `corebootstrap -disposable`.
ci-role-grants-live: ## live PostgreSQL 18 apply + parity + idempotency + pg_catalog proof for role-grant SQL.
	bash scripts/ci/role-grants-live.sh

help: ## List targets.
	@grep -E '^[a-z-]+: ## ' $(MAKEFILE_LIST) | sort | awk -F ': ## ' '{printf "%-20s %s\n", $$1, $$2}'
