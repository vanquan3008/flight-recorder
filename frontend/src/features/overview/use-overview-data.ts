import { keepPreviousData, useQueries, useQuery } from "@tanstack/react-query";
import { api, queryString } from "../../shared/api";
import { useAuth } from "../../shared/session";
import type { Incident, Page, RequestPerformance, TelemetryQuality, TraceSummary } from "../../shared/types";

const latest = <T,>(path: string, credential: string) => ({
  queryKey: ["overview", path],
  queryFn: ({ signal }: { signal: AbortSignal }) => api<Page<T>>(path, credential, { signal }),
  placeholderData: keepPreviousData,
});

export function useOverviewData(from: string, to: string) {
  const { credential } = useAuth();
  const filters = queryString({ from, to });
  const qualityPath = `/api/v1/telemetry/quality?${filters}`;
  const performancePath = `/api/v1/performance?${filters}`;

  const [incidents, traces] = useQueries({
    queries: [
      latest<Incident>(`/api/v1/incidents?${filters}`, credential),
      latest<TraceSummary>(`/api/v1/traces?${filters}`, credential),
    ],
  });

  const quality = useQuery({
    queryKey: ["overview", qualityPath],
    queryFn: ({ signal }: { signal: AbortSignal }) => api<TelemetryQuality>(qualityPath, credential, { signal }),
    enabled: !incidents.isPending && !traces.isPending,
    placeholderData: keepPreviousData,
  });

  const performance = useQuery({
    queryKey: ["performance", performancePath],
    queryFn: ({ signal }) => api<RequestPerformance>(performancePath, credential, { signal }),
    enabled: !incidents.isPending && !traces.isPending,
    placeholderData: keepPreviousData,
  });

  const isPending = incidents.isPending || traces.isPending;
  const error = incidents.isError ? incidents.error : traces.isError ? traces.error : null;
  const refetch = async () => {
    await Promise.all([incidents.refetch(), traces.refetch()]);
    await Promise.all([quality.refetch(), performance.refetch()]);
  };

  return {
    credential,
    filters,
    incidents: incidents.data?.data ?? [],
    traces: traces.data?.data ?? [],
    hasNextIncident: Boolean(incidents.data?.next_cursor),
    metricPoints: quality.isError ? "—" : (quality.data?.metric_points ?? 0),
    quality: quality.isError ? undefined : quality.data,
    performance: performance.data,
    performancePending: performance.isPending,
    isPending,
    /** A new time range is loading; the figures still belong to the previous one. */
    stale: incidents.isPlaceholderData || traces.isPlaceholderData,
    error,
    refetch,
  };
}

