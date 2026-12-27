# Terraform And OpenTofu Remote State Collector Setup

Use this guide to deploy the extracted `eshu-collector-terraform-state`
satellite (`v0.2.0`) through `componentExtensionCollector.activations` and
configure least-privilege read-only access for S3, Google Cloud Storage (GCS),
Azure Blob Storage (AzureRM), and HCP Terraform / Terraform Enterprise
(`remote`/`cloud`) backends.

The legacy in-tree `terraformStateCollector` chart block is retired
(`terraformStateCollector.enabled=true` fails closed). Run the digest-pinned
satellite image instead:

- **Component ID:** `dev.eshu.collector.terraform-state`
- **Component version:** `0.2.0`
- **GA digest pin (`v0.2.0`):**
  `ghcr.io/eshu-hq/eshu-collector-terraform-state@sha256:42ee0dc70cd3b3ddb7700ef189c4267fea2848e3a8985ce5fe18ba2a2ae4815b`

Replace all placeholder account IDs, buckets, storage accounts, hostnames,
organizations, and Secret names before applying. Never place credentials,
tokens, SAS URLs, or connection strings in Helm values or activation `config`
blocks — `ParseLiveConfig` and chart template validation both fail closed on
credential-shaped keys and values.

## Supported Remote State Backends

| Backend (`backend_kind` / `kind`) | Canonical Locator | Authentication Path | Least-Privilege Read-Only Permission | Optional Endpoint / Cloud Env |
| --- | --- | --- | --- | --- |
| AWS S3 (`s3`) | `s3://<bucket>/<key>` | EKS IRSA / ambient AWS credentials; optional cross-account `sts:AssumeRole` | `s3:ListBucket` (prefix listing only), `s3:GetObject`, optional `kms:Decrypt` (SSE-KMS), optional `sts:AssumeRole` | `AWS_S3_ENDPOINT`, `AWS_STS_ENDPOINT` |
| Google Cloud Storage (`gcs`) | `gs://<bucket>/<object>` | GKE Workload Identity / Application Default Credentials (ADC), OAuth2 scope `https://www.googleapis.com/auth/devstorage.read_only` | `roles/storage.objectViewer` bound at the state bucket (or custom `storage.objects.get` for exact seeds only) | `ESHU_TFSTATE_GCS_ENDPOINT` |
| Azure Blob Storage (`azurerm`) | `azurerm://<storage_account_name>/<container_name>/<key>` | AKS Workload Identity / Managed Identity via `azidentity.NewDefaultAzureCredential`, scope `https://storage.azure.com/.default` | `Storage Blob Data Reader` (`2a2b9908-6ea1-4ae2-8e65-a410df84e7d1`) scoped to the state container or storage account | `AZURE_ENVIRONMENT` (`public`, `usgovernment`, `china`), `ESHU_TFSTATE_AZURE_BLOB_ENDPOINT` |
| HCP Terraform / TFE (`remote`, alias `cloud`) | `tfe://<hostname>/<organization>/<workspace>` (default host `app.terraform.io`) | Read-only Team API Token via Kubernetes Secret -> `extraEnv` (`TF_TOKEN_<HOST>` > `ESHU_TFSTATE_TFE_TOKEN` > `TFE_TOKEN`; never `~/.terraformrc`) | Dedicated Team API Token with workspace **Read state only** (no Variables, Runs, Lock/Unlock, or org admin) | `ESHU_TFSTATE_TFE_ENDPOINT` |

Endpoint overrides must be credential-free `https://` base URLs (or loopback
`http://` for local tests; S3 also permits single-label in-cluster names such as
`http://minio:9000`) with no query or fragment. Cloud metadata addresses
(`169.254.0.0/16`, link-local IPv6, `metadata.google.internal`,
`instance-data`) are refused.

## Backend Permissions And Identity Setup

### 1. AWS S3 (`s3`)

Bind the activation pod's Kubernetes ServiceAccount to an EKS IRSA IAM role
(`AWS_ROLE_ARN` and `AWS_WEB_IDENTITY_TOKEN_FILE`), or rely on ambient AWS
workload credentials. Prefix listings automatically skip `.tflock` lockfiles
and `.tfstate.backup` files; explicit `.tflock` seeds fail validation closed.

