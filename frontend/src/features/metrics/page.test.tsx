import { afterEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { App } from "../../app/app";

afterEach(() => {
  cleanup();
  localStorage.clear();
  sessionStorage.clear();
  window.history.replaceState(null, "", "/");
  vi.unstubAllGlobals();
});

it("keeps distinct label and resource series apart even with the same metric and service", async () => {
  localStorage.setItem("tracepilot-signed-in", "1");
  window.history.pushState(null, "", "/metrics");
  const base = { name: "queue.depth", unit: "1", type: "gauge", service: "worker", occurred_at: "2026-12-13T00:00:00Z", exemplars: [] };
  const points = [
    { ...base, id: "a", series_id: "instance-a", value: 10, attributes: { queue: "orders" } },
    { ...base, id: "b", series_id: "instance-b", value: 20, attributes: { queue: "orders" } },
    { ...base, id: "c", series_id: "other-label", value: 30, attributes: { queue: "refunds" } },
  ];
  vi.stubGlobal("fetch", vi.fn().mockImplementation((input: string) => Promise.resolve(new Response(JSON.stringify({ data: input.includes("/metrics/query") ? points : [] }), { status: 200 }))));
  render(<App />);
  const first = await screen.findByRole("button", { name: "worker queue.depth series instance-a" });
  expect(screen.getByRole("button", { name: "worker queue.depth series instance-b" })).toBeTruthy();
  expect(screen.getByRole("button", { name: "worker queue.depth series other-label" })).toBeTruthy();
  expect(first.getAttribute("aria-pressed")).toBe("true");
  expect(screen.getByText("1 points · 0 exemplars")).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "worker queue.depth series instance-b" }));
  expect(first.getAttribute("aria-pressed")).toBe("false");
  expect(screen.getByText("1 points · 0 exemplars")).toBeTruthy();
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
