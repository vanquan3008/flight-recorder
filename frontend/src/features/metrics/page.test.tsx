import { afterEach, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import { App } from "../../app/app";

afterEach(() => {
  cleanup();
  localStorage.clear();
  sessionStorage.clear();
  window.history.replaceState(null, "", "/");
  vi.unstubAllGlobals();
});

it("queries metric points, renders chart, and links exemplars to traces", async () => {
  localStorage.setItem("tracepilot-signed-in", "1");
  window.history.pushState(null, "", "/metrics?range=1h");
  const fetchMock = vi.fn().mockImplementation((input: string) => {
    const url = new URL(input, "http://localhost");
    if (url.pathname === "/api/v1/metrics/query") {
      return new Response(JSON.stringify({
        data: [
          {
            id: "m1",
            name: "http.server.duration",
            unit: "ms",
            type: "histogram",
            service: "checkout",
            occurred_at: "2026-10-01T00:10:00Z",
            value: 245,
            attributes: { method: "POST" },
            exemplars: [{ occurred_at: "2026-10-01T00:10:00Z", value: 245, trace_id: "0123456789abcdef0123456789abcdef" }],
          },
          {
            id: "m2",
            name: "http.server.duration",
            unit: "ms",
            type: "histogram",
            service: "checkout",
            occurred_at: "2026-10-01T00:11:00Z",
            value: 190,
            attributes: { method: "POST" },
            exemplars: [],
          },
        ],
      }), { status: 200 });
    }
    return new Response(JSON.stringify({ data: [] }), { status: 200 });
  });
  vi.stubGlobal("fetch", fetchMock);
  render(<App />);

  expect(await screen.findByRole("heading", { name: "Metrics explorer" })).toBeTruthy();
  expect(await screen.findByRole("img", { name: "Metric time series for http.server.duration" })).toBeTruthy();
  expect(screen.getByText("Linked exemplars (1)")).toBeTruthy();
  expect(screen.getByRole("link", { name: "Trace ↗" }).getAttribute("href")).toBe("/traces/0123456789abcdef0123456789abcdef");
});
