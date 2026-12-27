import { useRef, useState } from "react";
import { Link } from "react-router-dom";
import { queryString } from "../../shared/api";
import type { PerformanceBucket } from "../../shared/types";
import { formatDuration, formatSignificant, formatTime } from "../../shared/ui";
import { buildSmoothSpline } from "./spline";
import { formatAxisTick, formatDateRange, formatTooltipTime } from "./trend-format";

export function PerformanceTrend({
  series,
  kind,
  service,
  onZoom,
}: {
  series: PerformanceBucket[];
  kind: "rate" | "latency";
  service?: string;
  onZoom?: (fromIso: string, toIso: string) => void;
}) {
  const rate = kind === "rate";
  const [hoverIndex, setHoverIndex] = useState<number | null>(null);
  const [selectedBucket, setSelectedBucket] = useState<PerformanceBucket | null>(null);
  const [latencyMode, setLatencyMode] = useState<"tail" | "avg">("tail");
  const svgRef = useRef<SVGSVGElement>(null);

  const lines = rate
    ? [
        { name: "Requests/s", color: "var(--accent)", value: (b: PerformanceBucket) => b.requests_per_second },
        { name: "Errors/s", color: "#ef4444", value: (b: PerformanceBucket) => b.errors / Math.max(1, (Date.parse(b.to) - Date.parse(b.from)) / 1000) },
      ]
    : latencyMode === "avg"
      ? [
          { name: "Avg", color: "#06b6d4", value: (b: PerformanceBucket) => b.average_latency_nanos },
          { name: "P95", color: "var(--accent)", value: (b: PerformanceBucket) => b.p95_latency_nanos },
        ]
      : [
          { name: "P95", color: "var(--accent)", value: (b: PerformanceBucket) => b.p95_latency_nanos },
          { name: "P99", color: "#f59e0b", value: (b: PerformanceBucket) => b.p99_latency_nanos },
        ];

  const hasRequests = series.some((bucket) => bucket.requests > 0);
  const maximum = Math.max(rate ? 0.1 : 1e6, ...lines.flatMap((line) => series.map(line.value)));
  const start = series[0]?.from ? Date.parse(series[0].from) : 0;
  const end = series.at(-1)?.to ? Date.parse(series.at(-1)!.to) : 0;
  const validWindow = Number.isFinite(start) && Number.isFinite(end) && end > start;
  const duration = validWindow ? end - start : 1;
  const midTime = validWindow ? new Date(start + duration / 2).toISOString() : "";

  const x = (bucket: PerformanceBucket) => 70 + 550 * ((Date.parse(bucket.from) + Date.parse(bucket.to)) / 2 - start) / duration;
  const y = (value: number) => 135 - 110 * (Number.isFinite(value) ? value : 0) / maximum;
  const label = (value: number) => rate ? formatSignificant(value, 3) : value === 0 ? "0ms" : formatDuration(value);

  const validBuckets = series.filter((b) => rate || b.requests > 0);
  const [primaryLine, secondaryLine] = lines;
  const primaryValues = validBuckets.map(primaryLine.value);
  const peakPrimary = primaryValues.length > 0 ? Math.max(0, ...primaryValues) : 0;
  const totalErrors = rate ? series.reduce((acc, b) => acc + b.errors, 0) : 0;
  const primarySpline = buildSmoothSpline(validBuckets.map((b) => ({ x: x(b), y: y(primaryLine.value(b)) })), 135);
  const secondarySpline = buildSmoothSpline(validBuckets.map((b) => ({ x: x(b), y: y(secondaryLine.value(b)) })), 135);
  const hasSecondaryValues = validBuckets.some((b) => secondaryLine.value(b) > 0);

  const handleMouseMove = (event: React.MouseEvent<SVGSVGElement>) => {
    if (!svgRef.current || validBuckets.length === 0) return;
    const rect = svgRef.current.getBoundingClientRect();
    const svgX = ((event.clientX - rect.left) / Math.max(1, rect.width)) * 640;
    let closestIdx = 0;
    let minDiff = Infinity;
    validBuckets.forEach((bucket, idx) => {
      const diff = Math.abs(x(bucket) - svgX);
      if (diff < minDiff) { minDiff = diff; closestIdx = idx; }
    });
    setHoverIndex(closestIdx);
  };

  const hoveredBucket = hoverIndex !== null ? validBuckets[hoverIndex] : null;
  const hoverX = hoveredBucket ? x(hoveredBucket) : 0;
  const tooltipX = hoverX > 400 ? hoverX - 195 : hoverX + 14;

  return (
    <figure className="performance-trend m-0 min-w-0 flex flex-col justify-between h-full rounded-xl border border-glass-divider bg-surface/35 px-4 pt-3 pb-2.5 [&>figcaption]:flex [&>figcaption]:flex-wrap [&>figcaption]:items-start [&>figcaption]:justify-between [&>figcaption]:gap-2 [&>figcaption]:text-[12.5px] [&>figcaption]:font-semibold [&>svg]:mt-1.5 [&>svg]:block [&>svg]:h-auto [&>svg]:w-full [&>svg]:cursor-crosshair [&>svg]:overflow-visible [&_svg_text]:fill-faint [&_svg_text]:font-mono [&_svg_text]:text-[10.5px]">
      <figcaption>
        <div className="performance-title-group flex flex-col gap-0.5">
          <div className="performance-title-row flex flex-wrap items-center gap-2">
            <strong>{rate ? "Observed request rate" : "Observed request latency"}</strong>
            {hasRequests && (
              <div className="performance-hud-chips inline-flex items-center gap-1">
                <span className="hud-chip inline-flex items-center gap-1 rounded-full border border-glass-divider bg-glass-field px-1.5 py-px text-[9.5px] leading-snug">
                  <span className="hud-chip-label text-[9px] font-bold tracking-wider text-muted">PEAK</span>
                  <span className="hud-chip-value font-mono font-bold text-text">{label(peakPrimary)}</span>
                </span>
                {rate && (
                  <span className={`hud-chip inline-flex items-center gap-1 rounded-full border border-glass-divider bg-glass-field px-1.5 py-px text-[9.5px] leading-snug ${totalErrors > 0 ? "hud-chip-warn border-red-500/30 bg-red-500/10 text-red-600 dark:text-red-400" : "hud-chip-ok border-emerald-500/30 bg-emerald-500/8 text-emerald-600 dark:text-emerald-400"}`}>
                    <i className="hud-dot size-1.25 rounded-full bg-current" />
                    <span className="hud-chip-label text-[9px] font-bold tracking-wider text-muted">{totalErrors > 0 ? `${totalErrors} ERR` : "STABLE"}</span>
                  </span>
                )}
              </div>
            )}
          </div>
          {series.length > 0 && (
            <div className="flex items-center gap-2">
              <span className="performance-chart-date font-mono text-[11px] font-semibold text-accent">{formatDateRange(series[0]?.from, series.at(-1)?.to)}</span>
              <span className="text-[10px] font-semibold tracking-wide uppercase text-muted rounded-md bg-neutral-bg px-1.5 py-0.5">
                {duration > 24 * 3600_000 ? `${Math.round(duration / 86400000)}d range` : duration > 3600_000 ? `${Math.round(duration / 3600000)}h range` : `${Math.round(duration / 60000)}m range`}
              </span>
            </div>
          )}
        </div>
        <div className="flex flex-wrap items-center gap-2.5">
          {!rate && (
            <button type="button" onClick={() => setLatencyMode((m) => (m === "tail" ? "avg" : "tail"))} className="rounded-md border border-glass-divider bg-glass-field px-2 py-0.5 text-[10px] font-semibold text-muted hover:text-text cursor-pointer">
              {latencyMode === "tail" ? "Show Avg" : "Show P99"}
            </button>
          )}
          <span className="performance-legend flex gap-3 text-[11px] font-medium text-muted [&>span]:inline-flex [&>span]:items-center [&>span]:gap-1.25 [&_i]:size-1.75 [&_i]:rounded-full">
            {lines.map((line) => <span key={line.name}><i style={{ background: line.color }} />{line.name}</span>)}
          </span>
        </div>
      </figcaption>
      {hasRequests ? (
        <>
          <svg
            ref={svgRef}
            viewBox="0 0 640 165"
            role="img"
            aria-label={rate ? "Observed request rate over time" : "Observed request latency over time"}
            onMouseMove={handleMouseMove}
            onMouseLeave={() => setHoverIndex(null)}
            onClick={() => hoveredBucket && setSelectedBucket(hoveredBucket)}
          >
            <defs>
              <linearGradient id={`area-grad-${kind}`} x1="0" y1="0" x2="0" y2="1">
                <stop offset="0%" stopColor="var(--accent)" stopOpacity="0.16" />
                <stop offset="65%" stopColor="var(--accent)" stopOpacity="0.03" />
                <stop offset="100%" stopColor="var(--accent)" stopOpacity="0.0" />
              </linearGradient>
            </defs>
            <title>{rate ? "Request and error rates; click any point to drill down" : "Latency percentiles; click any point to drill down"}</title>
            {[0, 0.5, 1].map((fraction) => {
              const lineY = y(maximum * fraction);
              return (
                <g key={fraction} className="chart-grid-line">
                  <line x1="70" x2="620" y1={lineY} y2={lineY} stroke="var(--line)" strokeDasharray="3 3" opacity="0.35" />
                  <text x="62" y={lineY + 4} textAnchor="end">{label(maximum * fraction)}</text>
                </g>
              );
            })}
            {primarySpline.areaPath && <path d={primarySpline.areaPath} fill={`url(#area-grad-${kind})`} className="motion-safe:animate-[fade-in_600ms_ease-out_250ms_backwards]" />}
            {secondarySpline.linePath && (
              <path d={secondarySpline.linePath} pathLength={1} className="motion-safe:animate-draw" fill="none" stroke={hasSecondaryValues ? secondaryLine.color : "var(--glass-divider)"} strokeWidth={hasSecondaryValues ? "2" : "1"} strokeOpacity={hasSecondaryValues ? 0.95 : 0.25} strokeLinecap="round" strokeLinejoin="round" />
            )}
            {primarySpline.linePath && <path d={primarySpline.linePath} pathLength={1} className="motion-safe:animate-draw" fill="none" stroke={primaryLine.color} strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round" />}
            {validBuckets.length <= 24 && validBuckets.map((bucket) => {
              const val = primaryLine.value(bucket);
              if (val <= 0) return null;
              return <circle key={`pri-${bucket.from}`} cx={x(bucket)} cy={y(val)} r="3.5" fill="var(--surface-solid)" stroke={primaryLine.color} strokeWidth="1.8" />;
            })}
            {hoveredBucket && (
              <g className="chart-interactive-hover pointer-events-none select-none">
                <line x1={hoverX} x2={hoverX} y1={15} y2={135} stroke="var(--line-strong)" strokeWidth="1" strokeDasharray="3 3" opacity="0.6" />
                <circle cx={hoverX} cy={y(primaryLine.value(hoveredBucket))} r="4.5" fill={primaryLine.color} stroke="#ffffff" strokeWidth="2" />
                {hasSecondaryValues && <circle cx={hoverX} cy={y(secondaryLine.value(hoveredBucket))} r="4" fill={secondaryLine.color} stroke="#ffffff" strokeWidth="1.8" />}
                <g transform={`translate(${tooltipX}, 14)`}>
                  <rect width="185" height="68" rx="10" ry="10" fill="var(--surface-header)" stroke="var(--glass-edge)" strokeWidth="1" />
                  <text x="12" y="17" fill="var(--accent)" fontSize="10.5" fontFamily="var(--font-mono)" fontWeight="700">{formatTooltipTime(hoveredBucket.from, hoveredBucket.to)}</text>
                  <circle cx="16" cy="34" r="3.5" fill={primaryLine.color} />
                  <text x="25" y="37" fill="var(--text)" fontSize="11" fontWeight="600">{primaryLine.name}: <tspan fontFamily="var(--font-mono)" fontWeight="700">{label(primaryLine.value(hoveredBucket))}</tspan></text>
                  <circle cx="16" cy="51" r="3.5" fill={secondaryLine.color} />
                  <text x="25" y="54" fill="var(--text)" fontSize="11" fontWeight="600">{secondaryLine.name}: <tspan fontFamily="var(--font-mono)" fontWeight="700">{label(secondaryLine.value(hoveredBucket))}</tspan></text>
                </g>
              </g>
            )}
            <g className="chart-x-axis [&_text]:fill-muted [&_text]:text-[10px] [&_text]:font-mono [&_text]:font-semibold" textAnchor="middle">
              <text x="70" y="156" textAnchor="start">{formatAxisTick(series[0]?.from, duration)}</text>
              {midTime && <text x="345" y="156">{formatAxisTick(midTime, duration)}</text>}
              <text x="620" y="156" textAnchor="end">{formatAxisTick(series.at(-1)?.to, duration)}</text>
            </g>
          </svg>
          {selectedBucket && (
            <div className="motion-safe:animate-appear mt-2 flex flex-wrap items-center justify-between gap-2 rounded-lg border border-glass-divider bg-glass-field px-2.5 py-1.5 text-[11px]">
              <span className="font-mono text-muted">Bucket {formatTime(selectedBucket.from)} – {formatTime(selectedBucket.to)} ({selectedBucket.requests} req)</span>
              <div className="flex items-center gap-2.5 font-semibold">
                {onZoom && <button type="button" onClick={() => { onZoom(selectedBucket.from, selectedBucket.to); setSelectedBucket(null); }} className="text-accent hover:underline cursor-pointer">Zoom</button>}
                <Link to={`/traces?${queryString({ from: selectedBucket.from, to: selectedBucket.to, service: service || undefined })}`} className="text-accent hover:underline">Traces →</Link>
                <Link to={`/logs?${queryString({ from: selectedBucket.from, to: selectedBucket.to, service: service || undefined })}`} className="text-accent hover:underline">Logs →</Link>
                <button type="button" onClick={() => setSelectedBucket(null)} className="text-muted hover:text-text cursor-pointer">×</button>
              </div>
            </div>
          )}
        </>
      ) : (
        <p className="empty m-0 p-8 text-center text-sm text-muted">No inbound requests to plot.</p>
      )}
    </figure>
  );
}
