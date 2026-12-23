import { useQuery } from "@tanstack/react-query";
import { useCallback, useEffect, useRef } from "react";
import { api, queryString, requestScopeKey } from "../../shared/api";
import type { LogRecord, Page } from "../../shared/types";

export const liveLogRefreshInterval = 5_000;
export function useLiveLogBuffer(enabled: boolean, flush: (logs: LogRecord[]) => void, liveKey: string) {
  const pending = useRef(new Map<string, LogRecord>());
  const frame = useRef<number | null>(null);
  useEffect(() => {
    const buffer = pending.current;
    return () => {
      if (frame.current !== null) cancelAnimationFrame(frame.current);
      frame.current = null;
      buffer.clear();
    };
  }, [enabled, flush, liveKey]);

  return useCallback((log: LogRecord) => {
    if (!enabled) return;
    const buffer = pending.current;
    buffer.delete(log.event_id);
    buffer.set(log.event_id, log);
    if (buffer.size > 100) buffer.delete(buffer.keys().next().value!);
    if (frame.current !== null) return;
    frame.current = requestAnimationFrame(() => {
      frame.current = null;
      const batch = Array.from(buffer.values()).reverse();
      buffer.clear();
      flush(batch);
    });
  }, [enabled, flush]);
}

// Shared-store reconciliation also picks up logs accepted by another replica.
export function useLiveLogs(enabled: boolean, credential: string, filters: Record<string, string | string[] | undefined>, duration: number, anyTime: boolean) {
  return useQuery({
    queryKey: ["live-logs", requestScopeKey(), filters, duration, anyTime],
    enabled: enabled && Boolean(credential),
    refetchInterval: enabled ? liveLogRefreshInterval : false,
    queryFn: ({ signal }) => {
      const now = Date.now();
      const times = anyTime ? {} : { from: new Date(now - duration).toISOString(), to: new Date(now).toISOString() };
      return api<Page<LogRecord>>(`/api/v1/logs?${queryString({ ...filters, ...times, limit: "100" })}`, credential, { signal });
    },
  });
}
