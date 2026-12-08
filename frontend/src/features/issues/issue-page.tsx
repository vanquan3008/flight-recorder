import { ArrowUpRight, Bug, Clock3, Hash, Layers3, Server, Tag } from "lucide-react";
import { useParams } from "react-router-dom";
import type { Issue, IssueEvent } from "../../shared/types";
import { BackLink, Badge, CopyButton, DetailLink, ErrorState, Loading, Panel, formatTime } from "../../shared/ui";
import { traceURL } from "../../shared/ui/links";
import { secondaryButtonClass } from "../../shared/ui/styles";
import { issueTransitions, releaseRange, useIssue } from "./use-issues";

const actions: Record<string, string> = { RESOLVED: "Resolve", IGNORED: "Ignore", UNRESOLVED: "Reopen" };

export function IssuePage() {
  const { issueID = "" } = useParams();
  return <IssueWorkspace key={issueID} issueID={issueID} />;
}

function IssueWorkspace({ issueID }: { issueID: string }) {
  const { issue, latest, status } = useIssue(issueID);
  if (issue.isPending) return <Loading page />;
  if (issue.isError) return <ErrorState error={issue.error} retry={() => void issue.refetch()} />;
  return (
    <div className="flex min-w-0 flex-col gap-4 pb-4">
      <IssueHeader issue={issue.data} pending={status.isPending} error={status.error} onStatus={(next) => status.mutate(next)} />
      <Panel title="Latest event">
        {latest.isPending ? <Loading />
          : latest.isError ? <ErrorState error={latest.error} retry={() => void latest.refetch()} />
          : latest.data ? <LatestEvent event={latest.data} />
          : <p className="m-0 p-5 text-xs text-muted">No retained event. Its telemetry expired, or it was stored before stack traces were kept.</p>}
      </Panel>
    </div>
  );
}

function IssueHeader({ issue, pending, error, onStatus }: { issue: Issue; pending: boolean; error?: Error | null; onStatus: (status: string) => void }) {
  const facts = [
    { icon: Layers3, label: "Total events", value: issue.occurrence_count.toLocaleString("en") },
    { icon: Clock3, label: "First seen", value: formatTime(issue.first_seen_at) },
    { icon: Clock3, label: "Last seen", value: formatTime(issue.last_seen_at) },
    { icon: Tag, label: "Releases", value: releaseRange(issue.first_release, issue.last_release) },
  ];
  return (
    <header className="min-w-0">
      <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
        <BackLink fallback="/issues" fallbackLabel="issues" />
        <div className="flex min-w-0 items-center gap-2 text-[11px] text-muted"><Hash size={12} /><code className="truncate">{issue.id}</code><CopyButton value={issue.id} label="Copy issue ID" /></div>
      </div>
      <section aria-label="Issue summary" className="overflow-hidden rounded-2xl border border-line bg-surface-solid shadow-sm">
        <div className="flex flex-wrap items-start justify-between gap-4 px-5 py-5 sm:px-6">
          <div className="min-w-0 flex-1">
            <div className="mb-2 flex flex-wrap items-center gap-2 text-xs text-muted"><Bug size={14} className="text-accent" /><span className="font-medium">Issue</span><span aria-hidden="true">/</span><span className="inline-flex items-center gap-1.5"><Server size={12} />{issue.primary_service}</span></div>
            <h1 className="m-0 text-xl leading-snug font-semibold tracking-tight break-words sm:text-2xl">{issue.error_type || issue.title}</h1>
            {issue.error_message && <p className="mt-2 max-w-3xl text-[13px] leading-relaxed break-words text-muted">{issue.error_message}</p>}
            {issue.status === "REGRESSED" && issue.regressed_at && <p className="mt-2 text-xs text-danger-fg">Regressed {formatTime(issue.regressed_at)} after it was resolved.</p>}
          </div>
          <div aria-live="polite"><Badge value={issue.status} /></div>
        </div>
        <dl className="m-0 grid grid-cols-1 divide-y divide-line-soft border-y border-line-soft bg-surface-sunken/30 sm:grid-cols-4 sm:divide-x sm:divide-y-0">
          {facts.map(({ icon: Icon, label, value }) => (
            <div key={label} className="px-5 py-3.5"><dt className="mb-1 flex items-center gap-1.5 text-[11px] text-muted"><Icon size={12} />{label}</dt><dd className="m-0 text-xs leading-relaxed font-medium">{value}</dd></div>
          ))}
        </dl>
        <div className="flex flex-wrap items-center gap-2 px-5 py-3" aria-label="Issue status actions">
          {(issueTransitions[issue.status] ?? []).map((next) => (
            <button key={next} type="button" disabled={pending} onClick={() => onStatus(next)}
              className={`${secondaryButtonClass} ${next === "RESOLVED" ? "border-emerald-500/25 text-ok-fg" : ""}`}>{actions[next]}</button>
          ))}
          {pending && <span role="status" className="text-xs text-muted">Updating status…</span>}
        </div>
        {error && <p role="alert" className="m-0 border-t border-rose-500/20 bg-danger-bg px-5 py-3 text-xs text-danger-fg">{error.message}</p>}
      </section>
    </header>
  );
}

function LatestEvent({ event }: { event: IssueEvent }) {
  return (
    <div className="flex flex-col gap-3 p-4">
      <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-muted">
        <span><time dateTime={event.occurred_at}>{formatTime(event.occurred_at)}</time>{event.operation && <> · <code>{event.operation}</code></>}{event.http_status ? <> · HTTP {event.http_status}</> : null}</span>
        {event.trace_id && <DetailLink to={traceURL(event.trace_id)} className="inline-flex items-center gap-1.5 font-medium text-accent no-underline hover:underline">Open trace<ArrowUpRight size={13} /></DetailLink>}
      </div>
      {event.error_message && <p className="m-0 font-mono text-xs break-words">{event.error_message}</p>}
      {event.stacktrace
        ? <pre aria-label="Stack trace" className="m-0 max-h-[60vh] overflow-auto rounded-xl border border-line bg-surface-sunken p-3 font-mono text-[11.5px] leading-relaxed whitespace-pre">{event.stacktrace}</pre>
        : <p className="m-0 text-xs text-muted">This event reported no stack trace.</p>}
    </div>
  );
}
