# Helm Quickstart

Use Helm when you want the supported split-service Kubernetes deployment. Keep
the first install small: API, MCP, ingester, resolution engine, schema
bootstrap, Postgres, and an existing Neo4j graph backend.

## Before You Start

- `kubectl` access to the target cluster, and Helm 3.8 or newer (OCI chart
  support; the chart release workflow uses Helm v4.2.3).
- A Postgres database and a Neo4j instance the cluster can reach. The chart
  installs neither. Neo4j is the supported deployed graph backend. See
  [Prerequisites](prerequisites.md) and [Storage](storage.md).
- No `eshu` source checkout. The chart runs the pre-built Eshu image named by
  `image.repository` and `image.tag` in the chart values (repository
  `ghcr.io/eshu-hq/eshu`).

## Pick A Chart Source

You can install the published chart or the chart in a checkout of this
repository. Both commands below take the same values file.

| Source | Chart reference | Needs |
| --- | --- | --- |
| Published OCI chart | `oci://ghcr.io/eshu-hq/charts/eshu --version <chart-version>` | Helm and network access to `ghcr.io` |
| This repository | `./helm/eshu` | A clone of `eshu-deploy` |

Always pass `--version` with the OCI chart so installs stay pinned.
Versions before `0.1.0` were pre-releases such as `0.0.3-pre-release-58`.
The `version:` field in [`helm/eshu/Chart.yaml`](../../helm/eshu/Chart.yaml)
on `main` names the newest published chart. Chart versions are immutable;
see [Upgrade and Rollback](upgrades-rollbacks.md#release-rollout-and-chart-immutability).

```bash
export ESHU_CHART_VERSION="0.6.1"  # version: in helm/eshu/Chart.yaml
helm show chart oci://ghcr.io/eshu-hq/charts/eshu --version "$ESHU_CHART_VERSION"
```

Check that the image tag the chart will run exists before you install, for
example with `docker manifest inspect ghcr.io/eshu-hq/eshu:<tag>`. Set
`image.tag` or `image.digest` (and `imagePullSecrets` for private mirrors) in
your values when you need a different published image; see
[Helm Values Reference](helm-values.md#core-image-air-gap-and-security).

## 1. Create Namespace

```bash
kubectl create namespace eshu
```

## 2. Create Required Secrets

The chart defaults expect:

- `eshu-api-auth` with key `api-key`
- `eshu-postgres` with key `dsn`
- `eshu-neo4j` with keys `username` and `password`
- `eshu-auth-secret-enc-key` with key `key` — a 32-byte random base64
  data-encryption key injected via `auth.secretEncKey` (`secretKeyRef` as
  `ESHU_AUTH_SECRET_ENC_KEY`) identically onto `api`, `extractedApi`, and
  `mcpServer`. Required by the default `ESHU_AUTH_BOOTSTRAP_MODE=generated`
  bootstrap flow (sealing the initial admin credential) and for scoped-token
  cursor pagination across API and MCP workloads. SSO-first clusters can set
  `env.ESHU_AUTH_BOOTSTRAP_MODE: sso-only` (and clear
  `auth.secretEncKey.secretName: ""` if not serving scoped-token pagination) to
  skip local admin seeding.
- `github-app-credentials` when `repoSync.auth.method=githubApp`
- optional collector credentials only for collectors you enable

For a direct Kubernetes Secret setup:

```bash
kubectl -n eshu create secret generic eshu-api-auth \
  --from-literal=api-key="$ESHU_API_KEY"

kubectl -n eshu create secret generic eshu-postgres \
  --from-literal=dsn="$ESHU_POSTGRES_DSN"

kubectl -n eshu create secret generic eshu-neo4j \
  --from-literal=username="$NEO4J_USERNAME" \
  --from-literal=password="$NEO4J_PASSWORD"

kubectl -n eshu create secret generic eshu-auth-secret-enc-key \
  --from-literal=key="$(openssl rand -base64 32)"

kubectl -n eshu create secret generic github-app-credentials \
  --from-literal=app-id="$GITHUB_APP_ID" \
  --from-literal=installation-id="$GITHUB_INSTALLATION_ID" \
  --from-file=private-key="$GITHUB_APP_PRIVATE_KEY_FILE"
```

For Confluence email/API-token auth:

```bash
kubectl -n eshu create secret generic confluence-collector-credentials \
  --from-literal=email="$CONFLUENCE_EMAIL" \
  --from-literal=api-token="$CONFLUENCE_API_TOKEN"
```

## 3. Write Minimal Values

The chart wires `auth.secretEncKey` (`secretName: eshu-auth-secret-enc-key`,
`key: key` by default) via `valueFrom.secretKeyRef` identically across the API
(`api`, `extractedApi`) and MCP (`mcpServer`) workloads so every replica shares
the same `ESHU_AUTH_SECRET_ENC_KEY`:

```yaml
contentStore:
  secretName: eshu-postgres
  dsnKey: dsn

neo4j:
  uri: bolt://neo4j.platform.svc.cluster.local:7687

auth:
  secretEncKey:
    secretName: eshu-auth-secret-enc-key
    key: key

repoSync:
  source:
    mode: githubOrg
    githubOrg: eshu-hq
    rules:
      - type: exact
        value: eshu-hq/eshu
```

For SSO-first clusters that do not want local admin seeding, set
`env.ESHU_AUTH_BOOTSTRAP_MODE: sso-only` instead of generating a local admin
credential (keep `auth.secretEncKey` set if you serve scoped-token pagination,
or set `auth.secretEncKey.secretName: ""` if you do not). To use a different
Secret name or key, override `auth.secretEncKey.secretName` and
`auth.secretEncKey.key` once at the top level.

> **Upgrading from chart `< 0.2.0`:** Because `auth.secretEncKey.secretName`
> now defaults to `eshu-auth-secret-enc-key`, existing installs using
> `ESHU_AUTH_BOOTSTRAP_MODE=sso-only`/`disabled`, env-seeded admin credentials,
> or a custom `ESHU_AUTH_SECRET_ENC_KEY_FILE` mount without that Secret must
> set `auth.secretEncKey.secretName: ""` before upgrading (or migrate to
> `auth.secretEncKey` and remove the manual `ESHU_AUTH_SECRET_ENC_KEY_FILE`
> override).

The chart defaults already select Neo4j (`env.ESHU_GRAPH_BACKEND: neo4j`,
`DEFAULT_DATABASE: neo4j`, `NEO4J_DATABASE: neo4j`), so the minimal values only
point `neo4j.uri` at your instance. Replace the host with your own service
address.

For EKS-specific ingress, IRSA, and External Secrets guidance, use
[Deploy to EKS](../eks/index.md).

## 4. Render, Then Install

From a checkout of this repository:

```bash
helm template eshu ./helm/eshu -f values.eshu.yaml

scripts/verify-hosted-helm-rollout-proof.sh \
  --out-dir .proof/helm-install \
  --namespace eshu \
  --release eshu \
  -f values.eshu.yaml

scripts/verify-hosted-security-posture.sh -f values.eshu.yaml

helm upgrade --install eshu ./helm/eshu \
  --namespace eshu \
  -f values.eshu.yaml
```

From the published chart, with no checkout:

```bash
helm template eshu oci://ghcr.io/eshu-hq/charts/eshu \
  --version "$ESHU_CHART_VERSION" \
  --namespace eshu \
  -f values.eshu.yaml

helm upgrade --install eshu oci://ghcr.io/eshu-hq/charts/eshu \
  --version "$ESHU_CHART_VERSION" \
  --namespace eshu \
  -f values.eshu.yaml
```

The two `scripts/verify-hosted-*.sh` checks run from a checkout of this
repository and use `./helm/eshu` by default.

The proof script records the chart version, app version, image reference,
rendered workload set, schema-bootstrap hook, and Helm dry-run result before a
cluster change. Use [Helm Rollout Proof](helm-rollout-proof.md) for live
API/MCP readback and upgrade or rollback declarations.

## 5. Check Rollout

```bash
kubectl -n eshu get pods
kubectl -n eshu rollout status deployment/eshu-extracted-api
kubectl -n eshu rollout status deployment/eshu-mcp-server
kubectl -n eshu rollout status statefulset/eshu
kubectl -n eshu rollout status deployment/eshu-resolution-engine
```

Exact resource names depend on the release name and chart helpers
(`deployment/eshu-extracted-api` runs standalone `eshu-api` by default on core
`v0.1.1+`; legacy `deployment/eshu-api` is retired and defaults to
`api.enabled=false`). Use logs, metrics, and `/admin/status` to
diagnose ingester or resolution-engine progress; pod health alone does not
prove indexing is complete.

## 6. Claim the Bootstrap Admin

With the default `ESHU_AUTH_BOOTSTRAP_MODE=generated`, `deploy/eshu-extracted-api`
generates a one-time admin credential on first boot and seals it in Postgres
using `ESHU_AUTH_SECRET_ENC_KEY` (mounted from `auth.secretEncKey`). After
rollout succeeds:

1. Confirm the cluster is awaiting initial setup (`needs_setup: true`) via your
   ingress or a local port-forward to the API service:

   ```bash
   kubectl -n eshu port-forward svc/eshu-extracted-api 8080:8080
   curl -fsS http://127.0.0.1:8080/api/v0/auth/setup-state
   ```

2. Retrieve the one-time credential either from the one-time startup banner in
   API logs or by running `eshu-admin` against Postgres:

   ```bash
   # Option A: read the one-time startup banner from API logs
   kubectl logs -n eshu deploy/eshu-extracted-api | grep -A 6 "BOOTSTRAP ADMIN CREDENTIAL"

   # Option B: read the sealed credential using eshu-admin in the ingester pod
   kubectl exec -n eshu statefulset/eshu -- /usr/local/bin/eshu-admin initial-credential
   ```

   If the credential needs to be rotated before completion, run
   `kubectl exec -n eshu statefulset/eshu -- /usr/local/bin/eshu-admin reset-initial-credential`.

3. Complete initial admin claim and setup either through the Console UI (built
   from [`eshu`](https://github.com/eshu-hq/eshu) `apps/console` and deployed
   separately from `helm/eshu`) or directly via the REST API setup flow
   (`GET /api/v0/auth/setup-state`, `POST /api/v0/auth/setup/claim`,
   `POST /api/v0/auth/setup/admin`, and `POST /api/v0/auth/setup/mfa`), then
   configure SSO or operator accounts. If you set
   `ESHU_AUTH_BOOTSTRAP_MODE=sso-only`, skip this step and sign in through your
   configured OIDC provider.

Before upgrading to a newer chart or app version, review Eshu's
[`CHANGELOG.md`](https://github.com/eshu-hq/eshu/blob/main/CHANGELOG.md) and
[Upgrade and Rollback](upgrades-rollbacks.md) for breaking changes, migration
notes, and rollback procedures.

## 7. Add Optional Runtimes

Enable collectors one family at a time. Claim-driven collectors require an
active workflow coordinator and collector instances. Provider webhooks run
through `webhookSatellite` and require a reachable core `eshu-webhook-intake`
service deployed outside `helm/eshu` (`webhookSatellite.intake.url`), a
dedicated intake bearer Secret, and the provider's verification Secret.

Use [Helm Values Reference](helm-values.md#collectors-workflow-and-webhooks) for
those values and guardrails.
