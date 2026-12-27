import { CreateForm, FormError } from "../form-parts";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { type FormEvent, useState } from "react";
import { useAuth } from "../../../shared/session";
import { api, pageItems, usePagedQuery } from "../../../shared/api";
import type { IngestToken } from "../../../shared/session";
import { InlineConfirm, Badge, CopyButton, PagedTable, Panel, formatTime } from "../../../shared/ui";
import { secondaryButtonClass } from "../../../shared/ui/styles";
import { SecretNotice } from "../secret-notice";

const tokenState = (token: IngestToken) => token.revoked_at ? "REVOKED" : Date.parse(token.expires_at) < Date.now() ? "EXPIRED" : token.replaced_by ? "RETIRING" : "ACTIVE";

/** How long a replaced token keeps working while its senders move to the new one. */
const overlaps = [["0", "at once"], ["24", "in 24 hours"], ["72", "in 3 days"], ["168", "in 7 days"]] as const;

/** How a sender uses the token: an OTLP header, and optionally the environment to write into. */
function usage(token: string) {
  return `OTEL_EXPORTER_OTLP_HEADERS=authorization=Bearer%20${token}`;
}

/** The credentials an application uses to send telemetry to this project. Owners create and revoke them. */
export function IngestTokensSection() {
  const { credential, session } = useAuth();
  const queryClient = useQueryClient();
  const projectID = session?.project?.project.id ?? "";
  const [issued, setIssued] = useState<{ title: string; secret: string } | null>(null);
  const [confirming, setConfirming] = useState("");
  const base = `/api/v1/projects/${projectID}/ingest-tokens`;
  const query = usePagedQuery<IngestToken>(["settings-ingest-tokens", projectID], `${base}?limit=50`, credential);
  const tokens = pageItems(query.data?.pages);
  const refresh = () => queryClient.invalidateQueries({ queryKey: ["settings-ingest-tokens", projectID] });
  const create = useMutation({
    mutationFn: (body: { name: string; expires_at?: string }) => api<{ token: IngestToken; jwt: string }>(base, credential, { method: "POST", body: JSON.stringify(body) }),
    onSuccess: async (result) => { setIssued({ title: `Ingest token “${result.token.name}” created`, secret: result.jwt }); await refresh(); },
  });
  const revoke = useMutation({
    mutationFn: (id: string) => api<void>(`${base}/${id}`, credential, { method: "DELETE" }),
    onSuccess: async () => { setConfirming(""); await refresh(); },
  });
  const [rotating, setRotating] = useState("");
  const rotate = useMutation({
    mutationFn: ({ id, hours }: { id: string; hours: number }) => api<{ token: IngestToken; jwt: string }>(`${base}/${id}/rotate`, credential, { method: "POST", body: JSON.stringify({ overlap_hours: hours }) }),
    onSuccess: async (result) => { setRotating(""); setIssued({ title: `New value for “${result.token.name}”`, secret: result.jwt }); await refresh(); },
  });
  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const form = event.currentTarget;
    const values = new FormData(form);
    const expires = String(values.get("expires") || "");
    create.mutate({ name: String(values.get("name") || "").trim(), ...(expires ? { expires_at: new Date(`${expires}T23:59:59`).toISOString() } : {}) }, { onSuccess: () => form.reset() });
  };
  if (!projectID) return null;
  const failure = create.error || revoke.error || rotate.error;
  return <>
    {issued && <SecretNotice {...issued} onDismiss={() => setIssued(null)} />}
    {issued && <p className="settings-hint col-span-full m-0 text-xs text-faint ingest-usage"><code>{usage(issued.secret)}</code> <CopyButton value={usage(issued.secret)} label="Copy OTLP header setting" /></p>}
    <Panel title="Ingest tokens" meta={`${tokens.length} loaded`}>
      <CreateForm title="New ingest token" hint={<>A token belongs to this project and can only send telemetry into it. Give each application its own, so one can be revoked alone. Pick the environment with the <code>X-Environment</code> header. Rotate a token to replace its value without a gap: both work until the old one stops.</>} onSubmit={submit}
        submit={{ pending: create.isPending, label: "Create token", pendingLabel: "Creating…" }}>
        <label>Name<input name="name" required maxLength={64} pattern="[A-Za-z0-9][A-Za-z0-9 ._\-]*" placeholder="e.g. checkout-service" /></label>
        <label>Expires (optional, default one year)<input type="date" name="expires" min={new Date().toISOString().slice(0, 10)} /></label>
      </CreateForm>
      <FormError error={failure} />
      <PagedTable query={query} empty="No ingest tokens yet." headers={["Name", "Status", "Last used", "Created", "Expires", "Actions"]}
        rows={tokens.map((token) => {
          const state = tokenState(token);
          return [token.name, <Badge value={state} />, token.last_used_at ? formatTime(token.last_used_at) : "Never", formatTime(token.created_at), formatTime(token.expires_at),
            state === "REVOKED" ? "—" : rotating === token.id ? <RotateForm name={token.name} pending={rotate.isPending} onRotate={(hours) => rotate.mutate({ id: token.id, hours })} onCancel={() => setRotating("")} /> : <span className="inline-flex flex-wrap items-center gap-1.5">
              {state === "ACTIVE" && confirming !== token.id && <button type="button" className={secondaryButtonClass} aria-label={`Rotate ${token.name}`} onClick={() => { rotate.reset(); setRotating(token.id); }}>Rotate</button>}
              <InlineConfirm
                confirming={confirming === token.id}
                pending={revoke.isPending}
                label="Revoke"
                confirmLabel="Confirm revoke"
                ariaLabel={`Revoke ${token.name}`}
                onStart={() => setConfirming(token.id)}
                onConfirm={() => revoke.mutate(token.id)}
                onCancel={() => setConfirming("")}
              />
            </span>];
        })} />
    </Panel>
  </>;
}

/** Asks when the current value stops working, then replaces it. */
function RotateForm({ name, pending, onRotate, onCancel }: { name: string; pending: boolean; onRotate: (hours: number) => void; onCancel: () => void }) {
  const [hours, setHours] = useState("24");
  return <span className="inline-flex flex-wrap items-center gap-1.5 text-xs" role="group" aria-label={`Rotate ${name}`}>
    <label className="inline-flex items-center gap-1.5">Old value stops
      <select value={hours} onChange={(event) => setHours(event.target.value)} className="rounded-lg border border-glass-field-edge bg-glass-field px-2 py-1.5 text-xs text-text">
        {overlaps.map(([value, label]) => <option key={value} value={value}>{label}</option>)}
      </select>
    </label>
    <button type="button" className={secondaryButtonClass} disabled={pending} onClick={() => onRotate(Number(hours))}>{pending ? "Rotating…" : "Create new value"}</button>
    <button type="button" className={secondaryButtonClass} onClick={onCancel}>Cancel</button>
  </span>;
}
