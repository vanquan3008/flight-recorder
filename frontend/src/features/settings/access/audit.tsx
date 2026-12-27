import { type FormEvent, useState } from "react";
import { useAuth } from "../../../shared/session";
import type { AuditEvent } from "../../../shared/session";
import { pageItems, queryString, usePagedQuery } from "../../../shared/api";
import { PagedTable, Panel, formatTime } from "../../../shared/ui";
import { ExportButtons } from "../../../shared/ui/export-buttons";
import { secondaryButtonClass, toolbarClass } from "../../../shared/ui/styles";

const actions: Record<string, string> = {
  "project.created": "Project created", "project.renamed": "Project renamed", "project.retention_updated": "Retention changed",
  "member.added": "Member added", "member.role_changed": "Role changed", "member.removed": "Member removed",
  "user.setup": "First administrator set up", "user.created": "Account created", "user.updated": "Account updated",
  "user.password_set": "Password set", "user.mfa_enabled": "Two-step sign-in turned on", "user.mfa_disabled": "Two-step sign-in turned off", "user.mfa_reset": "Two-step sign-in reset by an administrator", "user.registered": "Account registered", "environment.created": "Environment added",
  "session.started": "Signed in", "session.denied": "Sign-in refused",
  "ingest_token.created": "Ingest token created", "ingest_token.rotated": "Ingest token rotated", "ingest_token.revoked": "Ingest token revoked",
  "webhook.created": "Webhook created", "webhook.updated": "Webhook updated", "webhook.deleted": "Webhook deleted",
  "webhook.secret_rotated": "Webhook secret rotated", "webhook.redelivered": "Webhook delivery sent again",
  "alert_rule.created": "Alert rule created", "alert_rule.updated": "Alert rule updated", "alert_rule.deleted": "Alert rule deleted", "alert_rule.snoozed": "Alert rule snoozed",
  "logs.exported": "Logs exported", "audit.exported": "Audit log exported",
};

/** Action prefixes the API filters by, per trail. */
const projectGroups = [["project.", "Project"], ["environment.", "Environments"], ["member.", "Members"], ["ingest_token.", "Ingest tokens"], ["webhook.", "Webhooks"], ["alert_rule.", "Alert rules"], ["logs.exported", "Log exports"], ["audit.exported", "Audit exports"]] as const;
const platformGroups = [["session.", "Sign-ins"], ["session.denied", "Refused sign-ins"], ["user.", "Accounts"], ["audit.exported", "Audit exports"]] as const;

type Filters = { action?: string; from?: string; to?: string; actor?: string };

const short = (id?: string) => (id ? id.slice(0, 8) : "system");

/** Nested detail, such as the from/to pairs of an update, reads as compact JSON. */
const detailText = (detail: Record<string, unknown>) =>
  Object.entries(detail).map(([key, value]) => `${key}=${typeof value === "object" && value !== null ? JSON.stringify(value) : String(value)}`).join(" ");

const origin = (event: AuditEvent) => [event.user_agent, event.request_id && `request ${event.request_id}`].filter(Boolean).join(" · ");

/** One audit trail: who did what, when, and from where. */
function AuditLog({ title, name, cacheKey, endpoint, groups, empty }: { title: string; name: string; cacheKey: string[]; endpoint: string; groups: readonly (readonly [string, string])[]; empty: string }) {
  const { credential } = useAuth();
  const [filters, setFilters] = useState<Filters>({});
  const query = usePagedQuery<AuditEvent>(cacheKey, `${endpoint}?${queryString({ ...filters, limit: "50" })}`, credential);
  const events = pageItems(query.data?.pages);
  const filtered = Object.values(filters).some(Boolean);
  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const values = new FormData(event.currentTarget);
    const day = (field: string, time: string) => { const value = String(values.get(field) || ""); return value ? new Date(`${value}T${time}`).toISOString() : undefined; };
    setFilters({ actor: filters.actor, action: String(values.get("action") || "") || undefined, from: day("from", "00:00:00"), to: day("to", "23:59:59.999") });
  };
  return <Panel title={title} meta={<span className="inline-flex flex-wrap items-center justify-end gap-2.5"><span>{events.length} loaded</span><ExportButtons path={`${endpoint}/export?${queryString(filters)}`} name={name} credential={credential} /></span>}>
    <form className={`${toolbarClass} m-0 border-b border-line-soft px-4 py-3`} onSubmit={submit} onReset={() => setFilters({})} aria-label={`Filter the ${title.toLowerCase()}`}>
      <select name="action" aria-label="Action">
        <option value="">All actions</option>
        {groups.map(([value, label]) => <option key={value} value={value}>{label}</option>)}
      </select>
      <input type="date" name="from" aria-label="From day" />
      <input type="date" name="to" aria-label="To day" />
      <button type="submit">Apply</button>
      {filters.actor && <span className="text-xs text-muted">By <code>user {short(filters.actor)}</code></span>}
      {filtered && <button type="reset" className={`button-secondary ${secondaryButtonClass}`}>Clear</button>}
    </form>
    <PagedTable query={query} empty={filtered ? "Nothing matches these filters." : empty} headers={["When", "Action", "By", "From", "Target", "Detail"]}
      rows={events.map((event) => [
        formatTime(event.created_at), actions[event.action] ?? event.action,
        event.actor_user_id
          ? <button type="button" className="cursor-pointer hover:text-accent hover:underline" title={`Show only what ${event.actor_user_id} did`} onClick={() => setFilters({ ...filters, actor: event.actor_user_id })}><code>user {short(event.actor_user_id)}</code></button>
          : <code>system</code>,
        <code title={origin(event)}>{event.client_ip || "—"}</code>,
        <code title={event.target_id}>{event.target_type} {short(event.target_id)}</code>,
        <code>{detailText(event.detail)}</code>,
      ])} />
  </Panel>;
}

/** The control-plane history of the selected project. */
export function AuditSection() {
  const { session } = useAuth();
  return <AuditLog title="Audit log" name="audit" cacheKey={["settings-audit", session?.project?.project.id ?? ""]} groups={projectGroups}
    endpoint="/api/v1/audit-events" empty="No changes recorded yet." />;
}

/** What belongs to no project, such as sign-ins and account administration; super administrators only. */
export function PlatformAuditSection() {
  return <AuditLog title="Platform audit log" name="platform-audit" cacheKey={["settings-platform-audit"]} groups={platformGroups}
    endpoint="/api/v1/platform/audit-events" empty="No sign-ins or account changes recorded yet." />;
}
