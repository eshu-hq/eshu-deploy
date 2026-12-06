# Collector Cutover Hygiene

Use this runbook when cutting over a collector from a legacy in-tree deployment
to an extracted satellite collector (either via
`componentExtensionCollector.activations` or a dedicated satellite chart block).
It covers retiring legacy collector instances, draining and closing legacy work
items, auditing and retiring superseded or unsplit ingestion scopes, and
enabling cross-scope producer activation on the reducer.

This repository owns Helm/GitOps deployment configuration and read-only
verification queries. Durable-state mutations and rollback primitives stay in
`eshu-hq/eshu` (see [Rollout and Recovery](../rollout-recovery.md)).

## Why cutover hygiene matters

Two failure modes appear when a satellite replaces an in-tree collector without
retiring old state:

| Residue | How it happens | Effect if left behind |
| --- | --- | --- |
| Active legacy collector instance or pending work items | The old Deployment stays enabled, its `instance_id` remains in `workflowCoordinator.collectorInstances`, or never-claimed `workflow_work_items` rows remain `pending`. | Dual producer authority, repeated planning noise, or permanent unclaimed queue depth. |
| Superseded or unsplit `ingestion_scopes` rows | A satellite splits one coarse legacy scope into finer scopes (for example, per-state `state_snapshot:*` scopes replacing a single legacy Terraform state scope, or sharded alert scopes replacing an unsplit base scope). | The old `scope_id` retains its `active_generation_id`, so stale facts stay visible to queries, drift checks read stale snapshots, and freshness views stay noisy. |

## Cutover sequence

```mermaid
flowchart LR
  S1["1. Disable legacy collector & instance"] --> S2["2. Drain in-flight leases"]
  S2 --> S3["3. Retire unclaimed legacy work items"]
  S3 --> S4["4. Enable satellite activation"]
  S4 --> S5["5. Audit & retire superseded/unsplit scopes"]
  S5 --> S6["6. Enable producerActivationConsumerEnabled"]
  S6 --> S7["7. Verify single authority & convergence"]
```

Follow the steps in order. Do not enable a satellite for the same `scope_id`
until the legacy producer is stopped and its leases have drained.

## 1. Disable the legacy in-tree collector

1. In your Helm or GitOps values overlay:
   - Set the legacy collector block to `enabled: false` (for example
     `terraformStateCollector.enabled: false`, `awsCloudCollector.enabled: false`,
     `kubernetesLiveCollector.enabled: false`, `pagerDutyCollector.enabled: false`,
     `jiraCollector.enabled: false`, or `securityAlertCollector.enabled: false`).
   - Remove the legacy `instance_id` from `workflowCoordinator.collectorInstances`.
2. Render the chart before syncing and confirm the legacy Deployment is no
   longer rendered:

```bash
helm template eshu ./helm/eshu --namespace eshu \
  -f helm/eshu/values.yaml -f <your-overlay-values.yaml> \
  | rg -n 'kind: Deployment|name: eshu-.*collector'
```

3. Apply the change (or sync through Argo CD) and wait until no legacy collector
   pods remain and the workflow coordinator rollout finishes:

```bash
kubectl rollout status deployment/eshu-workflow-coordinator -n eshu
kubectl get pods -n eshu -l app.kubernetes.io/instance=eshu
```

4. Confirm the workflow coordinator marked the retired `instance_id` inactive in
   Postgres:

```sql
SELECT instance_id, collector_kind, enabled, deactivated_at, updated_at
FROM collector_instances
WHERE collector_kind = '<collector-kind>'
ORDER BY instance_id;
```

Proceed only when the legacy `instance_id` reports `enabled = false` and a
non-null `deactivated_at`.

## 2. Drain in-flight leases

Wait for any in-flight claim owned by the legacy instance to finish or expire
through the coordinator reaper (`ESHU_WORKFLOW_COORDINATOR_REAP_INTERVAL` and
`ESHU_WORKFLOW_COORDINATOR_CLAIM_LEASE_TTL`). Never update `workflow_work_items`
or `workflow_claims` leases directly with raw SQL; doing so bypasses fencing
tokens that protect against late writes.

Run this read-only check until both counts reach zero:

```sql
SELECT
    count(*) FILTER (
        WHERE w.status = 'claimed'
    ) AS claimed_work_items,
    count(*) FILTER (
        WHERE c.status = 'active'
    ) AS active_claims
FROM workflow_work_items AS w
LEFT JOIN workflow_claims AS c
    ON c.work_item_id = w.work_item_id
   AND c.status = 'active'
WHERE w.collector_kind = '<collector-kind>'
  AND w.collector_instance_id = '<legacy-instance-id>';
```

## 3. Retire unclaimed legacy work items

Pending work items that the coordinator planned before step 1 will never be
claimed once the legacy instance is deconfigured. Clear them with the core admin
API endpoint `POST /api/v0/admin/workflow-retire-unclaimed`.

