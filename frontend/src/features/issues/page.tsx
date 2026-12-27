import { ArrowRight, RotateCcw, Search, Server } from "lucide-react";
import type { FormEvent } from "react";
import { useSearchParams } from "react-router-dom";
import { compactSearchParams } from "../../shared/api";
import { ActivePill, Badge, DetailLink, ErrorState, PageHeader, PagedTable, Panel, TimeCell } from "../../shared/ui";
import { secondaryButtonClass } from "../../shared/ui/styles";
import { releaseRange, useIssuesQuery } from "./use-issues";

const statusTabs = [
  { key: "", label: "All" }, { key: "UNRESOLVED", label: "Unresolved" }, { key: "REGRESSED", label: "Regressed" },
  { key: "RESOLVED", label: "Resolved" }, { key: "IGNORED", label: "Ignored" },
];
const keptParams = ["project", "environment"];

export function IssuesPage() {
  const [params, setParams] = useSearchParams();
  const service = params.get("service") || "";
  const status = params.get("status") || "";
  const { query, issues } = useIssuesQuery({ service, status });

  const setStatus = (next: string) => {
    const search = new URLSearchParams(params);
    if (next) search.set("status", next); else search.delete("status");
    setParams(search);
  };
  const clear = () => {
    const search = new URLSearchParams();
    for (const key of keptParams) if (params.has(key)) search.set(key, params.get(key)!);
    setParams(search);
  };
  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setParams(compactSearchParams(event.currentTarget, params, [...keptParams, "status"]));
  };

  if (query.isError) return <ErrorState error={query.error} retry={() => void query.refetch()} fullPage />;

  return (
    <div className="flex h-full max-h-full min-h-0 w-full max-w-full flex-1 flex-col overflow-hidden">
      <div className="shrink-0">
        <PageHeader title="Issues">
          Each issue is one failure in your code, grouped by its stack trace or message, for as long as it keeps happening.
        </PageHeader>
        <div className="mb-3.5 flex flex-col justify-between gap-3 md:flex-row md:items-center">
          <div role="tablist" aria-label="Filter issues by status" className="relative inline-flex items-center gap-1 overflow-x-auto rounded-full border border-line bg-surface-solid p-1">
            <ActivePill watch={status} selector="[aria-selected=true]" className="rounded-full bg-btn shadow-sm" />
            {statusTabs.map((tab) => (
              <button key={tab.key} type="button" role="tab" aria-selected={status === tab.key} onClick={() => setStatus(tab.key)}
                className={`relative rounded-full px-3 py-1 text-xs font-semibold whitespace-nowrap transition-colors ${status === tab.key ? "text-btn-text" : "text-muted hover:text-text"}`}>
                {tab.label}
              </button>
            ))}
          </div>
          <form className="flex items-center gap-2" onSubmit={submit}>
            <div className="relative inline-flex items-center">
              <Search size={14} className="pointer-events-none absolute left-3 text-muted" aria-hidden="true" />
              <input name="service" placeholder="Filter by service…" aria-label="Filter by service" defaultValue={service} key={service}
                className="h-[34px] w-48 rounded-full border border-line bg-surface-solid pr-3 pl-8 text-xs focus:ring-2 focus:ring-accent/35 focus:outline-none md:w-56" />
            </div>
            <button type="submit" className={secondaryButtonClass}>Apply</button>
            {(service || status) && (
              <button type="button" onClick={clear} className="inline-flex items-center gap-1 text-xs font-semibold text-muted hover:text-text">
                <RotateCcw size={12} aria-hidden="true" />Clear
              </button>
            )}
          </form>
        </div>
      </div>
      <Panel fit title="Issue list" meta={query.isPending ? undefined : `${issues.length} loaded`} className="flex min-h-0 flex-1 flex-col overflow-hidden">
        <PagedTable
          query={query}
          rowKeys={issues.map((issue) => issue.id)}
          empty={service || status ? "No issues match the active filters." : "No issues yet. Failing spans and error logs appear here."}
          headers={["Last seen", "Status", "Issue", "Events", "Releases", ""]}
          rows={issues.map((issue) => [
            <TimeCell key="time" value={issue.last_seen_at} />,
            <Badge key="status" value={issue.status} />,
            <div key="title" className="flex min-w-0 flex-col gap-1 py-0.5">
              <span className="inline-flex w-fit items-center gap-1 rounded-md border border-sky-500/20 bg-sky-500/10 px-2 py-0.5 font-mono text-[11px] font-bold text-sky-700 dark:text-sky-300">
                <Server size={11} aria-hidden="true" />{issue.primary_service}
              </span>
              <DetailLink to={`/issues/${issue.id}`} className="line-clamp-1 text-[13px] font-semibold text-text no-underline hover:text-accent" title={issue.title}>
                {issue.error_type || issue.title}
              </DetailLink>
              {issue.error_message && <p className="m-0 line-clamp-1 font-mono text-[11px] text-muted">{issue.error_message}</p>}
            </div>,
            <span key="count" className="font-mono text-xs font-bold tabular-nums">{issue.occurrence_count.toLocaleString("en")}</span>,
            <span key="release" className="font-mono text-[11px] text-muted">{releaseRange(issue.first_release, issue.last_release)}</span>,
            <DetailLink key="open" to={`/issues/${issue.id}`} aria-label="Open issue" className={`${secondaryButtonClass} no-underline`}>
              Open<ArrowRight size={13} aria-hidden="true" />
            </DetailLink>,
          ])}
        />
      </Panel>
    </div>
  );
}

export { IssuePage } from "./issue-page";
