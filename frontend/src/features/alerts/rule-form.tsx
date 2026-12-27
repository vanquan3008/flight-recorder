import { type FormEvent, type ReactNode, useId, useState } from "react";
import { ActivePill, FormAlert } from "../../shared/ui";
import { primaryButtonClass, secondaryButtonClass } from "../../shared/ui/styles";
import { type AlertDefinition, type AlertMetric, defaults, metrics, minutesText, problemWith, suggestedName, windowsFor } from "./model";
import { RulePreview } from "./preview";
import { useServiceNames } from "./use-alerts";

const fieldClass = "h-9 w-full min-w-0 rounded-lg border border-glass-field-edge bg-glass-field px-3 text-[13px] text-text focus:border-accent focus:ring-2 focus:ring-accent/25 focus:outline-none";
const waits = [0, 1, 2, 5, 10, 15, 30, 60];
/** A sensible start for each metric, used until someone types a threshold. */
const thresholds: Record<AlertMetric, number> = { error_rate: 5, latency_p95: 1000, no_data: 0 };

type Props = { initial?: AlertDefinition; pending: boolean; error?: Error | null; onSave: (rule: AlertDefinition) => void; onCancel: () => void };

/** Creates or edits a rule beside a preview that follows every change. */
export function RuleForm({ initial, pending, error, onSave, onCancel }: Props) {
  const [rule, setRule] = useState<AlertDefinition>(initial ?? defaults);
  const [named, setNamed] = useState(Boolean(initial));
  const [tried, setTried] = useState(false);
  const services = useServiceNames();
  const listID = useId();
  const change = (next: Partial<AlertDefinition>) => setRule((current) => ({ ...current, ...next }));
  const name = named ? rule.name : suggestedName(rule);
  const problem = problemWith(rule);
  const numeric = (value: string) => value === "" ? Number.NaN : Number(value);

  const pickMetric = (metric: AlertMetric) => change({
    metric, threshold: initial?.metric === metric ? initial.threshold : thresholds[metric],
    window_minutes: windowsFor(metric).includes(rule.window_minutes) ? rule.window_minutes : 5,
    min_requests: Math.max(1, rule.min_requests || defaults.min_requests),
  });
  const submit = (event: FormEvent) => {
    event.preventDefault();
    setTried(true);
    if (!problem) onSave({ ...rule, name: name.trim(), service: rule.service.trim() });
  };
  const silence = rule.metric === "no_data";

  return (
    <form onSubmit={submit} noValidate aria-label={initial ? "Edit alert rule" : "New alert rule"} className="grid gap-5 p-4.5 min-[1100px]:grid-cols-[minmax(0,1fr)_minmax(0,1.05fr)]">
      <div className="grid min-w-0 content-start gap-4">
        <div role="radiogroup" aria-label="Alert on" className="relative grid grid-cols-3 gap-1 rounded-xl border border-line bg-surface-sunken p-1">
          <ActivePill watch={rule.metric} selector="[aria-checked=true]" className="rounded-lg bg-btn shadow-sm" />
          {metrics.map(({ value, label, hint }) => (
            <button key={value} type="button" role="radio" aria-checked={rule.metric === value} onClick={() => pickMetric(value)}
              className={`relative rounded-lg px-2 py-2 text-left transition-colors ${rule.metric === value ? "text-btn-text" : "text-muted hover:text-text"}`}>
              <strong className="block text-[13px] font-semibold">{label}</strong>
              <span className="block text-[11px] leading-snug opacity-85 max-md:hidden">{hint}</span>
            </button>
          ))}
        </div>
        <Field label="Service" hint={silence ? "The service that should keep sending spans or logs." : "Leave empty to watch every service, each on its own."}>
          <input name="service" value={rule.service} list={listID} maxLength={255} autoComplete="off" placeholder={silence ? "e.g. checkout" : "Every service"} className={fieldClass}
            onChange={(event) => change({ service: event.target.value })} />
        </Field>
        <datalist id={listID}>{services.map((service) => <option key={service} value={service} />)}</datalist>
        <div className="grid gap-4 min-[520px]:grid-cols-2">
          {!silence && (
            <Field label="Fires above">
              <span className="relative block">
                <input name="threshold" type="number" inputMode="decimal" step="any" min={0} value={Number.isNaN(rule.threshold) ? "" : rule.threshold} className={`${fieldClass} pr-10`}
                  onChange={(event) => change({ threshold: numeric(event.target.value) })} />
                <span className="pointer-events-none absolute inset-y-0 right-3 flex items-center text-xs text-muted" aria-hidden="true">{rule.metric === "error_rate" ? "%" : "ms"}</span>
              </span>
            </Field>
          )}
          <Field label={silence ? "Silent for" : "Measured over"}>
            <select name="window" value={rule.window_minutes} className={fieldClass} onChange={(event) => change({ window_minutes: Number(event.target.value) })}>
              {windowsFor(rule.metric).map((minutes) => <option key={minutes} value={minutes}>{minutesText(minutes)}</option>)}
            </select>
          </Field>
          {!silence && <>
            <Field label="Wait before firing">
              <select name="for" value={rule.for_minutes} className={fieldClass} onChange={(event) => change({ for_minutes: Number(event.target.value) })}>
                {(waits.includes(rule.for_minutes) ? waits : [...waits, rule.for_minutes].sort((a, b) => a - b)).map((minutes) => <option key={minutes} value={minutes}>{minutes ? `Above for ${minutesText(minutes)}` : "Fire at once"}</option>)}
              </select>
            </Field>
            <Field label="Minimum requests" hint="Quieter periods are not judged.">
              <input name="min_requests" type="number" inputMode="numeric" min={1} step={1} value={Number.isNaN(rule.min_requests) ? "" : rule.min_requests} className={fieldClass}
                onChange={(event) => change({ min_requests: numeric(event.target.value) })} />
            </Field>
          </>}
          <Field label="Incident severity">
            <select name="severity" value={rule.severity} className={fieldClass} onChange={(event) => change({ severity: event.target.value as AlertDefinition["severity"] })}>
              <option value="ERROR">Error</option>
              <option value="CRITICAL">Critical</option>
            </select>
          </Field>
        </div>
        <Field label="Name" hint="Incidents and webhooks show it.">
          <input name="name" value={name} maxLength={100} className={fieldClass} onChange={(event) => { setNamed(event.target.value !== ""); change({ name: event.target.value }); }} />
        </Field>
        <FormAlert message={(tried && problem) || error?.message} />
        <div className="flex flex-wrap items-center gap-2">
          <button type="submit" disabled={pending} className={primaryButtonClass}>{pending ? "Saving…" : initial ? "Save changes" : "Create rule"}</button>
          <button type="button" onClick={onCancel} className={`${secondaryButtonClass} py-2`}>Cancel</button>
        </div>
      </div>
      <RulePreview rule={rule} />
    </form>
  );
}

function Field({ label, hint, children }: { label: string; hint?: string; children: ReactNode }) {
  return (
    <label className="grid min-w-0 content-start gap-1.5 text-xs font-semibold text-muted">
      {label}
      {children}
      {hint && <span className="text-[11.5px] leading-snug font-normal text-faint">{hint}</span>}
    </label>
  );
}
