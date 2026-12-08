import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { APIError, api, pageItems, queryString, usePagedQuery } from "../../shared/api";
import { useAuth } from "../../shared/session";
import type { Issue, IssueEvent } from "../../shared/types";

/** Statuses a user may move an issue to; only ingest marks one regressed. */
export const issueTransitions: Record<string, string[]> = {
  UNRESOLVED: ["RESOLVED", "IGNORED"], REGRESSED: ["RESOLVED", "IGNORED"],
  RESOLVED: ["UNRESOLVED"], IGNORED: ["UNRESOLVED"],
};

/** "1.0.0 → 1.2.0", or one release when the issue has seen only one. */
export function releaseRange(first?: string, last?: string) {
  if (!first && !last) return "—";
  return !first || first === last ? (last || first)! : `${first} → ${last ?? first}`;
}

export function useIssuesQuery(filters: { service?: string; status?: string }) {
  const { credential } = useAuth();
  const path = `/api/v1/issues?${queryString({ service: filters.service || undefined, status: filters.status || undefined })}`;
  const query = usePagedQuery<Issue>(["issues"], path, credential);
  return { query, issues: pageItems(query.data?.pages) };
}

export function useIssue(issueID: string) {
  const { credential } = useAuth();
  const client = useQueryClient();
  const path = `/api/v1/issues/${issueID}`;
  const issue = useQuery({ queryKey: ["issue", issueID], queryFn: ({ signal }) => api<Issue>(path, credential, { signal }) });
  // An issue whose failures expired or predate stack trace storage has no latest event.
  const latest = useQuery({
    queryKey: ["issue-latest", issueID],
    queryFn: ({ signal }) => api<IssueEvent>(`${path}/latest-event`, credential, { signal })
      .catch((error: unknown) => { if (error instanceof APIError && error.status === 404) return null; throw error; }),
  });
  const status = useMutation({
    mutationFn: (next: string) => api<Issue>(path, credential, { method: "PATCH", body: JSON.stringify({ status: next }) }),
    onSuccess: async (updated) => {
      client.setQueryData(["issue", updated.id], updated);
      await client.invalidateQueries({ queryKey: ["issues"] });
    },
  });
  return { issue, latest, status };
}
