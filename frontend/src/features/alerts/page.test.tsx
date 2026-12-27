import { afterEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { App } from "../../app/app";
import { type AlertRule, describe as inWords, ruleStatus } from "./model";

const respond = (data: unknown, status = 200) => status === 204 ? new Response(null, { status }) : new Response(JSON.stringify(data), { status });
const project = { id: "01900000-0000-7000-8000-0000000000a1", slug: "alpha", name: "Alpha", created_at: "2026-01-01T00:00:00Z" };
const session = { user: { id: "u2", email: "user@example.com", display_name: "A User", platform_admin: false, must_change_password: false, created_at: "2026-01-01T00:00:00Z" }, access_token: "test-access-token", expires_at: "2099-01-01T00:00:00Z" };
const rule: AlertRule = {
  id: "01900000-0000-7000-8000-0000000000aa", name: "Checkout errors", service: "checkout", metric: "error_rate", threshold: 5, window_minutes: 5, for_minutes: 2,
  min_requests: 20, severity: "CRITICAL", enabled: true, evaluated_at: "2026-12-24T10:00:00Z", created_at: "2026-12-01T00:00:00Z", updated_at: "2026-12-01T00:00:00Z",
  alerts: [{ service: "checkout", status: "firing", since: "2026-12-24T09:40:00Z", value: 7.25, evaluated_at: "2026-12-24T10:00:00Z", incident_id: "incident-1" }],
};
const preview = {
  from: "2026-12-23T10:00:00Z", to: "2026-12-24T10:00:00Z", services: 1, firings: 1,
  details: [{ service: "checkout", judged: 1400, skipped: 41, peak: 9, firings: [{ from: "2026-12-23T12:00:00Z", to: "2026-12-23T12:30:00Z", peak: 9 }], series: [{ at: "2026-12-23T10:00:00Z", value: 1 }, { at: "2026-12-23T12:00:00Z", value: 9 }, { at: "2026-12-23T14:00:00Z", value: null }] }],
};

type Call = { method: string; path: string; body: unknown };

function open(rules: AlertRule[], role: "owner" | "user" = "owner", answer?: (call: Call) => Response | undefined) {
  localStorage.setItem("tracepilot-signed-in", "1");
  window.location.hash = "#/alerts";
  const calls: Call[] = [];
  vi.stubGlobal("fetch", vi.fn().mockImplementation((input: string, init?: RequestInit) => {
    const path = new URL(input, "http://localhost").pathname;
    if (path === "/api/v1/auth/refresh") return Promise.resolve(respond({ ...session, memberships: [{ project, role }] }));
    if (path === `/api/v1/projects/${project.id}`) return Promise.resolve(respond({ project, role, environments: [] }));
    if (!path.startsWith("/api/v1/alert-rules")) return Promise.resolve(respond({ data: [] }));
    const call = { method: init?.method ?? "GET", path: path.replace("/api/v1/alert-rules", ""), body: init?.body ? JSON.parse(String(init.body)) : undefined };
    if (call.method !== "GET") calls.push(call);
    return Promise.resolve(answer?.(call) ?? respond(call.path === "/preview" ? preview : call.method === "GET" ? { data: rules } : rule));
  }));
  render(<App />);
  return calls;
}

afterEach(() => { cleanup(); sessionStorage.clear(); window.location.hash = ""; vi.unstubAllGlobals(); });

it("shows a firing rule with its value and incident", async () => {
  open([rule]);
  expect(await screen.findByRole("heading", { name: "Checkout errors" })).toBeTruthy();
  expect(screen.getByText("checkout · Error rate above 5% over 5 minutes, for 2 minutes")).toBeTruthy();
  const breaching = screen.getByRole("list", { name: "Services breaching Checkout errors" });
  expect(within(breaching).getByText("7.25%")).toBeTruthy();
  expect(within(breaching).getByRole("link", { name: /Open incident/ }).getAttribute("href")).toContain("/incidents/incident-1");
  expect(screen.getByText("1 rule · 1 firing")).toBeTruthy();
});

it("lets a plain user read rules but not change them", async () => {
  open([rule], "user");
  expect(await screen.findByRole("heading", { name: "Checkout errors" })).toBeTruthy();
  for (const name of [/New rule/, /^Edit/, /^Delete/, /^Turn off/]) expect(screen.queryByRole("button", { name })).toBeNull();
});

it("creates a rule from a previewed definition and names it", async () => {
  const calls = open([]);
  fireEvent.click(await screen.findByRole("button", { name: "New rule" }));
  fireEvent.change(screen.getByLabelText(/^Service/), { target: { value: " checkout " } });
  fireEvent.change(screen.getByLabelText(/^Fires above/), { target: { value: "2.5" } });
  expect((screen.getByLabelText(/^Name/) as HTMLInputElement).value).toBe("High error rate: checkout");
  expect(await screen.findByText("1 time")).toBeTruthy();
  await waitFor(() => expect(calls.filter((call) => call.path === "/preview").at(-1)?.body).toMatchObject({ threshold: 2.5, metric: "error_rate" }));
  fireEvent.click(screen.getByRole("button", { name: "Create rule" }));
  await waitFor(() => expect(calls.find((call) => call.path === "" && call.method === "POST")?.body).toEqual({
    name: "High error rate: checkout", service: "checkout", metric: "error_rate", threshold: 2.5, window_minutes: 5, for_minutes: 0, min_requests: 20, severity: "ERROR",
  }));
  await waitFor(() => expect(screen.queryByRole("button", { name: "Create rule" })).toBeNull());
});

it("asks for a service before watching for silence", async () => {
  const calls = open([]);
  fireEvent.click(await screen.findByRole("button", { name: "New rule" }));
  fireEvent.click(screen.getByRole("radio", { name: /No data/ }));
  expect(screen.queryByLabelText(/^Fires above/)).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "Create rule" }));
  expect((await screen.findByRole("alert")).textContent).toContain("Choose the service");
  expect(calls.some((call) => call.path === "")).toBe(false);
});

