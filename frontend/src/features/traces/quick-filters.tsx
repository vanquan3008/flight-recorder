import { useState } from "react";
import { useSearchParams } from "react-router-dom";
import { api, queryString } from "../../shared/api";
import { useAuth } from "../../shared/session";
import type { RequestPerformance } from "../../shared/types";

type Props = { from: string; to: string; service: string };

const chipClass = "inline-flex h-7 items-center gap-1.5 rounded-full border px-3 text-xs font-semibold transition-colors";
const chipState = (active: boolean) =>
  active ? "border-accent bg-accent/12 text-accent" : "border-glass-field-edge bg-glass-field text-muted hover:text-text";

/**
 * The p95 a trace counts as slow above. An entry service's requests include the time of every call they
 * make, so without a service filter the slowest service's p95 stands for the p95 of whole requests.
 */
function slowThreshold(performance: RequestPerformance, service: string): number {
  if (service) return performance.summary.p95_latency_nanos;
  return Math.max(performance.summary.p95_latency_nanos, ...performance.services.map((group) => group.p95_latency_nanos));
}

/** One-click searches for failed traces and for traces slower than the window's p95 request latency. */
export function QuickFilters({ from, to, service }: Props) {
  const { credential } = useAuth();
  const [params, setParams] = useSearchParams();
  const [note, setNote] = useState("");
  const [loading, setLoading] = useState(false);
  const errorsOnly = params.get("status") === "ERROR";
  const minDuration = params.get("minDuration") ?? "";
  const update = (key: string, value: string) => {
    const next = new URLSearchParams(params);
    if (value) next.set(key, value); else next.delete(key);
    setParams(next);
  };
  // The threshold goes into the URL as a plain minimum duration, so the search is visible and can be shared.
  const toggleSlow = async () => {
    setNote("");
    if (minDuration) return update("minDuration", "");
    setLoading(true);
    try {
      const path = `/api/v1/performance?${queryString({ from, to, service: service || undefined })}`;
      const p95 = slowThreshold(await api<RequestPerformance>(path, credential), service);
      // The next whole millisecond, so a trace exactly at the p95 does not count as slow.
      if (p95 > 0) update("minDuration", `${Math.floor(p95 / 1e6) + 1}ms`);
      else setNote("No requests in this time range to compare against.");
    } catch {
      setNote("Could not read the p95 latency. Enter a minimum duration instead.");
    } finally {
      setLoading(false);
    }
  };
  return (
    <div className="mb-3 flex flex-wrap items-center gap-2" role="group" aria-label="Quick filters">
      <button type="button" aria-pressed={errorsOnly} className={`${chipClass} ${chipState(errorsOnly)}`} onClick={() => update("status", errorsOnly ? "" : "ERROR")}
        title="Traces with a span that failed: an ERROR status or an HTTP 5xx response">
        Failed traces
      </button>
      <button type="button" aria-pressed={Boolean(minDuration)} disabled={loading} className={`${chipClass} ${chipState(Boolean(minDuration))}`} onClick={() => void toggleSlow()}
        title="Traces that took longer than the p95 latency of requests in this time range (of the filtered service, or of the slowest one)">
        {minDuration ? `Slower than ${minDuration}` : loading ? "Reading p95…" : "Slower than p95"}
      </button>
      {note && <span role="status" className="text-xs text-muted">{note}</span>}
    </div>
  );
}
