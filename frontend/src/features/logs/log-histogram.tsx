import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { type KeyboardEvent, useRef, useState } from "react";
import { api, queryString, requestScopeKey } from "../../shared/api";
import { formatTime, formatTimeParts } from "../../shared/ui";

type Bucket = { start: string; total: number; errors: number; warnings: number };
type Histogram = { interval_seconds: number; buckets: Bucket[] };
type Props = {
  filters: Record<string, string | string[] | undefined>;
  from: string;
  to: string;
  credential: string;
  /** Follows the current time instead of the fixed window. */
  rolling: boolean;
  onSelectRange: (from: string, to: string) => void;
};

const day = 86_400_000;
const refreshInterval = 15_000;
const count = (value: number) => value.toLocaleString("en");
const series = [["errors", "Errors", "bg-chart-error"], ["warnings", "Warnings", "bg-chart-warning"], ["other", "Other", "bg-chart-other"]] as const;
const counts = (bucket: Bucket) => ({ errors: bucket.errors, warnings: bucket.warnings, other: Math.max(0, bucket.total - bucket.errors - bucket.warnings) });

function useLogHistogram({ filters, from, to, credential, rolling }: Omit<Props, "onSelectRange">) {
  const duration = Date.parse(to) - Date.parse(from);
  return useQuery({
    queryKey: ["log-histogram", requestScopeKey(), filters, rolling ? duration : `${from}/${to}`],
    enabled: Boolean(credential),
    refetchInterval: rolling ? refreshInterval : false,
    placeholderData: keepPreviousData,
    queryFn: ({ signal }) => {
      const now = Date.now();
      const range = rolling ? { from: new Date(now - duration).toISOString(), to: new Date(now).toISOString() } : { from, to };
      return api<Histogram>(`/api/v1/logs/histogram?${queryString({ ...filters, ...range })}`, credential, { signal });
    },
  });
}

