# Upgrade and rollback

Treat Eshu upgrades like data-plane changes. The application image, Postgres
schema, graph schema, and worker behavior move together.

## Before upgrade

1. Pin the target image tag in values.
2. Render the chart with the same values used by the cluster.
3. Review changes to workloads, environment variables, probes, security
   contexts, PVCs, and ServiceMonitors.
4. Confirm Postgres backups are recent enough for the rollout risk. Graph
   backups are useful for fast rollback. Graph storage (including legacy
   NornicDB setups — not supported for deployment; deprecated, disposable
   non-production experiments / legacy migration-off-NornicDB only) is
   rebuildable projection state while Postgres facts and source systems remain
   available.
5. Check current queue depth, queue age, dead-letter state, and indexing
   completeness.
6. Write an upgrade-state declaration for durable Postgres state, queue state,
   graph rebuild assumptions, and preserved volumes.
7. Check the release range for Postgres schema changes in two places: new
   numbered migration files, and DDL that Go code applies at startup. The
   schema Job (`eshu-bootstrap-data-plane`) applies only the numbered files
   in `go/internal/storage/postgres/migrations/`. Some stores also run their
   own DDL from `EnsureSchema`, but only in the binaries that own them
   (`webhook-intake`, `workflow-coordinator`). Schema that a release adds
   only in that Go DDL is missing for every other binary until an owner
   starts. For each Go file the second command lists, confirm that a
   numbered migration at or before the target tag makes the same change. If
   one is missing, hold the upgrade.

   A unit test fails the build when Go DDL declares a column,
   index name, table, named constraint, trigger, function, sequence, view,
   materialized view, procedure, type, or domain that no numbered migration
   declares, or any `ALTER INDEX`, `ALTER SEQUENCE`, `ALTER TYPE`,
   `ALTER DOMAIN`, or `ALTER [MATERIALIZED] VIEW` that is not allowlisted.
   It does not compare extensions, `ALTER COLUMN` changes, other statement
   kinds, or definitions (column types and defaults, index columns,
   constraint, trigger, function, view, and type bodies), and it does not
   apply a later `DROP` or `RENAME` in the migrations. It can also miss a
   clause that sits in a separate Go constant from the statement it ends.
   Read the diff of each listed file for those. The `-G` pattern is
   case-sensitive and Eshu's Go DDL is upper case; rerun it in lower case
   if a release adds lower-case SQL. It also lists Go files with changed
   Cypher graph-schema lines (`CREATE INDEX`, `CREATE FULLTEXT INDEX`, and
   so on) in code or comments, such as under `go/internal/graph`; those
   need no migration.

```bash
# Placeholders: use real release tags (OCI image tags omit leading v, e.g. 0.1.1).
FROM=<tag the cluster runs now>
TO=<tag you are upgrading to>

# New numbered migrations the schema Job will apply.
git diff --name-status --diff-filter=A "$FROM..$TO" -- \
  go/internal/storage/postgres/migrations/

# Go files whose Postgres DDL changed; each needs a matching migration.
git diff --stat "$FROM..$TO" \
  -G'ADD (COLUMN|IF NOT EXISTS|CONSTRAINT)|ADD [a-z_]+ [A-Z]|CREATE ([A-Z]+ )*(TABLE|INDEX|SEQUENCE|VIEW|TRIGGER|FUNCTION|PROCEDURE|TYPE|DOMAIN|EXTENSION)|ALTER (COLUMN|INDEX|SEQUENCE|TYPE|DOMAIN|VIEW|MATERIALIZED VIEW)' -- \
  'go/*.go' ':!*_test.go' ':!go/internal/storage/postgres/migrations/'
```

**Chart `0.6.0` breaking changes (core `v0.1.1` lockstep):**

- **NornicDB removed:** Bundled NornicDB templates and values are removed from
  `helm/eshu`. Setting `nornicdb.enabled=true` or `ESHU_GRAPH_BACKEND=nornicdb`
  fails closed at render time. Migrate any legacy non-production NornicDB setup
  to external Neo4j and rebuild the graph from Postgres facts before upgrading.
- **Retired `eshu-core-api`:** `api.enabled` now defaults to `false` because
  `/usr/local/bin/eshu-core-api` was removed in core `v0.1.1`. Standalone
  `extractedApi` (`/eshu-api`) serves `/api/*` and owns auth/session lifecycle,
  and `eshu-ingester` hosts the optional `:8089` `CommitClaimFacts` listener.