it("keeps the form open and shows why a rule was refused", async () => {
  open([], "owner", (call) => call.method === "POST" && call.path === "" ? respond({ error: { code: "ALERT_RULE_NAME_EXISTS", message: "an alert rule with this name already exists in this environment" } }, 409) : undefined);
  fireEvent.click(await screen.findByRole("button", { name: "New rule" }));
  fireEvent.click(screen.getByRole("button", { name: "Create rule" }));
  expect((await screen.findByRole("alert")).textContent).toContain("already exists");
  expect(screen.getByRole("button", { name: "Create rule" })).toBeTruthy();
});

it("snoozes, turns off and deletes a rule", async () => {
  const calls = open([rule], "owner", (call) => call.method === "DELETE" ? respond(null, 204) : undefined);
  fireEvent.change(await screen.findByLabelText("Snooze Checkout errors"), { target: { value: "480" } });
  await waitFor(() => expect(calls).toContainEqual({ method: "POST", path: `/${rule.id}/snooze`, body: { minutes: 480 } }));
  fireEvent.click(screen.getByRole("button", { name: "Turn off Checkout errors" }));
  await waitFor(() => expect(calls.find((call) => call.method === "PUT")?.body).toMatchObject({ name: "Checkout errors", enabled: false }));
  fireEvent.click(screen.getByRole("button", { name: "Delete Checkout errors" }));
  fireEvent.click(screen.getByRole("button", { name: "Confirm delete" }));
  await waitFor(() => expect(calls.some((call) => call.method === "DELETE" && call.path === `/${rule.id}`)).toBe(true));
});

it("puts a rule in words and derives its status", () => {
  const now = Date.parse("2026-12-24T10:00:00Z");
  expect(inWords({ ...rule, metric: "latency_p95", threshold: 1500, for_minutes: 0, window_minutes: 60 })).toBe("p95 latency above 1.5 s over 1 hour");
  expect(inWords({ ...rule, metric: "no_data", window_minutes: 10 })).toBe("Sends no spans or logs for 10 minutes");
  expect(ruleStatus(rule, now)).toBe("firing");
  expect(ruleStatus({ ...rule, snoozed_until: "2026-12-24T11:00:00Z" }, now)).toBe("snoozed");
  expect(ruleStatus({ ...rule, snoozed_until: "2026-12-24T09:00:00Z", alerts: [] }, now)).toBe("ok");
  expect(ruleStatus({ ...rule, enabled: false }, now)).toBe("off");
  expect(ruleStatus({ ...rule, alerts: [], evaluated_at: undefined }, now)).toBe("waiting");
});
