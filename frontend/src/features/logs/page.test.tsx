import { afterEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { App } from "../../app/app";

const traceID = "0123456789abcdef0123456789abcdef";
const respond = (data: unknown, status = 200) => new Response(JSON.stringify(data), { status });
const histogram = { interval_seconds: 60, buckets: [{ start: "2026-10-01T00:00:00Z", total: 12, errors: 3, warnings: 2 }, { start: "2026-10-01T00:01:00Z", total: 0, errors: 0, warnings: 0 }] };
const long = "x".repeat(900);
const logs = [
  { event_id: "e1", occurred_at: "2026-10-01T00:00:01Z", service_name: "checkout", severity_text: "ERROR", body: { message: "card declined" }, trace_id: traceID, span_id: "0123456789abcdef", attributes: { "user.id": "42" } },
  { event_id: "e2", occurred_at: "2026-10-01T00:00:00Z", service_name: "worker", severity_text: "INFO", body: long },
];

afterEach(() => { cleanup(); sessionStorage.clear(); window.history.pushState(null, "", "/"); window.location.hash = ""; vi.unstubAllGlobals(); });

function open(hash: string) {
  localStorage.setItem("tracepilot-signed-in", "1");
  const path = hash.startsWith("#") ? hash.slice(1) : hash;
  window.history.pushState(null, "", path);
  window.location.hash = "";
  const fetch = vi.fn().mockImplementation((input: string) => {
    const { pathname } = new URL(input, "http://localhost");
    if (pathname === "/api/v1/logs/histogram") return respond(histogram);
    return respond({ data: pathname === "/api/v1/logs" ? logs : [] });
  });
  vi.stubGlobal("fetch", fetch);
  render(<App />);
  return fetch;
}
const logRequest = (fetch: ReturnType<typeof vi.fn>) => new URL(String(fetch.mock.calls.map(([path]) => path).find((path) => String(path).startsWith("/api/v1/logs?"))), "http://localhost");

it("reads logs on their own inside the selected time window and links correlated logs to traces", async () => {
  const fetch = open("#/logs?range=1h&to=2026-10-01T01%3A00%3A00Z&service=checkout&severity=ERROR");
  expect(await screen.findByText(/card declined/)).toBeTruthy();
  const url = logRequest(fetch);
  expect(url.searchParams.get("from")).toBe("2026-10-01T00:00:00.000Z");
  expect(url.searchParams.get("to")).toBe("2026-10-01T01:00:00.000Z");
  expect(url.searchParams.get("service")).toBe("checkout");
  expect(url.searchParams.get("severity")).toBe("ERROR");
  const traceLink = new URL(screen.getByRole("link", { name: "Open trace" }).getAttribute("href")!, "http://localhost");
  expect(traceLink.pathname).toBe(`/traces/${traceID}`);
  expect(traceLink.searchParams.get("spanId")).toBe("0123456789abcdef");
  await waitFor(() => {
    const scopedLink = new URL(screen.getByRole("link", { name: "Open trace" }).getAttribute("href")!, "http://localhost");
    expect(scopedLink.searchParams.get("project")).toBe("01900000-0000-7000-8000-0000000000a1");
  });
  expect(screen.getByLabelText("Not correlated")).toBeTruthy();
});

it("collapses a very long log body until the operator expands it", async () => {
  open("#/logs");
  const expand = (await screen.findAllByRole("button", { name: "Expand log details" }))[1];
  expect(screen.queryByText(long)).toBeNull();
  fireEvent.click(expand);
  expect(await screen.findByText(long)).toBeTruthy();
  expect(screen.getByRole("button", { name: "Collapse log details" })).toBeTruthy();
});

it("opens a trace's logs without a time bound and keeps the span filter on refresh", async () => {
  const fetch = open(`#/logs?project=01900000-0000-7000-8000-0000000000a1&traceId=${traceID}&spanId=0123456789abcdef`);
  await screen.findByText(/card declined/);
  const url = logRequest(fetch);
  expect(url.searchParams.get("traceId")).toBe(traceID);
  expect(url.searchParams.get("spanId")).toBe("0123456789abcdef");
  expect(url.searchParams.has("from")).toBe(false);
  expect((screen.getByLabelText("Any time") as HTMLInputElement).checked).toBe(true);
  const requests = () => fetch.mock.calls.filter(([path]) => String(path).startsWith("/api/v1/logs?"));
  const before = requests().length;
  fireEvent.click(screen.getByRole("button", { name: "Refresh window" }));
  await waitFor(() => expect(requests()).toHaveLength(before + 1));
  expect(requests().at(-1)?.[0]).toBe(requests().at(0)?.[0]);
});

it("does not send body search until the operator chooses a supported window", async () => {
  const fetch = open("#/logs?from=2026-10-01T00:00:00Z&to=2026-10-09T00:00:00Z&search=timeout");
  expect(await screen.findByText(/Body search needs a time range/)).toBeTruthy();
  expect(fetch.mock.calls.some(([path]) => String(path).startsWith("/api/v1/logs?"))).toBe(false);
  fireEvent.click(screen.getByRole("button", { name: "Use last 7 days" }));
  await screen.findByText(/card declined/);
  const request = logRequest(fetch);
  expect(request.searchParams.get("search")).toBe("timeout");
  expect(Date.parse(request.searchParams.get("to")!) - Date.parse(request.searchParams.get("from")!)).toBe(7 * 24 * 60 * 60_000);
  fireEvent.click(screen.getByRole("button", { name: /Clear filters/ }));
  await waitFor(() => expect(window.location.search).not.toContain("search="));
  expect(window.location.search).toContain("range=7d");
});

it("respects the API limit of ten attribute filters in the toolbar and details", async () => {
  open("#/logs?" + Array.from({ length: 10 }, (_, i) => `attr=k${i}%3Dv`).join("&"));
  await screen.findByText(/card declined/);
  expect(screen.getByLabelText("Add an attribute filter").hasAttribute("disabled")).toBe(true);
  fireEvent.click(screen.getAllByRole("button", { name: "Expand log details" })[0]);
  expect(screen.getByLabelText("Only logs with user.id=42").hasAttribute("disabled")).toBe(true);
  fireEvent.click(screen.getByLabelText("Remove filter k0=v"));
  await waitFor(() => expect(screen.getByLabelText("Add an attribute filter").hasAttribute("disabled")).toBe(false));
});

it("filters by an attribute from a log's details, the toolbar and its chip", async () => {
  const fetch = open("#/logs?service=checkout&attr=host.name%3Dh1");
  await screen.findByText(/card declined/);
  expect(logRequest(fetch).searchParams.getAll("attr")).toEqual(["host.name=h1"]);
  fireEvent.click(screen.getAllByRole("button", { name: "Expand log details" })[0]);
  fireEvent.click(screen.getByRole("button", { name: "Hide logs with user.id=42" }));
  const filters = () => new URLSearchParams(window.location.search).getAll("attr");
  await waitFor(() => expect(filters()).toEqual(["host.name=h1", "user.id!=42"]));
  await waitFor(() => expect(fetch.mock.calls.some(([path]) => String(path).startsWith("/api/v1/logs?") && String(path).includes("user.id%21%3D42"))).toBe(true));
  fireEvent.change(screen.getByLabelText("Add an attribute filter"), { target: { value: "tenant=acme" } });
  fireEvent.click(screen.getByRole("button", { name: "Search logs" }));
  await waitFor(() => expect(filters()).toEqual(["host.name=h1", "user.id!=42", "tenant=acme"]));
  fireEvent.click(screen.getByRole("button", { name: "Remove filter host.name=h1" }));
  await waitFor(() => expect(filters()).toEqual(["user.id!=42", "tenant=acme"]));
  expect(window.location.search).toContain("service=checkout");
  fireEvent.click(screen.getByRole("button", { name: /Clear filters/ }));
  await waitFor(() => expect(filters()).toEqual([]));
});

it("charts the same filters and zooms into a bar", async () => {
  const fetch = open("#/logs?from=2026-10-01T00:00:30Z&to=2026-10-01T00:59:00Z&severity=ERROR");
  const bar = await screen.findByRole("button", { name: /: 12 logs, 3 errors, 2 warnings/ });
  const request = new URL(String(fetch.mock.calls.map(([path]) => path).find((path) => String(path).startsWith("/api/v1/logs/histogram"))), "http://localhost");
  expect(request.searchParams.get("severity")).toBe("ERROR");
  const range = () => { const params = new URLSearchParams(window.location.search); return [params.get("from"), params.get("to")]; };
  fireEvent.click(bar);
  await waitFor(() => expect(range()).toEqual(["2026-10-01T00:00:30.000Z", "2026-10-01T00:00:59.999Z"]));
});

it("keeps the logs readable when the chart fails", async () => {
  const fetch = open("#/logs");
  fetch.mockImplementation((input: string) => String(input).startsWith("/api/v1/logs/histogram") ? respond({ error: { message: "slow" } }, 400) : respond({ data: logs }));
  expect(await screen.findByText(/The log chart is unavailable/)).toBeTruthy();
  expect(await screen.findByText(/card declined/)).toBeTruthy();
});

it("filters by severity from the quick chips and keeps the other filters", async () => {
  const fetch = open("#/logs?service=checkout");
  await screen.findByText(/card declined/);
  fireEvent.click(screen.getByRole("button", { name: "ERROR" }));
  await waitFor(() => expect(window.location.search).toContain("severity=ERROR"));
  expect(window.location.search).toContain("service=checkout");
  expect(screen.getByRole("button", { name: "ERROR" }).getAttribute("aria-pressed")).toBe("true");
  await waitFor(() => expect(fetch.mock.calls.some(([path]) => String(path).includes("severity=ERROR"))).toBe(true));
  fireEvent.click(screen.getByRole("button", { name: "All" }));
  await waitFor(() => expect(window.location.search).not.toContain("severity="));
});

it("toggles live tail streaming mode", async () => {
  open("#/logs");
  const liveBtn = await screen.findByRole("button", { name: /Live tail/ });
  expect(liveBtn.getAttribute("aria-pressed")).toBe("false");
  fireEvent.click(liveBtn);
  expect(liveBtn.getAttribute("aria-pressed")).toBe("true");
});

it("coalesces overflow gaps without cancelling and restarting a request per event", async () => {
  const fetch = open("#/logs");
  fetch.mockImplementation((input: string) => String(input).includes("/api/v1/live/stream")
    ? new Response('data: {"type":"gap"}\n\n'.repeat(100), { headers: { "Content-Type": "text/event-stream" } })
    : respond({ data: logs }));
  fireEvent.click(await screen.findByRole("button", { name: /Live tail/ }));
  await waitFor(() => expect(fetch.mock.calls.filter(([path]) => String(path).includes("/live/stream")).length).toBeGreaterThanOrEqual(2), { timeout: 3000 });
  expect(fetch.mock.calls.filter(([path]) => String(path).startsWith("/api/v1/logs?")).length).toBeLessThanOrEqual(3);
});

it("keeps a fixed historical interval separate from live events", async () => {
  open("#/logs?from=2026-10-01T00:00:00Z&to=2026-10-01T01:00:00Z");
  const live = await screen.findByRole("button", { name: "Live tail" });
  expect(live.hasAttribute("disabled")).toBe(true);
  fireEvent.click(live);
  expect(live.getAttribute("aria-pressed")).toBe("false");
});

it("keeps SSE-only logs when the rolling window advances and clears them on a filter change", async () => {
  const fetch = open("#/logs?range=15m");
  await screen.findByText(/card declined/);
  const event = { ...logs[0], event_id: "pending", occurred_at: new Date().toISOString(), body: "SSE only" };
  const stream = `data: ${JSON.stringify({ type: "log", payload: event })}\n\n`;
  let sent = false;
  const nextEvent = () => {
    const data = sent ? ": heartbeat\n\n" : stream;
    sent = true;
    return new Response(data, { headers: { "Content-Type": "text/event-stream" } });
  };
  fetch.mockImplementation((input: string) => String(input).includes("/live/stream")
    ? nextEvent()
    : respond({ data: logs }));
  fireEvent.click(screen.getByRole("button", { name: "Live tail" }));
  await screen.findByText("SSE only");
  fireEvent.click(screen.getByRole("button", { name: "Refresh window" }));
  await waitFor(() => expect(window.location.search).toContain("to="));
  expect(await screen.findByText("SSE only")).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "ERROR" }));
  await waitFor(() => expect(screen.queryByText("SSE only")).toBeNull());
});

it("drops expired historical rows when following a rolling window", async () => {
  vi.spyOn(Date, "now").mockReturnValue(Date.parse("2026-10-01T00:15:01Z"));
  try {
    open("#/logs?range=15m");
    expect(await screen.findByText("worker")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Live tail" }));
    await waitFor(() => expect(screen.queryByText("worker")).toBeNull());
    expect(screen.getByText(/card declined/)).toBeTruthy();
  } finally {
    vi.restoreAllMocks();
  }
});
