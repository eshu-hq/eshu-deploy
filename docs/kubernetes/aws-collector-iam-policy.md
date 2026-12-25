# AWS Cloud Collector IAM Policy And IRSA Setup

Use this guide to provision the least-privilege AWS IAM read-only policy and
EKS IAM Roles for Service Accounts (IRSA) binding for `awsCloudCollector`.

The policy below grants exact parity with the 114 read-only AWS IAM actions
across all 26 supported services in the
[AWS Cloud Collector IAM reference](https://github.com/eshu-hq/eshu-collector-aws-cloud/blob/main/docs/reference/iam-readonly-policy.md):
90 baseline actions plus 24 attack-surface additions (`eshu-hq/eshu#12304`)
covering `autoscaling`, `cloudtrail`, `guardduty`, `opensearch`, `vpc`,
`wafv2`, EC2 launch templates, ELBv2 attributes/target health, and Route 53
private zone VPC associations. No Helm reducer lane changes are required for
these collectors.

Replace placeholder account IDs (`111122223333`, `222233334444`), regions, OIDC
provider IDs, and role names with your environment values before applying.

## IRSA And Helm Configuration

The AWS cloud collector authenticates exclusively through the ambient AWS
credential chain (IRSA web identity, task/instance role, or environment
credentials) plus optional cross-account `sts:AssumeRole`. Static AWS access
keys are rejected in collector configuration. Before reading any service, the
collector calls `sts:GetCallerIdentity` to verify that the active credentials
match `target_scopes.account_id`.

### 1. Create the IAM role trust policy (EKS IRSA)

Create a dedicated IAM role trusted only by the collector's Kubernetes
ServiceAccount in your EKS cluster's OIDC provider. When
`awsCloudCollector.serviceAccount.create: true` is set with an empty `name`,
the chart creates `<fullname>-aws-cloud-collector` (`<release>-aws-cloud-collector`
when `<release>` contains `eshu`, otherwise `<release>-eshu-aws-cloud-collector`;
for example, `eshu-aws-cloud-collector` for release `eshu` in namespace `eshu`).

```json
{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Effect": "Allow",
      "Principal": {
        "Federated": "arn:aws:iam::111122223333:oidc-provider/oidc.eks.us-east-1.amazonaws.com/id/EXAMPLEOIDCID00000000000000000000"
      },
      "Action": "sts:AssumeRoleWithWebIdentity",
      "Condition": {
        "StringEquals": {
          "oidc.eks.us-east-1.amazonaws.com/id/EXAMPLEOIDCID00000000000000000000:aud": "sts.amazonaws.com",
          "oidc.eks.us-east-1.amazonaws.com/id/EXAMPLEOIDCID00000000000000000000:sub": "system:serviceaccount:eshu:eshu-aws-cloud-collector"
        }
      }
    }
  ]
}
```

### 2. Wire `awsCloudCollector.serviceAccount.*` in Helm values

Enable a dedicated ServiceAccount so AWS IAM permissions stay isolated to the
collector pod instead of falling back to the chart's shared ServiceAccount.
When `ecs` is included in `allowed_services`, also point
`awsCloudCollector.redaction.secretName` at a Kubernetes Secret so the chart
injects `ESHU_AWS_REDACTION_KEY` via `secretKeyRef`.

```yaml
workflowCoordinator:
  enabled: true
  claimPlaneURL: http://eshu-workflow-claim-plane:8080
  deploymentMode: active
  claimsEnabled: true
  # collectorInstances: [...]  # required when claimsEnabled: true

awsCloudCollector:
  enabled: true
  instanceId: aws-cloud-primary
  # collectorInstances: [...]  # required when enabled: true
  serviceAccount:
    create: true
    name: ""
    annotations:
      eks.amazonaws.com/role-arn: arn:aws:iam::111122223333:role/eshu-aws-collector-readonly
  redaction:
    secretName: eshu-aws-redaction
    keyKey: redaction-key
```

If your platform pre-provisions ServiceAccounts outside Helm, set
`awsCloudCollector.serviceAccount.create: false` and set
`awsCloudCollector.serviceAccount.name` to that existing ServiceAccount name.
See [Helm Collector And Webhook Values](helm-collector-and-webhook-values.md)
for the full `collectorInstances` and workflow-coordinator claim contract.

## Least-Privilege Read-Only IAM Policy (114 Actions, 26 Services)

Attach the policy below to the collector IAM role (or to each target
cross-account read-only role). The JSON separates the 90 baseline actions from
the 24 `#12304` attack-surface additions (`EshuCollectorAttackSurfaceAdditions`)
so operators upgrading an existing role can add only the final statement, while
fresh installs can attach the full document as a single AWS managed policy.

```json
{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Sid": "EshuCollectorIdentity",
      "Effect": "Allow",
      "Action": [
        "sts:GetCallerIdentity"
      ],
      "Resource": "*"
    },
    {
      "Sid": "EshuCollectorBaselineComputeAndLoadBalancing",
      "Effect": "Allow",
      "Action": [
        "ec2:DescribeImages",
        "ec2:DescribeInstances",
        "ec2:DescribeNetworkInterfaces",
        "ec2:DescribeSecurityGroupRules",
        "ec2:DescribeSecurityGroups",
        "ec2:DescribeSubnets",
        "ec2:DescribeVolumes",
        "ec2:DescribeVpcs",
        "ecr:DescribeImages",
        "ecr:DescribeRepositories",
        "ecr:GetLifecyclePolicy",
        "ecr:ListTagsForResource",
        "ecs:DescribeClusters",
        "ecs:DescribeServices",
        "ecs:DescribeTaskDefinition",
        "ecs:DescribeTasks",
        "ecs:ListClusters",
        "ecs:ListServices",
        "ecs:ListTasks",
        "eks:DescribeAddon",
        "eks:DescribeCluster",
        "eks:DescribeNodegroup",
        "eks:ListAddons",
        "eks:ListClusters",
        "eks:ListNodegroups",
        "elasticloadbalancing:DescribeListeners",
        "elasticloadbalancing:DescribeLoadBalancers",
        "elasticloadbalancing:DescribeRules",
        "elasticloadbalancing:DescribeTargetGroups",
        "lambda:GetFunction",
        "lambda:ListAliases",
        "lambda:ListEventSourceMappings",
        "lambda:ListFunctions"
      ],
      "Resource": "*"
    },
    {
      "Sid": "EshuCollectorBaselineNetworkingAndEdge",
      "Effect": "Allow",
      "Action": [
        "apigateway:GET",
        "cloudfront:ListDistributions",
        "route53:ListHostedZones",
        "route53:ListResourceRecordSets"
      ],
      "Resource": "*"
    },
    {
      "Sid": "EshuCollectorBaselineStorageDataAndMessaging",
      "Effect": "Allow",
      "Action": [
        "dynamodb:DescribeTable",
        "dynamodb:ListTables",
        "events:ListEventBuses",
        "events:ListRules",
        "rds:DescribeDBClusters",
        "rds:DescribeDBInstances",
        "rds:DescribeDBSubnetGroups",
        "s3:GetBucketLogging",
        "s3:GetBucketOwnershipControls",
        "s3:GetBucketPolicy",
        "s3:GetBucketPolicyStatus",
        "s3:GetBucketPublicAccessBlock",
        "s3:GetBucketTagging",
        "s3:GetBucketVersioning",
        "s3:GetBucketWebsite",
        "s3:GetEncryptionConfiguration",
        "s3:GetReplicationConfiguration",
        "s3:ListAllMyBuckets",
        "s3:ListBucket",
        "secretsmanager:ListSecrets",
        "sns:GetTopicAttributes",
        "sns:ListSubscriptionsByTopic",
        "sns:ListTopics",
        "sqs:ListQueues"
      ],
      "Resource": "*"
    },
    {
      "Sid": "EshuCollectorBaselineSecurityGovernanceAndOperations",
      "Effect": "Allow",
      "Action": [
        "iam:GetOpenIDConnectProvider",
        "iam:GetPolicy",
        "iam:GetPolicyVersion",
        "iam:GetRole",
        "iam:GetRolePolicy",
        "iam:GetUser",
        "iam:GetUserPolicy",
        "iam:ListAttachedRolePolicies",
        "iam:ListAttachedUserPolicies",
        "iam:ListInstanceProfiles",
        "iam:ListOpenIDConnectProviders",
        "iam:ListPolicies",
        "iam:ListRolePolicies",
        "iam:ListRoles",
        "iam:ListUserPolicies",
        "iam:ListUsers",
        "kms:DescribeKey",
        "kms:GetKeyRotationStatus",
        "kms:ListAliases",
        "kms:ListGrants",
        "kms:ListKeyPolicies",
        "kms:ListKeys",
        "kms:ListResourceTags",
        "logs:DescribeLogGroups",
        "ssm:DescribeInstanceInformation",
        "ssm:DescribeParameters",
        "ssm:ListInventoryEntries",
        "tag:GetResources"
      ],
      "Resource": "*"
    },
    {
      "Sid": "EshuCollectorAttackSurfaceAdditions",
      "Effect": "Allow",
      "Action": [
        "autoscaling:DescribeAutoScalingGroups",
        "cloudtrail:DescribeTrails",
        "cloudtrail:GetTrailStatus",
        "ec2:DescribeFlowLogs",
        "ec2:DescribeLaunchTemplateVersions",
        "ec2:DescribeLaunchTemplates",
        "ec2:DescribeRouteTables",
        "ec2:DescribeTransitGatewayAttachments",
        "ec2:DescribeTransitGateways",
        "ec2:DescribeVpcEndpoints",
        "ec2:DescribeVpcPeeringConnections",
        "elasticloadbalancing:DescribeLoadBalancerAttributes",
        "elasticloadbalancing:DescribeTargetHealth",
        "es:DescribeDomains",
        "es:ListDomainNames",
        "guardduty:DescribePublishingDestination",
        "guardduty:GetDetector",
        "guardduty:ListDetectors",
        "guardduty:ListPublishingDestinations",
        "route53:GetHostedZone",
        "wafv2:GetLoggingConfiguration",
        "wafv2:GetWebACL",
        "wafv2:ListResourcesForWebACL",
        "wafv2:ListWebACLs"
      ],
      "Resource": "*"
    }
  ]
}
```

### Optional Cross-Account `sts:AssumeRole` Statement

When collecting target accounts via `target_scopes.assume_role`
(`mode: central_assume_role` with `role_arn` and `external_id`), grant the
central IRSA execution role `sts:AssumeRole` scoped strictly to the target
account read-only role ARNs, and attach the 114-action read-only policy above
to each target role:

```json
{
  "Sid": "EshuCollectorCrossAccountAssumeRole",
  "Effect": "Allow",
  "Action": "sts:AssumeRole",
  "Resource": [
    "arn:aws:iam::222233334444:role/eshu-aws-collector-readonly"
  ]
}
```

The collector rejects any `role_arn` whose account ID does not match
`target_scopes.account_id`.

## Service-By-Service Breakdown (26 Services)

| Service (`allowed_services`) | Release Group | AWS IAM Actions |
| --- | --- | --- |
| `apigateway` | Baseline | `apigateway:GET` |
| `autoscaling` | New (`#12304`) | `autoscaling:DescribeAutoScalingGroups` |
| `cloudfront` | Baseline | `cloudfront:ListDistributions` |
| `cloudtrail` | New (`#12304`) | `cloudtrail:DescribeTrails`, `cloudtrail:GetTrailStatus` |
| `cloudwatchlogs` | Baseline | `logs:DescribeLogGroups` |
| `dynamodb` | Baseline | `dynamodb:ListTables`, `dynamodb:DescribeTable` |
| `ec2` | Baseline + `#12304` | `ec2:DescribeVpcs`, `ec2:DescribeSubnets`, `ec2:DescribeSecurityGroups`, `ec2:DescribeSecurityGroupRules`, `ec2:DescribeNetworkInterfaces`, `ec2:DescribeInstances`, `ec2:DescribeImages`, `ec2:DescribeVolumes`; **`#12304`:** `ec2:DescribeLaunchTemplates`, `ec2:DescribeLaunchTemplateVersions` |
| `ecr` | Baseline | `ecr:DescribeRepositories`, `ecr:ListTagsForResource`, `ecr:DescribeImages`, `ecr:GetLifecyclePolicy` |
| `ecs` | Baseline | `ecs:ListClusters`, `ecs:DescribeClusters`, `ecs:ListServices`, `ecs:DescribeServices`, `ecs:ListTasks`, `ecs:DescribeTasks`, `ecs:DescribeTaskDefinition` |
| `eks` | Baseline | `eks:ListClusters`, `eks:DescribeCluster`, `eks:ListNodegroups`, `eks:DescribeNodegroup`, `eks:ListAddons`, `eks:DescribeAddon`, `iam:ListOpenIDConnectProviders`, `iam:GetOpenIDConnectProvider` |
| `elbv2` | Baseline + `#12304` | `elasticloadbalancing:DescribeLoadBalancers`, `elasticloadbalancing:DescribeListeners`, `elasticloadbalancing:DescribeRules`, `elasticloadbalancing:DescribeTargetGroups`; **`#12304`:** `elasticloadbalancing:DescribeLoadBalancerAttributes`, `elasticloadbalancing:DescribeTargetHealth` |
| `eventbridge` | Baseline | `events:ListEventBuses`, `events:ListRules` |
| `guardduty` | New (`#12304`) | `guardduty:ListDetectors`, `guardduty:GetDetector`, `guardduty:ListPublishingDestinations`, `guardduty:DescribePublishingDestination` |
| `iam` | Baseline | `iam:ListRoles`, `iam:GetRole`, `iam:ListAttachedRolePolicies`, `iam:ListRolePolicies`, `iam:GetRolePolicy`, `iam:ListUsers`, `iam:GetUser`, `iam:ListAttachedUserPolicies`, `iam:ListUserPolicies`, `iam:GetUserPolicy`, `iam:ListPolicies`, `iam:ListInstanceProfiles`, `iam:ListOpenIDConnectProviders`, `iam:GetOpenIDConnectProvider`, `iam:GetPolicy`, `iam:GetPolicyVersion` |
| `kms` | Baseline | `kms:ListKeys`, `kms:DescribeKey`, `kms:ListAliases`, `kms:ListGrants`, `kms:ListResourceTags`, `kms:ListKeyPolicies`, `kms:GetKeyRotationStatus` |
| `lambda` | Baseline | `lambda:ListFunctions`, `lambda:GetFunction`, `lambda:ListAliases`, `lambda:ListEventSourceMappings` |
| `opensearch` | New (`#12304`) | `es:ListDomainNames`, `es:DescribeDomains` (OpenSearch Service uses the `es:` IAM prefix) |
| `rds` | Baseline | `rds:DescribeDBInstances`, `rds:DescribeDBClusters`, `rds:DescribeDBSubnetGroups` |
| `route53` | Baseline + `#12304` | `route53:ListHostedZones`, `route53:ListResourceRecordSets`; **`#12304`:** `route53:GetHostedZone` |
| `s3` | Baseline | `s3:ListAllMyBuckets`, `s3:ListBucket`, `s3:GetBucketPolicy`, `s3:GetBucketPolicyStatus`, `s3:GetBucketOwnershipControls`, `s3:GetBucketPublicAccessBlock`, `s3:GetEncryptionConfiguration`, `s3:GetBucketVersioning`, `s3:GetBucketLogging`, `s3:GetReplicationConfiguration`, `s3:GetBucketWebsite`, `s3:GetBucketTagging` |
| `secretsmanager` | Baseline | `secretsmanager:ListSecrets` |
| `sns` | Baseline | `sns:ListTopics`, `sns:GetTopicAttributes`, `sns:ListSubscriptionsByTopic` |
| `sqs` | Baseline | `sqs:ListQueues` |
| `ssm` | Baseline | `ssm:DescribeParameters`, `tag:GetResources`, `ssm:DescribeInstanceInformation`, `ssm:ListInventoryEntries` |
| `vpc` | New (`#12304`) | `ec2:DescribeVpcEndpoints`, `ec2:DescribeVpcPeeringConnections`, `ec2:DescribeTransitGateways`, `ec2:DescribeTransitGatewayAttachments`, `ec2:DescribeRouteTables`, `ec2:DescribeFlowLogs` |
| `wafv2` | New (`#12304`) | `wafv2:ListWebACLs`, `wafv2:GetWebACL`, `wafv2:ListResourcesForWebACL`, `wafv2:GetLoggingConfiguration` |

## Explicit Security Exclusions

Do not grant data-plane secret reads, payload reads, or write permissions to
the collector role. The collector never calls the excluded APIs below and omits
sensitive control-plane response fields before emitting facts:

| Excluded Action / Class | Why It Is Excluded |
| --- | --- |
| `ec2:DescribeInstanceAttribute` (`userData`) | Instance bootstrap scripts and `userData` are never read or emitted. |
| `ec2:GetConsoleOutput` | Serial console logs can contain boot secrets and are never read. |
| `s3:GetObject`, `s3:ListObjects*` | Object payloads and object listings stay unread (`s3:ListBucket` is used only for `HeadBucket` metadata checks). |
| `logs:GetLogEvents`, `logs:FilterLogEvents` | Log stream contents stay unread (`logs:DescribeLogGroups` collects metadata only). |
| `guardduty:GetFindings` | GuardDuty finding bodies stay unread; only detector configuration and publishing destinations are collected. |
| `secretsmanager:GetSecretValue` | Secret values stay unread (`secretsmanager:ListSecrets` collects metadata only). |
| `ssm:GetParameter*`, `kms:Decrypt`, `kms:GenerateDataKey`, `kms:GetKeyPolicy`, `dynamodb:GetItem`/`Scan`/`Query` | Parameter values, cryptographic operations, key policy bodies, and table item data are never accessed. |
| `cloudtrail:LookupEvents`, `wafv2:GetIPSet`, `wafv2:ListIPSets` | CloudTrail event logs, VPC Flow Log payloads, and WAFv2 IP set contents are never fetched; only trail/flow-log/web-ACL control-plane metadata is read. |
| Omitted control-plane fields (`UserData` on launch templates, raw WAFv2 rule expressions from `wafv2:GetWebACL`, OpenSearch `AccessPolicies`/`MasterUserOptions` from `es:DescribeDomains`) | Although the parent control-plane describe calls are granted for posture metadata, these sensitive/raw fields are dropped in the collector mapper and never emitted in facts. |
| Any write, mutation, or privilege-escalation action (`Create*`, `Put*`, `Update*`, `Delete*`, `Modify*`, `Attach*`, `Detach*`, `PassRole`) | The collector is strictly read-only. |

## Graceful `AccessDenied` Degradation

You can upgrade the collector image before updating every target account's IAM
role without breaking collection generations:

- **Per-service isolation (`loader_failed`):** If a core listing call for one
  service returns an AWS authorization denial (`AccessDenied`,
  `AccessDeniedException`, `UnauthorizedOperation`, and related codes), the
  collector emits a structured `aws_warning` fact with
  `warning_kind: "loader_failed"` and `error_class: "access_denied"` for that
  `(service, region)` boundary while all other allowed services continue
  collecting in the same claim (as long as at least one other allowed service
  succeeds; if every loader fails and nothing is collected, the claim returns
  an error).
- **Optional and per-subresource degradation (`permission_denied`):** Denials
  on reviewed sub-calls — including EC2 `DescribeSecurityGroupRules`,
  `DescribeImages`, `DescribeLaunchTemplates`, and
  `DescribeLaunchTemplateVersions`; ELBv2 `DescribeLoadBalancerAttributes` and
  `DescribeTargetHealth`; Route 53 `GetHostedZone`; EKS OIDC reads; S3 posture
  getters; KMS detail reads; IAM inline/attached policy reads; WAFv2
  `GetWebACL`, `GetLoggingConfiguration`, `ListResourcesForWebACL`, and
  `CLOUDFRONT` scope; OpenSearch `DescribeDomains`; individual VPC `Describe*`
  calls; CloudTrail `GetTrailStatus`; and GuardDuty detector/destination reads
  — mark the claim partial, emit `aws_warning` (`warning_kind: "permission_denied"`,
  `error_class: "access_denied"` for `#12304` attack-surface loaders or
  `"permission_denied"` for baseline optional loaders), and leave unread
  attributes unknown rather than reporting a security control as disabled.
- **Operator visibility:** Durable `aws_warning` facts are emitted in the
  collector's partial result and persisted with the generation without aborting
  the generation (while at least one allowed service succeeds). Operators can
  inspect collector partial-result statuses, stderr health output, and persisted
  `aws_warning` facts; treat every `aws_warning` as proof that a surface was
  unread, never that the underlying resource or control is absent.

## Related Docs

- [Helm Collector And Webhook Values](helm-collector-and-webhook-values.md)
- [Deploy To EKS](../eks/index.md)
- [Deploy To Kubernetes](index.md)
- [Chart `values.yaml`](../../helm/eshu/values.yaml)
- [Upstream AWS Collector IAM Reference (`b98e9c93`)](https://github.com/eshu-hq/eshu-collector-aws-cloud/blob/b98e9c931ce0ecb8fa08ac79f49ac1a02f88fdc2/docs/reference/iam-readonly-policy.md)