Attach a bucket-scoped read-only IAM policy. Omit `s3:ListBucket` when every
target is configured as an exact seed (`discovery.seeds`) or keyed
`discovery.backend_filters[].key`. Add `kms:Decrypt` on the bucket CMK when the
bucket uses SSE-KMS (the collector never sends a version selector, so
`s3:GetObjectVersion` is not required):

```json
{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Sid": "ListStateBucket",
      "Effect": "Allow",
      "Action": "s3:ListBucket",
      "Resource": "arn:aws:s3:::example-terraform-state"
    },
    {
      "Sid": "ReadStateObjects",
      "Effect": "Allow",
      "Action": "s3:GetObject",
      "Resource": "arn:aws:s3:::example-terraform-state/env/*"
    }
  ]
}
```

For cross-account scopes (`deployment_mode: central`,
`credential_mode: central_assume_role` with `role_arn` and `external_id`):

- Attach an identity policy on the **workload IRSA role** allowing
  `sts:AssumeRole` on the target central role ARN (optionally conditioned on
  `sts:ExternalId`).
- Attach a **trust policy** (`AssumeRolePolicyDocument`) on the **target
  central role** that trusts the workload IRSA role ARN with a matching
  `sts:ExternalId` condition, and attach the bucket read-only policy above to
  the target central role.

Never grant `s3:PutObject`, `s3:DeleteObject`, `kms:Encrypt`,
`kms:GenerateDataKey`, or DynamoDB lock-table actions.

### 2. Google Cloud Storage (`gcs`)

Bind the collector's Kubernetes ServiceAccount to a Google Service Account via
GKE Workload Identity Federation so Application Default Credentials (ADC)
request the read-only OAuth2 scope
`https://www.googleapis.com/auth/devstorage.read_only`.

Grant `roles/storage.objectViewer` (`storage.objects.get` and
`storage.objects.list`) at the state bucket rather than project-wide:

```bash
gcloud storage buckets add-iam-policy-binding gs://example-terraform-state \
  --member="serviceAccount:eshu-tfstate-reader@example-project.iam.gserviceaccount.com" \
  --role="roles/storage.objectViewer"
```

For CMEK-encrypted buckets, GCS decrypts server-side using the Cloud Storage
service agent (`roles/cloudkms.cryptoKeyDecrypter` on the bucket key), so the
collector needs no direct Cloud KMS permissions. Prefix listings skip `.tflock`
and `.tfstate.backup` automatically; explicit `.tflock` seeds fail closed.
Never grant `roles/storage.objectAdmin`, `roles/storage.admin`, or any write,
delete, or IAM mutation permission.

### 3. Azure Blob Storage (`azurerm`)

Bind the collector's Kubernetes ServiceAccount to an Entra ID Workload Identity
(or Managed Identity) so `azidentity.NewDefaultAzureCredential` acquires tokens
for `https://storage.azure.com/.default`. No SAS token, storage account key, or
connection string is accepted in configuration.

Assign the built-in `Storage Blob Data Reader` role
(`2a2b9908-6ea1-4ae2-8e65-a410df84e7d1`) scoped to the state container (or
storage account):

```bash
az role assignment create \
  --assignee-object-id "<workload-identity-principal-id>" \
  --assignee-principal-type ServicePrincipal \
  --role "Storage Blob Data Reader" \
  --scope "/subscriptions/<sub-id>/resourceGroups/<rg>/providers/Microsoft.Storage/storageAccounts/<storage-account>/blobServices/default/containers/<container>"
```

Set `AZURE_ENVIRONMENT` to `public` (default, `core.windows.net`),
`usgovernment` (`core.usgovcloudapi.net`), or `china`
(`core.chinacloudapi.cn`) for sovereign clouds, and set
`ESHU_TFSTATE_AZURE_BLOB_ENDPOINT` only for trusted HTTPS mirrors or local
Azurite tests. Prefix listings skip `.tflock` and `.tfstate.backup`
automatically; explicit `.tflock` seeds fail closed. Never grant `Storage Blob
Data Contributor`, `Storage Blob Data Owner`, `listKeys`, SAS generation, or
lease/write/delete actions.

### 4. HCP Terraform And Terraform Enterprise (`remote` / `cloud`)

