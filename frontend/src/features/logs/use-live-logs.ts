import { useQuery } from "@tanstack/react-query";
import { api, queryString, requestScopeKey } from "../../shared/api";
import type { LogRecord, Page } from "../../shared/types";

export const liveLogRefreshInterval = 5_000;

// Shared-store reconciliation also picks up logs accepted by another replica.
export function useLiveLogs(enabled: boolean, credential: string, filters: Record<string, string | undefined>, duration: number, anyTime: boolean) {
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
