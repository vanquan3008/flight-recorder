import { Activity, ArrowUpRight, Search, X } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { useLocation, useNavigate } from "react-router-dom";
import { contextURL, traceURL } from "../../shared/ui/links";
import { navGroups } from "./nav-items";

const sections = navGroups.flatMap(([, items]) => items);

export function QuickJump() {
  const dialog = useRef<HTMLDialogElement>(null);
  const input = useRef<HTMLInputElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const [query, setQuery] = useState("");
  const [index, setIndex] = useState(0);
  const location = useLocation();
  const navigate = useNavigate();
  const term = query.trim().toLowerCase();
  const isTrace = /^[a-f0-9]{32}$/.test(term) && !/^0+$/.test(term);
  const matches = isTrace
    ? [{ label: "Open trace " + term, to: traceURL(term), Icon: Activity }]
    : sections.filter(item => (item.label + " " + item.short).toLowerCase().includes(term));

  function open() {
    setQuery("");
    setIndex(0);
    dialog.current?.showModal();
    input.current?.focus();
    if (list.current) list.current.scrollTop = 0;
  }

  useEffect(() => {
    function shortcut(event: KeyboardEvent) {
      if (event.defaultPrevented || !(event.ctrlKey || event.metaKey) || event.key.toLowerCase() !== "k") return;
      if (document.querySelector('dialog[open], [aria-modal="true"]')) return;
      event.preventDefault();
      open();
    }
    document.addEventListener("keydown", shortcut);
    return () => document.removeEventListener("keydown", shortcut);
  }, []);

  function go(to: string) {
    dialog.current?.close();
    navigate(contextURL(to, location.search, !isTrace));
  }

  return <>
    <button type="button" aria-label="Find page or trace ID" aria-keyshortcuts="Control+k Meta+k"
      title="Find page or trace ID (Ctrl / ⌘ K)" onClick={open}
      className="flex h-9 shrink-0 items-center justify-center gap-2 rounded-lg border border-glass-field-edge bg-surface-sunken px-2 text-xs text-muted hover:border-accent hover:text-text">
      <Search size={16} />
      <span className="max-[1399px]:hidden">Page or trace ID</span>
      <kbd className="ml-2 rounded bg-surface px-1.5 py-0.5 text-[11px] max-[1399px]:hidden">⌘/Ctrl K</kbd>
    </button>
    <dialog ref={dialog} aria-label="Quick navigation"
      className="fixed inset-x-0 top-[12dvh] mx-auto w-[min(92vw,32rem)] rounded-2xl border border-line bg-surface-solid text-text shadow-2xl backdrop:bg-slate-950/55"
      onClick={event => { if (event.target === event.currentTarget) dialog.current?.close(); }}>
      <div className="flex items-center gap-3 border-b border-line px-4 py-3">
        <Search size={18} className="text-accent" />
        <input ref={input} role="combobox" aria-expanded="true" aria-controls="jump-results"
          aria-label="Search pages or paste a trace ID" autoComplete="off"
          aria-activedescendant={matches.length ? "jump-" + index : undefined}
          placeholder="Search pages or paste a trace ID" value={query}
          className="min-w-0 flex-1 bg-transparent py-2 text-base outline-none! sm:text-sm"
          onChange={event => { setQuery(event.target.value); setIndex(0); if (list.current) list.current.scrollTop = 0; }}
          onKeyDown={event => {
            if (!matches.length || event.nativeEvent.isComposing) return;
            if (event.key === "Enter") go(matches[index].to);
            if (event.key !== "ArrowDown" && event.key !== "ArrowUp") return;
            event.preventDefault();
            const next = (index + (event.key === "ArrowDown" ? 1 : -1) + matches.length) % matches.length;
            setIndex(next);
            list.current?.children[next]?.scrollIntoView({ block: "nearest" });
          }} />
        <button type="button" aria-label="Close search" className="rounded-lg p-2 hover:bg-glass-hover" onClick={() => dialog.current?.close()}><X size={17} /></button>
      </div>
      <div ref={list} role="listbox" id="jump-results" aria-label="Destinations" className="max-h-[52dvh] overflow-y-auto p-2">
        {matches.map(({ label, Icon, to }, i) => <button key={to} type="button" tabIndex={-1}
          id={"jump-" + i} role="option" aria-selected={i === index}
          className="flex min-h-11 w-full items-center gap-3 rounded-lg px-3 text-left text-sm hover:bg-glass-hover aria-selected:bg-info-bg aria-selected:text-accent"
          onClick={() => go(to)}>
          <Icon size={17} className="shrink-0" /><span className="break-all">{label}</span>
          {i === index && <ArrowUpRight size={16} className="ml-auto shrink-0" />}
        </button>)}
      </div>
      {!matches.length && <p className="px-5 pb-5 text-sm text-muted" role="status">No matching page. To open a trace, paste its 32-character hexadecimal ID.</p>}
    </dialog>
  </>;
}