- **ServiceAccount token automount disabled by default:**
  `serviceAccount.automountServiceAccountToken` defaults to `false`. Set it to
  `true` only if a custom extension requires Kubernetes API access.

**Chart `0.6.2` GitOps rule-pack and Tier-3 plugin rollouts:**

- **Symlink-safe staging (`ESHU_RULE_PACK_DIR`):** Never mount a Kubernetes
  ConfigMap or Secret directly onto `ESHU_RULE_PACK_DIR`. `eshu-reducer` opens
  `ESHU_RULE_PACK_DIR` with `os.OpenRoot` and refuses kubelet `..data` symlinks.
  `ESHU_RULE_PACK_DIR` requires a core image built from `eshu` `main` after
  `0.1.1` (older `0.1.1` images ignore `ESHU_RULE_PACK_DIR` in single-Deployment
  mode and fail closed on appended pack domains in 4+1 lane mode; newer manifest
  fields such as `retract_nodes`, `publish_*`, `property_types`, and
  `readiness_entity_key_prefixes` require current `eshu` `main`). Enable
  `resolutionEngine.rulePacks.enabled=true` with digest-only bundle images
  (`repository@sha256:<64 hex>`), pack canonical `sha256:` digests,
  `trustPolicy.allowIds`/`allowPublishers`, and declarative `ReducerGrant`
  entries (stored in the `eshu-rule-packs` ConfigMap as checksum-tracked policy
  artifacts while core `LoadExternal` enforces pack `manifest.yaml` grants).
  The chart stages regular non-symlink files into a read-only `emptyDir` across
  single, per-lane, and maintenance Deployments, appends pack domains to their
  assigned worker lane's `ESHU_REDUCER_CLAIM_DOMAINS` in 4+1 mode, and rolls
  pods automatically via `checksum/rule-packs`.
- **Tier-3 reducer plugins (`ESHU_REDUCER_PLUGINS_DIR`):** Gated off by
  default. Enabling `resolutionEngine.plugins.enabled=true` stages digest-pinned
  plugin artifacts and policy files into `/var/lib/eshu/reducer-plugins` ahead
  of core's Tier-3 `reducer/extensionhost` runtime integration (current core
  `0.1.1` and `main` builds do not launch plugins from
  `ESHU_REDUCER_PLUGINS_DIR` yet). Keep credentials in
  `resolutionEngine.plugins.items[].extraEnv` (`secretKeyRef`); secret-like
  keys or credential values in `config`, literal `env`, or literal `extraEnv`
  fail Helm render closed.
- **Upgrading rule packs or plugins via GitOps:** Bump the digest-pinned OCI
  image and pack `digest` in your values overlay, run
  `helm template eshu ./helm/eshu --namespace eshu -f values.eshu.yaml` to
  confirm the updated `checksum/rule-packs` or `checksum/reducer-plugins`
  annotation and `seed-*` image digests before merging, and roll back by
  reverting the digest pin in Git.

```bash
helm template eshu ./helm/eshu \
  --namespace eshu \
  -f values.eshu.yaml

scripts/verify-hosted-helm-rollout-proof.sh \
  --mode upgrade \
  --out-dir .proof/helm-upgrade \
  --namespace eshu \
  --release eshu \
  --values values.eshu.yaml \
  --upgrade-state upgrade-state.json
```

## Upgrade

### Relationship identity cutover

The release that introduces keyed `RUNS_ON.identity_key` and workload
`DEPENDS_ON.identity_key` relationships is a non-rolling reducer upgrade. Old
reducers write propertyless relationships, while new reducers write keyed
identities. Do not let those revisions overlap, including across separately
configured resolution-engine lanes.

Before the Helm upgrade, let reducer queues drain, scale every
resolution-engine Deployment to zero, and wait until every old reducer pod is
gone. Also wait until Postgres reports no unexpired `claimed` or `running`
reducer lease:

