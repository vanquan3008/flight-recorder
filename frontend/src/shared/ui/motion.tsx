import { type RefObject, useEffect, useLayoutEffect, useRef, useState } from "react";

const reducedMotion = () => typeof window.matchMedia === "function" && window.matchMedia("(prefers-reduced-motion: reduce)").matches;
/** False in tests and for people who prefer less motion, so what closes is removed at once. */
const canAnimate = () => typeof Element.prototype.animate === "function" && !reducedMotion();

/** Keeps something mounted while its closing animation plays. Spread `closing` onto it so nothing can reach it meanwhile. */
export function usePresence(open: boolean, exitMs = 160) {
  const [lingering, setLingering] = useState(false);
  const wasOpen = useRef(open);
  if (wasOpen.current !== open) {
    wasOpen.current = open;
    setLingering(!open && canAnimate());
  }
  useEffect(() => {
    if (!lingering) return;
    const timer = window.setTimeout(() => setLingering(false), exitMs);
    return () => window.clearTimeout(timer);
  }, [lingering, exitMs]);
  const closing = !open && lingering;
  return { mounted: open || closing, closing: closing ? { inert: true, "aria-hidden": true } as const : undefined };
}

/** The entrance or exit of a menu that hangs from its button. */
export const popoverMotion = (closing: unknown) => closing ? "motion-safe:animate-pop-out" : "motion-safe:animate-pop-in";

type Box = { x: number; y: number; width: number; height: number };

/**
 * The highlight behind the active item of a switch, tab strip or menu. It slides to the next one instead of
 * jumping. Put it first in a `relative` parent and mark the active item; the items need `relative` to sit above it.
 * It takes its new size at once and only its `transform` animates, so moving it never lays the page out again.
 */
export function ActivePill({ watch, selector = "[data-active=true]", className = "rounded-md bg-btn shadow-sm", as: Tag = "span" }: { watch: unknown; selector?: string; className?: string; as?: "span" | "li" }) {
  const ref = useRef<HTMLElement>(null);
  const box = useRef<Box | null>(null);
  useLayoutEffect(() => {
    const pill = ref.current;
    const track = pill?.parentElement;
    if (!pill || !track) return;
    const target = track.querySelector<HTMLElement>(selector);
    const place = (slide: boolean) => {
      const from = box.current;
      const to = target?.offsetWidth ? { x: target.offsetLeft, y: target.offsetTop, width: target.offsetWidth, height: target.offsetHeight } : null;
      if (from && to && from.x === to.x && from.y === to.y && from.width === to.width && from.height === to.height) return;
      box.current = to;
      pill.style.opacity = to ? "1" : "0";
      if (!to) return;
      const end = `translate(${to.x}px, ${to.y}px)`;
      Object.assign(pill.style, { transform: end, width: `${to.width}px`, height: `${to.height}px` });
      if (slide && from && canAnimate()) {
        pill.animate([{ transform: `translate(${from.x}px, ${from.y}px) scale(${from.width / to.width}, ${from.height / to.height})` }, { transform: end }],
          { duration: 240, easing: "cubic-bezier(.16, 1, .3, 1)" });
      }
    };
    place(true);
    if (typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(() => place(false));
    observer.observe(track);
    if (target) observer.observe(target);
    return () => observer.disconnect();
  }, [watch, selector]);
  return <Tag ref={ref as RefObject<HTMLLIElement & HTMLSpanElement | null>} aria-hidden="true" style={{ opacity: 0 }}
    className={`active-pill pointer-events-none absolute top-0 left-0 origin-top-left ${className}`} />;
}

/**
 * Applies a change of theme as one cross-fade, or at once where that is not possible or not wanted. Every
 * element changes colour here, so their own transitions are held back: thousands at a time stall the page.
 */
export function crossfade(apply: () => void) {
  const root = document.documentElement;
  const change = () => {
    root.classList.add("theme-switching");
    apply();
    window.setTimeout(() => root.classList.remove("theme-switching"), 60);
  };
  if (typeof document.startViewTransition !== "function" || document.visibilityState === "hidden" || reducedMotion()) change();
  else document.startViewTransition(change);
}