Each call transitions up to 100 never-claimed pending rows (`status = 'pending'`,
`attempt_count = 0`, no active claim) for one deconfigured instance to
`failed_terminal`. The endpoint fails closed with `409 Conflict` if the instance
is still configured or `404 Not Found` if the instance does not exist. Repeat
until the response reports `"count": 0`:

```bash
curl -fsS -X POST \
  -H "Authorization: Bearer ${ESHU_ADMIN_TOKEN}" \
  -H "Content-Type: application/json" \
  -d '{
    "collector_kind": "<collector-kind>",
    "collector_instance_id": "<legacy-instance-id>",
    "operator_note": "Retiring legacy in-tree collector after satellite cutover"
  }' \
  "${ESHU_API_URL}/api/v0/admin/workflow-retire-unclaimed"
```

Confirm no open work items remain for the retired instance:

```sql
SELECT status, count(*)
FROM workflow_work_items
WHERE collector_kind = '<collector-kind>'
  AND collector_instance_id = '<legacy-instance-id>'
  AND status IN ('pending', 'claimed', 'failed_retryable', 'expired')
GROUP BY status;
```

## 4. Activate the satellite collector

1. Configure the digest-pinned satellite activation under
   `componentExtensionCollector.activations` (see
   [Run An Extracted Collector](run-an-extracted-collector.md)) or enable the
   dedicated satellite chart block.
2. Render, apply, and verify the seed and reconcile init containers succeed on
   both the worker and the workflow coordinator:

```bash
kubectl logs deploy/eshu-cx-<instance-id> -n eshu -c reconcile-<instance-id>
kubectl logs deploy/eshu-workflow-coordinator -n eshu -c reconcile-activations
```

3. Wait for at least one completed planning and commit pass from the satellite
   and confirm its scopes have active generations:

```sql
SELECT
    w.collector_instance_id,
    w.scope_id,
    max(w.last_completed_at) AS last_completed_at,
    s.active_generation_id,
    g.activated_at
FROM workflow_work_items AS w
LEFT JOIN ingestion_scopes AS s
    ON s.scope_id = w.scope_id
LEFT JOIN scope_generations AS g
    ON g.generation_id = s.active_generation_id
WHERE w.collector_kind = '<collector-kind>'
  AND w.collector_instance_id = '<satellite-instance-id>'
  AND w.status = 'completed'
GROUP BY w.collector_instance_id, w.scope_id, s.active_generation_id, g.activated_at
ORDER BY w.scope_id;
```

## 5. Audit and retire superseded or unsplit ingestion scopes

Wait until **every** enabled collector instance of `<collector-kind>` has
completed at least one planning pass (not only the newly cut-over satellite)
before judging scopes stale. Then compare every currently active scope for the
collector kind against all enabled collector instances of that kind so
multi-instance topologies (for example, per-account AWS collectors or sharded
alert collectors) are not misclassified:

```sql
WITH enabled_instances AS (
    SELECT instance_id
    FROM collector_instances
    WHERE collector_kind = '<collector-kind>'
      AND enabled = TRUE
),
latest_completed_producer AS (
    SELECT DISTINCT ON (w.scope_id)
        w.scope_id,
        w.collector_instance_id,
        w.last_completed_at
    FROM workflow_work_items AS w
    WHERE w.collector_kind = '<collector-kind>'
      AND w.status = 'completed'
    ORDER BY w.scope_id, w.last_completed_at DESC
),
pending_enabled_plan AS (
    SELECT DISTINCT w.scope_id
    FROM workflow_work_items AS w
    JOIN enabled_instances AS ei
        ON ei.instance_id = w.collector_instance_id
    WHERE w.collector_kind = '<collector-kind>'
      AND w.status IN ('pending', 'claimed', 'failed_retryable', 'expired')
)
SELECT
    s.scope_id,
    s.scope_kind,
    s.source_system,
    s.active_generation_id,
    g.activated_at,
    lcp.collector_instance_id AS last_completed_instance_id,
    CASE
        WHEN lcp.collector_instance_id = '<satellite-instance-id>' THEN 'owned_by_target_satellite'
        WHEN ei.instance_id IS NOT NULL THEN 'owned_by_other_enabled_instance'
        WHEN pep.scope_id IS NOT NULL THEN 'planned_by_enabled_instance'
        ELSE 'stale_or_unsplit'
    END AS cutover_status
FROM ingestion_scopes AS s
LEFT JOIN scope_generations AS g
    ON g.generation_id = s.active_generation_id
LEFT JOIN latest_completed_producer AS lcp
    ON lcp.scope_id = s.scope_id
LEFT JOIN enabled_instances AS ei
    ON ei.instance_id = lcp.collector_instance_id
LEFT JOIN pending_enabled_plan AS pep
    ON pep.scope_id = s.scope_id
WHERE s.collector_kind = '<collector-kind>'
  AND s.active_generation_id IS NOT NULL
ORDER BY cutover_status, s.scope_id;
```

Handle the results according to scope shape:

