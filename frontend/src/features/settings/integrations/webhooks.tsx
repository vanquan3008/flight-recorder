import { CreateForm, FormError } from "../form-parts";
import { secondaryButtonClass } from "../../../shared/ui/styles";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { type FormEvent, useState } from "react";
import { useAuth } from "../../../shared/session";
import { api, APIError, pageItems, queryString, usePagedQuery } from "../../../shared/api";
import { Badge, Empty, PagedTable, Panel, formatTime } from "../../../shared/ui";
import { SecretNotice } from "../secret-notice";
import type { Webhook, WebhookDelivery, WebhookTestResult } from "./types";

type Actions = { webhook: Webhook; selected: boolean; editing: boolean; busy: boolean; onSelect: (id: string) => void; onTest: () => void; onEdit: () => void; onToggle: () => void; onRotate: () => void; onDelete: () => void };

const allowedEvents = ["incident.opened", "incident.resolved"] as const;

export function WebhooksSection() {
  const { credential } = useAuth();
  const queryClient = useQueryClient();
  const [secret, setSecret] = useState<{ title: string; secret: string } | null>(null);
  const [selected, setSelected] = useState("");
  const [editing, setEditing] = useState<Webhook | null>(null);
  const [probe, setProbe] = useState<{ name: string; result: WebhookTestResult } | null>(null);
  const query = usePagedQuery<Webhook>(["settings-webhooks"], "/api/v1/webhooks?limit=50", credential);
  const hooks = pageItems(query.data?.pages);
  const refresh = () => queryClient.invalidateQueries({ queryKey: ["settings-webhooks"] });
  const create = useMutation({
    mutationFn: (body: { name: string; url: string; events: string[] }) => api<{ webhook: Webhook; secret: string }>("/api/v1/webhooks", credential, { method: "POST", body: JSON.stringify(body) }),
    onSuccess: async (result) => { setSecret({ title: `Signing secret for “${result.webhook.name}”`, secret: result.secret }); await refresh(); },
  });
  const update = useMutation({
    mutationFn: (hook: { id: string; name: string; url: string; events: string[]; enabled: boolean }) =>
      api<Webhook>(`/api/v1/webhooks/${hook.id}`, credential, { method: "PUT", body: JSON.stringify({ name: hook.name, url: hook.url, events: hook.events, enabled: hook.enabled }) }),
    onSuccess: async () => { setEditing(null); await refresh(); },
  });
  const rotate = useMutation({
    mutationFn: (hook: Webhook) => api<{ secret: string }>(`/api/v1/webhooks/${hook.id}/rotate`, credential, { method: "POST" }).then((result) => ({ hook, result })),
    onSuccess: ({ hook, result }) => setSecret({ title: `New signing secret for “${hook.name}”`, secret: result.secret }),
  });
  const testHook = useMutation({
    mutationFn: (hook: Webhook) => api<WebhookTestResult>(`/api/v1/webhooks/${hook.id}/test`, credential, { method: "POST" }).then((result) => ({ name: hook.name, result })),
    onSuccess: (outcome) => setProbe(outcome),
  });
  const toggle = useMutation({
    mutationFn: (hook: Webhook) => api<Webhook>(`/api/v1/webhooks/${hook.id}`, credential, { method: "PUT", body: JSON.stringify({ name: hook.name, url: hook.url, events: hook.events, enabled: !hook.enabled }) }),
    onSuccess: refresh,
  });
  const remove = useMutation({
    mutationFn: (hook: Webhook) => api<void>(`/api/v1/webhooks/${hook.id}`, credential, { method: "DELETE" }),
    onSuccess: async () => { setSelected(""); setEditing(null); await refresh(); },
  });
  if (query.error instanceof APIError && query.error.status === 501) {
    return <Panel title="Webhooks"><Empty>Webhook notifications are not enabled on this server. Enable them in the deployment configuration to manage endpoints here.</Empty></Panel>;
  }
  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const form = event.currentTarget;
    const values = new FormData(form);
    const events = values.getAll("events").map(String).filter(Boolean);
    create.mutate({ name: String(values.get("name") || "").trim(), url: String(values.get("url") || "").trim(), events: events.length ? events : ["incident.opened"] }, { onSuccess: () => form.reset() });
  };
  const submitEdit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!editing) return;
    const values = new FormData(event.currentTarget);
    const events = values.getAll("events").map(String).filter(Boolean);
    update.mutate({ id: editing.id, name: String(values.get("name") || "").trim(), url: String(values.get("url") || "").trim(), events: events.length ? events : ["incident.opened"], enabled: editing.enabled });
  };
  const failure = create.error || update.error || rotate.error || testHook.error || toggle.error || remove.error;
  const busy = update.isPending || testHook.isPending || toggle.isPending || rotate.isPending || remove.isPending;
  const chosen = hooks.find((hook) => hook.id === selected);
  return <>
    {secret && <SecretNotice {...secret} onDismiss={() => setSecret(null)} />}
    <Panel title="Webhook endpoints" meta={`${hooks.length} loaded`}>
      <CreateForm title="New webhook" hint={<>Sends selected incident lifecycle events, signed with a server-generated secret.</>} onSubmit={submit}
        submit={{ pending: create.isPending, label: "Add webhook", pendingLabel: "Creating…" }}>
        <label>Name<input name="name" required maxLength={128} placeholder="e.g. on-call chat" /></label>
        <label>HTTPS endpoint<input name="url" type="url" required pattern="https://.*" placeholder="https://hooks.example.com/tracepilot" /></label>
        <div className="flex flex-wrap items-center gap-3 self-end pb-1 text-xs">
          {allowedEvents.map((ev) => (
            <label key={ev} className="inline-flex items-center gap-1.5 cursor-pointer">
              <input type="checkbox" name="events" value={ev} defaultChecked={ev === "incident.opened"} />
              <code>{ev}</code>
            </label>
          ))}
        </div>
      </CreateForm>
      {editing && (
        <form key={editing.id} onSubmit={submitEdit} className="mx-4.5 mb-3 flex flex-wrap items-end gap-3 rounded-xl border border-accent/30 bg-accent/5 p-3 text-xs">
          <label className="grid gap-1">Name<input name="name" required defaultValue={editing.name} maxLength={128} className="rounded-lg border border-glass-field-edge bg-glass-field px-2.5 py-1.5 text-text" /></label>
          <label className="grid min-w-56 flex-1 gap-1">HTTPS endpoint<input name="url" type="url" required pattern="https://.*" defaultValue={editing.url} className="rounded-lg border border-glass-field-edge bg-glass-field px-2.5 py-1.5 text-text" /></label>
          <div className="flex items-center gap-3 pb-1">
            {allowedEvents.map((ev) => (
              <label key={ev} className="inline-flex items-center gap-1.5 cursor-pointer">
                <input type="checkbox" name="events" value={ev} defaultChecked={editing.events.includes(ev)} />
                <code>{ev}</code>
              </label>
            ))}
          </div>
          <button type="submit" disabled={update.isPending} className="rounded-lg bg-btn px-3 py-1.5 font-semibold text-btn-text cursor-pointer">{update.isPending ? "Saving…" : "Save webhook"}</button>
          <button type="button" onClick={() => setEditing(null)} className={secondaryButtonClass}>Cancel</button>
        </form>
      )}
      {probe && (
        <div role="status" className={`mx-4.5 mb-3 flex flex-wrap items-center justify-between gap-2 rounded-xl border px-3 py-2 text-xs ${probe.result.succeeded ? "border-emerald-500/30 bg-emerald-500/10 text-ok-fg" : "border-rose-500/30 bg-rose-500/10 text-danger-fg"}`}>
          <span>
            Test probe for <strong>{probe.name}</strong>:{" "}
            {probe.result.succeeded ? `HTTP ${probe.result.http_status ?? 200}` : probe.result.error || `HTTP ${probe.result.http_status ?? "failed"}`}{" "}
            ({probe.result.duration_ms}ms)
          </span>
          <button type="button" onClick={() => setProbe(null)} className="text-muted hover:text-text cursor-pointer">Dismiss</button>
        </div>
      )}
      <FormError error={failure} />
      <PagedTable query={query} rowKeys={hooks.map((hook) => hook.id)} empty="No webhooks configured." headers={["Name", "Endpoint", "Events", "Status", "Actions"]}
        rows={hooks.map((hook) => [hook.name, <code>{hook.url}</code>, hook.events.join(", "), <Badge value={hook.enabled ? "ACTIVE" : "DISABLED"} />,
          <HookActions webhook={hook} selected={selected === hook.id} editing={editing?.id === hook.id} busy={busy} onSelect={setSelected} onTest={() => testHook.mutate(hook)} onEdit={() => setEditing(editing?.id === hook.id ? null : hook)} onToggle={() => toggle.mutate(hook)} onRotate={() => rotate.mutate(hook)} onDelete={() => remove.mutate(hook)} />])} />
    </Panel>
    {chosen && <Deliveries webhook={chosen} />}
  </>;
}

