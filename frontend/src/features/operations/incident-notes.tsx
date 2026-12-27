import { useMutation, useQueryClient } from "@tanstack/react-query";
import { MessageSquare, UserRound } from "lucide-react";
import { type FormEvent, useRef } from "react";
import { api, pageItems, usePagedQuery } from "../../shared/api";
import { useAuth } from "../../shared/session";
import type { IncidentActivity } from "../../shared/types";
import { Empty, ErrorState, Loading, TimeCell } from "../../shared/ui";
import { primaryButtonClass, secondaryButtonClass } from "../../shared/ui/styles";

/** The incident's log book: notes and changes of owner, newest first. Entries cannot be edited. */
export function IncidentNotes({ incidentID }: { incidentID: string }) {
  const { credential } = useAuth();
  const client = useQueryClient();
  const field = useRef<HTMLTextAreaElement>(null);
  const path = `/api/v1/incidents/${incidentID}`;
  const query = usePagedQuery<IncidentActivity>(["incident-activity", incidentID], `${path}/activity?limit=25`, credential);
  const entries = pageItems(query.data?.pages);
  const add = useMutation({
    mutationFn: (body: string) => api<IncidentActivity>(`${path}/notes`, credential, { method: "POST", body: JSON.stringify({ body }) }),
    onSuccess: async () => {
      if (field.current) field.current.value = "";
      await client.invalidateQueries({ queryKey: ["incident-activity", incidentID] });
    },
  });
  const submit = (event: FormEvent) => {
    event.preventDefault();
    const body = field.current?.value.trim();
    if (body && !add.isPending) add.mutate(body);
  };
  return <section className="overflow-hidden rounded-2xl border border-line bg-surface-solid shadow-sm" aria-label="Notes">
    <form onSubmit={submit} className="grid gap-2.5 border-b border-line-soft px-5 py-4">
      <h2 className="m-0 inline-flex items-center gap-2 text-sm font-semibold"><MessageSquare size={15} className="text-muted" aria-hidden="true" />Notes</h2>
      <textarea ref={field} aria-label="Add a note" required maxLength={4000} rows={3} placeholder="What did you find or change? Notes cannot be edited, and must not hold secrets."
        onKeyDown={(event) => { if (event.key === "Enter" && (event.ctrlKey || event.metaKey)) submit(event); }}
        className="w-full resize-y rounded-lg border border-glass-field-edge bg-glass-field px-3 py-2 text-[13px] leading-relaxed text-text placeholder:text-faint" />
      <div className="flex flex-wrap items-center gap-3"><button type="submit" className={primaryButtonClass} disabled={add.isPending}>{add.isPending ? "Adding…" : "Add note"}</button>
        {add.isError && <span role="alert" className="text-xs text-danger-fg">{add.error.message}</span>}</div>
    </form>
    {query.isPending ? <Loading /> : query.isError && !query.data ? <ErrorState error={query.error} retry={() => void query.refetch()} />
      : !entries.length ? <Empty>No notes yet. Record what you tried, so the next person does not start over.</Empty>
      : <ol className="m-0 list-none divide-y divide-line-soft p-0">{entries.map((entry) => <Entry key={entry.id} entry={entry} />)}</ol>}
    {query.hasNextPage && <div className="border-t border-line-soft px-5 py-3"><button type="button" className={secondaryButtonClass} disabled={query.isFetchingNextPage} onClick={() => void query.fetchNextPage()}>{query.isFetchingNextPage ? "Loading…" : "Older entries"}</button></div>}
  </section>;
}

function Entry({ entry }: { entry: IncidentActivity }) {
  const actor = <strong className="font-semibold">{entry.actor?.display_name ?? "Deleted account"}</strong>;
  return <li className="incident-record grid min-w-0 gap-1.5 px-5 py-3.5">
    <div className="flex flex-wrap items-center gap-x-2.5 gap-y-1 text-xs">
      {entry.kind === "assigned" && <UserRound size={13} className="text-muted" aria-hidden="true" />}
      <span>{entry.kind === "note" ? actor : entry.assignee ? <>{actor} assigned this to <strong className="font-semibold">{entry.assignee.display_name}</strong></> : <>{actor} removed the owner</>}</span>
      <time dateTime={entry.created_at} className="text-[11px] text-muted"><TimeCell value={entry.created_at} /></time>
    </div>
    {entry.body && <p className="m-0 whitespace-pre-wrap break-words text-[13px] leading-relaxed">{entry.body}</p>}
  </li>;
}
