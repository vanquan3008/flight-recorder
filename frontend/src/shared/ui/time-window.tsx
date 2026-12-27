import { CalendarRange, RefreshCw } from "lucide-react";
import { type FormEvent, useMemo, useState } from "react";
import { useLocation, useSearchParams } from "react-router-dom";
import { pad } from "./formatters";
import { ActivePill, popoverMotion, usePresence } from "./motion";

const durations = { "15m": 15 * 60_000, "1h": 60 * 60_000, "24h": 24 * 60 * 60_000, "7d": 7 * 24 * 60 * 60_000 };
type Range = keyof typeof durations;

function toLocalDateTimeInput(iso?: string): string {
  if (!iso) return "";
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return "";
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

export function useTimeWindow() {
  const [params, setParams] = useSearchParams();
  const { state } = useLocation();
  const selected = params.get("range") || "15m";
  const preset: Range = Object.hasOwn(durations, selected) ? selected as Range : "15m";
  const anchor = params.get("to");
  const start = params.get("from");
  const window = useMemo(() => {
    const parsed = anchor ? Date.parse(anchor) : NaN;
    const parsedStart = start ? Date.parse(start) : NaN;
    const end = Number.isFinite(parsed) ? parsed : Date.now();
    const explicit = Number.isFinite(parsed) && Number.isFinite(parsedStart) && parsedStart < end;
    const duration = explicit ? end - parsedStart : durations[preset];
    const range = explicit ? Object.entries(durations).find(([, value]) => value === duration)?.[0] ?? "custom" : preset;
    return { from: new Date(end - duration).toISOString(), to: new Date(end).toISOString(), range, duration };
  }, [preset, anchor, start]);

  const select = (value: string) => {
    const next = new URLSearchParams(params);
    const end = Date.now();
    next.delete("from");
    next.delete("cursor");
    next.set("range", value === "custom" ? "15m" : value);
    next.set("to", new Date(end).toISOString());
    if (value === "custom") next.set("from", new Date(end - window.duration).toISOString());
    setParams(next, { state });
  };

  const selectRange = (fromIso: string, toIso: string) => {
    const startMs = Date.parse(fromIso);
    const endMs = Date.parse(toIso);
    if (!Number.isFinite(startMs) || !Number.isFinite(endMs) || startMs >= endMs) return;
    const next = new URLSearchParams(params);
    next.delete("cursor");
    next.delete("range");
    next.set("from", new Date(startMs).toISOString());
    next.set("to", new Date(endMs).toISOString());
    setParams(next, { state });
  };

  return { ...window, select, selectRange };
}

const choices = [["15m", "15m", "Last 15 minutes"], ["1h", "1h", "Last hour"], ["24h", "24h", "Last 24 hours"], ["7d", "7d", "Last 7 days"]] as const;

export function TimeWindowFilter({
  range,
  select,
  selectRange,
  allowAny = false,
  from,
  to,
}: {
  range: string;
  select: (value: string) => void;
  selectRange?: (fromIso: string, toIso: string) => void;
  allowAny?: boolean;
  from?: string;
  to?: string;
}) {
  const [customOpen, setCustomOpen] = useState(false);
  const { mounted, closing } = usePresence(customOpen);
  const [turns, setTurns] = useState(0);
  const [customFrom, setCustomFrom] = useState(() => toLocalDateTimeInput(from));
  const [customTo, setCustomTo] = useState(() => toLocalDateTimeInput(to));
  const [customError, setCustomError] = useState("");
  const shown = allowAny ? [...choices, ["any", "Any", "Any time"] as const] : choices;

  const toggleCustom = () => {
    setCustomFrom(toLocalDateTimeInput(from));
    setCustomTo(toLocalDateTimeInput(to));
    setCustomError("");
    setCustomOpen((open) => !open);
  };

  const applyCustom = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const startMs = Date.parse(customFrom);
    const endMs = Date.parse(customTo);
    if (!Number.isFinite(startMs) || !Number.isFinite(endMs) || startMs >= endMs) {
      setCustomError("Start time must be earlier than end time.");
      return;
    }
    setCustomError("");
    selectRange?.(new Date(startMs).toISOString(), new Date(endMs).toISOString());
    setCustomOpen(false);
  };

  return (
    <div className="time-filter relative flex flex-wrap items-center gap-2" title={from && to && range !== "any" ? `${new Date(from).toLocaleString()} – ${new Date(to).toLocaleString()} (${Intl.DateTimeFormat().resolvedOptions().timeZone})` : undefined}>
      <span className="time-filter-label sr-only" aria-hidden="true">Time range</span>
      <fieldset className="segmented relative inline-flex min-w-0 gap-0.5 rounded-lg border border-glass-field-edge bg-glass-field p-0.75 m-0" aria-label="Time range">
        <ActivePill watch={customOpen ? "custom" : range} />
        {shown.map(([value, text, name]) => (
          <label className="segment relative inline-flex cursor-pointer" key={value} data-active={range === value && !customOpen}>
            <input className="peer absolute inset-0 size-full cursor-pointer opacity-0" type="radio" name="time-range" value={value} checked={range === value} aria-label={name} onChange={() => { setCustomOpen(false); select(value); }} />
            <span className="rounded-md px-2.5 py-1 text-xs font-semibold leading-snug text-muted transition-colors in-data-[active=true]:text-btn-text hover:text-text in-data-[active=true]:hover:text-btn-text peer-focus-visible:outline-2 peer-focus-visible:outline-accent">{text}</span>
          </label>
        ))}
        <button
          type="button"
          onClick={toggleCustom}
          aria-label="Custom time range"
          aria-expanded={customOpen}
          data-active={range === "custom" || customOpen}
          className={`relative inline-flex items-center gap-1 rounded-md px-2.5 py-1 text-xs font-semibold leading-snug transition-colors cursor-pointer ${
            range === "custom" || customOpen ? "text-btn-text" : "text-muted hover:text-text"
          }`}
        >
          <CalendarRange size={12} aria-hidden="true" />
          <span>Custom</span>
        </button>
      </fieldset>
      <button type="button" className="refresh group inline-flex items-center gap-1.5 rounded-lg border border-glass-field-edge bg-glass-field px-3 py-1.25 text-xs font-semibold hover:bg-glass-field-focus cursor-pointer" aria-label="Refresh window" onClick={() => { setTurns(turns + 1); select(range); }}>
        <RefreshCw size={13} aria-hidden="true" className="transition-[rotate] duration-500 ease-enter" style={{ rotate: `${turns * 360}deg` }} /> Refresh
      </button>
      {mounted && (
        <form {...closing} onSubmit={applyCustom} className={`${popoverMotion(closing)} origin-top-right absolute right-0 top-full z-40 mt-2 grid w-72 gap-2.5 rounded-2xl border border-glass-edge bg-surface-solid p-3.5 shadow-xl`}>
          <div className="flex items-center justify-between">
            <strong className="text-xs font-semibold text-text">Custom window</strong>
            <button type="button" onClick={() => setCustomOpen(false)} className="text-[11px] text-muted hover:text-text cursor-pointer">Close</button>
          </div>
          <label className="grid gap-1 text-[11px] font-medium text-muted">
            From
            <input type="datetime-local" value={customFrom} onChange={(e) => setCustomFrom(e.target.value)} required className="rounded-lg border border-glass-field-edge bg-glass-field px-2.5 py-1.5 font-mono text-xs text-text" />
          </label>
          <label className="grid gap-1 text-[11px] font-medium text-muted">
            To
            <input type="datetime-local" value={customTo} onChange={(e) => setCustomTo(e.target.value)} required className="rounded-lg border border-glass-field-edge bg-glass-field px-2.5 py-1.5 font-mono text-xs text-text" />
          </label>
          {customError && <p className="m-0 text-[11px] text-danger-fg">{customError}</p>}
          <button type="submit" className="rounded-lg bg-btn px-3 py-1.5 text-xs font-semibold text-btn-text hover:opacity-95 cursor-pointer">
            Apply range
          </button>
        </form>
      )}
    </div>
  );
}
