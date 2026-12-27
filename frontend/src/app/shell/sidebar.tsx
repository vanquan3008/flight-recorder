import { PanelLeftClose, PanelLeftOpen } from "lucide-react";
import { NavLink, useLocation } from "react-router-dom";
import { useLiveAlerts } from "../../shared/api";
import { ActivePill } from "../../shared/ui";
import { contextURL } from "../../shared/ui/links";
import { navGroups as groups } from "./nav-items";

/** Sidebar on desktop, and a drop-down drawer on tablets. Phones use the bottom bar instead. */
export function Sidebar({ open, collapsed, onToggle }: { open: boolean; collapsed: boolean; onToggle: () => void }) {
  const location = useLocation();
  const { unreadCount } = useLiveAlerts();

  return <nav aria-label="Console sections" className={`z-20 flex h-full max-h-full shrink-0 flex-col min-[901px]:relative gap-4 overflow-y-auto overflow-x-hidden border-r border-line bg-surface py-5 px-2.5 max-[900px]:rounded-xl max-[900px]:shadow-xl max-[900px]:motion-safe:animate-pop-in max-[900px]:fixed max-[900px]:inset-x-3.5 max-[900px]:top-[74px] max-[900px]:z-40 max-[900px]:h-auto max-[900px]:max-h-[calc(100dvh-90px)] max-[900px]:w-auto max-[900px]:overflow-auto max-[900px]:bg-glass-strong max-[620px]:top-[116px] max-[620px]:max-h-[calc(100dvh-128px)] ${open ? "open max-[900px]:flex" : "max-[900px]:hidden"} ${collapsed ? "w-14 collapsed" : "w-52"}`}>
    <ActivePill watch={`${location.pathname}:${collapsed}:${open}`} selector="a[aria-current=page]" className="rounded-lg bg-info-bg" />
    <div className={`flex items-center min-h-[32px] pb-2 border-b border-black/5 dark:border-white/10 ${collapsed ? "justify-center" : "justify-between px-1"}`}>
      {!collapsed && <span className="text-[10.5px] font-semibold tracking-widest text-faint uppercase select-none">Console</span>}
      <button
        type="button"
        className="w-7 h-7 rounded-xl flex items-center justify-center text-muted hover:text-slate-950 dark:hover:text-white hover:bg-white/60 dark:hover:bg-white/10 active:scale-90 transition-all cursor-pointer p-0 shadow-none border-0"
        onClick={onToggle}
        title={collapsed ? "Expand sidebar" : "Collapse sidebar"}
        aria-label={collapsed ? "Expand sidebar" : "Collapse sidebar"}
      >
        {collapsed ? <PanelLeftOpen size={15} /> : <PanelLeftClose size={15} />}
      </button>
    </div>
    {groups.map(([label, links]) => <div className="grid shrink-0 gap-1" key={label}>
      {!collapsed && <small className="px-3 py-1 text-[11px] font-semibold tracking-wider text-faint uppercase">{label}</small>}
      {links.map(({ to, label: name, Icon }) => <NavLink
        to={contextURL(to, location.search, true)}
        key={to}
        title={name}
        end={to === "/overview"}
        className={({ isActive }) => `relative flex items-center gap-2.5 rounded-lg text-[13px] font-semibold no-underline transition-colors ${
          collapsed ? "w-full h-9 justify-center p-0 mx-auto" : "px-3 py-2"
        } ${
          isActive
            ? "text-accent [&>svg]:text-accent"
            : "text-muted hover:bg-glass-hover hover:text-text"
        }`}
      >
        <Icon size={16} className="shrink-0" />
        {!collapsed && <span className="flex-1 truncate">{name}</span>}
        {!collapsed && to === "/incidents" && unreadCount > 0 && (
          <span className="rounded-full bg-rose-500 px-1.5 py-px font-mono text-[10px] font-bold leading-none text-white">
            {unreadCount}
          </span>
        )}
      </NavLink>)}
    </div>)}
  </nav>;
}
