import { Activity, BellRing, Bug, Gauge, GitBranch, LineChart, Network, ScrollText, Server, Settings, Siren, TrendingUp, type LucideIcon } from "lucide-react";

type NavItem = { to: string; label: string; short: string; Icon: LucideIcon };

const item = (to: string, label: string, short: string, Icon: LucideIcon): NavItem => ({ to, label, short, Icon });

const overview = item("/overview", "Overview", "Overview", Gauge);
const services = item("/services", "Services", "Services", Server);
const metrics = item("/metrics", "Metrics", "Metrics", LineChart);
const performance = item("/performance", "Performance", "Performance", TrendingUp);
const traces = item("/traces", "Trace explorer", "Traces", Activity);
const logs = item("/logs", "Log explorer", "Logs", ScrollText);
const topology = item("/topology", "Service topology", "Topology", Network);
const incidents = item("/incidents", "Incidents", "Incidents", BellRing);
const alerts = item("/alerts", "Alerts", "Alerts", Siren);
const issues = item("/issues", "Issues", "Issues", Bug);
const settings = item("/settings", "Settings", "Settings", Settings);
const flow = item("/flow", "How it works", "How it works", GitBranch);

/** Sidebar sections on wider screens. */
export const navGroups: [string, NavItem[]][] = [
  ["Observe", [overview, services, performance, metrics, traces, logs, topology]],
  ["Respond", [alerts, issues, incidents]],
  ["Manage", [settings, flow]],
];

/** The phone bottom bar keeps the investigation path one tap away; the rest lives under More. */
export const primaryTabs = [overview, traces, logs, incidents];
export const moreItems = [alerts, issues, services, performance, metrics, topology, settings, flow];

export const isActivePath = (pathname: string, to: string) => pathname === to || pathname.startsWith(`${to}/`);
