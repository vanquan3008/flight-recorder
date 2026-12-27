import { QuickJump } from "./quick-jump";
import { useIsFetching, useQuery, useQueryClient } from "@tanstack/react-query";
import { GitBranch, Menu, X } from "lucide-react";
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { NavLink, useLocation, useNavigate, useSearchParams } from "react-router-dom";
import { api, APIError, LiveAlertsProvider, onSessionRefreshed, onUnauthorized, refreshAccess, sessionCredential, setAccessToken, setProjectContext } from "../../shared/api";
import { ChangePasswordGate, NoProject, TwoStepGate } from "../access/access-gates";
import { AppRoutes } from "../routes";
import { AuthContext, projectStorageKey, type ProjectDetail, type SessionView, signedInHint } from "../../shared/session";
import { ThemeToggle } from "./theme";
import { Sidebar } from "./sidebar";
import { SessionControls } from "./session-controls";
import { MobileTabBar } from "./mobile-tab-bar";
import { ScopeChip } from "../scope/scope-sheet";
import { ErrorState, useIsMobile } from "../../shared/ui";

/** A thin line under the top bar while a page asks for data. Live tail polls on its own and does not count. */
function FetchProgress() {
  const busy = useIsFetching({ predicate: ({ queryKey }) => queryKey[0] !== "live-logs" }) > 0;
  return <div className="fetch-progress" data-busy={busy} aria-hidden="true" />;
}

function BrandIcon() {
  return <div className="brand-icon relative flex items-center justify-center w-[34px] h-[34px] rounded-[11px] bg-gradient-to-tr from-blue-700 via-blue-600 to-sky-400 ring-1 ring-white/60 ring-inset shadow-sm overflow-hidden shrink-0 group-hover:scale-105 active:scale-95 transition-transform duration-200">
    <div className="absolute inset-x-0 top-0 h-1/2 bg-gradient-to-b from-white/40 to-transparent pointer-events-none" />
    <svg className="w-[18px] h-[18px] text-white relative z-10 drop-shadow-sm" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round">
      <path d="M17.8 19.2 16 11l3.5-3.5C21 6 21.5 4 21 3c-1-.5-3 0-4.5 1.5L13 8 4.8 6.2c-.5-.1-.9.1-1.1.5l-.3.5c-.2.5-.1 1 .3 1.3L9 12l-2 3H4l-1 1 3 2 2 3 1-1v-3l3-2 3.5 5.3c.3.4.8.5 1.3.3l.5-.3c.4-.2.6-.6.5-1.1z" />
    </svg>
  </div>;
}

// Keep access token in memory only (shared/api), never in React state.
const withoutToken = (view: SessionView): SessionView => ({ ...view, access_token: undefined });

