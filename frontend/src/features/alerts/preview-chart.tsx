import { type PointerEvent, useState } from "react";
import { type AlertDefinition, type AlertPreview, type AlertPreviewDetail, formatValue } from "./model";

const [left, right, top, bottom] = [52, 628, 12, 138];
const clock = (at: number) => new Date(at).toLocaleTimeString("en", { hour: "2-digit", minute: "2-digit", hour12: false });

/** One service's value over the preview, with the threshold and the periods in which the rule would have fired. */
export function PreviewChart({ rule, preview, detail }: { rule: AlertDefinition; preview: AlertPreview; detail: AlertPreviewDetail }) {
  const [active, setActive] = useState<number | null>(null);
  const [start, end] = [Date.parse(preview.from), Math.max(Date.parse(preview.to), Date.parse(preview.from) + 1)];
  const silence = rule.metric === "no_data";
  const ceiling = silence ? 1 : Math.max(rule.threshold * 1.25, detail.peak * 1.1, 1e-6);
  const x = (at: number) => left + ((right - left) * (Math.min(Math.max(at, start), end) - start)) / (end - start);
  const y = (value: number) => bottom - ((bottom - top) * value) / ceiling;

  // A gap in the line is time with too few requests to judge.
  let path = "";
  let drawing = false;
  for (const point of detail.series) {
    if (point.value === null) { drawing = false; continue; }
    path += `${drawing ? "L" : "M"}${x(Date.parse(point.at)).toFixed(1)} ${y(point.value).toFixed(1)}`;
    drawing = true;
  }
  const move = (event: PointerEvent<SVGSVGElement>) => {
    const box = event.currentTarget.getBoundingClientRect();
    const at = start + (((event.clientX - box.left) / box.width) * 640 - left) / (right - left) * (end - start);
    let nearest = 0;
    detail.series.forEach((point, index) => { if (Math.abs(Date.parse(point.at) - at) < Math.abs(Date.parse(detail.series[nearest].at) - at)) nearest = index; });
    setActive(detail.series.length ? nearest : null);
  };
  const shown = active === null ? undefined : detail.series[active];

  return (
    <figure className="relative m-0">
      <svg viewBox="0 0 640 160" role="img" className="block h-auto w-full touch-pan-y overflow-visible [&_text]:fill-muted [&_text]:font-mono [&_text]:text-[10px]"
        aria-label={`${detail.service} over the last day: ${detail.firings.length ? `would have fired ${detail.firings.length} times` : "would not have fired"}`}
        onPointerMove={move} onPointerLeave={() => setActive(null)}>
        {!silence && [0, 0.5, 1].map((part) => (
          <g key={part}>
            <line x1={left} x2={right} y1={y(ceiling * part)} y2={y(ceiling * part)} stroke="var(--line)" strokeDasharray="3 3" opacity="0.5" />
            <text x={left - 6} y={y(ceiling * part) + 3} textAnchor="end">{formatValue(rule.metric, ceiling * part)}</text>
          </g>
        ))}
        {detail.firings.map((firing) => {
          const from = x(Date.parse(firing.from));
          return <rect key={firing.from} x={from} y={top} width={Math.max(2, x(firing.to ? Date.parse(firing.to) : end) - from)} height={bottom - top} rx="2" className="fill-danger/20 motion-safe:animate-fade-in" />;
        })}
        {silence
          ? <line x1={left} x2={right} y1={bottom} y2={bottom} stroke="var(--line)" />
          : <path d={path} pathLength={1} className="motion-safe:animate-draw" fill="none" stroke="var(--accent)" strokeWidth="2" strokeLinejoin="round" strokeLinecap="round" />}
        {!silence && <line x1={left} x2={right} y1={y(rule.threshold)} y2={y(rule.threshold)} stroke="var(--danger)" strokeWidth="1.5" strokeDasharray="6 4" className="transition-[y1,y2]" />}
        {shown && <line x1={x(Date.parse(shown.at))} x2={x(Date.parse(shown.at))} y1={top} y2={bottom} stroke="var(--muted)" opacity="0.6" />}
        {shown?.value != null && !silence && <circle cx={x(Date.parse(shown.at))} cy={y(shown.value)} r="4" fill="var(--accent)" stroke="var(--surface-solid)" strokeWidth="2" />}
        <text x={left} y="154">{clock(start)}</text>
        <text x={(left + right) / 2} y="154" textAnchor="middle">{clock((start + end) / 2)}</text>
        <text x={right} y="154" textAnchor="end">{clock(end)}</text>
      </svg>
      <figcaption className="mt-1 flex min-h-4 flex-wrap items-center gap-x-4 gap-y-1 text-[11px] text-muted">
        {shown
          ? <span className="font-mono text-text">{clock(Date.parse(shown.at))} · {shown.value === null ? "Too few requests" : formatValue(rule.metric, shown.value)}</span>
          : <>
            {!silence && <span className="inline-flex items-center gap-1.5"><i className="h-0.5 w-4 rounded bg-accent" aria-hidden="true" />{rule.metric === "error_rate" ? "Error rate" : "p95 latency"}</span>}
            {!silence && <span className="inline-flex items-center gap-1.5"><i className="w-4 border-t-2 border-dashed border-danger" aria-hidden="true" />Threshold</span>}
            <span className="inline-flex items-center gap-1.5"><i className="size-2.5 rounded-xs bg-danger/25" aria-hidden="true" />Would have fired</span>
          </>}
      </figcaption>
    </figure>
  );
}
