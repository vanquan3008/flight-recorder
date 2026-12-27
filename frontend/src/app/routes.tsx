import { lazy, memo, Suspense, useEffect } from "react";
import { Navigate, Route, Routes, useLocation } from "react-router-dom";
import { ErrorBoundary } from "../shared/ui";
import { Welcome } from "./access/welcome";

const load = {
  alerts: () => import("../features/alerts/page"),
  flow: () => import("../features/flow/page"),
  incidents: () => import("../features/operations/page"),
  issues: () => import("../features/issues/page"),
  logs: () => import("../features/logs/page"),
  metrics: () => import("../features/metrics/page"),
  overview: () => import("../features/overview/page"),
  performance: () => import("../features/performance/page"),
  services: () => import("../features/services/page"),
  settings: () => import("../features/settings/page"),
  topology: () => import("../features/topology/page"),
  traces: () => import("../features/traces/page"),
};

const AlertsPage = lazy(() => load.alerts().then((m) => ({ default: m.AlertsPage })));
const FlowPage = lazy(() => load.flow().then((m) => ({ default: m.FlowPage })));
const IssuePage = lazy(() => load.issues().then((m) => ({ default: m.IssuePage })));
const IssuesPage = lazy(() => load.issues().then((m) => ({ default: m.IssuesPage })));
const IncidentPage = lazy(() => load.incidents().then((m) => ({ default: m.IncidentPage })));
const OperationsPage = lazy(() => load.incidents().then((m) => ({ default: m.OperationsPage })));
const LogsPage = lazy(() => load.logs().then((m) => ({ default: m.LogsPage })));
const MetricsPage = lazy(() => load.metrics().then((m) => ({ default: m.MetricsPage })));
const OverviewPage = lazy(() => load.overview().then((m) => ({ default: m.OverviewPage })));
const PerformancePage = lazy(() => load.performance().then((m) => ({ default: m.PerformancePage })));
const ServicesPage = lazy(() => load.services().then((m) => ({ default: m.ServicesPage })));
const SettingsPage = lazy(() => load.settings().then((m) => ({ default: m.SettingsPage })));
const TopologyPage = lazy(() => load.topology().then((m) => ({ default: m.TopologyPage })));
const TraceDetailPage = lazy(() => load.traces().then((m) => ({ default: m.TraceDetailPage })));
const TracesPage = lazy(() => load.traces().then((m) => ({ default: m.TracesPage })));

/** Fetches the other pages' code while the browser is idle, so opening one does not start with a spinner. */
function usePreloadedPages(enabled: boolean) {
  useEffect(() => {
    if (!enabled || typeof window.requestIdleCallback !== "function") return;
    // A page that fails to load here is asked for again when it is opened.
    const idle = window.requestIdleCallback(() => { for (const page of Object.values(load)) void page().catch(() => undefined); }, { timeout: 4000 });
    return () => window.cancelIdleCallback(idle);
  }, [enabled]);
}

function RouteLoading() {
  return (
    <div className="loading flex min-h-[40vh] items-center justify-center p-8 text-accent/70" role="status" aria-label="Loading route">
      <div className="w-7 h-7 rounded-full border-2 border-current border-t-transparent animate-spin" />
    </div>
  );
}

export const AppRoutes = memo(function AppRoutes({ isAuthenticated }: { isAuthenticated: boolean }) {
  const { pathname } = useLocation();
  usePreloadedPages(isAuthenticated);
  if (!isAuthenticated) {
    return (
      <ErrorBoundary key={pathname}>
        <Suspense fallback={<RouteLoading />}>
          <Routes>
            <Route path="/flow" element={<FlowPage />} />
            <Route path="*" element={<Welcome />} />
          </Routes>
        </Suspense>
      </ErrorBoundary>
    );
  }
  return (
    <ErrorBoundary key={pathname}>
      <Suspense fallback={<RouteLoading />}>
        <Routes>
          <Route path="/overview" element={<OverviewPage />} />
          <Route path="/services" element={<ServicesPage />} />
          <Route path="/metrics" element={<MetricsPage />} />
          <Route path="/flow" element={<FlowPage />} />
          <Route path="/performance" element={<PerformancePage />} />
          <Route path="/traces" element={<TracesPage />} />
          <Route path="/traces/:traceID" element={<TraceDetailPage />} />
          <Route path="/logs" element={<LogsPage />} />
          <Route path="/settings" element={<SettingsPage />} />
          <Route path="/topology" element={<TopologyPage />} />
          <Route path="/alerts" element={<AlertsPage />} />
          <Route path="/incidents" element={<OperationsPage />} />
          <Route path="/incidents/:incidentID" element={<IncidentPage />} />
          <Route path="/issues" element={<IssuesPage />} />
          <Route path="/issues/:issueID" element={<IssuePage />} />
          <Route path="*" element={<Navigate replace to="/overview" />} />
        </Routes>
      </Suspense>
    </ErrorBoundary>
  );
});
