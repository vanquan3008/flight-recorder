import { QueryClient, QueryClientProvider, useQuery } from "@tanstack/react-query";
import { act, render } from "@testing-library/react";
import { MemoryRouter, useSearchParams } from "react-router-dom";
import { expect, it, vi } from "vitest";
import { AutoRefreshControl } from "./auto-refresh";

it("refreshes the new window once and leaves Live Tail and inactive pages alone", async () => {
  vi.useFakeTimers();
  localStorage.setItem("tracepilot-auto-refresh", "10000");
  const client = new QueryClient();
  const logs = vi.fn(async () => []);
  const live = vi.fn(async () => []);
  const inactive = ["traces", "last-page"];
  client.setQueryData(inactive, []);
  function Console() {
    const [params] = useSearchParams();
    useQuery({ queryKey: ["logs", "/logs?to=" + params.get("to")], queryFn: logs });
    useQuery({ queryKey: ["live-logs"], queryFn: live });
    return <AutoRefreshControl />;
  }
  const view = render(<QueryClientProvider client={client}>
    <MemoryRouter initialEntries={["/logs?range=15m&to=old"]}><Console /></MemoryRouter>
  </QueryClientProvider>);
  try {
    await act(async () => { await vi.advanceTimersByTimeAsync(10_000); });
    expect(logs).toHaveBeenCalledTimes(2);
    expect(live).toHaveBeenCalledTimes(1);
    expect(client.getQueryState(inactive)?.isInvalidated).toBe(false);
  } finally {
    view.unmount();
    client.clear();
    vi.useRealTimers();
  }
});
