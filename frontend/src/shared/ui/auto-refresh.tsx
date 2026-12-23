import { useQueryClient } from "@tanstack/react-query";
import { Timer } from "lucide-react";
import { useEffect, useState } from "react";
import { useLocation, useSearchParams } from "react-router-dom";

const storageKey = "tracepilot-auto-refresh";
const intervals = [
  { value: 0, label: "Off" },
  { value: 10_000, label: "10s" },
  { value: 30_000, label: "30s" },
  { value: 60_000, label: "1m" },
] as const;

export function AutoRefreshControl() {
  const queryClient = useQueryClient();
  const [params, setParams] = useSearchParams();
  const { state } = useLocation();
  const [intervalMs, setIntervalMs] = useState<number>(() => {
    const saved = Number(localStorage.getItem(storageKey));
    return intervals.some((item) => item.value === saved) ? saved : 0;
  });

  useEffect(() => {
    localStorage.setItem(storageKey, String(intervalMs));
  }, [intervalMs]);

  useEffect(() => {
    if (!intervalMs) return;
    const id = window.setInterval(() => {
      if (document.visibilityState === "hidden") return;
      const range = params.get("range");
      const hasExplicitStart = params.has("from");
      const rolling = Boolean(range && range !== "any" && !hasExplicitStart);
      if (rolling) {
        const next = new URLSearchParams(params);
        next.set("to", new Date().toISOString());
        setParams(next, { replace: true, state });
      }
      // A moving window already starts a new query. Avoid fetching the old
      // window too, or interrupting a slow request on the next tick.
      void queryClient.refetchQueries({
        type: "active",
        predicate: ({ queryKey }) => {
          if (queryKey[0] === "live-logs") return false;
          const path = queryKey.at(-1);
          return !(rolling && typeof path === "string" && /[?&]to=/.test(path));
        },
      }, { cancelRefetch: false });
    }, intervalMs);
    return () => window.clearInterval(id);
  }, [intervalMs, params, setParams, state, queryClient]);

  return (
    <label
      className="inline-flex h-[34px] shrink-0 items-center gap-1.5 rounded-full border border-white/80 bg-white/75 px-2.5 text-xs font-medium text-slate-600 backdrop-blur-3xl dark:border-white/10 dark:bg-white/5 dark:text-slate-300"
      title="Auto-refresh interval"
    >
      <Timer size={13} className={intervalMs > 0 ? "text-emerald-500" : "text-slate-400"} aria-hidden="true" />
      <span className="sr-only">Auto-refresh</span>
      <select
        aria-label="Auto-refresh"
        value={intervalMs}
        onChange={(event) => setIntervalMs(Number(event.target.value))}
        className="cursor-pointer bg-transparent pr-1 font-mono text-[11px] font-semibold text-text focus:outline-none"
      >
        {intervals.map((option) => (
          <option key={option.value} value={option.value} className="bg-surface-solid text-text">
            {option.value === 0 ? "Auto: Off" : `Auto: ${option.label}`}
          </option>
        ))}
      </select>
    </label>
  );
}

