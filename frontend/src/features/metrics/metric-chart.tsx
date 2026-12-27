import { Link } from "react-router-dom";
import type { MetricExemplar, MetricPoint } from "../../shared/types";
import { Empty, formatTime } from "../../shared/ui";

const valueOf = (point: MetricPoint): number => point.value ?? point.sum ?? point.count ?? 0;

export function MetricChart({
  title,
  unit,
  points,
  onSelectExemplar,
}: {
  title: string;
  unit?: string;
  points: MetricPoint[];
  onSelectExemplar?: (exemplar: MetricExemplar) => void;
}) {
  if (!points.length) return <Empty>Select a metric series to render its timeline.</Empty>;

  const sorted = [...points].sort((a, b) => Date.parse(a.occurred_at) - Date.parse(b.occurred_at));
  const values = sorted.map(valueOf);
  const start = Date.parse(sorted[0].occurred_at);
  const end = Math.max(start + 1, Date.parse(sorted.at(-1)!.occurred_at));
  const minVal = Math.min(0, ...values);
  const maxVal = Math.max(minVal + 1e-6, ...values);

  const xAt = (ts: number) => 56 + (564 * (ts - start)) / (end - start);
  const yAt = (val: number) => 144 - (116 * (val - minVal)) / (maxVal - minVal);

  const path = sorted
    .map((point, idx) => `${idx === 0 ? "M" : "L"} ${xAt(Date.parse(point.occurred_at)).toFixed(1)} ${yAt(valueOf(point)).toFixed(1)}`)
    .join(" ");

  const exemplars = sorted.flatMap((point) => point.exemplars ?? []);

  return (
    <div className="grid gap-3">
      <figure className="m-0 rounded-2xl border border-glass-divider bg-surface/40 p-4">
        <figcaption className="mb-2 flex flex-wrap items-center justify-between gap-2 text-xs">
          <div className="flex items-center gap-2">
            <strong className="font-mono text-sm text-text">{title}</strong>
            {unit && <span className="rounded bg-neutral-bg px-1.5 py-0.5 font-mono text-[10px] text-muted">{unit}</span>}
          </div>
          <span className="font-mono text-[11px] text-faint">
            {sorted.length} points · {exemplars.length} exemplars
          </span>
        </figcaption>

        <svg viewBox="0 0 640 175" className="block h-auto w-full overflow-visible [&_text]:fill-faint [&_text]:font-mono [&_text]:text-[10px]" role="img" aria-label={`Metric time series for ${title}`}>
          {[0, 0.5, 1].map((frac) => {
            const val = minVal + (maxVal - minVal) * frac;
            const y = yAt(val);
            return (
              <g key={frac}>
                <line x1="56" x2="620" y1={y} y2={y} stroke="var(--line)" strokeDasharray="3 3" opacity="0.4" />
                <text x="50" y={y + 3} textAnchor="end">{val.toLocaleString("en", { maximumSignificantDigits: 3 })}</text>
              </g>
            );
          })}
          <path d={path} pathLength={1} className="motion-safe:animate-draw" fill="none" stroke="var(--accent)" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round" />
          {sorted.map((point) => (
            <circle key={point.id} cx={xAt(Date.parse(point.occurred_at))} cy={yAt(valueOf(point))} r="3" className="fill-accent motion-safe:animate-[fade-in_300ms_ease-out_450ms_backwards]">
              <title>{`${formatTime(point.occurred_at)}: ${valueOf(point)} ${unit || ""}`}</title>
            </circle>
          ))}
          {exemplars.map((ex, idx) => {
            const ts = Math.max(start, Math.min(end, Date.parse(ex.occurred_at) || start));
            const val = Math.max(minVal, Math.min(maxVal, ex.value));
            return (
              <g
                key={`${ex.trace_id ?? "ex"}-${idx}`}
                transform={`translate(${xAt(ts)} ${yAt(val)})`}
                className="cursor-pointer"
                onClick={() => onSelectExemplar?.(ex)}
              >
                <polygon points="0,-6 6,0 0,6 -6,0" className="fill-amber-500 stroke-surface-solid stroke-[1.5]" />
                <title>{`Exemplar ${ex.value} · ${formatTime(ex.occurred_at)}${ex.trace_id ? ` · trace ${ex.trace_id}` : ""}`}</title>
              </g>
            );
          })}
          <text x="56" y="166">{formatTime(sorted[0].occurred_at)}</text>
          <text x="620" y="166" textAnchor="end">{formatTime(sorted.at(-1)!.occurred_at)}</text>
        </svg>
      </figure>

      {exemplars.length > 0 && (
        <div className="rounded-2xl border border-glass-divider bg-glass-nested p-3">
          <h4 className="m-0 mb-2 text-[11px] font-bold uppercase tracking-wider text-faint">Linked exemplars ({exemplars.length})</h4>
          <div className="flex flex-wrap gap-2">
            {exemplars.slice(0, 12).map((ex, idx) => (
              <div key={`${ex.trace_id ?? "ex"}-${idx}`} className="inline-flex items-center gap-2 rounded-xl border border-glass-divider bg-surface-solid px-2.5 py-1.5 text-xs">
                <span className="font-mono font-semibold text-amber-500">{ex.value.toLocaleString("en", { maximumSignificantDigits: 4 })}</span>
                <span className="font-mono text-[11px] text-muted">{formatTime(ex.occurred_at)}</span>
                {ex.trace_id && (
                  <Link to={`/traces/${ex.trace_id}`} className="font-semibold text-accent hover:underline">
                    Trace ↗
                  </Link>
                )}
              </div>
            ))}
          </div>
        </div>
      )}
    </div>
  );
}

