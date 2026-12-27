import { useQuery } from "@tanstack/react-query";
import { UserRound } from "lucide-react";
import { api } from "../../shared/api";
import { canManageRole, type Member, useAuth } from "../../shared/session";
import type { Incident } from "../../shared/types";
import { secondaryButtonClass } from "../../shared/ui/styles";

/** Who works on the incident. Anyone in the project can take it or let it go; owners can hand it to any member. */
export function IncidentOwner({ incident, pending, onAssign }: { incident: Incident; pending: boolean; onAssign: (userID: string) => void }) {
  const { credential, session } = useAuth();
  const projectID = session?.project?.project.id;
  const manages = canManageRole(session?.role) && Boolean(projectID);
  const members = useQuery({
    queryKey: ["settings-members", projectID], enabled: manages, staleTime: 60_000,
    queryFn: ({ signal }) => api<{ data: Member[] }>(`/api/v1/projects/${projectID}/members`, credential, { signal }),
  });
  const { assignee } = incident;
  const me = session?.user.id;
  const people = (members.data?.data ?? []).filter(({ user }) => !user.disabled_at);
  // A former member can still own the incident, and stays on show until somebody takes it over.
  const listed = !assignee || people.some(({ user }) => user.id === assignee.id);
  return <div className="flex flex-wrap items-center gap-2 text-xs" aria-label="Incident owner" role="group">
    <UserRound size={13} className="text-muted" aria-hidden="true" />
    {manages && members.data
      ? <select aria-label="Assign incident to" value={assignee?.id ?? ""} disabled={pending} onChange={(event) => onAssign(event.target.value)}
        className="max-w-52 rounded-lg border border-glass-field-edge bg-glass-field px-2 py-1.5 text-xs text-text">
        <option value="">Unassigned</option>
        {!listed && <option value={assignee.id}>{assignee.display_name} (former member)</option>}
        {people.map(({ user }) => <option key={user.id} value={user.id}>{user.display_name || user.email}</option>)}
      </select>
      : <span className={assignee ? "font-medium" : "text-muted"}>{assignee?.display_name ?? "Unassigned"}</span>}
    {me && assignee?.id !== me && <button type="button" className={secondaryButtonClass} disabled={pending} onClick={() => onAssign(me)}>Assign to me</button>}
    {me && assignee?.id === me && !manages && <button type="button" className={secondaryButtonClass} disabled={pending} onClick={() => onAssign("")}>Unassign</button>}
  </div>;
}
