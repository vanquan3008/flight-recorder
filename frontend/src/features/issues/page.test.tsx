import { afterEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { App } from "../../app/app";

const issue = {
  id: "01900000-0000-7000-8000-0000000000a1",
  fingerprint: "f".repeat(64),
  primary_service: "checkout",
  title: "checkout POST /pay failed",
  error_type: "java.lang.IllegalStateException",
  error_message: "card declined",
  status: "REGRESSED",
  first_seen_at: "2026-10-01T00:00:00Z",
  last_seen_at: "2026-10-02T00:00:00Z",
  regressed_at: "2026-10-02T00:00:00Z",
  occurrence_count: 42,
  first_release: "1.0.0",
  last_release: "1.2.0",
};

const stacktrace = "java.lang.IllegalStateException: card declined\n\tat com.example.pay.PaymentService.charge(PaymentService.java:88)";

afterEach(() => {
  cleanup();
  localStorage.clear();
  sessionStorage.clear();
  window.history.replaceState(null, "", "/");
  vi.unstubAllGlobals();
});

function signIn(path: string) {
  localStorage.setItem("tracepilot-signed-in", "1");
  window.history.pushState(null, "", path);
}

it("lists issues with their release range and filters by status", async () => {
  signIn("/issues");
  const fetchMock = vi.fn().mockImplementation((input: string) => {
    const url = new URL(input, "http://localhost");
    if (url.pathname === "/api/v1/issues") {
      return new Response(JSON.stringify({ data: url.searchParams.get("status") === "IGNORED" ? [] : [issue] }));
    }
    return new Response(JSON.stringify({ data: [] }));
  });
  vi.stubGlobal("fetch", fetchMock);
  render(<App />);

  expect(await screen.findByRole("heading", { name: "Issues" })).toBeTruthy();
  expect(await screen.findByText("java.lang.IllegalStateException")).toBeTruthy();
  expect(screen.getByText("1.0.0 → 1.2.0")).toBeTruthy();

  fireEvent.click(screen.getByRole("tab", { name: "Ignored" }));
  expect(await screen.findByText("No issues match the active filters.")).toBeTruthy();
  expect(fetchMock.mock.calls.some(([input]) => String(input).includes("status=IGNORED"))).toBe(true);
});

it("shows the latest stack trace and resolves the issue", async () => {
  signIn(`/issues/${issue.id}`);
  let current = issue;
  const fetchMock = vi.fn().mockImplementation((input: string, init?: RequestInit) => {
    const url = new URL(input, "http://localhost");
    if (url.pathname === `/api/v1/issues/${issue.id}/latest-event`) {
      return new Response(JSON.stringify({ event_id: "e1", occurred_at: issue.last_seen_at, service_name: "checkout", trace_id: "0102030405060708090a0b0c0d0e0f10", stacktrace }));
    }
    if (url.pathname === `/api/v1/issues/${issue.id}`) {
      if (init?.method === "PATCH") current = { ...issue, status: JSON.parse(String(init.body)).status };
      return new Response(JSON.stringify(current));
    }
    return new Response(JSON.stringify({ data: [] }));
  });
  vi.stubGlobal("fetch", fetchMock);
  render(<App />);

  expect((await screen.findByLabelText("Stack trace")).textContent).toContain("PaymentService.charge");
  expect(screen.getByText(/Regressed .* after it was resolved/)).toBeTruthy();
  expect(screen.getByRole("link", { name: /Open trace/ })).toBeTruthy();

  fireEvent.click(screen.getByRole("button", { name: "Resolve" }));
  await waitFor(() => expect(screen.getByRole("button", { name: "Reopen" })).toBeTruthy());
  const patch = fetchMock.mock.calls.find(([, init]) => init?.method === "PATCH");
  expect(JSON.parse(String(patch?.[1]?.body))).toEqual({ status: "RESOLVED" });
});

it("explains an issue without a retained event", async () => {
  signIn(`/issues/${issue.id}`);
  vi.stubGlobal("fetch", vi.fn().mockImplementation((input: string) => {
    const url = new URL(input, "http://localhost");
    if (url.pathname.endsWith("/latest-event")) {
      return new Response(JSON.stringify({ error: { code: "NOT_FOUND", message: "issue event not found" } }), { status: 404 });
    }
    if (url.pathname === `/api/v1/issues/${issue.id}`) return new Response(JSON.stringify({ ...issue, status: "UNRESOLVED" }));
    return new Response(JSON.stringify({ data: [] }));
  }));
  render(<App />);

  expect(await screen.findByText(/No retained event/)).toBeTruthy();
  expect(screen.getByRole("button", { name: "Ignore" })).toBeTruthy();
});
