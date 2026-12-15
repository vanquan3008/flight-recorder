import { afterEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { App } from "../../app/app";

const incidentID = "01900000-0000-7000-8000-000000000001";
const record = {
  id: incidentID,
  title: "Checkout failed",
  status: "OPEN",
  severity: "ERROR",
  primary_service: "checkout",
  occurrence_count: 2,
  first_seen_at: "2026-10-01T00:00:00Z",
  last_seen_at: "2026-10-01T00:01:00Z",
};

afterEach(() => {
  cleanup();
  localStorage.clear();
  sessionStorage.clear();
  window.history.replaceState(null, "", "/");
  vi.unstubAllGlobals();
});

it("runs an incident replay and refreshes execution history", async () => {
  localStorage.setItem("tracepilot-signed-in", "1");
  window.history.pushState(null, "", `/incidents/${incidentID}?tab=replay`);
  let replayed = false;
  const fetchMock = vi.fn().mockImplementation((input: string, init?: RequestInit) => {
    const url = new URL(input, "http://localhost");
    if (url.pathname === `/api/v1/incidents/${incidentID}`) return new Response(JSON.stringify(record), { status: 200 });
    if (url.pathname.endsWith("/replays") && init?.method === "POST") {
      expect(new Headers(init.headers).get("Idempotency-Key")).toMatch(/^[a-f0-9-]{36}$/);
      replayed = true;
      return new Response(JSON.stringify({
        id: "ex-1",
        result: {
        target: "https://api.example.com/checkout",
        status: "FAILED",
        http_status: 502,
        duration: 125e6,
        response_bytes: 512,
        body_truncated: false,
        reason: "HTTP 502 from upstream",
        },
      }), { status: 201 });
    }
    if (url.pathname.endsWith("/executions")) {
      return new Response(JSON.stringify({
        data: replayed
          ? [{
              id: "ex-1",
              incident_id: incidentID,
              target: "https://api.example.com/checkout",
              status: "FAILED",
              http_status: 502,
              duration_ns: 125e6,
              comparison: { reason: "HTTP 502 from upstream" },
              created_by: "u1",
              created_at: "2026-10-01T00:02:00Z",
            }]
          : [],
      }), { status: 200 });
    }
    return new Response(JSON.stringify({ data: [] }), { status: 200 });
  });
  vi.stubGlobal("fetch", fetchMock);
  render(<App />);

  expect(await screen.findByRole("button", { name: "Run replay" })).toBeTruthy();
  fireEvent.change(screen.getByLabelText("Replay target URL"), { target: { value: "https://api.example.com/checkout" } });
  fireEvent.click(screen.getByRole("button", { name: "Run replay" }));

  await waitFor(() => expect(screen.getAllByText("HTTP 502 from upstream").length).toBeGreaterThanOrEqual(1));
  expect(screen.getByText("HTTP 502")).toBeTruthy();
});

it.each([false, true])("reuses the replay key after a transient failure (reload %s)", async (reload) => {
  localStorage.setItem("tracepilot-signed-in", "1");
  window.history.pushState(null, "", `/incidents/${incidentID}?tab=replay`);
  const keys: string[] = [];
  vi.stubGlobal("fetch", vi.fn().mockImplementation((input: string, init?: RequestInit) => {
    const url = new URL(input, "http://localhost");
    if (url.pathname === `/api/v1/incidents/${incidentID}`) return new Response(JSON.stringify(record));
    if (url.pathname.endsWith("/replays")) {
      keys.push(new Headers(init?.headers).get("Idempotency-Key") ?? "");
      if (keys.length === 1) return new Response(JSON.stringify({ error: { message: "temporary replay failure" } }), { status: 503 });
      return new Response(JSON.stringify({ id: "ex-1", result: { target: "https://api.example.com/checkout", status: "succeeded", http_status: 200, duration: 1, response_bytes: 0, body_truncated: false } }), { status: 201 });
    }
    return new Response(JSON.stringify({ data: [] }));
  }));
  render(<App />);
  await screen.findByRole("button", { name: "Run replay" });
  fireEvent.change(screen.getByLabelText("Replay target URL"), { target: { value: "https://api.example.com/checkout" } });
  fireEvent.click(screen.getByRole("button", { name: "Run replay" }));
  await screen.findByText("temporary replay failure");
  if (reload) {
    expect(JSON.stringify(sessionStorage)).not.toContain("api.example.com");
    cleanup();
    render(<App />);
    await screen.findByText(/Previous replay outcome is uncertain/);
    fireEvent.change(screen.getByLabelText("Replay target URL"), { target: { value: "https://api.example.com/checkout" } });
  }
  fireEvent.click(screen.getByRole("button", { name: "Run replay" }));
  await screen.findByText("HTTP 200");
  expect(keys).toHaveLength(2);
  expect(keys[0]).toBeTruthy();
  expect(keys[1]).toBe(keys[0]);
});

