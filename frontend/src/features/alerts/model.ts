import { formatSignificant } from "../../shared/ui";

export type AlertMetric = "error_rate" | "latency_p95" | "no_data";

export type AlertDefinition = {
  name: string;
  /** Empty watches every service, each on its own. */
  service: string;
  metric: AlertMetric;
  /** Percent for error_rate, milliseconds for latency_p95, unused for no_data. */
  threshold: number;
  window_minutes: number;
  for_minutes: number;
  min_requests: number;
  severity: "ERROR" | "CRITICAL";
};

export type AlertState = {
  service: string;
  status: "pending" | "firing";
  since: string;
  clear_since?: string;
  value: number;
  evaluated_at: string;
  incident_id?: string;
};

export type AlertRule = AlertDefinition & {
  id: string;
  enabled: boolean;
  snoozed_until?: string;
  evaluated_at?: string;
  created_at: string;
  updated_at: string;
  alerts: AlertState[];
};

export type AlertFiring = { from: string; to?: string; peak: number };
export type AlertPreviewDetail = {
  service: string;
  judged: number;
  skipped: number;
  peak: number;
  firings: AlertFiring[];
  series: { at: string; value: number | null }[];
};
export type AlertPreview = { from: string; to: string; services: number; firings: number; details: AlertPreviewDetail[] };

export const metrics: { value: AlertMetric; label: string; hint: string }[] = [
  { value: "error_rate", label: "Error rate", hint: "Too many requests fail" },
  { value: "latency_p95", label: "Latency", hint: "The slowest 5% get too slow" },
  { value: "no_data", label: "No data", hint: "A service stops sending" },
];

const allWindows = [1, 5, 10, 15, 30, 60];
/** Silence needs at least five minutes, to leave room for batched exports. */
export const windowsFor = (metric: AlertMetric) => metric === "no_data" ? allWindows.filter((minutes) => minutes >= 5) : allWindows;

export const defaults: AlertDefinition = {
  name: "", service: "", metric: "error_rate", threshold: 5, window_minutes: 5, for_minutes: 0, min_requests: 20, severity: "ERROR",
};

export const minutesText = (minutes: number) => minutes === 1 ? "1 minute" : minutes === 60 ? "1 hour" : `${minutes} minutes`;

export function formatValue(metric: AlertMetric, value: number): string {
  if (metric === "error_rate") return `${formatSignificant(value)}%`;
  if (metric === "latency_p95") return value >= 1000 ? `${formatSignificant(value / 1000)} s` : `${formatSignificant(value)} ms`;
  return value > 0 ? "No data" : "Receiving";
}

/** The rule in words, so a list of rules reads without knowing the fields. */
export function describe(rule: AlertDefinition): string {
  if (rule.metric === "no_data") return `Sends no spans or logs for ${minutesText(rule.window_minutes)}`;
  const what = rule.metric === "error_rate" ? "Error rate" : "p95 latency";
  const wait = rule.for_minutes > 0 ? `, for ${minutesText(rule.for_minutes)}` : "";
  return `${what} above ${formatValue(rule.metric, rule.threshold)} over ${minutesText(rule.window_minutes)}${wait}`;
}

export function suggestedName(rule: AlertDefinition): string {
  const label = { error_rate: "High error rate", latency_p95: "Slow requests", no_data: "No data" }[rule.metric];
  return rule.service.trim() ? `${label}: ${rule.service.trim()}` : label;
}

export type RuleStatus = "firing" | "pending" | "snoozed" | "off" | "waiting" | "ok";

export function ruleStatus(rule: AlertRule, now = Date.now()): RuleStatus {
  if (!rule.enabled) return "off";
  if (isSnoozed(rule, now)) return "snoozed";
  if (rule.alerts.some((alert) => alert.status === "firing")) return "firing";
  if (rule.alerts.length) return "pending";
  return rule.evaluated_at ? "ok" : "waiting";
}

export const isSnoozed = (rule: AlertRule, now = Date.now()) => Boolean(rule.snoozed_until && Date.parse(rule.snoozed_until) > now);

/** Only what the API accepts back. */
export function definitionOf({ name, service, metric, threshold, window_minutes, for_minutes, min_requests, severity }: AlertDefinition): AlertDefinition {
  return { name, service, metric, threshold, window_minutes, for_minutes, min_requests, severity };
}

/** Why a definition cannot be previewed or saved yet, or "" when it can. */
export function problemWith(rule: AlertDefinition): string {
  if (rule.metric === "no_data") return rule.service.trim() ? "" : "Choose the service that should keep sending.";
  if (!Number.isFinite(rule.threshold)) return "Enter a threshold.";
  if (rule.metric === "error_rate" && (rule.threshold < 0 || rule.threshold >= 100)) return "Enter a percentage from 0 to below 100.";
  if (rule.metric === "latency_p95" && (rule.threshold <= 0 || rule.threshold > 3_600_000)) return "Enter a latency from 1 to 3,600,000 ms.";
  if (!Number.isInteger(rule.min_requests) || rule.min_requests < 1) return "Enter at least 1 request.";
  return "";
}
