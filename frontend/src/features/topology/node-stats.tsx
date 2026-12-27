import type { TopologyNode } from "../../shared/types";
import { formatDuration, formatPercent } from "../../shared/ui";

type Stat = { label: string; value: string; bad?: boolean };
type Props = { node: TopologyNode; extra?: Stat[]; className?: string };

/** The requests a node handled; a dependency handles the calls made to it. */
export function NodeStats({ node, extra = [], className = "grid-cols-2" }: Props) {
  const requests = node.request_count ?? 0, errors = node.error_count ?? 0;
  const stats: Stat[] = [
    { label: "Requests", value: requests.toLocaleString("en") },
    { label: "Error rate", value: requests ? formatPercent(errors / requests) : "—", bad: errors > 0 },
    { label: "Avg latency", value: requests ? formatDuration(node.average_latency_nanos) : "—" },
    { label: "P95 latency", value: requests ? formatDuration(node.p95_latency_nanos) : "—" },
    ...extra,
  ];
  return (
    <dl className={`node-stats m-0 grid gap-2 px-4.5 py-3 ${className}`}>
      {stats.map(({ label, value, bad = false }) => (
        <div key={label} className={`rounded-xl border p-2.5 transition-colors ${bad ? "bad border-red-500/35 bg-red-500/10 text-danger-fg" : "border-glass-divider bg-glass-field"}`}>
          <dt className="flex items-center justify-between text-[9.5px] font-semibold tracking-wider text-faint uppercase">
            <span>{label}</span>
            {bad && <i className="size-1.5 rounded-full bg-current animate-pulse" />}
          </dt>
          <dd className={`mt-1 font-mono text-[17px] font-bold tabular-nums ${bad ? "text-danger-fg" : "text-text"}`}>{value}</dd>
        </div>
      ))}
    </dl>
  );
}