/** Logs over time, split by severity. Clicking a bar or dragging over several narrows the time range. */
export function LogHistogram(props: Props) {
  const { from, to, onSelectRange } = props;
  const query = useLogHistogram(props);
  const [active, setActive] = useState<number | null>(null);
  const [anchor, setAnchor] = useState<number | null>(null);
  const plot = useRef<HTMLDivElement>(null);
  const buckets = query.data?.buckets ?? [];
  const step = (query.data?.interval_seconds ?? 0) * 1000;
  const peak = Math.max(1, ...buckets.map((bucket) => bucket.total));
  const totals = buckets.reduce((sum, bucket) => {
    const parts = counts(bucket);
    return { errors: sum.errors + parts.errors, warnings: sum.warnings + parts.warnings, other: sum.other + parts.other };
  }, { errors: 0, warnings: 0, other: 0 });
  // The bars rise when a window or filter brings new ones, not each time a rolling window moves on.
  const drawing = props.rolling ? "rolling" : `${buckets[0]?.start}:${step}:${peak}`;
  const shown = active === null ? undefined : buckets[active];
  const selected = (index: number) => anchor !== null && active !== null && index >= Math.min(anchor, active) && index <= Math.max(anchor, active);

  const select = (first: number, last: number) => {
    const start = Math.max(Date.parse(buckets[Math.min(first, last)].start), Date.parse(from));
    // The API includes the end of a range, so it stops just before the next bar.
    const end = Math.min(Date.parse(buckets[Math.max(first, last)].start) + step - 1, props.rolling ? Date.now() : Date.parse(to));
    onSelectRange(new Date(start).toISOString(), new Date(end).toISOString());
  };
  const move = (event: KeyboardEvent, index: number) => {
    const target = { ArrowLeft: index - 1, ArrowRight: index + 1, Home: 0, End: buckets.length - 1 }[event.key];
    if (target === undefined || target < 0 || target >= buckets.length) return;
    event.preventDefault();
    plot.current?.querySelectorAll("button")[target]?.focus();
  };
  const axis = (at: number) => new Date(at).toLocaleString("en", {
    ...(Date.parse(to) - Date.parse(from) > day ? { month: "short", day: "numeric" } : {}), hour: "2-digit", minute: "2-digit", hour12: false,
  });

  if (query.isError && !query.data) {
    return <p role="status" className="m-0 mb-3 text-xs text-muted">The log chart is unavailable. <button type="button" className="text-accent underline" onClick={() => void query.refetch()}>Try again</button></p>;
  }
  return <section aria-label="Logs over time" className="log-histogram mb-3 shrink-0 rounded-xl border border-line bg-surface-solid px-3 pt-2.5 pb-2">
    <div className="flex min-h-5 flex-wrap items-center justify-between gap-x-4 gap-y-1 text-[11px] text-muted">
      <ul className="m-0 flex list-none flex-wrap gap-x-4 gap-y-1 p-0">
        {series.map(([name, label, color]) => <li key={name} className="inline-flex items-center gap-1.5">
          <span aria-hidden="true" className={`size-2 rounded-xs ${color}`} />{label}
          <strong className="font-semibold text-text tabular-nums">{query.data ? count((shown ? counts(shown) : totals)[name]) : "—"}</strong>
        </li>)}
      </ul>
      <span className="tabular-nums">{shown ? `${formatTime(shown.start)} · ${count(shown.total)} logs` : query.data ? `Peak ${count(peak === 1 && !totals.errors && !totals.warnings && !totals.other ? 0 : peak)} per bar` : ""}</span>
    </div>
    <div ref={plot} role="group" aria-label="Log count per interval. Use the arrow keys to move and Enter to zoom in."
      key={drawing} aria-busy={query.isPlaceholderData}
      className="stale mt-1.5 flex h-14 touch-pan-y items-end gap-0.5 border-b border-line select-none max-md:h-10 max-md:gap-px"
      onPointerLeave={() => { setActive(null); setAnchor(null); }} onPointerCancel={() => { setActive(null); setAnchor(null); }}
      onPointerUp={() => { if (anchor !== null && active !== null) select(anchor, active); setAnchor(null); }}>
      {buckets.map((bucket, index) => {
        const parts = counts(bucket);
        return <button key={bucket.start} type="button" tabIndex={index === 0 ? 0 : -1}
          aria-label={`${formatTimeParts(bucket.start)?.time ?? bucket.start}: ${count(bucket.total)} logs, ${count(parts.errors)} errors, ${count(parts.warnings)} warnings`}
          className={`flex h-full min-w-0 flex-1 cursor-pointer flex-col justify-end rounded-t-xs border-0 p-0 transition-colors ${selected(index) ? "bg-accent/20" : active === index ? "bg-hover" : "bg-transparent"}`}
          onPointerEnter={() => setActive(index)} onPointerDown={() => { setAnchor(index); setActive(index); }}
          onFocus={() => setActive(index)} onBlur={() => setActive(null)} onKeyDown={(event) => move(event, index)}
          onClick={(event) => { if (event.detail === 0) select(index, index); }}>
          {bucket.total > 0 && <span className={`mx-auto flex w-full max-w-6 origin-bottom flex-col-reverse gap-px overflow-hidden rounded-t-xs ${props.rolling ? "" : "motion-safe:animate-grow-up"}`} style={{ height: `${Math.max(4, bucket.total / peak * 100)}%` }}>
            {series.map(([name, , color]) => parts[name] > 0 && <span key={name} className={`min-h-0.5 ${color}`} style={{ flex: `${parts[name]} 1 0` }} />)}
          </span>}
        </button>;
      })}
    </div>
    <div aria-hidden="true" className="mt-1 flex justify-between text-[10px] text-faint tabular-nums"><span>{axis(Date.parse(from))}</span><span>{axis((Date.parse(from) + Date.parse(to)) / 2)}</span><span>{axis(Date.parse(to))}</span></div>
  </section>;
}