function HookActions({ webhook, selected, editing, busy, onSelect, onTest, onEdit, onToggle, onRotate, onDelete }: Actions) {
  const [confirming, setConfirming] = useState(false);
  if (confirming) return <span className="inline-confirm inline-flex flex-wrap items-center gap-1.5"><button className="button-danger inline-flex items-center justify-center gap-1.5 whitespace-nowrap rounded-lg border px-3 py-1.5 text-xs font-semibold leading-snug transition-colors hover:border-accent/45 border-danger/40 bg-danger-bg text-danger-fg hover:bg-danger/20" onClick={onDelete}>Confirm delete</button><button className={`button-secondary ${secondaryButtonClass}`} onClick={() => setConfirming(false)}>Cancel</button></span>;
  return <span className="table-actions inline-flex flex-wrap items-center gap-1.5">
    <button className={`button-secondary ${secondaryButtonClass}`} aria-pressed={selected} onClick={() => onSelect(selected ? "" : webhook.id)}>{selected ? "Hide deliveries" : "Deliveries"}</button>
    <button className={`button-secondary ${secondaryButtonClass}`} disabled={busy} onClick={onTest} aria-label={`Send test to ${webhook.name}`}>Send test</button>
    <button className={`button-secondary ${secondaryButtonClass}`} aria-pressed={editing} onClick={onEdit}>Edit</button>
    <button className={`button-secondary ${secondaryButtonClass}`} disabled={busy} onClick={onToggle}>{webhook.enabled ? "Disable" : "Enable"}</button>
    <button className={`button-secondary ${secondaryButtonClass}`} disabled={busy} onClick={onRotate} aria-label={`Rotate secret for ${webhook.name}`}>Rotate secret</button>
    <button className="button-danger inline-flex items-center justify-center gap-1.5 whitespace-nowrap rounded-lg border px-3 py-1.5 text-xs font-semibold leading-snug transition-colors hover:border-accent/45 border-danger/40 bg-danger-bg text-danger-fg hover:bg-danger/20" onClick={() => setConfirming(true)} aria-label={`Delete ${webhook.name}`}>Delete</button>
  </span>;
}

