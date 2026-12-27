import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useMemo, useState } from "react";
import { api } from "../../shared/api";
import { useAuth } from "../../shared/session";
import type { Page, ServiceSummary } from "../../shared/types";
import { type AlertDefinition, type AlertPreview, type AlertRule, definitionOf, problemWith } from "./model";

const path = "/api/v1/alert-rules";
const listPath = `${path}?limit=100`;

/** The environment's rules. Rules run once a minute, so the list keeps up by itself. */
export function useAlertRules() {
  const { credential } = useAuth();
  return useQuery({
    queryKey: ["alert-rules", listPath],
    queryFn: ({ signal }) => api<Page<AlertRule>>(listPath, credential, { signal }),
    refetchInterval: 30_000,
  });
}

export function useAlertActions() {
  const { credential } = useAuth();
  const client = useQueryClient();
  const onSuccess = () => client.invalidateQueries({ queryKey: ["alert-rules"] });
  const send = <T,>(suffix: string, method: string, body?: unknown) =>
    api<T>(`${path}${suffix}`, credential, { method, body: body === undefined ? undefined : JSON.stringify(body) });
  const save = useMutation({
    mutationFn: ({ id, definition }: { id?: string; definition: AlertDefinition }) =>
      send<AlertRule>(id ? `/${id}` : "", id ? "PUT" : "POST", definitionOf(definition)),
    onSuccess,
  });
  const toggle = useMutation({ mutationFn: (rule: AlertRule) => send<AlertRule>(`/${rule.id}`, "PUT", { ...definitionOf(rule), enabled: !rule.enabled }), onSuccess });
  const snooze = useMutation({ mutationFn: ({ rule, minutes }: { rule: AlertRule; minutes: number }) => send<AlertRule>(`/${rule.id}/snooze`, "POST", { minutes }), onSuccess });
  const remove = useMutation({ mutationFn: (rule: AlertRule) => send<void>(`/${rule.id}`, "DELETE"), onSuccess });
  return { save, toggle, snooze, remove };
}

/** What the rule would have done over the last day. It follows the form once typing pauses. */
export function useAlertPreview(definition: AlertDefinition) {
  const { credential } = useAuth();
  // The name and severity do not change when a rule fires.
  const wanted = JSON.stringify({ ...definitionOf(definition), name: "", severity: "ERROR" });
  const [body, setBody] = useState(wanted);
  useEffect(() => {
    const id = window.setTimeout(() => setBody(wanted), 350);
    return () => window.clearTimeout(id);
  }, [wanted]);
  const query = useQuery({
    queryKey: ["alert-preview", body],
    queryFn: ({ signal }) => api<AlertPreview>(`${path}/preview`, credential, { method: "POST", body, signal }),
    enabled: !problemWith(JSON.parse(body) as AlertDefinition),
    placeholderData: keepPreviousData,
    staleTime: 60_000,
    retry: false,
  });
  return { ...query, stale: query.isPlaceholderData || body !== wanted };
}

/** Names to suggest while typing a service: those seen in the last day. */
export function useServiceNames() {
  const { credential } = useAuth();
  const servicesPath = useMemo(() => `/api/v1/services?from=${encodeURIComponent(new Date(Date.now() - 86_400_000).toISOString())}`, []);
  const query = useQuery({ queryKey: ["services", servicesPath], queryFn: ({ signal }) => api<Page<ServiceSummary>>(servicesPath, credential, { signal }), staleTime: 300_000 });
  return query.data?.data.map((service) => service.name) ?? [];
}
