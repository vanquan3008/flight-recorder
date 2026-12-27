import { describe, expect, it } from "vitest";
import { fireEvent, renderHook } from "@testing-library/react";
import { useVirtualList } from "./use-virtual-list";

describe("useVirtualList", () => {
  it("bounds the first render of a 5000-span trace before measurements are available", () => {
    const { result } = renderHook(() => useVirtualList({ count: 5000, rowHeight: 56, containerRef: { current: null } }));
    expect(result.current.isVirtualized).toBe(true);
    expect(result.current.virtualItems.length).toBeLessThan(100);
    expect(result.current.totalHeight).toBe(280000);
  });
  it("skips pixel-only changes and jumps to a deep row without rendering the full trace", () => {
    const containerRef = { current: document.createElement("div") };
    const { result } = renderHook(() => useVirtualList({ count: 5000, rowHeight: 56, containerRef }));
    const initial = result.current.virtualItems;
    fireEvent.scroll(containerRef.current, { target: { scrollTop: 40 } });
    expect(result.current.virtualItems).toBe(initial);
    fireEvent.scroll(containerRef.current, { target: { scrollTop: 56 * 4000 } });
    expect(result.current.virtualItems[0]).toEqual({ index: 3992, top: 3992 * 56 });
    expect(result.current.virtualItems.length).toBeLessThan(40);
  });
  it("returns empty virtual items when count is zero", () => {
    const container = { current: null };
    const { result } = renderHook(() =>
      useVirtualList({
        count: 0,
        rowHeight: 36,
        containerRef: container,
      }),
    );
    expect(result.current.virtualItems).toEqual([]);
    expect(result.current.totalHeight).toBe(0);
  });

  it("renders all items when count is small or unmeasured (JSDOM fallback)", () => {
    const container = { current: document.createElement("div") };
    const { result } = renderHook(() =>
      useVirtualList({
        count: 10,
        rowHeight: 36,
        containerRef: container,
      }),
    );
    expect(result.current.virtualItems.length).toBe(10);
    expect(result.current.totalHeight).toBe(360);
    expect(result.current.virtualItems[0].top).toBe(0);
    expect(result.current.virtualItems[9].top).toBe(9 * 36);
  });
});