const deliveryStatuses = ["", "succeeded", "pending", "sending", "failed"] as const;

function Deliveries({ webhook }: { webhook: Webhook }) {
  const { credential } = useAuth();
  const [status, setStatus] = useState<string>("");
  const path = `/api/v1/webhooks/${webhook.id}/deliveries?${queryString({ limit: "50", status: status || undefined })}`;
  const query = usePagedQuery<WebhookDelivery>(["settings-deliveries", webhook.id, status], path, credential);
  const rows = pageItems(query.data?.pages);
  return <Panel title={`Delivery history · ${webhook.name}`} meta={<div className="flex items-center gap-2.5">
    <select aria-label="Filter deliveries by status" value={status} onChange={(e) => setStatus(e.target.value)} className="rounded-lg border border-glass-field-edge bg-glass-field px-2 py-1 text-xs text-text">
      {deliveryStatuses.map((s) => <option key={s || "all"} value={s}>{s || "All statuses"}</option>)}
    </select>
    <span>{rows.length} loaded</span>
  </div>}>
    <PagedTable query={query} rowKeys={rows.map((row) => row.id)} empty="No deliveries yet. An attempt is recorded each time an incident opens." headers={["Created", "Event", "Status", "Attempt", "HTTP", "Next attempt", "Last error"]}
      rows={rows.map((row) => [formatTime(row.created_at), row.event_type, <Badge value={row.status} />, `${row.attempt}/${row.max_attempts}`, row.http_status ?? "—", formatTime(row.next_attempt_at), row.last_error || "—"])} />
  </Panel>;
}
