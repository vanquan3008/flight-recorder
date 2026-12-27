import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useLiveStream } from "../../shared/api";
import type { LogRecord } from "../../shared/types";
import { compareLogs, matchesLogFilters, mergeLogs, withinLiveWindow } from "./log-model";
import { liveLogRefreshInterval, useLiveLogBuffer, useLiveLogs } from "./use-live-logs";

type Options = {
  allowed: boolean;
  credential: string;
  params: URLSearchParams;
  filters: Record<string, string | string[] | undefined>;
  duration: number;
  anyTime: boolean;
  pagedLogs: LogRecord[];
};

/** Live tail: recent logs from the stream and the store, merged above the pages already read. */
export function useLogStream({ allowed, credential, params, filters, duration, anyTime, pagedLogs }: Options) {
  const [enabled, setEnabled] = useState(false);
  const [recent, setRecent] = useState<LogRecord[]>([]);
  const [gap, setGap] = useState(false);
  const lastGapRefresh = useRef(0);
  const streaming = enabled && allowed;
  // The rolling window advances without changing the active subscription.
  const key = JSON.stringify([filters, anyTime ? "any" : duration]);

  useEffect(() => {
    setRecent([]);
    setGap(false);
    lastGapRefresh.current = 0;
    if (!allowed) setEnabled(false);
  }, [key, streaming, allowed]);
  const flush = useCallback((batch: LogRecord[]) => {
    const ids = new Set(batch.map((item) => item.event_id));
    setRecent((previous) => batch.concat(previous.filter((item) => !ids.has(item.event_id))).slice(0, 100));
  }, []);
  const buffer = useLiveLogBuffer(streaming, flush, key);
  const onLog = useCallback((log: LogRecord) => {
    if ((anyTime || withinLiveWindow(log, Date.now(), duration)) && matchesLogFilters(log, params)) buffer(log);
  }, [params, buffer, anyTime, duration]);

  const store = useLiveLogs(streaming, credential, filters, duration, anyTime);
  const { refetch } = store;
  useEffect(() => {
    if (!streaming || !store.data) return;
    setRecent((previous) => mergeLogs(previous, store.data.data).sort(compareLogs).slice(0, 100));
  }, [streaming, store.data, key]);
  const onGap = useCallback((reason?: "connected" | "gap") => {
    if (reason !== "connected") setGap(true);
    const now = Date.now();
    if (!allowed || now - lastGapRefresh.current < liveLogRefreshInterval) return;
    lastGapRefresh.current = now;
    void refetch({ cancelRefetch: false });
  }, [refetch, allowed]);
  const { connected, error } = useLiveStream({ enabled: streaming, credential, onLog, onGap });

  const { logs, liveCount } = useMemo(() => {
    if (!streaming) return { logs: pagedLogs, liveCount: 0 };
    const now = Date.now();
    const inside = (log: LogRecord) => anyTime || withinLiveWindow(log, now, duration);
    const visible = recent.filter((log) => inside(log) && matchesLogFilters(log, params));
    return { logs: mergeLogs(visible, pagedLogs.filter(inside)), liveCount: visible.length };
    // Each refresh of the store moves the rolling window on, even when it brought no new log.
    // oxlint-disable-next-line react-hooks/exhaustive-deps
  }, [streaming, recent, params, pagedLogs, anyTime, duration, store.dataUpdatedAt]);

  return { enabled, setEnabled, streaming, connected, error, gap, store, logs, liveCount, key };
}
