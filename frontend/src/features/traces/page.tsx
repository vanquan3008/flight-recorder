import { primaryButtonClass, secondaryButtonClass } from "../../shared/ui/styles";
import { RotateCcw, Search } from "lucide-react";
import type { FormEvent } from "react";
import { Link, useLocation, useSearchParams } from "react-router-dom";
import { compactSearchParams } from "../../shared/api";
import { contextURL } from "../../shared/ui/links";
import {
  Badge,
  DetailLink,
  ErrorState,
  PageHeader,
  PagedTable,
  Panel,
  TimeWindowFilter,
  formatDuration,
  formatTime,
  useTimeWindow,
} from "../../shared/ui";
import { QuickFilters } from "./quick-filters";
import { useTracesQuery } from "./use-traces-query";

const normalizeDuration = (value: string) => {
  const trimmed = value.trim();
  return /^\d+(\.\d+)?$/.test(trimmed) ? `${trimmed}ms` : trimmed;
};

export function TracesPage() {
  const { search } = useLocation();
  const [params, setParams] = useSearchParams();
  const window = useTimeWindow();

  const service = params.get("service") || "";
  const operation = params.get("operation") || "";
  const status = params.get("status") || "";
  const attributes = params.getAll("attribute").filter(Boolean);
  const traceId = params.get("traceId") || "";
  const minDuration = params.get("minDuration") || "";
  const maxDuration = params.get("maxDuration") || "";
  const rawLimit = Number(params.get("limit"));

  const { query, traces, safePageIndex, pagination } = useTracesQuery(
    {
      service: service || undefined,
      operation: operation || undefined,
      status: status || undefined,
      attributes,
      traceId: traceId || undefined,
      minDuration: minDuration || undefined,
      maxDuration: maxDuration || undefined,
      from: window.from,
      to: window.to,
    },
    rawLimit || 15,
    (newSize) => {
      const next = new URLSearchParams(params);
      next.set("limit", String(newSize));
      setParams(next);
    },
  );

  const filterKey = `${service}|${operation}|${status}|${attributes.join("&")}|${traceId}|${minDuration}|${maxDuration}|${pagination.pageSize}`;
  const hasActiveFilters = Boolean(service || operation || status || attributes.length || traceId || minDuration || maxDuration);

  const clearFilters = () => {
    const next = new URLSearchParams();
    for (const key of ["range", "from", "to", "project", "environment", "limit"]) {
      if (params.has(key)) next.set(key, params.get(key)!);
    }
    setParams(next);
  };

  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const next = compactSearchParams(event.currentTarget, params, ["range", "from", "to", "limit"]);
    for (const key of ["minDuration", "maxDuration"]) {
      const value = next.get(key);
      if (value) next.set(key, normalizeDuration(value));
    }
    setParams(next);
  };

  if (query.isError && !query.data) {
    return <ErrorState error={query.error} retry={() => void query.refetch()} fullPage />;
  }

  return (
    <div className="trace-explorer-page flex h-full max-h-full min-h-0 w-full max-w-full flex-1 flex-col overflow-hidden">
      <div className="shrink-0">
        <PageHeader title="Trace explorer" action={<TimeWindowFilter {...window} />}>
          Find slow or failed requests, then inspect their spans and correlated logs.
        </PageHeader>
        <form className="toolbar mb-3 grid grid-cols-2 items-end gap-2 rounded-xl border border-line bg-surface p-3 shadow-glass sm:grid-cols-4 xl:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_minmax(0,1fr)_minmax(0,0.85fr)_minmax(0,1.25fr)_minmax(0,0.9fr)_minmax(0,0.9fr)_auto] [&_label]:grid [&_label]:min-w-0 [&_label]:gap-1 [&_label]:text-xs [&_label]:font-medium [&_label]:text-muted [&_input]:min-w-0 [&_input]:w-full [&_input]:rounded-lg [&_input]:border [&_input]:border-glass-field-edge [&_input]:px-2.5 [&_input]:text-text [&_input]:bg-glass-field [&_input]:h-9 max-md:[&_input]:h-11" key={filterKey} onSubmit={submit}>
          <label>Service
            <input
              name="service"
              placeholder="Any service"
              aria-label="Filter by service"
              defaultValue={service}
            />
          </label>
          <label>Operation
            <input
              name="operation"
              placeholder="Any operation"
              aria-label="Filter by operation"
              defaultValue={operation}
            />
          </label>
          <label>Status
            <select className="h-9 min-w-0 rounded-lg border border-glass-field-edge bg-glass-field px-2 text-text max-md:h-11" name="status" aria-label="Filter by status" defaultValue={status}>
              <option value="">All traces</option>
              <option value="ERROR">With errors</option>
              <option value="OK">Without errors</option>
            </select>
          </label>
          <label>Attribute
            <input name="attribute" placeholder="key=value" aria-label="Filter by attribute" title="A span or resource attribute, such as http.route=/checkout" defaultValue={attributes[0] ?? ""} />
          </label>
          <label>Trace ID
            <input
              name="traceId"
              placeholder="32 hex characters"
              aria-label="Filter by trace ID"
              defaultValue={traceId}
            />
          </label>
          <label>Min duration
            <input
              name="minDuration"
              placeholder="250ms"
              aria-label="Minimum duration"
              defaultValue={minDuration}
            />
          </label>
          <label>Max duration
            <input
              name="maxDuration"
              placeholder="5s"
              aria-label="Maximum duration"
              defaultValue={maxDuration}
            />
          </label>
          <div className="col-span-2 flex gap-2 xl:col-span-1">
            <button className={`${primaryButtonClass} h-9 flex-1 whitespace-nowrap max-md:h-11`}>
              <Search size={16} /> Search traces
            </button>
            {hasActiveFilters && (
              <button
                type="button"
                onClick={clearFilters}
                className={`button-secondary ${secondaryButtonClass} h-9 max-md:h-11`}
                title="Clear search filters"
              >
                <RotateCcw size={14} aria-hidden="true" /> Clear
              </button>
            )}
          </div>
        </form>
        <QuickFilters from={window.from} to={window.to} service={service} />
      </div>
      <Panel
        title="Recent traces"
        fit
        meta={query.isPending ? undefined : `Page ${safePageIndex + 1} · ${traces.length} traces`}
      >
        <PagedTable
          query={query}
          rowKeys={traces.map((trace) => trace.trace_id)}
          pagination={pagination}
          empty={
            hasActiveFilters ? (
              <div className="flex flex-col items-center justify-center gap-2 py-2">
                <span>No traces match those filters.</span>
                <button
                  type="button"
                  onClick={clearFilters}
                  className={`inline-flex items-center gap-1.5 px-3 py-1 rounded-full text-xs font-semibold ${secondaryButtonClass}`}
                >
                  <RotateCcw size={12} aria-hidden="true" />
                  Clear filters
                </button>
              </div>
            ) : (
              <>No traces match those filters. <Link to={contextURL("/overview", search, true)}>Review the setup steps.</Link></>
            )
          }
          headers={["Started", "Service", "Operation", "Duration", "Spans", "Errors", "Trace ID", ""]}
          rows={traces.map((trace) => [
            formatTime(trace.started_at),
            trace.root_service,
            <span key={`op-${trace.trace_id}`} className="block max-w-72 truncate" title={trace.root_operation}>{trace.root_operation || "—"}</span>,
            formatDuration(trace.duration_nanos),
            trace.span_count,
            <Badge key={`stat-${trace.trace_id}`} value={trace.error_count ? "ERROR" : "OK"} />,
            <code key={`id-${trace.trace_id}`}>{trace.trace_id}</code>,
            <DetailLink key={`inspect-${trace.trace_id}`} to={`/traces/${trace.trace_id}`}>Inspect</DetailLink>,
          ])}
        />
      </Panel>
    </div>
  );
}

export { TraceDetailPage } from "./trace-detail";
