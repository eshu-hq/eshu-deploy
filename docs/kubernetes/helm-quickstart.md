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

Always pass `--version` with the OCI chart. Published versions are
pre-releases such as `0.0.3-pre-release-58`, and without `--version` Helm
picks the newest stable version instead, which is an older chart. The
`version:` field in [`helm/eshu/Chart.yaml`](../../helm/eshu/Chart.yaml) on
`main` names the newest published chart. Chart versions are immutable; see
[Rollout and Recovery](../rollout-recovery.md).

```bash
export ESHU_CHART_VERSION="0.0.3-pre-release-58"  # version: in helm/eshu/Chart.yaml
helm show chart oci://ghcr.io/eshu-hq/charts/eshu --version "$ESHU_CHART_VERSION"
```

Check that the image tag the chart will run exists before you install, for
example with `docker manifest inspect ghcr.io/eshu-hq/eshu:<tag>`. Set
`image.tag` in your values when you need a different published image.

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
  data-encryption key required by the default `ESHU_AUTH_BOOTSTRAP_MODE=generated`
  bootstrap flow (sealing the initial admin credential) and for scoped-token
  cursor pagination across API and MCP workloads. SSO-first clusters can set
  `ESHU_AUTH_BOOTSTRAP_MODE=sso-only` instead to skip local admin seeding,
  though API and MCP workloads still need the same key if serving scoped-token
  pagination. ([`eshu-deploy#93`](https://github.com/eshu-hq/eshu-deploy/issues/93)
  tracks a dedicated chart value for this Secret.)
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

Mount `eshu-auth-secret-enc-key` read-only and wire
`ESHU_AUTH_SECRET_ENC_KEY_FILE` consistently across the API (`api`,
`extractedApi`) and MCP (`mcpServer`) workloads so every replica shares the
same key:

```yaml
contentStore:
  secretName: eshu-postgres
  dsnKey: dsn

neo4j:
  uri: bolt://neo4j.platform.svc.cluster.local:7687

api:
  env:
    ESHU_AUTH_SECRET_ENC_KEY_FILE: /etc/eshu/auth-enc-key/key
  extraVolumes:
    - name: auth-secret-enc-key
      secret:
        secretName: eshu-auth-secret-enc-key
        defaultMode: 0400
  extraVolumeMounts:
    - name: auth-secret-enc-key
      mountPath: /etc/eshu/auth-enc-key
      readOnly: true

extractedApi:
  env:
    ESHU_AUTH_SECRET_ENC_KEY_FILE: /etc/eshu/auth-enc-key/key
  extraVolumes:
    - name: auth-secret-enc-key
      secret:
        secretName: eshu-auth-secret-enc-key
        defaultMode: 0400
  extraVolumeMounts:
    - name: auth-secret-enc-key
      mountPath: /etc/eshu/auth-enc-key
      readOnly: true

mcpServer:
  env:
    ESHU_AUTH_SECRET_ENC_KEY_FILE: /etc/eshu/auth-enc-key/key
  extraVolumes:
    - name: auth-secret-enc-key
      secret:
        secretName: eshu-auth-secret-enc-key
        defaultMode: 0400
  extraVolumeMounts:
    - name: auth-secret-enc-key
      mountPath: /etc/eshu/auth-enc-key
      readOnly: true

repoSync:
  source:
    mode: githubOrg
    githubOrg: eshu-hq
    rules:
      - type: exact
        value: eshu-hq/eshu
```

For SSO-first clusters that do not want local admin seeding, you can set
`env.ESHU_AUTH_BOOTSTRAP_MODE: sso-only` instead of generating a local admin
credential (keep the `ESHU_AUTH_SECRET_ENC_KEY_FILE` mount if you serve
scoped-token pagination). `defaultMode: 0400` is readable by the Eshu
containers because the chart sets `podSecurityContext.fsGroup: 10001` (matching
the non-root `runAsUser`/`runAsGroup: 10001`).
[`eshu-deploy#93`](https://github.com/eshu-hq/eshu-deploy/issues/93)
tracks replacing these `extraVolumes`/`extraVolumeMounts` blocks with a
dedicated chart value.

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
kubectl -n eshu rollout status deployment/eshu-api
kubectl -n eshu rollout status deployment/eshu-extracted-api
kubectl -n eshu rollout status deployment/eshu-mcp-server
kubectl -n eshu rollout status statefulset/eshu
kubectl -n eshu rollout status deployment/eshu-resolution-engine
```

Exact resource names depend on the release name and chart helpers
(`deployment/eshu-extracted-api` is rendered by default because
`extractedApi.enabled=true`). Use logs, metrics, and `/admin/status` to
diagnose ingester or resolution-engine progress; pod health alone does not
prove indexing is complete.

## 6. Claim the Bootstrap Admin

With the default `ESHU_AUTH_BOOTSTRAP_MODE=generated`, `deploy/eshu-api`
generates a one-time admin credential on first boot and seals it in Postgres
using `ESHU_AUTH_SECRET_ENC_KEY_FILE`. After rollout succeeds:

1. Confirm the cluster is awaiting initial setup (`needs_setup: true`) via your
   ingress or a local port-forward to the API service:

   ```bash
   kubectl -n eshu port-forward svc/eshu-extracted-api 8080:8080
   curl -fsS http://127.0.0.1:8080/api/v0/auth/setup-state
   ```

2. Retrieve the one-time credential either from the one-time startup banner in
   API logs or by running `eshu admin initial-credential` inside the API pod:

   ```bash
   # Option A: read the one-time startup banner from API logs
   kubectl logs -n eshu deploy/eshu-api | grep -A 6 "BOOTSTRAP ADMIN CREDENTIAL"

   # Option B: read the sealed credential directly from the API pod
   kubectl exec -n eshu deploy/eshu-api -- eshu admin initial-credential
   ```

   If the credential needs to be rotated before completion, run
   `kubectl exec -n eshu deploy/eshu-api -- eshu admin reset-initial-credential`.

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
[Rollout and Recovery](../rollout-recovery.md) for breaking changes, migration
notes, and rollback procedures.

## 7. Add Optional Runtimes

Enable collectors one family at a time. Claim-driven collectors require an
active workflow coordinator and collector instances. Provider webhooks run
through `webhookSatellite` and require a reachable core `eshu-webhook-intake`
service deployed outside `helm/eshu` (`webhookSatellite.intake.url`), a
dedicated intake bearer Secret, and the provider's verification Secret.

Use [Collector and Webhook Values](helm-collector-and-webhook-values.md) for
those values and guardrails.
