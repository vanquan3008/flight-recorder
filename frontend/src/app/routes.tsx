import { lazy, Suspense } from "react";
import { Navigate, Route, Routes, useLocation } from "react-router-dom";
import { ErrorBoundary } from "../shared/ui";
import { Welcome } from "./access/welcome";

const FlowPage = lazy(() => import("../features/flow/page").then((m) => ({ default: m.FlowPage })));
const IssuePage = lazy(() => import("../features/issues/page").then((m) => ({ default: m.IssuePage })));
const IssuesPage = lazy(() => import("../features/issues/page").then((m) => ({ default: m.IssuesPage })));
const IncidentPage = lazy(() => import("../features/operations/page").then((m) => ({ default: m.IncidentPage })));
const OperationsPage = lazy(() => import("../features/operations/page").then((m) => ({ default: m.OperationsPage })));
const LogsPage = lazy(() => import("../features/logs/page").then((m) => ({ default: m.LogsPage })));
const MetricsPage = lazy(() => import("../features/metrics/page").then((m) => ({ default: m.MetricsPage })));
const OverviewPage = lazy(() => import("../features/overview/page").then((m) => ({ default: m.OverviewPage })));
const PerformancePage = lazy(() => import("../features/performance/page").then((m) => ({ default: m.PerformancePage })));
const ServicesPage = lazy(() => import("../features/services/page").then((m) => ({ default: m.ServicesPage })));
const SettingsPage = lazy(() => import("../features/settings/page").then((m) => ({ default: m.SettingsPage })));
const TopologyPage = lazy(() => import("../features/topology/page").then((m) => ({ default: m.TopologyPage })));
const TraceDetailPage = lazy(() => import("../features/traces/page").then((m) => ({ default: m.TraceDetailPage })));
const TracesPage = lazy(() => import("../features/traces/page").then((m) => ({ default: m.TracesPage })));

function RouteLoading() {
  return (
    <div className="flex items-center justify-center min-h-[40vh] p-8 text-sky-500/70 dark:text-sky-400/70" role="status" aria-label="Loading route">
      <div className="w-7 h-7 rounded-full border-2 border-current border-t-transparent animate-spin" />
    </div>
  );
}

export function AppRoutes({ isAuthenticated }: { isAuthenticated: boolean }) {
  const { pathname } = useLocation();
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
          <Route path="/incidents" element={<OperationsPage />} />
          <Route path="/incidents/:incidentID" element={<IncidentPage />} />
          <Route path="/issues" element={<IssuesPage />} />
          <Route path="/issues/:issueID" element={<IssuePage />} />
          <Route path="*" element={<Navigate replace to="/overview" />} />
        </Routes>
      </Suspense>
    </ErrorBoundary>
  );
}
