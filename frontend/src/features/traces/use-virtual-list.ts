import { useLayoutEffect, useMemo, useState, type RefObject } from "react";

type VirtualListOptions = {
  count: number;
  rowHeight: number;
  containerRef: RefObject<HTMLElement | null>;
  overscan?: number;
};

export function useVirtualList({
  count,
  rowHeight,
  containerRef,
  overscan = 8,
}: VirtualListOptions) {
  const [firstRow, setFirstRow] = useState(0);
  const [viewportHeight, setViewportHeight] = useState(600);
  const isVirtualized = count > 25;

  useLayoutEffect(() => {
    const element = containerRef.current;
    if (!element || !isVirtualized) return;
    // Ignore sub-row scrolling. Overscan covers the partial last row.
    const onScroll = () => setFirstRow(Math.floor(Math.max(0, element.scrollTop) / rowHeight));
    const measure = () => {
      setViewportHeight(element.clientHeight || 600);
      onScroll();
    };
    measure();
    element.addEventListener("scroll", onScroll, { passive: true });
    const observer = typeof ResizeObserver !== "undefined" ? new ResizeObserver(measure) : null;
    observer?.observe(element);
    return () => {
      element.removeEventListener("scroll", onScroll);
      observer?.disconnect();
    };
  }, [containerRef, isVirtualized, rowHeight]);

  const visible = Math.ceil(viewportHeight / rowHeight) + 1;
  const first = Math.min(firstRow, Math.max(0, count - visible + 1));
  const start = isVirtualized ? Math.max(0, first - overscan) : 0;
  const end = isVirtualized ? Math.min(count, first + visible + overscan) : count;
  const virtualItems = useMemo(() => Array.from({ length: end - start }, (_, offset) => {
    const index = start + offset;
    return { index, top: index * rowHeight };
  }), [start, end, rowHeight]);

  return { virtualItems, totalHeight: count * rowHeight, isVirtualized };
}
