import { useId, useState } from "react";
import { formatSignificant } from "../ui";

/** A tiny trend line for a stat card with hover point feedback. */
export function Sparkline({ values, tone = "var(--accent)" }: { values: number[]; tone?: string }) {
  const rawId = useId();
  const [hoverIdx, setHoverIdx] = useState<number | null>(null);
  if (values.length < 2) return null;
  const width = 100;
  const height = 28;
  const pad = 3;
  const maximum = Math.max(...values);
  const minimum = Math.min(...values);
  const span = maximum - minimum;
  const x = (index: number) => (index / (values.length - 1)) * width;
  // A flat series sits on the baseline instead of dividing by zero.
  const y = (value: number) => span === 0 ? height - pad : height - pad - ((value - minimum) / span) * (height - pad * 2);
  const line = values.map((value, index) => `${index === 0 ? "M" : "L"} ${x(index).toFixed(2)} ${y(value).toFixed(2)}`).join(" ");
  const area = `${line} L ${width} ${height} L 0 ${height} Z`;
  const id = `spark-${rawId.replace(/[^a-z0-9]/gi, "")}`;
  const fmt = (v: number) => formatSignificant(v, 3, "0");
  return (
    <svg
      className="sparkline mb-0.5 h-5.5 w-14 shrink-0 overflow-visible"
      viewBox={`0 0 ${width} ${height}`}
      preserveAspectRatio="none"
      aria-hidden="true"
      focusable="false"
      onMouseMove={(e) => {
        const rect = e.currentTarget.getBoundingClientRect();
        const ratio = Math.max(0, Math.min(1, (e.clientX - rect.left) / Math.max(1, rect.width)));
        setHoverIdx(Math.round(ratio * (values.length - 1)));
      }}
      onMouseLeave={() => setHoverIdx(null)}
    >
      <defs>
        <linearGradient id={id} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0%" stopColor={tone} stopOpacity=".32" />
          <stop offset="100%" stopColor={tone} stopOpacity="0" />
        </linearGradient>
      </defs>
      <title>{`min ${fmt(minimum)} · latest ${fmt(values.at(-1) ?? 0)} · max ${fmt(maximum)}`}</title>
      <path d={area} fill={`url(#${id})`} className="motion-safe:animate-[fade-in_600ms_ease-out_250ms_backwards]" />
      <path d={line} pathLength={1} className="motion-safe:animate-draw" fill="none" stroke={tone} strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" vectorEffect="non-scaling-stroke" />
      {hoverIdx !== null && (
        <circle cx={x(hoverIdx)} cy={y(values[hoverIdx])} r="2.8" fill={tone} stroke="var(--surface-solid)" strokeWidth="1.2" />
      )}
    </svg>
  );
}
