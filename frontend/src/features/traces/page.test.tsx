import { afterEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { App } from "../../app/app";

const traceID1 = "0123456789abcdef0123456789abcdef";
const traceID2 = "fedcba9876543210fedcba9876543210";
const respond = (data: unknown, status = 200) => new Response(JSON.stringify(data), { status });

afterEach(() => {
  cleanup();
  sessionStorage.clear();
  window.history.pushState(null, "", "/");
  window.location.hash = "";
  vi.unstubAllGlobals();
});

function open(hash = "#/traces") {
  localStorage.setItem("tracepilot-signed-in", "1");
  const path = hash.startsWith("#") ? hash.slice(1) : hash;
  window.history.pushState(null, "", path);
  window.location.hash = "";

  const fetchMock = vi.fn().mockImplementation((input: string) => {
    const url = new URL(input, "http://localhost");
    if (url.pathname === "/api/v1/traces") {
      const cursor = url.searchParams.get("cursor");
      if (cursor === "cursor-page-2") {
        return respond({
          data: [
            {
              trace_id: traceID2,
              started_at: "2026-10-01T00:05:00Z",
              ended_at: "2026-10-01T00:05:01Z",
              duration_nanos: 5e8,
              root_service: "worker",
              span_count: 1,
              error_count: 0,
            },
          ],
        });
      }
      return respond({
        data: [
          {
            trace_id: traceID1,
            started_at: "2026-10-01T00:10:00Z",
            ended_at: "2026-10-01T00:10:01Z",
            duration_nanos: 1e9,
            root_service: "checkout",
            root_operation: "POST /checkout",
            span_count: 3,
            error_count: 1,
          },
        ],
        next_cursor: "cursor-page-2",
      });
    }
    if (url.pathname === "/api/v1/performance") return respond({ summary: { p95_latency_nanos: 1e8 }, services: [{ service: "checkout", p95_latency_nanos: 4.2e8 }] });
    return respond({ data: [] });
  });

  vi.stubGlobal("fetch", fetchMock);
  render(<App />);
  return fetchMock;
}

it("renders the trace list with pagination controls and handles Next / Prev navigation", async () => {
  open();

  // Page 1 should display trace 1
  expect(await screen.findByText("checkout")).toBeTruthy();
  expect(screen.getByText(traceID1)).toBeTruthy();
  expect(screen.getByText("Page 1 · 1 traces")).toBeTruthy();

  // Prev button should be disabled on page 1
  const prevBtn = screen.getByRole("button", { name: "Previous page" });
  expect(prevBtn).toHaveProperty("disabled", true);

  // Next button should be enabled
  const nextBtn = screen.getByRole("button", { name: "Next page" });
  expect(nextBtn).toHaveProperty("disabled", false);

  // Click Next -> loads page 2
  fireEvent.click(nextBtn);
  expect(await screen.findByText("worker")).toBeTruthy();
  expect(screen.getByText(traceID2)).toBeTruthy();
  expect(screen.getByText("Page 2 · 1 traces")).toBeTruthy();

  // Now Prev button should be enabled
  expect(prevBtn).toHaveProperty("disabled", false);

  // Click Prev -> returns to page 1
  fireEvent.click(prevBtn);
  expect(await screen.findByText("checkout")).toBeTruthy();
  expect(screen.getByText(traceID1)).toBeTruthy();
  expect(screen.getByText("Page 1 · 1 traces")).toBeTruthy();
});

it("supports selecting page size and re-fetches with new limit", async () => {
  const fetchMock = open();
  expect(await screen.findByText("checkout")).toBeTruthy();

  const select = screen.getByLabelText("Rows per page");
  expect((select as HTMLSelectElement).value).toBe("15");

  fireEvent.change(select, { target: { value: "25" } });
  await waitFor(() => {
    const traceCalls = fetchMock.mock.calls
      .map(([p]) => String(p))
      .filter((p) => p.includes("/api/v1/traces"));
    const lastCall = traceCalls[traceCalls.length - 1];
    expect(lastCall).toContain("limit=25");
  });
});

it("shows smart empty state with clear filters button when active filters match nothing", async () => {
  localStorage.setItem("tracepilot-signed-in", "1");
  window.history.pushState(null, "", "/traces?service=unknown-service&status=ERROR");
  window.location.hash = "";

  const fetchMock = vi.fn().mockImplementation(() => respond({ data: [] }));
  vi.stubGlobal("fetch", fetchMock);
  render(<App />);

  expect(await screen.findByText("No traces match those filters.")).toBeTruthy();
  const clearButtons = screen.getAllByRole("button", { name: /Clear/i });
  expect(clearButtons.length).toBeGreaterThan(0);

  // Click clear filters button
  fireEvent.click(clearButtons[0]);
  await waitFor(() => {
    expect(window.location.search).not.toContain("service=unknown-service");
    expect(window.location.search).not.toContain("status=ERROR");
  });
});

const traceRequests = (fetchMock: ReturnType<typeof open>) =>
  fetchMock.mock.calls.map(([path]) => new URL(String(path), "http://localhost")).filter((url) => url.pathname === "/api/v1/traces");

it("shows each trace's root operation and searches by attribute", async () => {
  const fetchMock = open();
  expect(await screen.findByText("POST /checkout")).toBeTruthy();
  fireEvent.change(screen.getByLabelText("Filter by attribute"), { target: { value: "http.route=/checkout" } });
  fireEvent.click(screen.getByRole("button", { name: /Search traces/ }));
  await waitFor(() => expect(traceRequests(fetchMock).at(-1)?.searchParams.getAll("attribute")).toEqual(["http.route=/checkout"]));
  expect(window.location.search).toContain("attribute=http.route%3D%2Fcheckout");
});

it("finds failed traces and traces slower than the window's p95 in one click", async () => {
  const fetchMock = open();
  await screen.findByText("checkout");
  fireEvent.click(screen.getByRole("button", { name: "Failed traces" }));
  await waitFor(() => expect(traceRequests(fetchMock).at(-1)?.searchParams.get("status")).toBe("ERROR"));
  expect((screen.getByLabelText("Filter by status") as HTMLSelectElement).value).toBe("ERROR");

  fireEvent.click(screen.getByRole("button", { name: "Slower than p95" }));
  expect(await screen.findByRole("button", { name: "Slower than 421ms" })).toBeTruthy();
  await waitFor(() => expect(traceRequests(fetchMock).at(-1)?.searchParams.get("minDuration")).toBe("421ms"));
  fireEvent.click(screen.getByRole("button", { name: "Slower than 421ms" }));
  await waitFor(() => expect(window.location.search).not.toContain("minDuration"));
  expect(window.location.search).toContain("status=ERROR");
});
