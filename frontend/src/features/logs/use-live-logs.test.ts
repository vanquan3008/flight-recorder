import { renderHook } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import type { LogRecord } from "../../shared/types";
import { useLiveLogBuffer } from "./use-live-logs";

it("coalesces a burst into the latest 100 unique events and cancels pending work on pause", () => {
  let paint: FrameRequestCallback | undefined;
  const cancel = vi.fn();
  vi.stubGlobal("requestAnimationFrame", vi.fn((callback: FrameRequestCallback) => {
    paint = callback;
    return 42;
  }));
  vi.stubGlobal("cancelAnimationFrame", cancel);
  try {
    const flush = vi.fn<(logs: LogRecord[]) => void>();
    const { result, rerender, unmount } = renderHook(({ enabled, key }) => useLiveLogBuffer(enabled, flush, key),
      { initialProps: { enabled: true, key: "checkout" } });
    for (let i = 0; i < 1000; i++) result.current({ event_id: String(i) } as LogRecord);
    result.current({ event_id: "950", body: "updated" } as LogRecord);
    expect(requestAnimationFrame).toHaveBeenCalledTimes(1);
    expect(flush).not.toHaveBeenCalled();
    paint?.(0);
    const [logs] = flush.mock.calls[0];
    expect(logs).toHaveLength(100);
    expect(logs[0]).toMatchObject({ event_id: "950", body: "updated" });
    expect(logs[1].event_id).toBe("999");
    expect(logs.at(-1)?.event_id).toBe("900");
    result.current(logs[0]);
    rerender({ enabled: true, key: "worker" });
    expect(cancel).toHaveBeenCalledTimes(1);
    result.current(logs[1]);
    rerender({ enabled: false, key: "worker" });
    expect(cancel).toHaveBeenCalledTimes(2);
    expect(cancel).toHaveBeenCalledWith(42);
    unmount();
  } finally {
    vi.unstubAllGlobals();
  }
});
