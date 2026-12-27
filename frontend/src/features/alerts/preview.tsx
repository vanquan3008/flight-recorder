import { useState } from "react";
import { ActivePill, Empty, formatCount } from "../../shared/ui";
import { type AlertDefinition, type AlertFiring, formatValue, minutesText, problemWith } from "./model";
import { PreviewChart } from "./preview-chart";
import { useAlertPreview } from "./use-alerts";

const shownFirings = 5;

/** Shows what the rule being edited would have done, before anyone is notified by it. */
export function RulePreview({ rule }: { rule: AlertDefinition }) {
  const { data, error, isFetching, stale } = useAlertPreview(rule);
  const [chosen, setChosen] = useState("");
  const problem = problemWith(rule);
  if (problem) return <Frame><Empty>{problem}</Empty></Frame>;
  if (error && !isFetching) return <Frame><p role="alert" className="m-0 p-4 text-xs font-medium text-danger-fg">{error.message}</p></Frame>;
  if (!data) return <Frame><div className="loading p-4" role="status" aria-label="Loading preview"><div className="sk h-36 rounded-lg" /></div></Frame>;

  const detail = data.details.find((item) => item.service === chosen) ?? data.details[0];
  if (!detail) return <Frame><Empty>No service received requests in the last day, so there is nothing to compare with yet.</Empty></Frame>;
  const unjudged = detail.judged === 0;
  return (
    <Frame>
      <div className="stale grid gap-3 p-4" aria-busy={stale}>
        <p className="m-0 text-[13px] text-text" role="status">
          {data.firings
            ? <>Would have fired <strong className="text-danger-fg">{formatCount(data.firings, "time")}</strong> across {formatCount(data.services, "service")}.</>
            : <>Would <strong className="text-ok-fg">not have fired</strong> for {data.services === 1 ? detail.service : `any of ${data.services} services`}.</>}
        </p>
        {data.details.length > 1 && (
          <div className="relative flex flex-wrap gap-1" role="group" aria-label="Previewed service">
            <ActivePill watch={`${detail.service}:${data.details.map((item) => item.service).join()}`} selector="[aria-pressed=true]" />
            {data.details.map((item) => (
              <button key={item.service} type="button" aria-pressed={item === detail} onClick={() => setChosen(item.service)}
                className={`relative rounded-md px-2.5 py-1 text-[11px] font-semibold transition-colors ${item === detail ? "text-btn-text" : "text-muted hover:text-text"}`}>
                {item.service}{item.firings.length > 0 && ` · ${item.firings.length}`}
              </button>
            ))}
          </div>
        )}
        {unjudged
          ? <Empty>{detail.service} never had {formatCount(rule.min_requests, "request")} within {minutesText(rule.window_minutes)}, so this rule could not judge it. Lower the minimum or use a longer window.</Empty>
          : <PreviewChart rule={rule} preview={data} detail={detail} />}
        {detail.firings.length > 0 && (
          <ul className="m-0 grid list-none gap-1 p-0 text-xs" aria-label="Periods in which the rule would have fired">
            {detail.firings.slice(-shownFirings).reverse().map((firing) => (
              <li key={firing.from} className="flex items-center justify-between gap-3 rounded-md bg-surface-sunken/50 px-2.5 py-1.5">
                <span className="font-mono text-muted">{new Date(firing.from).toLocaleString("en", { month: "short", day: "2-digit", hour: "2-digit", minute: "2-digit", hour12: false })}</span>
                <span className="text-muted">{duration(firing, data.to)}</span>
                {rule.metric !== "no_data" && <span className="font-semibold text-danger-fg">peak {formatValue(rule.metric, firing.peak)}</span>}
              </li>
            ))}
            {detail.firings.length > shownFirings && <li className="px-2.5 text-[11px] text-faint">and {detail.firings.length - shownFirings} earlier</li>}
          </ul>
        )}
      </div>
    </Frame>
  );
}

function duration(firing: AlertFiring, end: string) {
  const minutes = Math.round((Date.parse(firing.to ?? end) - Date.parse(firing.from)) / 60_000);
  const text = minutes >= 60 ? `${Math.floor(minutes / 60)} h ${minutes % 60} min` : `${minutes} min`;
  return firing.to ? text : `${text}, still firing`;
}

function Frame({ children }: { children: React.ReactNode }) {
  return (
    <section aria-label="Preview" className="min-w-0 rounded-xl border border-line-soft bg-surface/35">
      <h3 className="m-0 border-b border-line-soft px-4 py-2.5 text-[11px] font-bold tracking-wider text-faint uppercase">Last 24 hours</h3>
      {children}
    </section>
  );
}
