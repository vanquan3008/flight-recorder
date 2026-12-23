import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { type FormEvent, useId, useState } from "react";
import { api } from "../../../shared/api";
import { ErrorState, Loading, Panel, formatCount } from "../../../shared/ui";
import { primaryButtonClass, secondaryButtonClass } from "../../../shared/ui/styles";
import { settingsFormClass } from "../form-styles";

type Retention = { retention_days: number | null; retention_hours: number; default_age_seconds: number; max_days: number };
const hourSeconds = 3_600;

function formatHours(total: number): string {
  const days = Math.floor(total / 24), hours = total % 24;
  return [days > 0 && formatCount(days, "day"), hours > 0 && formatCount(hours, "hour")].filter(Boolean).join(" ");
}

function systemAge(seconds: number): string {
  if (!seconds) return "keep indefinitely";
  return seconds % hourSeconds === 0 ? formatHours(seconds / hourSeconds) : formatCount(seconds, "second");
}

// The project's own policy in hours, or null when it inherits the system default.
function ownHours(policy: Retention): number | null {
  return policy.retention_days === null ? null : policy.retention_days * 24 + policy.retention_hours;
}

export function ProjectRetention({ projectID, projectName, credential, editable }: { projectID: string; projectName: string; credential: string; editable: boolean }) {
  const queryClient = useQueryClient();
  const queryKey = ["project-retention", projectID];
  const path = `/api/v1/projects/${projectID}/retention`;
  const policy = useQuery({ queryKey, queryFn: ({ signal }) => api<Retention>(path, credential, { signal }) });
  const update = useMutation({
    mutationFn: (total: number | null) => api<Retention>(path, credential, {
      method: "PUT",
      body: JSON.stringify(total === null ? { retention_days: null } : { retention_days: Math.floor(total / 24), retention_hours: total % 24 }),
    }),
    onSuccess: (saved) => queryClient.setQueryData(queryKey, saved),
  });

  return <Panel title="Data retention" meta={projectName}>
    {policy.isPending ? <Loading /> : policy.isError ? <ErrorState error={policy.error} retry={() => void policy.refetch()} /> : <>
      <p className="m-0 px-5 pt-4 text-sm text-muted">Applies to logs, traces, and metrics in every environment of this project.</p>
      {editable ? <RetentionForm key={String(ownHours(policy.data))} policy={policy.data} pending={update.isPending} onSave={update.mutate} />
        : <p className="m-0 px-5 py-4 text-sm font-medium">{policy.data.retention_days === null ? `System default (${systemAge(policy.data.default_age_seconds)})` : formatHours(ownHours(policy.data) ?? 0)}</p>}
      {update.error && <p role="alert" className="m-0 px-5 pb-4 text-sm text-danger-fg">{update.error.message}</p>}
      {update.isSuccess && <p role="status" className="m-0 px-5 pb-4 text-sm text-ok-fg">Retention saved.</p>}
    </>}
  </Panel>;
}

function RetentionForm({ policy, pending, onSave }: { policy: Retention; pending: boolean; onSave: (total: number | null) => void }) {
  const policyLabel = useId();
  const saved = ownHours(policy);
  const initial = saved ?? (Math.ceil(policy.default_age_seconds / hourSeconds) || 24);
  const [custom, setCustom] = useState(saved !== null);
  const [confirm, setConfirm] = useState<number | null>();
  const [empty, setEmpty] = useState(false);
  const edited = () => { setConfirm(undefined); setEmpty(false); };
  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    const total = custom ? Number(form.get("days")) * 24 + Number(form.get("hours")) : null;
    setEmpty(total === 0);
    if (total === 0 || total === saved) return;
    const effectiveAge = (hours: number | null) => hours === null ? policy.default_age_seconds || Infinity : hours * hourSeconds;
    if (effectiveAge(total) < effectiveAge(saved)) setConfirm(total);
    else onSave(total);
  };

  return <form className={`${settingsFormClass} sm:grid-cols-[minmax(0,18rem)_minmax(0,8rem)_minmax(0,8rem)_auto] border-b-0`} onSubmit={submit}>
    <label><span id={policyLabel}>Retention policy</span>
      <select aria-labelledby={policyLabel} value={custom ? "custom" : "system"} disabled={pending} onChange={(event) => { setCustom(event.target.value === "custom"); edited(); }}>
        <option value="system">System default ({systemAge(policy.default_age_seconds)})</option>
        <option value="custom">Custom retention</option>
      </select>
    </label>
    {custom && <>
      <label>Retention days
        <input name="days" type="number" required min={0} max={policy.max_days} step={1} disabled={pending} defaultValue={Math.floor(initial / 24)} onChange={edited} />
      </label>
      <label>Retention hours
        <input name="hours" type="number" required min={0} max={23} step={1} disabled={pending} defaultValue={initial % 24} onChange={edited} />
      </label>
    </>}
    <div><button type="submit" className={primaryButtonClass} disabled={pending || confirm !== undefined}>{pending ? "Saving…" : "Save retention"}</button></div>
    {empty && <p role="alert" className="col-span-full m-0 text-sm text-danger-fg">Keep data for at least 1 hour.</p>}
    {confirm !== undefined && <div className="col-span-full rounded-lg border border-warning/40 bg-warn-bg p-3 text-sm text-warn-fg">
      <p className="m-0">Data older than the new retention period will be permanently deleted during cleanup.</p>
      <div className="mt-2 flex flex-wrap gap-2">
        <button type="button" className={primaryButtonClass} onClick={() => { onSave(confirm); setConfirm(undefined); }}>Confirm shorter retention</button>
        <button type="button" className={secondaryButtonClass} onClick={() => setConfirm(undefined)}>Cancel</button>
      </div>
    </div>}
  </form>;
}
