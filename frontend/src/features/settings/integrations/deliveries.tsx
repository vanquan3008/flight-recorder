import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { api, pageItems, queryString, usePagedQuery } from "../../../shared/api";
import { useAuth } from "../../../shared/session";
import { Badge, PagedTable, Panel, formatTime } from "../../../shared/ui";
import { secondaryButtonClass } from "../../../shared/ui/styles";
import { FormError } from "../form-parts";
import type { Webhook, WebhookDelivery } from "./types";

const deliveryStatuses = ["", "succeeded", "pending", "sending", "failed"] as const;

/** What one webhook was sent. A finished delivery can be sent again with the same ID, which receivers use to spot repeats. */
export function Deliveries({ webhook }: { webhook: Webhook }) {
  const { credential } = useAuth();
  const queryClient = useQueryClient();
  const [status, setStatus] = useState<string>("");
  const base = `/api/v1/webhooks/${webhook.id}/deliveries`;
  const query = usePagedQuery<WebhookDelivery>(["settings-deliveries", webhook.id, status], `${base}?${queryString({ limit: "50", status: status || undefined })}`, credential);
  const rows = pageItems(query.data?.pages);
  const redeliver = useMutation({
    mutationFn: (id: string) => api<WebhookDelivery>(`${base}/${id}/redeliver`, credential, { method: "POST" }),
    onSettled: () => queryClient.invalidateQueries({ queryKey: ["settings-deliveries", webhook.id] }),
  });
  const sendAgain = (row: WebhookDelivery) => row.status === "succeeded" || row.status === "failed"
    ? <button type="button" className={secondaryButtonClass} disabled={redeliver.isPending || !webhook.enabled} title={webhook.enabled ? undefined : "Enable the webhook first"}
      aria-label={`Send ${row.event_type} from ${formatTime(row.created_at)} again`} onClick={() => redeliver.mutate(row.id)}>Send again</button>
    : "—";
  return <Panel title={`Delivery history · ${webhook.name}`} meta={<div className="flex items-center gap-2.5">
    <select aria-label="Filter deliveries by status" value={status} onChange={(e) => setStatus(e.target.value)} className="rounded-lg border border-glass-field-edge bg-glass-field px-2 py-1 text-xs text-text">
      {deliveryStatuses.map((s) => <option key={s || "all"} value={s}>{s || "All statuses"}</option>)}
    </select>
    <span>{rows.length} loaded</span>
  </div>}>
    <FormError error={redeliver.error} />
    <PagedTable query={query} rowKeys={rows.map((row) => row.id)} empty="No deliveries yet. An attempt is recorded each time an incident opens." headers={["Created", "Event", "Status", "Attempt", "HTTP", "Next attempt", "Last error", "Actions"]}
      rows={rows.map((row) => [formatTime(row.created_at), row.event_type, <Badge value={row.status} />, `${row.attempt}/${row.max_attempts}`, row.http_status ?? "—", formatTime(row.next_attempt_at), row.last_error || "—", sendAgain(row)])} />
  </Panel>;
}