export function AppShell() {
  const queryClient = useQueryClient();
  const [menuOpen, setMenuOpen] = useState(false);
  const [collapsed, setCollapsed] = useState(() => localStorage.getItem("tracepilot-sidebar-collapsed") === "true");
  // Set by the toggle, so the slide does not play when the page first opens.
  const [sidebarMotion, setSidebarMotion] = useState("");
  const location = useLocation();
  const mobile = useIsMobile();
  const navigate = useNavigate();
  const [params, setParams] = useSearchParams();
  // On reload, try trading the refresh cookie when signedInHint is set.
  const [session, setSession] = useState<SessionView | null>(null);
  const [expiresAt, setExpiresAt] = useState<number>(0);
  const [booting, setBooting] = useState(() => localStorage.getItem(signedInHint) === "1");
  const [projectID, setProjectID] = useState(() => localStorage.getItem(projectStorageKey) || "");
  // Prevent an in-flight refresh from signing back in after logout.
  const ended = useRef(false);

  const clearSession = useCallback(() => {
    ended.current = true;
    setAccessToken("");
    queryClient.clear();
    localStorage.removeItem(signedInHint);
    setSession(null);
  }, [queryClient]);

  const adopt = useCallback((view: SessionView) => {
    if (ended.current) return;
    if (view.access_token) setAccessToken(view.access_token);
    if (view.expires_at) setExpiresAt(Date.parse(view.expires_at));
    localStorage.setItem(signedInHint, "1");
    setSession(withoutToken(view));
  }, []);

  // Register auth listeners once; adopt and clearSession are stable callbacks.
  useEffect(() => {
    onSessionRefreshed(adopt);
    onUnauthorized(clearSession);
    return () => {
      onSessionRefreshed(undefined);
      onUnauthorized(undefined);
    };
  }, [adopt, clearSession]);

  useEffect(() => {
    if (!booting) return;
    let cancelled = false;
    void refreshAccess().then((view) => {
      if (cancelled) return;
      if (!view) localStorage.removeItem(signedInHint);
      setBooting(false);
    });
    return () => { cancelled = true; };
  }, [booting]);

  // Refresh 60s before expiry (clamped to browser setTimeout limit).
  useEffect(() => {
    if (!session || !expiresAt) return;
    const wait = Math.min(Math.max(5_000, expiresAt - Date.now() - 60_000), 20 * 60_000);
    const timer = window.setTimeout(() => void refreshAccess().then((view) => { if (!view) clearSession(); }), wait);
    return () => window.clearTimeout(timer);
  }, [session, expiresAt, clearSession]);

  const requestedProject = params.get("project");
  const current = session ? session.memberships.find(({ project }) => project.id === (requestedProject || projectID) || project.slug === requestedProject)
    ?? (requestedProject ? undefined : session.memberships[0]) : undefined;
  const unknownProject = Boolean(session && requestedProject && !current);
  const environmentStorageKey = `tracepilot-environment:${current?.project.id ?? ""}`;
  const environment = params.get("environment") ?? localStorage.getItem(environmentStorageKey) ?? "";
  const scopeKey = `${current?.project.id ?? ""}:${environment}`;
  const previousScope = useRef(scopeKey);

  // Keep module-level request context in sync with the active project. A layout effect, not a passive one:
  // pages below start their queries in passive effects, which run before this component's own, so they
  // would send their first requests without the project.
  useLayoutEffect(() => {
    setProjectContext({ project: current?.project.id ?? "", environment });
    if (previousScope.current !== scopeKey) queryClient.clear();
    previousScope.current = scopeKey;
  }, [current?.project.id, environment, scopeKey, queryClient]);

  useEffect(() => {
    if (!current) return;
    localStorage.setItem(projectStorageKey, current.project.id);
    localStorage.setItem(environmentStorageKey, environment);
    // Router navigations commit as transitions, so right after `navigate()` this render can still hold the
    // previous location. `setParams` would then rewrite the URL from that stale path and query (sign-in would
    // end on "/?project=…" instead of "/overview"; a just-picked time range would be dropped). Wait for the
    // router to catch up with the browser URL; `location.pathname` and `location.search` re-run this effect.
    if (location.pathname !== window.location.pathname || location.search !== window.location.search) return;
    const next = new URLSearchParams(params);
    next.set("project", current.project.id);
    if (environment) next.set("environment", environment); else next.delete("environment");
    if (next.toString() !== params.toString()) setParams(next, { replace: true, state: location.state });
  }, [current, environment, environmentStorageKey, location.pathname, location.search, location.state, params, setParams]);

  const credential = session ? sessionCredential : "";
  // Either gate leaves the account only its own sign-in settings, so the rest of the console waits behind both.
  const twoStepRequired = Boolean(session?.mfa_setup_required) && !session?.user.must_change_password;
  // Once up, the gate stays until the person says the recovery codes are stored: the session reloads in the
  // background as soon as two-step sign-in is on, and would otherwise close the gate over codes shown only once.
  const [twoStepHeld, setTwoStepHeld] = useState(false);
  if (twoStepHeld !== (Boolean(session) && (twoStepRequired || twoStepHeld))) setTwoStepHeld(!twoStepHeld);
  const mustSetUpTwoStep = twoStepRequired || (Boolean(session) && twoStepHeld);
  const mustChangePassword = Boolean(session?.user.must_change_password) || mustSetUpTwoStep;
  const needsProject = Boolean(session) && !current && !unknownProject;
  const connection = useQuery({
    queryKey: ["connection", credential, scopeKey],
    enabled: Boolean(credential) && !mustChangePassword && !needsProject && !unknownProject,
    retry: (count, error) => !(error instanceof APIError && error.status < 500) && count < 2,
    // The project read checks the token, project access and environment like any scoped call, but reads
    // only cached identity rows, never telemetry: listing traces here scanned spans on every page load.
    queryFn: ({ signal }) => api<ProjectDetail>(`/api/v1/projects/${encodeURIComponent(current?.project.id ?? "")}`, credential, { signal }),
  });

  useEffect(() => setMenuOpen(false), [location.pathname]);
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => event.key === "Escape" && setMenuOpen(false);
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, []);

  const signIn = useCallback((view: SessionView) => {
    queryClient.clear();
    ended.current = false;
    adopt(view);
    navigate("/overview");
  }, [queryClient, adopt, navigate]);

  const signOut = useCallback(() => {
    // The server ends the refresh session and clears its cookie; a failed request still ends this browser's view of it.
    void api<void>("/api/v1/auth/logout", "", { method: "POST" }).catch(() => undefined).finally(clearSession);
  }, [clearSession]);

  const reloadSession = useCallback(async () => {
    const view = await api<SessionView>("/api/v1/auth/me", credential);
    setSession(withoutToken(view));
  }, [credential]);

  const switchProject = useCallback((id: string) => {
    queryClient.clear();
    localStorage.setItem(projectStorageKey, id);
    setProjectID(id);
    const next = new URLSearchParams();
    for (const key of ["range", "from", "to"]) if (params.has(key)) next.set(key, params.get(key)!);
    next.set("project", id);
    const savedEnvironment = localStorage.getItem(`tracepilot-environment:${id}`);
    if (savedEnvironment) next.set("environment", savedEnvironment);
    navigate(`/overview?${next}`);
  }, [queryClient, params, navigate]);

  const switchEnvironment = (value: string) => {
    localStorage.setItem(environmentStorageKey, value);
    const detailRoot = /^\/(traces|incidents|issues)\/[^/]+/.exec(location.pathname)?.[1];
    if (detailRoot) {
      const next = new URLSearchParams();
      for (const key of ["range", "from", "to", "project"]) if (params.has(key)) next.set(key, params.get(key)!);
      if (value) next.set("environment", value);
      navigate(`/${detailRoot}?${next}`);
      return;
    }
    const next = new URLSearchParams(params);
    next.delete("cursor");
    if (value) next.set("environment", value); else next.delete("environment");
    setParams(next);
  };

  const toggleCollapsed = useCallback(() => {
    const next = !collapsed;
    localStorage.setItem("tracepilot-sidebar-collapsed", String(next));
    setCollapsed(next);
    setSidebarMotion(next ? "sidebar-collapsing" : "sidebar-expanding");
  }, [collapsed]);

  const isAuthenticated = Boolean(session);
  const showSidebar = isAuthenticated || location.pathname === "/flow";
  // Phones swap the sidebar for a bottom bar once someone is signed in and able to move between sections.
  const tabBar = mobile && isAuthenticated && !mustChangePassword;

  // A session the server no longer accepts (refresh failed, signed out elsewhere, account disabled) ends here.
  useEffect(() => {
    if (session && connection.error instanceof APIError && connection.error.status === 401) clearSession();
  }, [session, connection.error, clearSession]);

  const status = !isAuthenticated ? "Signed out" : (mustChangePassword || needsProject) ? "Signed in" : connection.isPending ? "Checking API" : connection.isSuccess ? "Connected" : "Connection failed";
  const statusDotBg = !isAuthenticated ? "bg-slate-400" : connection.isSuccess ? "bg-emerald-500 shadow-[0_0_8px_rgba(16,185,129,0.7)]" : connection.isError ? "bg-rose-500" : "bg-amber-500 animate-pulse";

  // One object while nothing in it changes: every page reads it, and must not render again when only the shell does.
  const auth = useMemo(() => ({ credential, isAuthenticated, signIn, session: session ? { user: session.user, memberships: session.memberships, restricted: mustChangePassword, project: current, environment, role: session.user.platform_admin ? "owner" as const : current?.role, switchProject, refresh: reloadSession, adopt, signOut } : undefined }),
    [credential, isAuthenticated, signIn, session, current, environment, switchProject, reloadSession, adopt, signOut, mustChangePassword]);
  const liveEnabled = Boolean(credential) && !mustChangePassword && !needsProject && !unknownProject && connection.isSuccess;
  if (booting) return <div className="app-shell relative flex h-screen items-center justify-center" role="status"><span className="loading-label inline-flex items-center gap-2 text-xs font-semibold text-muted [&_svg]:text-accent">Restoring your session…</span></div>;

  return <AuthContext.Provider value={auth}>
    <LiveAlertsProvider enabled={liveEnabled} credential={credential} scopeKey={scopeKey}>
    <div className="app-shell relative flex flex-col h-dvh max-h-dvh overflow-hidden">
      <a className="fixed -top-24 left-4 z-100 rounded-lg border-2 border-accent bg-surface-solid px-3 py-2 text-text! focus:top-2" href="#content">Skip to content</a>

      {/* Keep project controls available while the content scrolls. */}
      <header className="topbar relative z-30 flex min-h-16 shrink-0 items-center justify-between gap-3 border-b border-line bg-surface-header px-5 max-md:min-h-14 max-md:gap-2 max-md:px-3 pt-[env(safe-area-inset-top)]">
        <div className="topbar-title flex shrink-0 items-center gap-2 sm:gap-4">
          {showSidebar && !mobile && <button className="mobile-menu flex size-8 shrink-0 items-center justify-center rounded-full text-muted hover:bg-glass-hover min-[901px]:hidden" onClick={() => setMenuOpen((open) => !open)} aria-label="Toggle navigation" aria-expanded={menuOpen}>{menuOpen ? <X size={16} /> : <Menu size={16} />}</button>}
          <NavLink className="brand group flex items-center gap-2.5 text-slate-950 dark:text-white font-semibold text-[15px] tracking-tight no-underline whitespace-nowrap" to="/overview" aria-label="TracePilot overview">
            <BrandIcon />
            <span className={`text-slate-950 dark:text-white font-semibold tracking-tight ${mobile && session ? "max-[389px]:sr-only" : ""}`}>TracePilot</span>
          </NavLink>
          {session && !mustChangePassword && !needsProject && !unknownProject && <QuickJump />}
        </div>
        <div className={`topbar-actions flex min-w-0 items-center gap-3 [&>.theme-toggle]:shrink-0 ${mobile ? "flex-1 justify-end gap-2" : ""}`}>
          {mobile && session ? <ScopeChip environment={environment} onEnvironment={switchEnvironment} dot={statusDotBg} /> : <>
            <ThemeToggle />
            {session ? <SessionControls status={status} dot={statusDotBg} environment={environment} onEnvironment={switchEnvironment} />
              : <NavLink to="/flow" aria-label="Architecture" className="inline-flex items-center gap-1.5 text-xs font-bold text-slate-700 dark:text-sky-300 hover:text-slate-950 dark:hover:text-white px-3.5 py-1.5 rounded-full backdrop-blur-2xl bg-white/70 dark:bg-white/5 border border-white/80 dark:border-white/10 shadow-xs active:scale-95 transition-all no-underline max-md:size-9 max-md:justify-center max-md:p-0"><GitBranch size={13} /><span className="max-md:sr-only">Architecture</span></NavLink>}
          </>}
        </div>
        {isAuthenticated && <FetchProgress />}
      </header>
      <main className={`flex-1 min-h-0 overflow-hidden w-full relative z-10 ${showSidebar ? `grid gap-0 max-[900px]:grid-cols-1 ${sidebarMotion} ${collapsed ? "grid-cols-[56px_minmax(0,1fr)] sidebar-collapsed" : "grid-cols-[208px_minmax(0,1fr)]"}` : "flex flex-col"}`}>
        {showSidebar && !mobile && <Sidebar open={menuOpen} collapsed={collapsed} onToggle={toggleCollapsed} />}
        <section id="content" tabIndex={-1} className={`w-full h-full min-w-0 flex flex-col ${showSidebar ? "overflow-y-auto overflow-x-hidden p-3 md:p-5" : "overflow-hidden items-center justify-center"} ${tabBar ? "pb-[calc(64px+env(safe-area-inset-bottom))]" : ""}`}>
          <div key={scopeKey} className="page-flow flex-1 flex flex-col min-h-0 w-full [&>*]:shrink-0">
            {mustSetUpTwoStep ? <TwoStepGate onDone={() => setTwoStepHeld(false)} /> : mustChangePassword ? <ChangePasswordGate onChanged={adopt} /> : unknownProject ? <ErrorState error={new APIError(403, "Choose a project you have access to.")} /> : needsProject ? <NoProject /> : <AppRoutes isAuthenticated={isAuthenticated} />}
          </div>
        </section>
      </main>
      {tabBar && <MobileTabBar status={status} dot={statusDotBg} />}
    </div>
    </LiveAlertsProvider>
  </AuthContext.Provider>;
}
