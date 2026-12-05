import { Activity, AlertTriangle, BellRing, Gauge } from "lucide-react";
import { Link, useLocation } from "react-router-dom";
import { useAuth } from "../../shared/session";
import {
  Badge,
  DataTable,
  DetailLink,
  ErrorState,
  Loading,
  PageHeader,
  Panel,
  TimeWindowFilter,
  formatDuration,
  formatTime,
  useTimeWindow,
} from "../../shared/ui";
import { contextURL } from "../../shared/ui/links";
import { Onboarding } from "../onboarding/onboarding";
import { StatusHero, overviewStatus } from "./hero";
import { useOverviewData } from "./use-overview-data";

export function OverviewPage() {
  const { session } = useAuth();
  const window = useTimeWindow();
  const location = useLocation();
  const {
    credential,
    filters,
    incidents,
    traces,
    hasNextIncident,
    metricPoints,
    quality,
    performance,
    performancePending,
    isPending,
    error,
    refetch,
  } = useOverviewData(window.from, window.to);

  if (isPending) return <Loading page />;
  if (error) return <ErrorState error={error} retry={refetch} />;

  const actionable = incidents.filter(
    (i) => i.status === "OPEN" || i.status === "INVESTIGATING",
  );
  const failedTraces = traces.filter((t) => t.error_count > 0).length;
  const cards = [
    {
      label: "Loaded active incidents",
      value: actionable.length,
      path: `/incidents?${filters}`,
      hint: `open or investigating · ${incidents.length} incidents on this page (max 50)`,
      Icon: BellRing,
      color: "text-rose-400 bg-rose-500/10",
    },
    {
      label: "Loaded traces",
      value: traces.length,
      path: `/traces?${filters}`,
      hint: "latest page in window · max 50",
      Icon: Activity,
      color: "text-sky-400 bg-sky-500/10",
    },
    {
      label: "Loaded failed traces",
      value: failedTraces,
      path: `/traces?${filters}&status=ERROR`,
      hint: "with an error span · latest page only",
      Icon: AlertTriangle,
      color: "text-amber-400 bg-amber-500/10",
    },
    {
      label: "Metric points",
      value: metricPoints,
      hint: "all stored points in window",
      Icon: Gauge,
      color: "text-emerald-400 bg-emerald-500/10",
    },
  ];
  const hasTrace = traces.length > 0;
  const status = overviewStatus({
    openIncidents: actionable.length,
    failedTraces,
    performance,
    incidentsIncomplete: hasNextIncident,
  });
  const showHero = hasTrace || status.tone !== "idle";
  const quiet = !hasTrace && cards.every((card) => !card.value);

  return (
    <div className="overview-page flex min-h-0 flex-1 flex-col">
      <div className="shrink-0">
        <PageHeader
          title="Telemetry overview"
          action={<TimeWindowFilter {...window} />}
        >
          Start with a failed trace, inspect its spans, then follow the correlated logs.
        </PageHeader>
        <Onboarding
          credential={credential}
          projectID={session?.project?.project.id ?? ""}
          environment={session?.environment ?? ""}
          canCreate={session?.role === "owner"}
          hasTrace={hasTrace}
        />
        {showHero && (
          <StatusHero
            status={status}
            incidents={actionable}
            performance={performance}
            pending={performancePending}
            filters={filters}
          />
        )}
        {!quiet && (
          <div className="stat-grid mb-3.5 grid grid-cols-2 overflow-hidden rounded-[18px] border border-glass-edge bg-glass shadow-glass backdrop-glass min-[901px]:grid-cols-4">
            {cards.map((card) => {
              const { Icon, color } = card;
              const content = (
                <>
                  <div className="mb-1 flex items-center justify-between">
                    <span className="text-[10px] font-semibold uppercase tracking-wider text-slate-600 dark:text-slate-300">
                      {card.label}
                    </span>
                    <span className={`rounded-md p-1 ${color}`}>
                      <Icon size={14} />
                    </span>
                  </div>
                  <strong className="my-0.5 block text-2xl font-black tracking-tight text-slate-950 dark:text-white">
                    {card.value}
                  </strong>
                  <span title={card.hint} className="truncate text-[11px] font-medium text-faint">
                    {card.hint}
                  </span>
                </>
              );
              const cardClasses =
                "stat-card flex min-w-0 flex-col justify-between border-r border-glass-divider px-4 py-3 text-inherit no-underline transition-colors hover:bg-glass-hover last:border-r-0 max-[900px]:even:border-r-0 max-[900px]:nth-[-n+2]:border-b";
              return card.path ? (
                <Link
                  className={cardClasses}
                  to={contextURL(card.path, location.search, true)}
                  key={card.label}
                >
                  {content}
                </Link>
              ) : (
                <div className={cardClasses} key={card.label}>
                  {content}
                </div>
              );
            })}
          </div>
        )}
        {!quiet && (performance?.services.length || (quality && (quality.spans > 0 || quality.logs > 0))) ? (
          <div className="mb-3.5 grid gap-3 min-[901px]:grid-cols-[minmax(0,2fr)_minmax(0,1fr)]">
            <div className="rounded-[18px] border border-glass-edge bg-glass px-4 py-3 shadow-glass backdrop-glass">
              <div className="mb-2 flex items-center justify-between text-xs">
                <strong className="font-semibold text-text">Service health snapshot</strong>
                <Link to={contextURL(`/services?${filters}`, location.search, true)} className="text-[11px] font-semibold text-accent hover:underline">
                  All services →
                </Link>
              </div>
              {performance?.services.length ? (
                <div className="grid grid-cols-1 gap-1.5 sm:grid-cols-2 lg:grid-cols-3">
                  {[...performance.services].sort((a, b) => b.errors - a.errors || b.requests - a.requests).slice(0, 6).map((svc) => (
                    <Link
                      key={svc.service}
                      to={contextURL(`/traces?from=${encodeURIComponent(window.from)}&to=${encodeURIComponent(window.to)}&service=${encodeURIComponent(svc.service)}`, location.search, true)}
                      className="flex items-center justify-between rounded-xl border border-glass-divider bg-glass-nested px-2.5 py-1.5 text-xs no-underline hover:bg-glass-hover"
                    >
                      <span className="truncate font-semibold text-text">{svc.service}</span>
                      <span className={`shrink-0 font-mono text-[11px] font-semibold ${svc.errors > 0 ? "text-danger-fg" : "text-ok-fg"}`}>
                        {svc.errors > 0 ? `${svc.errors} err` : formatDuration(svc.p95_latency_nanos)}
                      </span>
                    </Link>
                  ))}
                </div>
              ) : (
                <p className="m-0 text-xs text-muted">No inbound service traffic in this window.</p>
              )}
            </div>
            {quality && (
              <div className="rounded-[18px] border border-glass-edge bg-glass px-4 py-3 shadow-glass backdrop-glass">
                <div className="mb-2 flex items-center justify-between text-xs">
                  <strong className="font-semibold text-text">Telemetry quality</strong>
                  <Link to={contextURL(`/performance?${filters}`, location.search, true)} className="text-[11px] font-semibold text-accent hover:underline">
                    Details →
                  </Link>
                </div>
                <div className="grid grid-cols-2 gap-2 text-xs">
                  <div className="rounded-xl border border-glass-divider bg-glass-nested px-2.5 py-1.5">
                    <span className="block text-[10px] font-semibold uppercase text-faint">Orphan spans</span>
                    <strong className={`font-mono text-sm ${(quality.orphan_spans ?? 0) > 0 ? "text-amber-500" : "text-text"}`}>
                      {(quality.orphan_spans ?? 0).toLocaleString()} / {(quality.spans ?? 0).toLocaleString()}
                    </strong>
                  </div>
                  <div className="rounded-xl border border-glass-divider bg-glass-nested px-2.5 py-1.5">
                    <span className="block text-[10px] font-semibold uppercase text-faint">Uncorrelated logs</span>
                    <strong className={`font-mono text-sm ${(quality.uncorrelated_logs ?? 0) > 0 ? "text-amber-500" : "text-text"}`}>
                      {(quality.uncorrelated_logs ?? 0).toLocaleString()} / {(quality.logs ?? 0).toLocaleString()}
                    </strong>
                  </div>
                </div>
              </div>
            )}
          </div>
        ) : null}
      </div>

      {!quiet && (
        <Panel
          fit
          title="Recent traces"
          meta={
            <Link to={contextURL(`/traces?${filters}`, location.search, true)}>
              View all traces →
            </Link>
          }
        >
          <DataTable
            headers={["Started", "Service", "Duration", "Spans", "Status", ""]}
            empty="No traces yet. Complete the setup steps above to send the first one."
            rows={traces.slice(0, 10).map((trace) => [
              formatTime(trace.started_at),
              trace.root_service,
              formatDuration(trace.duration_nanos),
              trace.span_count,
              <Badge key={`status-${trace.trace_id}`} value={trace.error_count ? "ERROR" : "OK"} />,
              <DetailLink key={`detail-${trace.trace_id}`} to={`/traces/${trace.trace_id}`}>Inspect</DetailLink>,
            ])}
          />
        </Panel>
      )}
    </div>
  );
}
