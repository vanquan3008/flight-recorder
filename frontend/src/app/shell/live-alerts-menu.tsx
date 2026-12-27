import { Bell, CheckCheck, Radio, Trash2 } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { Link, useLocation } from "react-router-dom";
import { useLiveAlerts } from "../../shared/api";
import { formatTime, popoverMotion, usePresence } from "../../shared/ui";
import { contextURL } from "../../shared/ui/links";

export function LiveAlertsMenu() {
  const { alerts, unreadCount, connected, markAllRead, clearAlerts } = useLiveAlerts();
  const [open, setOpen] = useState(false);
  const { mounted, closing } = usePresence(open);
  const location = useLocation();
  const rootRef = useRef<HTMLDivElement>(null);

  useEffect(() => setOpen(false), [location.pathname]);

  useEffect(() => {
    if (!open) return;
    const onPointerDown = (event: MouseEvent) => {
      if (rootRef.current && !rootRef.current.contains(event.target as Node)) setOpen(false);
    };
    window.addEventListener("mousedown", onPointerDown);
    return () => window.removeEventListener("mousedown", onPointerDown);
  }, [open]);

  const toggle = () => {
    setOpen((prev) => {
      const next = !prev;
      if (next) markAllRead();
      return next;
    });
  };

  return (
    <div ref={rootRef} className="relative shrink-0">
      <button
        type="button"
        onClick={toggle}
        aria-label={unreadCount > 0 ? `Live alerts (${unreadCount} unread)` : "Live alerts"}
        aria-expanded={open}
        title={connected ? "Live incident stream connected" : "Live incident stream reconnecting"}
        className="relative inline-flex h-[34px] items-center gap-1.5 rounded-full border border-line bg-glass-field px-2.5 text-xs font-semibold text-text transition-colors hover:bg-hover"
      >
        <Bell size={14} className={unreadCount > 0 ? "text-rose-500" : connected ? "text-emerald-500" : "text-slate-400"} aria-hidden="true" />
        {unreadCount > 0 && (
          <span className="inline-flex min-w-4 items-center justify-center rounded-full motion-safe:animate-pop-in bg-rose-500 px-1 py-px font-mono text-[10px] font-bold leading-none text-white">
            {unreadCount}
          </span>
        )}
      </button>

      {mounted && (
        <div {...closing} className={`${popoverMotion(closing)} origin-top-right absolute right-0 top-full z-50 mt-2 w-80 overflow-hidden rounded-2xl border border-glass-edge bg-surface-solid shadow-xl`}>
          <div className="flex items-center justify-between border-b border-glass-divider px-3.5 py-2.5">
            <div className="flex items-center gap-2">
              <Radio size={13} className={connected ? "text-emerald-500" : "text-amber-500"} aria-hidden="true" />
              <strong className="text-xs font-semibold text-text">Live failure signals</strong>
            </div>
            <div className="flex items-center gap-2">
              {unreadCount > 0 && (
                <button type="button" onClick={markAllRead} className="inline-flex items-center gap-1 text-[11px] font-medium text-muted hover:text-text cursor-pointer">
                  <CheckCheck size={12} /> Read
                </button>
              )}
              {alerts.length > 0 && (
                <button type="button" onClick={clearAlerts} className="inline-flex items-center gap-1 text-[11px] font-medium text-muted hover:text-danger-fg cursor-pointer">
                  <Trash2 size={12} /> Clear
                </button>
              )}
            </div>
          </div>

          {alerts.length === 0 ? (
            <p className="m-0 px-3.5 py-5 text-center text-xs text-muted">
              No live failure signals received in this session.
            </p>
          ) : (
            <ul className="m-0 max-h-72 list-none divide-y divide-glass-divider overflow-y-auto p-0">
              {alerts.map((alert) => (
                <li key={alert.event_id} className="grid gap-1 px-3.5 py-2.5 text-xs hover:bg-glass-hover">
                  <div className="flex items-center justify-between gap-2">
                    <span className="truncate font-semibold text-text">{alert.service_name}</span>
                    <time className="shrink-0 font-mono text-[10px] text-faint">{formatTime(alert.occurred_at)}</time>
                  </div>
                  <span className="truncate font-medium text-danger-fg">{alert.title || alert.error_type || "Error candidate"}</span>
                  {alert.error_message && <p className="m-0 truncate text-[11px] text-muted">{alert.error_message}</p>}
                  <div className="flex items-center gap-3 pt-0.5 text-[11px] font-semibold">
                    {alert.trace_id && (
                      <Link to={contextURL(`/traces/${alert.trace_id}`, location.search, true)} className="text-accent hover:underline">
                        Open trace →
                      </Link>
                    )}
                    <Link to={contextURL("/incidents", location.search, true)} className="text-muted hover:text-text hover:underline">
                      Incidents
                    </Link>
                  </div>
                </li>
              ))}
            </ul>
          )}
        </div>
      )}
    </div>
  );
}

