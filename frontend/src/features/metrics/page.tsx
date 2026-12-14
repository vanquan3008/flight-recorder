import { useQuery } from "@tanstack/react-query";
import { RotateCcw, Search } from "lucide-react";
import { type FormEvent, useMemo, useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { api, compactSearchParams, queryString } from "../../shared/api";
import { useAuth } from "../../shared/session";
import type { MetricExemplar, MetricPoint, Page } from "../../shared/types";
import { DataTable, Empty, ErrorState, Loading, PageHeader, Panel, TimeWindowFilter, formatSignificant, formatTime, useTimeWindow } from "../../shared/ui";
import { secondaryButtonClass, toolbarClass } from "../../shared/ui/styles";
import { MetricChart } from "./metric-chart";

type SeriesGroup = {
  key: string;
  name: string;
  service: string;
  type: string;
  unit: string;
  points: MetricPoint[];
};

const formatMetricValue = (point: MetricPoint) => {
  if (point.value !== undefined) return formatSignificant(point.value, 5);
  if (point.sum !== undefined && point.count !== undefined) return `sum ${point.sum} · count ${point.count}`;
  if (point.count !== undefined) return `count ${point.count}`;
  return "—";
};

export function MetricsPage() {
  const { credential } = useAuth();
  const window = useTimeWindow();
  const [params, setParams] = useSearchParams();
  const [selectedKey, setSelectedKey] = useState("");
  const [pickedExemplar, setPickedExemplar] = useState<MetricExemplar | null>(null);

  const service = params.get("service") || "";
  const metric = params.get("metric") || "";
  const limit = params.get("limit") || "100";

  const path = `/api/v1/metrics/query?${queryString({
    from: window.from,
    to: window.to,
    service: service || undefined,
    metric: metric || undefined,
    limit,
  })}`;

  const query = useQuery({
    queryKey: ["metrics-query", path],
    queryFn: ({ signal }) => api<Page<MetricPoint>>(path, credential, { signal }),
  });

  const groups = useMemo<SeriesGroup[]>(() => {
    const byKey = new Map<string, SeriesGroup>();
    for (const point of query.data?.data ?? []) {
      const key = point.series_id || JSON.stringify([point.service, point.name, point.type, point.unit, Object.entries(point.attributes ?? {}).sort(([a], [b]) => a.localeCompare(b))]);
      const existing = byKey.get(key);
      if (existing) existing.points.push(point);
      else byKey.set(key, { key, name: point.name, service: point.service, type: point.type, unit: point.unit, points: [point] });
    }
    return [...byKey.values()].sort((a, b) => a.service.localeCompare(b.service) || a.name.localeCompare(b.name));
  }, [query.data?.data]);

  const activeGroup = groups.find((g) => g.key === selectedKey) ?? groups[0];

  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setParams(compactSearchParams(event.currentTarget, params, ["range", "from", "to", "project", "environment"]));
  };

  const clearFilters = () => {
    const next = new URLSearchParams();
    for (const key of ["range", "from", "to", "project", "environment"]) {
      if (params.has(key)) next.set(key, params.get(key)!);
    }
    setParams(next);
  };

  if (query.isPending) return <Loading page />;
  if (query.isError) return <ErrorState error={query.error} retry={() => void query.refetch()} fullPage />;

  return (
    <div className="metrics-page flex min-h-0 flex-1 flex-col gap-3.5 pb-2">
      <div className="shrink-0">
        <PageHeader title="Metrics explorer" action={<TimeWindowFilter {...window} />}>
          Inspect ingested OTLP counters, gauges, histograms, and trace exemplars.
        </PageHeader>
        <form className={`toolbar ${toolbarClass}`} key={`${service}|${metric}|${limit}`} onSubmit={submit}>
          <input name="metric" placeholder="Metric name" aria-label="Filter by metric name" defaultValue={metric} />
          <input name="service" placeholder="Service" aria-label="Filter by service" defaultValue={service} />
          <select name="limit" aria-label="Max metric points" defaultValue={limit}>
            <option value="50">50 points</option>
            <option value="100">100 points</option>
            <option value="200">200 points</option>
          </select>
          <button type="submit"><Search size={15} /> Query metrics</button>
          {(service || metric) && (
            <button type="button" onClick={clearFilters} className={secondaryButtonClass}>
              <RotateCcw size={13} /> Clear
            </button>
          )}
        </form>
      </div>

      {groups.length === 0 ? (
        <Panel title="Metric series"><Empty>No metric points matched the selected window and filters.</Empty></Panel>
      ) : (
        <div className="grid min-h-0 flex-1 gap-3.5 min-[960px]:grid-cols-[280px_minmax(0,1fr)]">
          <Panel title="Metric series" fit meta={`${groups.length} series`}>
            <ul className="m-0 grid list-none content-start gap-1 overflow-y-auto p-2">
              {groups.map((group) => (
                <li key={group.key}>
                  <button
                    type="button"
                    aria-label={`${group.service} ${group.name} series ${group.key}`}
                    aria-pressed={activeGroup?.key === group.key}
                    onClick={() => { setSelectedKey(group.key); setPickedExemplar(null); }}
                    className={`grid w-full gap-0.5 rounded-xl px-3 py-2 text-left transition-colors cursor-pointer ${
                      activeGroup?.key === group.key ? "bg-accent/16 text-text" : "text-muted hover:bg-glass-hover hover:text-text"
                    }`}
                  >
                    <span className="truncate font-mono text-xs font-semibold text-text">{group.name}</span>
                    <span className="truncate font-mono text-[10px] text-muted" title={JSON.stringify(group.points[0]?.attributes ?? {})}>{JSON.stringify(group.points[0]?.attributes ?? {})}</span>
                    <span className="flex items-center justify-between text-[11px] text-muted">
                      <span className="truncate">{group.service} · {group.type}</span>
                      <span className="font-mono text-[10px]">{group.points.length}</span>
                    </span>
                  </button>
                </li>
              ))}
            </ul>
          </Panel>

          <Panel title={activeGroup ? `${activeGroup.service} · ${activeGroup.name}` : "Metric chart"} fit meta={activeGroup?.type}>
            <div className="grid gap-4 p-4 overflow-y-auto">
              <MetricChart
                title={activeGroup?.name ?? ""}
                unit={activeGroup?.unit}
                points={activeGroup?.points ?? []}
                onSelectExemplar={setPickedExemplar}
              />
              {pickedExemplar?.trace_id && (
                <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-amber-500/30 bg-amber-500/10 px-3.5 py-2 text-xs">
                  <span>Exemplar value <strong>{pickedExemplar.value}</strong> at {formatTime(pickedExemplar.occurred_at)}</span>
                  <Link to={`/traces/${pickedExemplar.trace_id}`} className="font-semibold text-accent hover:underline">
                    Open linked trace {pickedExemplar.trace_id.slice(0, 12)}… →
                  </Link>
                </div>
              )}
              <DataTable
                headers={["Time", "Value", "Exemplars", "Attributes"]}
                rowKeys={(activeGroup?.points ?? []).map((p) => p.id)}
                rows={(activeGroup?.points ?? []).map((point) => [
                  formatTime(point.occurred_at),
                  <span className="font-mono font-semibold">{formatMetricValue(point)}</span>,
                  point.exemplars?.length ?? 0,
                  <code className="text-[11px] text-muted">{JSON.stringify(point.attributes ?? {})}</code>,
                ])}
              />
            </div>
          </Panel>
        </div>
      )}
    </div>
  );
}

