import { useAuth } from "../../../shared/session";
import type { AuditEvent } from "../../../shared/session";
import { pageItems, usePagedQuery } from "../../../shared/api";
import { PagedTable, Panel, formatTime } from "../../../shared/ui";

const actions: Record<string, string> = {
  "project.created": "Project created", "project.renamed": "Project renamed", "project.retention_updated": "Retention changed",
  "member.added": "Member added", "member.role_changed": "Role changed", "member.removed": "Member removed",
  "user.setup": "First administrator set up", "user.created": "Account created", "user.updated": "Account updated",
  "user.password_set": "Password set", "user.registered": "Account registered", "environment.created": "Environment added",
  "ingest_token.created": "Ingest token created", "ingest_token.revoked": "Ingest token revoked",
  "webhook.created": "Webhook created", "webhook.updated": "Webhook updated", "webhook.deleted": "Webhook deleted",
  "webhook.secret_rotated": "Webhook secret rotated",
};

const short = (id?: string) => (id ? id.slice(0, 8) : "system");

/** Nested detail, such as the from/to pairs of an update, reads as compact JSON. */
const detailText = (detail: Record<string, unknown>) =>
  Object.entries(detail).map(([key, value]) => `${key}=${typeof value === "object" && value !== null ? JSON.stringify(value) : String(value)}`).join(" ");

const origin = (event: AuditEvent) => [event.user_agent, event.request_id && `request ${event.request_id}`].filter(Boolean).join(" · ");

/** One audit trail: who changed what, when, and from where. */
function AuditLog({ title, cacheKey, endpoint, empty }: { title: string; cacheKey: string[]; endpoint: string; empty: string }) {
  const { credential } = useAuth();
  const query = usePagedQuery<AuditEvent>(cacheKey, `${endpoint}?limit=50`, credential);
  const events = pageItems(query.data?.pages);
  return <Panel title={title} meta={`${events.length} loaded`}>
    <PagedTable query={query} empty={empty} headers={["When", "Action", "By", "From", "Target", "Detail"]}
      rows={events.map((event) => [
        formatTime(event.created_at), actions[event.action] ?? event.action,
        <code title={event.actor_user_id}>{event.actor_user_id ? `user ${short(event.actor_user_id)}` : "system"}</code>,
        <code title={origin(event)}>{event.client_ip || "—"}</code>,
        <code title={event.target_id}>{event.target_type} {short(event.target_id)}</code>,
        <code>{detailText(event.detail)}</code>,
      ])} />
  </Panel>;
}

/** The control-plane history of the selected project. */
export function AuditSection() {
  const { session } = useAuth();
  return <AuditLog title="Audit log" cacheKey={["settings-audit", session?.project?.project.id ?? ""]}
    endpoint="/api/v1/audit-events" empty="No changes recorded yet." />;
}

/** Changes that belong to no project, such as account administration; super administrators only. */
export function PlatformAuditSection() {
  return <AuditLog title="Platform audit log" cacheKey={["settings-platform-audit"]}
    endpoint="/api/v1/platform/audit-events" empty="No account changes recorded yet." />;
}
