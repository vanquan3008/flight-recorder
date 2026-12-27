import { BellOff } from "lucide-react";
import { useState } from "react";
import { Badge, DetailLink, InlineConfirm, formatTime } from "../../shared/ui";
import { secondaryButtonClass } from "../../shared/ui/styles";
import { type AlertRule, type AlertState, describe, formatValue, isSnoozed, type RuleStatus, ruleStatus } from "./model";

const snoozes = [[60, "1 hour"], [480, "8 hours"], [1440, "1 day"], [10080, "7 days"]] as const;
const badges: Record<RuleStatus, string> = { firing: "Firing", pending: "Pending", snoozed: "Snoozed", off: "Off", waiting: "Starting", ok: "OK" };
const buttonClass = `button-secondary ${secondaryButtonClass}`;

type Props = {
  rule: AlertRule;
  editable: boolean;
  busy: boolean;
  onEdit: () => void;
  onToggle: () => void;
  onSnooze: (minutes: number) => void;
  onDelete: () => void;
};

export function RuleItem({ rule, editable, busy, onEdit, onToggle, onSnooze, onDelete }: Props) {
  const [confirming, setConfirming] = useState(false);
  const status = ruleStatus(rule);
  const snoozed = rule.enabled && isSnoozed(rule);
  return (
    <li className="border-b border-line-soft px-4.5 py-3.5 last:border-b-0">
      <div className="flex flex-wrap items-start justify-between gap-x-4 gap-y-2.5">
        <div className="min-w-0 flex-1 basis-72">
          <div className="flex flex-wrap items-center gap-2">
            <h3 className={`m-0 text-[13.5px] font-semibold break-words ${rule.enabled ? "text-text" : "text-muted"}`}>{rule.name}</h3>
            {status === "firing" ? <FiringBadge /> : <Badge value={badges[status]} />}
            {rule.severity === "CRITICAL" && <span className="text-[11px] font-semibold text-danger-fg">Critical</span>}
          </div>
          <p className="mt-1 mb-0 text-xs text-muted">{rule.service || "Every service"} · {describe(rule)}</p>
          <p className="mt-0.5 mb-0 text-[11px] text-faint">
            {snoozed ? `Quiet until ${formatTime(rule.snoozed_until)}` : !rule.enabled ? "Not evaluated while off" : rule.evaluated_at ? `Checked ${formatTime(rule.evaluated_at)}` : "First check within a minute or two"}
          </p>
        </div>
        {editable && (
          <div className="flex flex-wrap items-center gap-1.5">
            {confirming ? null : <>
              <button type="button" className={buttonClass} onClick={onEdit} aria-label={`Edit ${rule.name}`}>Edit</button>
              {rule.enabled && (snoozed
                ? <button type="button" className={buttonClass} disabled={busy} onClick={() => onSnooze(0)}>End snooze</button>
                : <span className={`${secondaryButtonClass} relative`}>
                  <BellOff size={13} aria-hidden="true" />Snooze
                  <select aria-label={`Snooze ${rule.name}`} value="" disabled={busy} onChange={(event) => onSnooze(Number(event.target.value))} className="absolute inset-0 size-full cursor-pointer opacity-0">
                    <option value="" disabled>Snooze for…</option>
                    {snoozes.map(([minutes, label]) => <option key={minutes} value={minutes}>{label}</option>)}
                  </select>
                </span>)}
              <button type="button" className={buttonClass} disabled={busy} onClick={onToggle} aria-label={`Turn ${rule.enabled ? "off" : "on"} ${rule.name}`}>{rule.enabled ? "Turn off" : "Turn on"}</button>
            </>}
            <InlineConfirm confirming={confirming} pending={busy} label="Delete" confirmLabel="Confirm delete" ariaLabel={`Delete ${rule.name}`}
              onStart={() => setConfirming(true)} onConfirm={onDelete} onCancel={() => setConfirming(false)} />
          </div>
        )}
      </div>
      {rule.alerts.length > 0 && (
        <ul className="m-0 mt-3 grid list-none gap-1.5 p-0" aria-label={`Services breaching ${rule.name}`}>
          {rule.alerts.map((alert) => <AlertLine key={alert.service} rule={rule} alert={alert} />)}
        </ul>
      )}
    </li>
  );
}

function AlertLine({ rule, alert }: { rule: AlertRule; alert: AlertState }) {
  const firing = alert.status === "firing";
  return (
    <li className={`flex flex-wrap items-center justify-between gap-x-4 gap-y-1 rounded-lg border px-3 py-2 text-xs motion-safe:animate-appear ${firing ? "border-danger/30 bg-danger-bg" : "border-warning/30 bg-warn-bg"}`}>
      <span className="min-w-0"><strong className="font-semibold text-text">{alert.service}</strong> <span className={firing ? "text-danger-fg" : "text-warn-fg"}>{formatValue(rule.metric, alert.value)}</span></span>
      <span className="text-muted">{firing ? alert.clear_since ? "Recovering" : `Firing since ${formatTime(alert.since)}` : `Above since ${formatTime(alert.since)}`}</span>
      {alert.incident_id && <DetailLink to={`/incidents/${alert.incident_id}`}>Open incident →</DetailLink>}
    </li>
  );
}

function FiringBadge() {
  return (
    <span className="inline-flex items-center gap-1.5 rounded-full border border-rose-500/25 bg-danger-bg px-2 py-px text-[10px] font-bold tracking-wide text-danger-fg uppercase">
      <i className="relative size-1.25 rounded-full bg-current before:absolute before:inset-0 before:rounded-full before:bg-current motion-safe:before:animate-ping" aria-hidden="true" />Firing
    </span>
  );
}