```bash
kubectl scale deployment \
  -l app.kubernetes.io/component=resolution-engine \
  --replicas=0 --namespace eshu
kubectl wait --for=delete pod \
  -l app.kubernetes.io/component=resolution-engine \
  --timeout=6m --namespace eshu

psql "$ESHU_POSTGRES_DSN" -v ON_ERROR_STOP=1 -c \
  "SELECT count(*) FROM fact_work_items
   WHERE stage = 'reducer'
     AND status IN ('claimed', 'running')
     AND claim_until > clock_timestamp();"
```

Proceed only when that query returns zero. A normal `helm upgrade` then starts
only new reducer binaries. Run the graph rebuild procedure after the upgrade;
its full replay replaces duplicate or propertyless legacy `RUNS_ON` and workload
`DEPENDS_ON` edges with one keyed identity per endpoint pair. This coordinated
stop applies to every lane Deployment; changing one lane at a time is unsafe.

```bash
helm upgrade eshu ./helm/eshu \
  --namespace eshu \
  -f values.eshu.yaml
```

Watch the rollout with `kubectl get pods` and `kubectl rollout status` for the
API, MCP, ingester, and resolution-engine workloads.

### Supply-chain impact fencing token

The release that adds the supply-chain impact fencing token (Postgres
migration 154) is a non-rolling reducer upgrade for the same reason as the
relationship identity cutover. An old reducer never reads the new admission
table, so a pass it commits after the last new pass for an idle scope and
generation can leave stale impact findings that nothing retracts until a later
intent re-runs that pair. A plain `helm upgrade` overlaps old and new reducers
(the resolution-engine Deployment uses the default rolling update), so use the
same stop-and-wait procedure: scale every resolution-engine Deployment to zero,
wait for the old pods to go, and proceed only when the lease query in the
relationship identity cutover section above returns zero. Then run the normal
`helm upgrade`. Migration 154 only adds a table and a sequence, so there is no
rebuild step.

If a rollout already overlapped, the stale rows are `reducer_supply_chain_impact_finding`
rows at `fencing_token = 0` that no current pass derives. They are retracted when a
complete supply-chain impact pass next runs for that scope and generation, so
re-run the scope's supply_chain_impact intents (admin replay) or wait until the
scope's next generation becomes active; an ingest that produces no new
generation does nothing.

### Infra read model rollout

The release that adds the Postgres infra read model is a normal
rolling upgrade. Until every ingester, projector, and bootstrap-index pod runs
the new release, an older pod can still write content rows without updating
the read model. Postgres triggers mark each repository such a write touches,
and the infra aggregate routes keep reading the graph while any repository is
marked. After the rollout, the reducer's reconcile repairs each marked
repository. Reads then switch to the read model on their own. Watch
`eshu_dp_infra_inventory_dirty_repos` fall to zero,
`eshu_dp_infra_inventory_reads_total{source="read_model"}` rise, and the
`/admin/status` field `infra_inventory` report `state=ready`. Nothing repairs
marks while `ESHU_INFRA_INVENTORY_RECONCILE_ENABLED=false`.

If a connection pooler sits in front of the Postgres DSN, it must forward the
session setting `eshu.infra_inventory_writer` (pgbouncer:
`track_extra_parameters`). A pooler that drops it makes new pods look like old
ones: reads stay on the graph, `postgres.session_unfenced` is logged at
startup, and `eshu_dp_infra_inventory_derives_total{outcome="ok_unfenced_session"}`
rises.

### Rolling back past the infra read model

Migration 109 stays after a Helm rollback to an earlier release, and so do its
triggers on `content_entities`. The earlier release does not read the read
model, so the marks its writes leave are harmless, but each of its content
writes of an infrastructure entity pays the trigger: up to about 2
microseconds per deleted row and about 0.5 per upserted row. Marks accumulate
until a release with the read model runs again, and that release's reducer
repairs them before reads use the table.

Keep the triggers. If you drop them, the schema bootstrap does not re-create
them on the next upgrade, because migration 109 is already recorded, and
unmarked writes from the earlier release leave the table stale. Before
upgrading to a release with the read model again, remove the migration's
record and the backfill marker, so bootstrap re-applies migration 109 (it is
idempotent) and the backfill re-derives every repository before readers trust
the table:

```sql
DELETE FROM eshu_schema_migrations
WHERE path = 'go/internal/storage/postgres/migrations/109_infra_resource_entities.sql';
DELETE FROM infra_resource_entity_backfill_markers;
```

