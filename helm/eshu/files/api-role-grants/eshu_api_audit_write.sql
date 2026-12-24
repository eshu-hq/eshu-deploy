-- Verbatim role-grant SQL from eshu-hq/eshu-api@a996919e
-- Source: docs/reference/postgres-roles.md (rendered by pgpools.RenderRoleSQL)
-- Role: eshu_api_audit_write for 4-role audit-isolation mode (4 statements)
GRANT USAGE ON SCHEMA "public" TO "eshu_api_audit_write";
GRANT SELECT ("checksum_sha256", "path", "variant") ON TABLE "public"."eshu_schema_migrations" TO "eshu_api_audit_write";
GRANT INSERT ("actor_class", "actor_id_hash", "correlation_id", "decision", "event_id", "event_type", "occurred_at", "persisted_at", "policy_revision_hash", "reason_code", "scope_class", "scope_id_hash", "service_principal_id", "tenant_id", "workspace_id") ON TABLE "public"."governance_audit_events" TO "eshu_api_audit_write";
GRANT SELECT ("event_id") ON TABLE "public"."governance_audit_events" TO "eshu_api_audit_write";
