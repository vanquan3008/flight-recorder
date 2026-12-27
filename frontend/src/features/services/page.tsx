import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { ArrowDownUp, ArrowUpRight, Layers, Search, Server, X } from "lucide-react";
import { useMemo, useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { api, queryString } from "../../shared/api";
import { useAuth } from "../../shared/session";
import type { Page, ServiceDependenciesResponse, ServiceSummary } from "../../shared/types";
import { Badge, DataTable, Empty, ErrorState, Loading, PageHeader, Panel, TimeWindowFilter, formatDuration, formatPercent, useTimeWindow } from "../../shared/ui";
import { secondaryButtonClass, toolbarClass } from "../../shared/ui/styles";

type SortField = "errors" | "error_rate" | "requests" | "latency" | "name";

export function ServicesPage() {
  const { credential } = useAuth();
  const window = useTimeWindow();
  const [params, setParams] = useSearchParams();
  const filterText = params.get("service") || "";
  const selectedService = params.get("selected") || "";
  const [sortBy, setSortBy] = useState<SortField>("errors");
  const [sortAsc, setSortAsc] = useState(false);

  const listPath = `/api/v1/services?${queryString({ from: window.from, to: window.to })}`;
  const servicesQuery = useQuery({
    queryKey: ["services", listPath],
    queryFn: ({ signal }) => api<Page<ServiceSummary>>(listPath, credential, { signal }),
    placeholderData: keepPreviousData,
  });

  const depsPath = selectedService ? `/api/v1/services/${encodeURIComponent(selectedService)}/dependencies` : "";
  const depsQuery = useQuery({
    queryKey: ["service-dependencies", depsPath],
    enabled: Boolean(depsPath),
    queryFn: ({ signal }) => api<ServiceDependenciesResponse>(depsPath, credential, { signal }),
  });

  const rows = useMemo(() => {
    const items = servicesQuery.data?.data ?? [];
    const term = filterText.trim().toLowerCase();
    const filtered = term ? items.filter((item) => item.name.toLowerCase().includes(term)) : items;
    const factor = sortAsc ? 1 : -1;
    return [...filtered].sort((a, b) => {
      switch (sortBy) {
        case "name": return factor * a.name.localeCompare(b.name);
        case "requests": return factor * (a.request_count - b.request_count);
        case "error_rate": return factor * (a.error_rate - b.error_rate);
        case "latency": return factor * (a.average_latency_nanos - b.average_latency_nanos);
        default: return factor * (a.error_count - b.error_count) || (b.request_count - a.request_count);
      }
    });
  }, [servicesQuery.data?.data, filterText, sortBy, sortAsc]);

  const toggleSort = (field: SortField) => {
    if (sortBy === field) setSortAsc((prev) => !prev);
    else { setSortBy(field); setSortAsc(field === "name"); }
  };

  const selectService = (name: string) => {
    const next = new URLSearchParams(params);
    if (!name || selectedService === name) next.delete("selected");
    else next.set("selected", name);
    setParams(next);
  };

  if (servicesQuery.isPending) return <Loading page />;
  if (servicesQuery.isError) return <ErrorState error={servicesQuery.error} retry={() => void servicesQuery.refetch()} fullPage />;

  const allServices = servicesQuery.data?.data ?? [];
  const degradedCount = allServices.filter((s) => s.error_count > 0).length;
  const totalRequests = allServices.reduce((sum, s) => sum + s.request_count, 0);
  const totalErrors = allServices.reduce((sum, s) => sum + s.error_count, 0);
  const avgLatency = totalRequests > 0
    ? allServices.reduce((sum, s) => sum + s.average_latency_nanos * s.request_count, 0) / totalRequests
    : 0;
  const selected = allServices.find((s) => s.name === selectedService);

  return (
    <div className="services-page flex min-h-0 flex-1 flex-col gap-3.5 pb-2">
      <div className="shrink-0">
        <PageHeader title="Service catalog" action={<TimeWindowFilter {...window} />}>
          RED health directory and downstream service dependencies across the selected time range.
        </PageHeader>

        <div className="grid grid-cols-2 gap-2.5 mb-3.5 min-[901px]:grid-cols-4">
          <div className="rounded-2xl border border-glass-edge bg-glass px-4 py-3 backdrop-glass">
            <div className="text-[11px] font-semibold uppercase tracking-wider text-muted">Active services</div>
            <div className="mt-1 font-mono text-2xl font-bold tabular-nums text-text">{allServices.length}</div>
          </div>
          <div className="rounded-2xl border border-glass-edge bg-glass px-4 py-3 backdrop-glass">
            <div className="text-[11px] font-semibold uppercase tracking-wider text-muted">Services with errors</div>
            <div className={`mt-1 font-mono text-2xl font-bold tabular-nums ${degradedCount > 0 ? "text-danger-fg" : "text-ok-fg"}`}>{degradedCount}</div>
          </div>
          <div className="rounded-2xl border border-glass-edge bg-glass px-4 py-3 backdrop-glass">
            <div className="text-[11px] font-semibold uppercase tracking-wider text-muted">Total requests</div>
            <div className="mt-1 font-mono text-2xl font-bold tabular-nums text-text">{totalRequests.toLocaleString()}</div>
          </div>
          <div className="rounded-2xl border border-glass-edge bg-glass px-4 py-3 backdrop-glass">
            <div className="text-[11px] font-semibold uppercase tracking-wider text-muted">Aggregate error / avg</div>
            <div className="mt-1 font-mono text-sm font-bold tabular-nums text-text">
              {totalRequests ? formatPercent(totalErrors / totalRequests) : "—"} · {totalRequests ? formatDuration(avgLatency) : "—"}
            </div>
          </div>
        </div>

        <div className={`toolbar ${toolbarClass} flex-wrap`}>
          <div className="relative flex-1 min-w-48 max-w-xs">
            <Search size={14} className="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-muted" aria-hidden="true" />
            <input
              aria-label="Filter services"
              placeholder="Filter services by name..."
              value={filterText}
              onChange={(e) => {
                const next = new URLSearchParams(params);
                if (e.target.value) next.set("service", e.target.value); else next.delete("service");
                setParams(next, { replace: true });
              }}
              className="w-full pl-8!"
            />
          </div>
          <div className="flex flex-wrap items-center gap-1.5 text-xs">
            <span className="inline-flex items-center gap-1 text-muted font-medium"><ArrowDownUp size={12} /> Sort:</span>
            {([["errors", "Errors"], ["error_rate", "Error rate"], ["requests", "Requests"], ["latency", "Latency"], ["name", "Name"]] as [SortField, string][]).map(([field, label]) => (
              <button
                key={field}
                type="button"
                onClick={() => toggleSort(field)}
                className={`button-secondary rounded-lg border px-2.5 py-1 text-xs font-semibold ${sortBy === field ? "border-accent bg-accent/15 text-accent" : "border-glass-field-edge bg-glass-field text-muted hover:text-text"}`}
              >
                {label}{sortBy === field ? (sortAsc ? " ↑" : " ↓") : ""}
              </button>
            ))}
          </div>
        </div>
      </div>

      <div className={`grid min-h-0 flex-1 gap-3.5 ${selected ? "min-[1000px]:grid-cols-[minmax(0,1fr)_360px]" : "grid-cols-1"}`}>
        <Panel title="Observed services" fit meta={`${rows.length} shown`}>
          <DataTable
            headers={["Service", "Status", "Requests", "Errors", "Error rate", "Avg latency", "Traces", ""]}
            rowKeys={rows.map((s) => s.name)}
            empty="No services recorded in this window."
            rows={rows.map((service) => [
              <button type="button" onClick={() => selectService(service.name)} className="inline-flex items-center gap-2 font-semibold text-accent hover:underline cursor-pointer">
                <Server size={13} aria-hidden="true" />
                <span>{service.name}</span>
              </button>,
              <Badge value={service.error_count > 0 ? "ERROR" : "OK"} />,
              service.request_count.toLocaleString(),
              <span className={service.error_count > 0 ? "font-semibold text-danger-fg" : ""}>{service.error_count.toLocaleString()}</span>,
              service.request_count ? formatPercent(service.error_rate) : "—",
              service.request_count ? formatDuration(service.average_latency_nanos) : "—",
              service.trace_count.toLocaleString(),
              <button type="button" onClick={() => selectService(service.name)} className={`${secondaryButtonClass} h-7 px-2.5 text-[11px]`}>
                {selectedService === service.name ? "Close" : "Inspect"}
              </button>,
            ])}
          />
        </Panel>

        {selected && (
          <Panel
            key={selected.name}
            className="motion-safe:animate-panel-in"
            title={selected.name}
            meta={<button type="button" onClick={() => selectService("")} aria-label="Close service details" className="text-muted hover:text-text cursor-pointer"><X size={15} /></button>}
          >
            <div className="grid gap-4 p-4 text-xs">
              <div className="grid grid-cols-2 gap-2.5">
                <div className="rounded-xl border border-glass-divider bg-glass-field p-2.5">
                  <div className="text-[10px] font-semibold uppercase text-faint">Requests</div>
                  <div className="mt-0.5 font-mono text-sm font-bold text-text">{selected.request_count.toLocaleString()}</div>
                </div>
                <div className="rounded-xl border border-glass-divider bg-glass-field p-2.5">
                  <div className="text-[10px] font-semibold uppercase text-faint">Error rate</div>
                  <div className={`mt-0.5 font-mono text-sm font-bold ${selected.error_count > 0 ? "text-danger-fg" : "text-ok-fg"}`}>
                    {selected.request_count ? formatPercent(selected.error_rate) : "0.00%"}
                  </div>
                </div>
              </div>

              <div className="grid gap-1.5">
                <h3 className="m-0 flex items-center gap-1.5 text-[11px] font-bold uppercase tracking-wider text-faint">
                  <Layers size={12} /> Downstream dependencies
                </h3>
                {depsQuery.isPending ? <Loading /> : depsQuery.isError ? (
                  <ErrorState error={depsQuery.error} retry={() => void depsQuery.refetch()} />
                ) : (depsQuery.data?.dependencies ?? []).length === 0 ? (
                  <Empty>No outbound service dependencies recorded.</Empty>
                ) : (
                  <ul className="m-0 grid list-none gap-1.5 p-0">
                    {depsQuery.data!.dependencies.map((dep) => (
                      <li key={dep.service_name} className="flex items-center justify-between rounded-xl border border-glass-divider bg-glass-nested px-3 py-2">
                        <Link to={`/services?${queryString({ from: window.from, to: window.to, selected: dep.service_name })}`} className="font-semibold text-text hover:text-accent hover:underline">
                          {dep.service_name}
                        </Link>
                        <span className="font-mono text-[11px] text-muted">{dep.call_count.toLocaleString()} calls</span>
                      </li>
                    ))}
                  </ul>
                )}
              </div>

              <div className="grid gap-1.5 border-t border-glass-divider pt-3">
                <span className="text-[11px] font-bold uppercase tracking-wider text-faint">Drilldown</span>
                <div className="grid grid-cols-2 gap-2">
                  <Link to={`/performance?${queryString({ from: window.from, to: window.to, performanceService: selected.name })}`} className={`${secondaryButtonClass} justify-between no-underline`}>
                    Performance <ArrowUpRight size={12} />
                  </Link>
                  <Link to={`/traces?${queryString({ from: window.from, to: window.to, service: selected.name })}`} className={`${secondaryButtonClass} justify-between no-underline`}>
                    Traces <ArrowUpRight size={12} />
                  </Link>
                  <Link to={`/logs?${queryString({ from: window.from, to: window.to, service: selected.name })}`} className={`${secondaryButtonClass} justify-between no-underline`}>
                    Logs <ArrowUpRight size={12} />
                  </Link>
                  <Link to={`/metrics?${queryString({ from: window.from, to: window.to, service: selected.name })}`} className={`${secondaryButtonClass} justify-between no-underline`}>
                    Metrics <ArrowUpRight size={12} />
                  </Link>
                </div>
              </div>
            </div>
          </Panel>
        )}
      </div>
    </div>
  );
}

