import type { LogRecord } from "../../shared/types";
import { logBodyText } from "../../shared/ui/formatters";
import { matchesAttributeFilter } from "./log-attributes";
import { normalizeSeverityText, severityGroups } from "../../shared/ui/log-format";

export function matchesLogFilters(log: LogRecord, params: URLSearchParams): boolean {
  const service = params.get("service")?.trim();
  if (service && service !== log.service_name) return false;
  for (const [key, value] of [["traceId", log.trace_id], ["spanId", log.span_id]] as const) {
    const filter = params.get(key)?.trim().toLowerCase();
    if (filter && filter !== value) return false;
  }
  if (!params.getAll("attr").every((filter) => matchesAttributeFilter([log.attributes, log.resource_attributes], filter))) return false;
  const severity = params.get("severity")?.trim();
  if (severity) {
    const group = normalizeSeverityText(severity);
    if (group !== normalizeSeverityText(log.severity_text, severityGroups.includes(group) ? log.severity_number : undefined)) return false;
  }
  const search = params.get("search")?.trim();
  return !search || logBodyText(log.body).toLocaleLowerCase().includes(search.toLocaleLowerCase());
}

export function mergeLogs(live: LogRecord[], historical: LogRecord[]): LogRecord[] {
	const full = new Map(historical.map((log) => [log.event_id, log]));
	const ids = new Set(live.map((log) => log.event_id));
	return [...live.map((log) => full.get(log.event_id) ?? log), ...historical.filter((log) => !ids.has(log.event_id))];
}

export function compareLogs(a: LogRecord, b: LogRecord): number {
  const nanos = (value: string) => {
    const milliseconds = Date.parse(value);
    const fraction = value.match(/\.(\d+)(?:Z|[+-]\d{2}:\d{2})$/)?.[1] ?? "";
    return BigInt(Number.isFinite(milliseconds) ? milliseconds : 0) * 1_000_000n + BigInt(fraction.padEnd(9, "0").slice(3, 9));
  };
  const first = nanos(a.occurred_at), second = nanos(b.occurred_at);
  return first === second ? b.event_id.localeCompare(a.event_id) : first > second ? -1 : 1;
}

export function withinLiveWindow(log: LogRecord, now: number, duration: number): boolean {
  const occurred = Date.parse(log.occurred_at);
  return occurred >= now - duration && occurred <= now;
}