## Rollback

First determine whether the target revision predates Postgres migration 096
(`provenance_edge_identity_upgrade_096`). Migration 096 is a forward-only
compatibility fence: a pre-096 reducer can read the upgraded schema, but every
terminal transition for affected provenance work is requeued because the old
writer cannot clear the capability flag. Do not use a Helm-only rollback to a
pre-096 reducer.

If migration 096 is present, stop all reducer pods and prefer rolling forward
with the compatible reducer and graph backend (Neo4j is the sole supported
deployment backend; legacy NornicDB is not supported for deployment —
deprecated, disposable non-production experiments / legacy
migration-off-NornicDB only). A full rollback requires coordinated restoration
of both Postgres and graph backups taken before migration 096. Deploy the
pre-096 application and backend only after both stores are restored, then
resume reducers. Do not disable or drop the migration triggers against
upgraded state.

Migration 154 (the supply-chain impact fencing token) leaves the schema
readable by an older reducer, but rolling back to a reducer that predates it freezes the
impact findings the new reducer stamped: the old reducer binds token `0`, so it
cannot upsert over, revive or retract rows that carry a token. Before starting
the older reducers, stop every resolution-engine replica and reset the tokens:

```sql
UPDATE fact_records SET fencing_token = 0
WHERE fact_kind = 'reducer_supply_chain_impact_finding' AND fencing_token > 0;
```

On a large install run it in batches by `scope_id`. The admission table and the
sequence can stay: the old code ignores them, and a later roll-forward keeps
issuing tokens above every watermark.

For revisions that do not cross a forward-only migration boundary, use the
normal Helm rollback flow:

```bash
helm history eshu --namespace eshu
helm rollback eshu <revision> --namespace eshu
```

Rollback does not replace a database restore plan. Compatibility includes both
schema readability and the older worker's ability to complete durable queue
transitions. If an upgrade changes either contract, restore Postgres according
to your platform backup runbook. If only the graph volume is lost or unreadable
(including a legacy or disposable non-production NornicDB PVC — NornicDB is not
supported for deployment; deprecated, disposable non-production experiments /
legacy migration-off-NornicDB only) and no coordinated restore is required,
preserve it when forensic evidence matters, recreate the graph volume (or
migrate to Neo4j), run schema bootstrap, and rebuild projection from facts or
source systems.

Before relying on a rollback plan, run the rollout proof in rollback mode with a
declaration that separately names the Helm rollback command, Postgres restore
decision point, graph rebuild plan, and operator decision boundary.

## Release rollout and chart immutability

This repository owns rollout and recovery for the deployment assets it
publishes. The release image, the schema-bootstrap and repair
implementation, and durable-state ownership stay core-owned by
`eshu-hq/eshu`; recovery of stored state uses the core-owned repair
commands, never anything in this repository.

1. Cut a chart release through `.github/workflows/chart-release.yml`: lint,
   render, and the Compose/Helm parity verifier run first; packaging and the
   OCI push (`scripts/ci/push-helm-chart.sh`) run only after they pass.
2. Record the published chart version and every image pin in
   `docs/compatibility-matrix.md` as a new tested pair.
3. Deploy through the reviewed GitOps path (see `gitops/` and
   `docs/kubernetes/argocd.md`). The `schema-bootstrap` Job renders the
   pinned core image and must reach `Complete` before long-lived workloads
   are trusted.

Chart versions are immutable: a published version is never overwritten, and
this repository moves no tags. Recovery restores a prior compatible
chart version and its prior values and image pins in configuration, then
redeploys through the same reviewed path. It never rewrites a release.

After recovery, verify the `schema-bootstrap` Job reaches `Complete` and
that API and graph reads agree with the pre-recovery state, then record the
before and after image pins with the verification output in the cutover
evidence.

## Related

- [QA drill window](https://github.com/eshu-hq/eshu/blob/main/docs/internal/runbooks/qa-drill-window.md) — rehearses this
  checklist on a QA environment before the real cutover.
- [Upgrades and Rollback](https://github.com/eshu-hq/eshu/blob/main/docs/public/operate/upgrades-and-rollback.md) — core upgrade and rollback reference.
- [Collector Cutover Hygiene](collector-cutover-hygiene.md) — cutover and rollback checklist for extracted collectors.