| Case | Meaning | Action |
| --- | --- | --- |
| `owned_by_target_satellite` (same `scope_id` preserved) | The new satellite completed work on this `scope_id`. | No scope cleanup needed. The new active generation supersedes the old generation automatically, and the reducer's generation-retention runner prunes old generations. |
| `owned_by_other_enabled_instance` or `planned_by_enabled_instance` | Another enabled collector instance of `<collector-kind>` owns this scope, or an enabled instance has already planned work for it that has not finished yet. | Do **not** retire. Wait for pending work to complete and re-run the audit query if verifying a newly planned scope. |
| `stale_or_unsplit` still targeted by an enabled instance that has not planned yet | An enabled instance's configuration targets this `scope_id`, but the coordinator has not yet minted its first work item (so neither CTE sees it). | Do **not** retire. Wait for that enabled instance's planning pass to complete and re-run the audit query so it moves to `owned_by_*` or `planned_by_enabled_instance`. |
| `stale_or_unsplit` with coordinator shard retirement (for example, sharded security-alert org scopes) | An unsplit base scope or retired shard scope has no enabled producer after a split or merge. | Confirm the coordinator planned and activated a retirement generation for the old scope; wait one reconcile cycle and re-run the inventory query. |
| `stale_or_unsplit` with no enabled producer (for example, legacy unsplit Terraform state or renamed cloud/cluster scopes) | Confirmed against all enabled instance configs that no configured collector targets the old `scope_id`, so its `active_generation_id` will never be superseded on its own. | Record the exact `scope_id` and `active_generation_id` list, back up Postgres, and retire those scopes using the core-owned retirement/cleanup procedure in `eshu-hq/eshu` during a tracked maintenance window. |

Re-run the audit query once every enabled instance has planned and confirmed
orphan scopes are retired: zero active `ingestion_scopes` rows for
`<collector-kind>` should remain in `stale_or_unsplit` without an enabled
producer.

## 6. Enable the reducer producer-activation consumer

Once per-state `state_snapshot:*` scopes and live AWS scopes are both active,
enable the reducer's cross-scope producer-activation consumer in your Helm
values:

```yaml
resolutionEngine:
  producerActivationConsumerEnabled: true
```

This wires `ESHU_PRODUCER_ACTIVATION_CONSUMER_ENABLED="true"` into the reducer
Deployment (or exclusively into `eshu-resolution-engine-maintenance` when
`resolutionEngine.maintenance.enabled=true` in 4+1 lane mode; worker lanes stay
pinned to `"false"`). Newly activated `state_snapshot:*` generations then reopen
matching AWS drift runs automatically instead of waiting for the 24-hour audit
leg. See [Helm Runtime Values](helm-runtime-values.md#producer-activation-consumer-resolutionengineproduceractivationconsumerenabled).

Confirm obligations are draining after rollout:

```sql
SELECT state, count(*), min(created_at) AS oldest_created_at
FROM producer_activation_obligations
GROUP BY state
ORDER BY state;
```

With the consumer enabled, `pending` should drain toward zero as obligations
settle to `completed`, `inapplicable`, or `obsolete`.

## 7. Post-cutover verification checklist

| Check | How to verify | Pass bar |
| --- | --- | --- |
| Active producer(s) enabled | Query `collector_instances` for `<collector-kind>` | Only the intended active collector instance(s) are enabled; the retired legacy instance has `enabled = false` and `deactivated_at IS NOT NULL`. |
| No legacy backlog or leases | Query `workflow_work_items` and `workflow_claims` for `<legacy-instance-id>` | 0 `pending`, `claimed`, `failed_retryable`, or `expired` items; 0 `active` claims. |
| No orphaned stale/unsplit active scopes | Run the step 5 `ingestion_scopes` audit query | 0 `stale_or_unsplit` rows without an enabled producer remain with a non-null `active_generation_id` (see step 5 for scopes still targeted by an enabled instance that has not yet planned). |
| Producer-activation consumer active | Inspect rendered env on the reducer (or maintenance lane) Deployment and query `producer_activation_obligations` | `ESHU_PRODUCER_ACTIVATION_CONSUMER_ENABLED="true"` on the maintenance-running reducer pod (`"false"` on 4+1 worker lanes); `pending` obligations drain. |
| Read-surface parity | Query the collector's HTTP/MCP read surface (for example drift, cloud inventory, or alert endpoints) | Fresh satellite observations appear with no duplicate records from retired scopes. |

## Rollback

If a cutover must hand authority back to an in-tree collector before in-tree
removal, follow the core-owned rollback procedure in `eshu-hq/eshu`
(`docs/internal/runbooks/collector-cutover-rollback.md` and
`docs/internal/runbooks/collector-cutover-truth-checks.md`) and
[Upgrade and Rollback](upgrades-rollbacks.md). Never re-enable a legacy
collector while the satellite still holds active claims or grants.

## Related

- [Run An Extracted Collector](run-an-extracted-collector.md)
- [Helm Runtime Values](helm-runtime-values.md)
- [Helm Collector And Webhook Values](helm-collector-and-webhook-values.md)
- [Upgrade and Rollback](upgrades-rollbacks.md)
- [Rollout and Recovery](../rollout-recovery.md)
