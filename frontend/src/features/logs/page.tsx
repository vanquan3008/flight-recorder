import { Columns, Radio, Rows } from "lucide-react";
import { type FormEvent, useMemo, useState } from "react";
import { useLocation, useSearchParams } from "react-router-dom";
import { compactSearchParams, pageItems, queryString, usePagedQuery } from "../../shared/api";
import { useAuth } from "../../shared/session";
import type { LogRecord } from "../../shared/types";
import {
  BackLink,
  Empty,
  ErrorState,
  Loading,
  PageHeader,
  Panel,
  TimeWindowFilter,
  useTimeWindow,
} from "../../shared/ui";
import { ExportButtons } from "../../shared/ui/export-buttons";
import { secondaryButtonClass } from "../../shared/ui/styles";
import { withAttributeFilter, withoutAttributeFilter } from "./log-attributes";
import { LogFilters } from "./log-filters";
import { LogHistogram } from "./log-histogram";
import { LogTable } from "./log-table";
import { useLogStream } from "./use-log-stream";

// The API refuses a body search over a longer range.
const maxSearchRange = 7 * 24 * 60 * 60_000;
const filterNames = ["service", "severity", "search", "traceId", "spanId"];

export function LogsPage() {
  const { credential } = useAuth();
  const { state } = useLocation();
  const [params, setParams] = useSearchParams();
  const window = useTimeWindow();
  const [density, setDensity] = useState<"compact" | "expanded">("compact");

  const traceID = params.get("traceId") || "";
  const anyTime = Boolean(traceID) && ((!params.has("range") && !params.has("from") && !params.has("to")) || params.get("range") === "any");
  const search = params.get("search")?.trim();
  const searchNeedsWindow = Boolean(search) && (anyTime || window.duration > maxSearchRange);
  const attributes = params.getAll("attr");
  const values = { ...Object.fromEntries(filterNames.map((name) => [name, params.get(name) || undefined])), attr: attributes };
  const filterQuery = queryString({ ...values, from: anyTime ? undefined : window.from, to: anyTime ? undefined : window.to });
  const path = `/api/v1/logs?${filterQuery}`;
  const query = usePagedQuery<LogRecord>(["logs"], path, credential, !searchNeedsWindow);
  const fixedWindow = !anyTime && params.has("from") && params.has("to");
  const pagedLogs = useMemo(() => pageItems(query.data?.pages), [query.data?.pages]);
  const live = useLogStream({ allowed: !searchNeedsWindow && !fixedWindow, credential, params, filters: values, duration: window.duration, anyTime, pagedLogs });
  const { logs, liveCount, streaming } = live;
  const active = [...filterNames.filter((name) => params.get(name)), ...attributes];

  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    let next = compactSearchParams(event.currentTarget, params, ["range", "from", "to"]);
    const added = next.get("attr");
    next.delete("attr");
    for (const filter of attributes) next.append("attr", filter);
    if (added) next = withAttributeFilter(next, added);
    setParams(next, { state });
  };
  const pick = (severity: string) => {
    const next = new URLSearchParams(params);
    if (severity) next.set("severity", severity); else next.delete("severity");
    setParams(next, { state });
  };
  // A new search opens a new table, scrolled to the top, once its logs are here. A refresh keeps the scroll and open rows.
  const searchKey = JSON.stringify([values, anyTime, window.range === "custom" ? [window.from, window.to] : window.range]);
  const [tableKey, setTableKey] = useState(searchKey);
  if (!query.isPlaceholderData && tableKey !== searchKey) setTableKey(searchKey);

  const clear = () => setParams(new URLSearchParams([...params].filter(([key]) => key !== "attr" && !filterNames.includes(key))), { state });

  return (
    <div className="logs-page flex h-full max-h-full min-h-0 w-full max-w-full flex-1 flex-col overflow-hidden">
      <div className="mb-2 empty:hidden"><BackLink /></div>
      <PageHeader
        title="Log explorer"
        action={
          <div className="header-controls log-header-controls flex flex-wrap items-center justify-end gap-2.5">
            <button
              type="button"
              className={`button-secondary ${secondaryButtonClass} compact live-tail-btn h-8 rounded-full px-3 py-0 text-[11.5px] ${live.enabled ? "border-accent bg-accent/12 text-accent active" : ""}`}
              aria-pressed={live.enabled}
              disabled={fixedWindow || searchNeedsWindow}
              title={fixedWindow ? "Select a relative time range to use Live tail" : "Follow the latest logs in a rolling time window"}
              onClick={() => {
                if (!live.enabled && !anyTime && params.has("to")) window.select(window.range);
                live.setEnabled(!live.enabled);
              }}
            >
              <span className={`live-dot inline-block size-1.75 rounded-full ${live.connected ? "bg-emerald-500 shadow-[0_0_8px_#10b981] motion-safe:animate-pulse connected" : "bg-muted"}`} />
              <Radio size={13} aria-hidden="true" />
              {live.enabled ? (live.connected ? "Live streaming" : live.error ? "Stream unavailable" : "Connecting...") : "Live tail"}
            </button>
            <TimeWindowFilter
              range={anyTime ? "any" : window.range}
              select={(range) => range === "any" && anyTime && !searchNeedsWindow ? void query.refetch() : window.select(range)}
              selectRange={window.selectRange}
              allowAny={Boolean(traceID)}
              from={window.from}
              to={window.to}
            />
          </div>
        }
      >
        Read logs on their own or follow a log to the trace and span that produced it.
      </PageHeader>

      {live.enabled && (
        <p className="muted text-muted log-note -mt-1 mb-4 text-xs" role="status">
          {anyTime ? "Following this trace across all time." : "The selected time range moves with the current time."} Up to 100 live events appear above historical results.
        </p>
      )}
      {live.error && <ErrorState error={live.error} />}
      {live.enabled && live.gap && <p role="status" className="muted mb-3 text-xs">Live tail is a preview of recent logs. Results refresh from storage every 5 seconds, including after reconnects or slow delivery. Use historical search to investigate the full window.</p>}
      {live.enabled && live.store.isError && <ErrorState error={live.store.error} retry={() => void live.store.refetch()} />}

      <div className="log-toolbar-bar mb-4 flex w-full flex-wrap items-start justify-between gap-3 max-md:mb-3">
        <LogFilters params={params} formKey={JSON.stringify(values)} active={active}
          onSubmit={submit} onPick={pick} onClear={clear}
          attributes={attributes} onRemoveAttribute={(filter) => setParams(withoutAttributeFilter(params, filter), { state })} />

        <div className="log-toolbar-actions inline-flex items-center gap-2 max-md:hidden">
          <button
            type="button"
            className={`density-toggle-btn ${secondaryButtonClass} h-9 ${density === "expanded" ? "border-accent bg-accent/12 text-accent active" : "text-muted"}`}
            onClick={() => setDensity(density === "compact" ? "expanded" : "compact")}
            title={density === "compact" ? "Expand all log details" : "Collapse to compact single-line view"}
            aria-label={density === "compact" ? "Switch to expanded mode" : "Switch to compact mode"}
          >
            {density === "compact" ? <Rows size={14} /> : <Columns size={14} />}
            {density === "compact" ? "Expand all" : "Compact view"}
          </button>
        </div>
      </div>

      {!anyTime && !searchNeedsWindow && <LogHistogram filters={values} from={window.from} to={window.to} credential={credential}
        rolling={streaming} onSelectRange={window.selectRange} />}

      <Panel
        fit
        className="log-panel flex min-h-0 flex-1 flex-col overflow-hidden"
        title="Logs"
        meta={query.isPending || searchNeedsWindow ? undefined : (
          <span className="inline-flex flex-wrap items-center justify-end gap-2.5">
            <span>{`${logs.length} loaded${streaming && liveCount > 0 ? ` (${liveCount} live)` : ""}${query.hasNextPage ? " · scroll for more" : ""}`}</span>
            {logs.length > 0 && <ExportButtons path={`/api/v1/logs/export?${filterQuery}`} name="logs" credential={credential} />}
          </span>
        )}
      >
        {searchNeedsWindow ? (
          <Empty>
            <span>Body search needs a time range of 7 days or less.
              {" "}<button type="button" className="text-accent underline" onClick={() => window.select("7d")}>Use last 7 days</button>
            </span>
          </Empty>
        ) : (query.isPending || query.isPlaceholderData) && logs.length === 0 ? (
          <Loading />
        ) : query.isError && !query.data ? (
          <ErrorState error={query.error} retry={() => void query.refetch()} />
        ) : logs.length === 0 ? (
          <Empty>
            <div className="flex flex-col items-center gap-3">
              <span>No logs match these filters in the selected time range.</span>
              <div className="flex flex-wrap justify-center gap-2">
                {active.length > 0 && <button type="button" className={secondaryButtonClass} onClick={clear}>Reset log filters</button>}
                {!anyTime && window.duration < 86_400_000 && (
                  <button type="button" className={secondaryButtonClass} onClick={() => window.select("24h")}>Search last 24 hours</button>
                )}
              </div>
            </div>
          </Empty>
        ) : (
          <div className="stale flex min-h-0 flex-1 flex-col" aria-busy={query.isPlaceholderData && !streaming}><LogTable key={streaming ? live.key : tableKey} logs={logs} liveCount={liveCount} expanded={density === "expanded"}
            hasMore={query.hasNextPage} loading={query.isFetchingNextPage} limitReached={query.limitReached}
            onLoadMore={query.fetchNextPage} /></div>
        )}
      </Panel>
    </div>
  );
}
