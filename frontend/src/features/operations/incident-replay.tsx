import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Play } from "lucide-react";
import { type FormEvent, useState } from "react";
import { api, pageItems, usePagedQuery } from "../../shared/api";
import { useAuth } from "../../shared/session";
import type { ReplayExecution, ReplayOutcome, ReplayResult } from "../../shared/types";
import { Badge, FormAlert, PagedTable, Panel, TimeCell, formatDuration } from "../../shared/ui";
import { primaryButtonClass, toolbarClass } from "../../shared/ui/styles";

const methods = ["GET", "POST", "PUT", "PATCH", "DELETE", "HEAD"] as const;

export function IncidentReplay({ incidentID }: { incidentID: string }) {
  const { session } = useAuth();
  const scope = JSON.stringify([session?.user.id, session?.project?.project.id, session?.environment, incidentID]);
  return <ReplayForm key={scope} incidentID={incidentID} storageKey={`tracepilot-replay:${scope}`} />;
}

function ReplayForm({ incidentID, storageKey }: { incidentID: string; storageKey: string }) {
  const { credential } = useAuth();
  const client = useQueryClient();
  const [target, setTarget] = useState("");
  const [method, setMethod] = useState<string>("GET");
  const [headersRaw, setHeadersRaw] = useState("");
  const [bodyRaw, setBodyRaw] = useState("");
  const [inputError, setInputError] = useState("");
  const [lastOutcome, setLastOutcome] = useState<ReplayResult | null>(null);
  // Keep only the opaque key. The server checks the payload hash even after a reload.
  const [unresolved, setUnresolved] = useState(() => {
    try { return !!sessionStorage.getItem(storageKey); } catch { return false; }
  });

  const executionsQuery = usePagedQuery<ReplayExecution>(
    ["incident-executions", incidentID],
    `/api/v1/incidents/${incidentID}/executions?limit=25`,
    credential,
  );
  const executions = pageItems(executionsQuery.data?.pages);

  const runReplay = useMutation({
    mutationFn: (payload: { target: string; method: string; headers?: Record<string, string>; body?: unknown }) => {
      const body = JSON.stringify(payload);
      let key: string;
      try {
        key = sessionStorage.getItem(storageKey) || crypto.randomUUID();
        sessionStorage.setItem(storageKey, key);
      } catch {
        throw new Error("Replay requires session storage to safely retry a request.");
      }
      setUnresolved(true);
      return api<ReplayOutcome>(`/api/v1/incidents/${incidentID}/replays`, credential, {
        method: "POST",
        headers: { "Idempotency-Key": key },
        body,
      });
    },
    onError: () => {
      void client.invalidateQueries({ queryKey: ["incident-executions", incidentID] });
    },
    onSuccess: async (outcome) => {
      try {
        sessionStorage.removeItem(storageKey);
        setUnresolved(false);
      } catch {
        setUnresolved(true);
      }
      setLastOutcome(outcome.result);
      await client.invalidateQueries({ queryKey: ["incident-executions", incidentID] });
    },
  });

  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setInputError("");
    const trimmedTarget = target.trim();
    if (!trimmedTarget) {
      setInputError("Target URL is required.");
      return;
    }

    let parsedHeaders: Record<string, string> | undefined;
    if (headersRaw.trim()) {
      try {
        const value = JSON.parse(headersRaw);
        if (!value || typeof value !== "object" || Array.isArray(value)) {
          setInputError("Headers must be a JSON object.");
          return;
        }
        parsedHeaders = Object.fromEntries(Object.entries(value).map(([k, v]) => [k, String(v)]));
      } catch {
        setInputError("Headers must be valid JSON.");
        return;
      }
    }

    let parsedBody: unknown;
    if (bodyRaw.trim()) {
      try {
        parsedBody = JSON.parse(bodyRaw);
      } catch {
        setInputError("Body must be valid JSON.");
        return;
      }
    }

    setLastOutcome(null);
    runReplay.mutate({ target: trimmedTarget, method, headers: parsedHeaders, body: parsedBody });
  };

  return (
    <div className="grid gap-4">
      <Panel title="Replay captured request" meta="Runs sanitized outbound probe">
        <form onSubmit={submit} className="grid gap-3 p-4">
          <div className={`toolbar ${toolbarClass} flex-wrap`}>
            <select aria-label="Replay HTTP method" value={method} onChange={(e) => setMethod(e.target.value)}>
              {methods.map((m) => <option key={m} value={m}>{m}</option>)}
            </select>
            <input
              type="url"
              required
              aria-label="Replay target URL"
              placeholder="https://service.internal/checkout"
              value={target}
              onChange={(e) => setTarget(e.target.value)}
              className="min-w-64 flex-1"
            />
            <button type="submit" disabled={runReplay.isPending} className={primaryButtonClass}>
              <Play size={13} aria-hidden="true" />
              {runReplay.isPending ? "Running…" : "Run replay"}
            </button>
          </div>
          <div className="grid gap-3 md:grid-cols-2">
            <label className="grid gap-1 text-xs font-medium text-muted">
              Headers (optional JSON object)
              <textarea
                aria-label="Replay headers JSON"
                rows={2}
                placeholder='{"X-Debug":"1"}'
                value={headersRaw}
                onChange={(e) => setHeadersRaw(e.target.value)}
                className="rounded-xl border border-glass-field-edge bg-glass-field px-3 py-2 font-mono text-xs text-text"
              />
            </label>
            <label className="grid gap-1 text-xs font-medium text-muted">
              Body (optional JSON)
              <textarea
                aria-label="Replay body JSON"
                rows={2}
                placeholder='{"order_id":"123"}'
                value={bodyRaw}
                onChange={(e) => setBodyRaw(e.target.value)}
                className="rounded-xl border border-glass-field-edge bg-glass-field px-3 py-2 font-mono text-xs text-text"
              />
            </label>
          </div>
          {unresolved && !runReplay.isPending && (
            <div role="alert" className="grid gap-2 text-sm">
              <p>Previous replay outcome is uncertain. Check execution history before retrying. To retry with the same key, enter the original request and select Run replay.</p>
              <button
                type="button"
                className="justify-self-start underline"
                onClick={() => {
                  try {
                    sessionStorage.removeItem(storageKey);
                    setUnresolved(false);
                    setLastOutcome(null);
                    runReplay.reset();
                  } catch {
                    setInputError("Cannot clear the previous replay key.");
                  }
                }}
              >I checked history. Prepare a new replay</button>
            </div>
          )}
          {inputError && <p className="m-0 text-xs font-medium text-danger-fg">{inputError}</p>}
          {runReplay.error && <FormAlert message={runReplay.error.message} />}
          {lastOutcome && (
            <div className="flex flex-wrap items-center gap-3 rounded-xl border border-glass-divider bg-glass-nested px-3.5 py-2.5 text-xs">
              <Badge value={lastOutcome.status} />
              <span className="font-mono font-semibold">HTTP {lastOutcome.http_status ?? "—"}</span>
              <span className="font-mono text-muted">{formatDuration(lastOutcome.duration)}</span>
              <span className="font-mono text-muted">{lastOutcome.response_bytes.toLocaleString()} bytes</span>
              {lastOutcome.reason && <span className="text-muted">{lastOutcome.reason}</span>}
            </div>
          )}
        </form>
      </Panel>

      <Panel title="Replay execution history" fit meta={`${executions.length} loaded`}>
        <PagedTable
          query={executionsQuery}
          rowKeys={executions.map((row) => row.id)}
          empty="No replay executions recorded for this incident yet."
          headers={["Created", "Status", "HTTP", "Duration", "Target", "Details"]}
          rows={executions.map((row) => [
            <TimeCell key={`t-${row.id}`} value={row.created_at} />,
            <Badge key={`s-${row.id}`} value={row.status} />,
            row.http_status ?? "—",
            row.duration_ns != null ? formatDuration(row.duration_ns) : "—",
            <code key={`u-${row.id}`} className="text-[11px]">{row.target}</code>,
            <span key={`d-${row.id}`} className="text-xs text-muted">{row.comparison?.reason || row.created_by}</span>,
          ])}
        />
      </Panel>
    </div>
  );
}