Create a dedicated **Team API Token** scoped only to the target projects or
workspaces with workspace permission **Read state only** (State Versions:
**Read**; Variables: **None**; Runs: **None**; Lock/Unlock: **Disabled**).
Avoid User API Tokens and Organization Owner tokens.

Store the token in a Kubernetes Secret and inject it through the activation's
`extraEnv` `secretKeyRef`. The collector reads tokens strictly from process
environment variables in this precedence order and never reads
`~/.terraformrc`:

1. `TF_TOKEN_<HOST>` — host-specific token where `.` becomes `_` and `-`
   becomes `__` (for example `TF_TOKEN_app_terraform_io` or
   `TF_TOKEN_tfe_my__corp_example`). Checked first so multi-host deployments
   never send a global fallback token to a host with its own token.
2. `ESHU_TFSTATE_TFE_TOKEN` — Eshu-scoped global fallback.
3. `TFE_TOKEN` — generic global fallback.

Pin allowed hostnames on each `target_scopes[]` entry with `allowed_hostnames`
(default hostname `app.terraform.io`). Set `ESHU_TFSTATE_TFE_ENDPOINT` only for
trusted HTTPS mirrors or loopback HTTP tests.

## Embedded Provider Schemas, Redaction, And Safe Degradation

- **Embedded multi-major provider schemas:** `eshu-collector-terraform-state
  v0.2.0` embeds `eshu-sdk/terraformschema v0.1.0` (covering AWS v5/v6,
  Google/Google-Beta, AzureRM, Vault, Snowflake, Datadog, Okta, and more)
  merged with the built-in drift allowlist and hard-sensitive attribute table.
  Attributes marked `sensitive` or `write_only` (including `_wo` paths) fail
  closed across all bundled majors.
- **Optional custom schema override:** To supplement or override bundled
  provider schemas with private/in-house providers, mount a read-only directory
  of `.json` or `.json.gz` `terraform providers schema -json` bundles and set
  `ESHU_TERRAFORM_SCHEMA_DIR` to that mount path. A set-but-missing, empty,
  unreadable, or corrupt directory fails closed.
- **Stable production redaction HMAC key:** Set `ESHU_TFSTATE_REDACTION_KEY`
  from a Kubernetes Secret (`secretKeyRef`) in production so redaction HMAC
  markers remain stable across pod restarts (when unset, the collector falls
  back to an ephemeral per-process CSPRNG key).
- **OpenTofu encrypted state and legacy Terraform state v3:** State documents
  encrypted with OpenTofu state encryption (`unsupported_encrypted_state`) and
  legacy non-v4 state files such as Terraform state `version: 3`
  (`unsupported_state_version`) emit **zero** resource facts and degrade
  cleanly to `ResultPartial` with a classified `terraform_state_warning` fact
  carrying a stable per-candidate key and zero ciphertext or metadata leaks.

## Helm Activation Example

The sanitized example below runs `eshu-collector-terraform-state v0.2.0` as a
digest-pinned activation under `componentExtensionCollector.activations` with
multi-backend `target_scopes`, Kubernetes Secret `extraEnv` passthrough (zero
secret values committed), and all nine `1.0.0` producer grants declared in the
`v0.2.0` manifest:

```yaml
workflowCoordinator:
  enabled: true
  claimPlaneURL: http://eshu-workflow-claim-plane:8080
  deploymentMode: active
  claimsEnabled: true

componentExtensionCollector:
  enabled: true
  trustMode: allowlist
  allowIds: dev.eshu.collector.terraform-state
  allowPublishers: eshu-hq
  extensionEgressPolicyJSON: >-
    {"mode":"restricted","extensions":[{"component_id":"dev.eshu.collector.terraform-state","decision":"allow"}]}
  pollInterval: 30s
  claimLeaseTTL: 5m
  heartbeatInterval: 30s
  activations:
    - instanceId: tfstate-enterprise
      componentId: dev.eshu.collector.terraform-state
      componentVersion: 0.2.0
      mode: scheduled
      scanInterval: 15m
      seed:
        image: ghcr.io/eshu-hq/eshu-collector-terraform-state@sha256:42ee0dc70cd3b3ddb7700ef189c4267fea2848e3a8985ce5fe18ba2a2ae4815b
      host:
        sourceSystem: terraform_state
        scope:
          id: state_snapshot:enterprise:primary
          kind: state_snapshot
      process:
        args: ["--sdk-stdio"]
        stdoutLimitBytes: 33554432
      config:
        limits:
          claimTimeoutSeconds: 240
          maxPayloadBytes: 65536
          maxRecordsPerClaim: 5000
        discovery:
          seeds:
            - kind: s3
              target_scope_id: aws-prod
              bucket: example-terraform-state
              key: env/prod/terraform.tfstate
              region: us-east-1
            - kind: gcs
              target_scope_id: gcp-prod
              bucket: example-gcp-tfstate
              key: env/prod/default.tfstate
            - kind: azurerm
              target_scope_id: azure-prod
              storage_account_name: exampletfstateacct
              container_name: tfstate
              key: prod.terraform.tfstate
            - kind: remote
              target_scope_id: hcp-prod
              hostname: app.terraform.io
              organization: example-org
              workspace: prod-network
        target_scopes:
          - target_scope_id: aws-prod
            provider: aws
            deployment_mode: account_local
            allowed_backends: [s3]
            allowed_regions: [us-east-1]
          - target_scope_id: gcp-prod
            provider: gcp
            allowed_backends: [gcs]
          - target_scope_id: azure-prod
            provider: azure
            allowed_backends: [azurerm]
          - target_scope_id: hcp-prod
            provider: tfe
            allowed_backends: [remote]
            allowed_hostnames: [app.terraform.io]
      grants:
        - kind: terraform_state_snapshot
          schemaVersions: ["1.0.0"]
          scope: terraform_state
          expiresIn: 720h
        - kind: terraform_state_resource
          schemaVersions: ["1.0.0"]
          scope: terraform_state
          expiresIn: 720h
        - kind: terraform_state_output
          schemaVersions: ["1.0.0"]
          scope: terraform_state
          expiresIn: 720h
        - kind: terraform_state_module
          schemaVersions: ["1.0.0"]
          scope: terraform_state
          expiresIn: 720h
        - kind: terraform_state_provider_binding
          schemaVersions: ["1.0.0"]
          scope: terraform_state
          expiresIn: 720h
        - kind: terraform_state_tag_observation
          schemaVersions: ["1.0.0"]
          scope: terraform_state
          expiresIn: 720h
        - kind: terraform_state_warning
          schemaVersions: ["1.0.0"]
          scope: terraform_state
          expiresIn: 720h
        - kind: incident_routing.applied_pagerduty_resource
          schemaVersions: ["1.0.0"]
          scope: terraform_state
          expiresIn: 720h
        - kind: incident_routing.applied_alert_route
          schemaVersions: ["1.0.0"]
          scope: terraform_state
          expiresIn: 720h
      extraEnv:
        - name: ESHU_TFSTATE_REDACTION_KEY
          valueFrom:
            secretKeyRef:
              name: eshu-tfstate-secrets
              key: redaction-key
        - name: TF_TOKEN_app_terraform_io
          valueFrom:
            secretKeyRef:
              name: eshu-tfstate-secrets
              key: tfe-token
```

To split state collection by cloud identity (for example separate EKS IRSA,
GKE Workload Identity, or AKS Workload Identity ServiceAccounts, or distinct
per-state `state_snapshot:*` scopes), declare one activation entry per identity
boundary with its own `instanceId`. Pair this satellite with
`ingester.gitSatellite` (`eshu-collector-git v0.3.0`) so OpenTofu
(`.tofu`/`.tofu.json`/`.tf.json`), `ephemeral`, `_wo`/sensitive redaction,
`lifecycle.enabled`, and modern backend declarations correlate end-to-end.

## Related Docs

- [Run An Extracted Collector](run-an-extracted-collector.md)
- [Helm Collector And Webhook Values](helm-collector-and-webhook-values.md)
- [Helm Runtime Values](helm-runtime-values.md)
- [AWS Cloud Collector IAM Policy And IRSA Setup](aws-collector-iam-policy.md)
- [Upstream Terraform State Collector Configuration](https://github.com/eshu-hq/eshu-collector-terraform-state/blob/v0.2.0/docs/reference/configuration.md)
