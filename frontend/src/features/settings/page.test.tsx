import { afterEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { App } from "../../app/app";

const respond = (data: unknown, status = 200) => new Response(JSON.stringify(data), { status });
const existing = { id: "01900000-0000-7000-8000-0000000000aa", name: "checkout-ingest", created_at: "2026-10-01T00:00:00Z", expires_at: "2099-10-01T00:00:00Z" };
const project = { id: "01900000-0000-7000-8000-0000000000a1", slug: "alpha", name: "Alpha", created_at: "2026-01-01T00:00:00Z" };
const retention = { retention_days: null, retention_hours: 0, default_age_seconds: 604800, max_days: 106751 };
const session = { user: { id: "u2", email: "user@example.com", display_name: "A User", platform_admin: false, must_change_password: false, created_at: "2026-01-01T00:00:00Z" }, access_token: "test-access-token", expires_at: "2099-01-01T00:00:00Z" };

afterEach(() => { cleanup(); sessionStorage.clear(); window.location.hash = ""; vi.unstubAllGlobals(); });

function open(hash: string, handler: (path: string, init?: RequestInit) => Response) {
  localStorage.setItem("tracepilot-signed-in", "1");
  window.location.hash = hash;
  const fetch = vi.fn().mockImplementation((input: string, init?: RequestInit) => {
    const path = new URL(input, "http://localhost").pathname;
    return path === "/api/v1/traces" ? respond({ data: [] }) : handler(path, init);
  });
  vi.stubGlobal("fetch", fetch);
  render(<App />);
  return fetch;
}

it("shows a plain user only their projects, with no way into owner settings", async () => {
  localStorage.setItem("tracepilot-signed-in", "1");
  window.location.hash = "#/settings?tab=tokens";
  vi.stubGlobal("fetch", vi.fn().mockImplementation((input: string) => {
    const path = new URL(input, "http://localhost").pathname;
    if (path === "/api/v1/auth/refresh") return respond({ ...session, memberships: [{ project, role: "user" }] });
    if (path === `/api/v1/projects/${project.id}`) return respond({ project, role: "user", environments: [] });
    if (path.endsWith("/retention")) return respond(retention);
    return respond({ data: [] });
  }));
  render(<App />);
  expect(await screen.findByRole("button", { name: "Projects" })).toBeTruthy();
  for (const owner of ["Ingest tokens", "Webhooks", "Members", "Audit", "Accounts", "Platform audit"]) expect(screen.queryByRole("button", { name: owner })).toBeNull();
  expect(screen.getByRole("heading", { name: "Your projects" })).toBeTruthy();
  expect(await screen.findByText("System default (7 days)")).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Save retention" })).toBeNull();
});

it("shows a policy of days and hours to a plain user", async () => {
  open("#/settings?tab=projects", (path) => {
    if (path === "/api/v1/auth/refresh") return respond({ ...session, memberships: [{ project, role: "user" }] });
    if (path.endsWith("/retention")) return respond({ ...retention, retention_days: 1, retention_hours: 6 });
    if (path === `/api/v1/projects/${project.id}`) return respond({ project, role: "user", environments: [] });
    return respond({ data: [] });
  });
  expect(await screen.findByText("1 day 6 hours")).toBeTruthy();
});

it("sets project retention, confirms a decrease and restores the default", async () => {
  const updates: Array<{ retention_days: number | null; retention_hours?: number }> = [];
  open("#/settings?tab=projects", (path, init) => {
    if (path === "/api/v1/auth/refresh") return respond({ ...session, memberships: [{ project, role: "owner" }] });
    if (path.endsWith("/retention")) {
      if (init?.method === "PUT") updates.push(JSON.parse(String(init.body)));
      return respond({ ...retention, ...updates.at(-1) });
    }
    if (path === `/api/v1/projects/${project.id}`) return respond({ project, role: "owner", environments: [] });
    return respond({ data: [] });
  });
  fireEvent.change(await screen.findByLabelText("Retention policy"), { target: { value: "custom" } });
  expect((screen.getByLabelText("Retention days") as HTMLInputElement).value).toBe("7");
  fireEvent.change(screen.getByLabelText("Retention days"), { target: { value: "0" } });
  fireEvent.click(screen.getByRole("button", { name: "Save retention" }));
  expect(screen.getByRole("alert").textContent).toBe("Keep data for at least 1 hour.");
  fireEvent.change(screen.getByLabelText("Retention days"), { target: { value: "3" } });
  fireEvent.change(screen.getByLabelText("Retention hours"), { target: { value: "12" } });
  expect(screen.queryByRole("alert")).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "Save retention" }));
  expect(updates).toEqual([]);
  fireEvent.click(screen.getByRole("button", { name: "Confirm shorter retention" }));
  expect(await screen.findByText("Retention saved.")).toBeTruthy();
  expect(updates).toEqual([{ retention_days: 3, retention_hours: 12 }]);
  expect((screen.getByLabelText("Retention hours") as HTMLInputElement).value).toBe("12");
  fireEvent.change(screen.getByLabelText("Retention policy"), { target: { value: "system" } });
  fireEvent.click(screen.getByRole("button", { name: "Save retention" }));
  await waitFor(() => expect(updates.slice(1)).toEqual([{ retention_days: null }]));
});

it("creates an ingest token, shows its secret once and refreshes the list", async () => {
  let created = false;
  const fetch = open("#/settings?tab=tokens", (path, init) => {
    if (path.endsWith("/ingest-tokens") && init?.method === "POST") {
      created = true;
      return respond({ token: { ...existing, id: "new", name: "billing" }, jwt: "eyJ.secret.value" }, 201);
    }
    return respond({ data: created ? [existing, { ...existing, id: "new", name: "billing" }] : [existing] });
  });
  fireEvent.change(await screen.findByLabelText("Name"), { target: { value: "billing" } });
  fireEvent.click(screen.getByRole("button", { name: "Create token" }));
  expect(await screen.findByText("eyJ.secret.value")).toBeTruthy();
  expect(screen.getByText(/shown only once/)).toBeTruthy();
  expect(screen.getByText(/OTEL_EXPORTER_OTLP_HEADERS/)).toBeTruthy();
  const post = fetch.mock.calls.find(([path, init]) => String(path).endsWith("/ingest-tokens") && init?.method === "POST")!;
  expect(JSON.parse(post[1].body)).toEqual({ name: "billing" });
  expect(new Headers(post[1].headers).get("Authorization")).toBe("Bearer test-access-token");
  expect(await screen.findByText("billing", { selector: "td" })).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "I have stored it" }));
  expect(screen.queryByText("eyJ.secret.value")).toBeNull();
});

it("requires confirmation before revoking an ingest token and reports a failed mutation", async () => {
  const fetch = open("#/settings?tab=tokens", (_path, init) => init?.method === "DELETE" ? respond({ error: { message: "ingest token not found" } }, 404) : respond({ data: [existing] }));
  fireEvent.click(await screen.findByRole("button", { name: "Revoke checkout-ingest" }));
  expect(fetch.mock.calls.some(([, init]) => init?.method === "DELETE")).toBe(false);
  fireEvent.click(screen.getByRole("button", { name: "Confirm revoke" }));
  expect(await screen.findByText("ingest token not found")).toBeTruthy();
  expect(fetch.mock.calls.filter(([, init]) => init?.method === "DELETE")).toHaveLength(1);
});

it("explains when webhook notifications are not enabled", async () => {
  open("#/settings?tab=webhooks", () => respond({ error: { message: "webhook notifications are not enabled" } }, 501));
  expect(await screen.findByText(/not enabled on this server/)).toBeTruthy();
});

it("lists webhook delivery history on demand", async () => {
  const hook = { id: "01900000-0000-7000-8000-0000000000bb", name: "on-call", url: "https://hooks.example.com/x", events: ["incident.opened"], enabled: true, created_at: "2026-10-01T00:00:00Z", updated_at: "2026-10-01T00:00:00Z" };
  open("#/settings?tab=webhooks", (path) => path.endsWith("/deliveries")
    ? respond({ data: [{ id: "d1", webhook_id: hook.id, event_type: "incident.opened", status: "FAILED", attempt: 2, max_attempts: 5, http_status: 502, last_error: "bad gateway", next_attempt_at: "2026-10-01T00:05:00Z", created_at: "2026-10-01T00:00:00Z" }] })
    : respond({ data: [hook] }));
  fireEvent.click(await screen.findByRole("button", { name: "Deliveries" }));
  expect(await screen.findByText("bad gateway")).toBeTruthy();
  await waitFor(() => expect(screen.getByText("2/5")).toBeTruthy());
});

it("sends a webhook probe and filters delivery history by status", async () => {
  const hook = { id: "01900000-0000-7000-8000-0000000000bb", name: "on-call", url: "https://hooks.example.com/x", events: ["incident.opened"], enabled: true, created_at: "2026-10-01T00:00:00Z", updated_at: "2026-10-01T00:00:00Z" };
  const queries: string[] = [];
  localStorage.setItem("tracepilot-signed-in", "1");
  window.location.hash = "#/settings?tab=webhooks";
  const fetch = vi.fn().mockImplementation((input: string, init?: RequestInit) => {
    const url = new URL(input, "http://localhost");
    if (url.pathname.endsWith("/test") && init?.method === "POST") {
      return respond({ webhook_id: hook.id, delivery_id: "probe-1", succeeded: true, http_status: 204, duration_ms: 19 });
    }
    if (url.pathname.endsWith("/deliveries")) {
      queries.push(url.search);
      return respond({ data: [] });
    }
    return respond({ data: [hook] });
  });
  vi.stubGlobal("fetch", fetch);
  render(<App />);
  fireEvent.click(await screen.findByRole("button", { name: "Send test to on-call" }));
  expect(await screen.findByText(/HTTP 204/)).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "Deliveries" }));
  fireEvent.change(await screen.findByLabelText("Filter deliveries by status"), { target: { value: "failed" } });
  await waitFor(() => expect(queries.some((q) => q.includes("status=failed"))).toBe(true));
});

it("lets a user leave a project after confirming", async () => {
  localStorage.setItem("tracepilot-signed-in", "1");
  window.location.hash = "#/settings";
  const fetch = vi.fn().mockImplementation((input: string, init?: RequestInit) => {
    const path = new URL(input, "http://localhost").pathname;
    if (path === "/api/v1/auth/refresh") return respond({ ...session, memberships: [{ project, role: "user" }] });
    if (init?.method === "DELETE") return new Response(null, { status: 204 });
    if (path === "/api/v1/auth/me") return respond({ user: session.user, memberships: [] });
    if (path === `/api/v1/projects/${project.id}`) return respond({ project, role: "user", environments: [] });
    if (path.endsWith("/retention")) return respond(retention);
    return respond({ data: [] });
  });
  vi.stubGlobal("fetch", fetch);
  render(<App />);
  fireEvent.click(await screen.findByRole("button", { name: "Leave Alpha" }));
  expect(fetch.mock.calls.some(([, init]) => init?.method === "DELETE")).toBe(false);
  fireEvent.click(screen.getByRole("button", { name: "Confirm leave" }));
  await waitFor(() => expect(fetch.mock.calls.some(([path, init]) => String(path) === `/api/v1/projects/${project.id}/members/u2` && init?.method === "DELETE")).toBe(true));
});

it("shows where an audited change came from and what it changed", async () => {
  const event = {
    id: "a1", actor_user_id: "01900000-0000-7000-8000-0000000000c1", action: "webhook.updated", target_type: "webhook",
    target_id: "01900000-0000-7000-8000-0000000000bb", created_at: "2026-10-01T00:00:00Z",
    detail: { changes: { enabled: { from: true, to: false } } },
    request_id: "req-42", client_ip: "203.0.113.7", user_agent: "console/1.0",
  };
  open("#/settings?tab=audit", (path) => respond({ data: path === "/api/v1/audit-events" ? [event] : [] }));
  expect(await screen.findByText("Webhook updated")).toBeTruthy();
  expect(screen.getByText("203.0.113.7").getAttribute("title")).toBe("console/1.0 · request req-42");
  expect(screen.getByText('changes={"enabled":{"from":true,"to":false}}')).toBeTruthy();
});

it("shows the super administrator the changes that belong to no project", async () => {
  const admin = { ...session, user: { ...session.user, platform_admin: true }, memberships: [{ project, role: "owner" }] };
  const event = {
    id: "p1", actor_user_id: "01900000-0000-7000-8000-0000000000c1", action: "user.created", target_type: "user",
    target_id: "01900000-0000-7000-8000-0000000000c2", created_at: "2026-10-01T00:00:00Z", detail: { email: "new@example.com" },
    request_id: "req-7", client_ip: "198.51.100.4", user_agent: "console/1.0",
  };
  const fetch = open("#/settings?tab=platform-audit", (path) => path === "/api/v1/auth/refresh"
    ? respond(admin)
    : respond({ data: path === "/api/v1/platform/audit-events" ? [event] : [] }));
  expect(await screen.findByText("Account created")).toBeTruthy();
  expect(screen.getByText("Platform audit log")).toBeTruthy();
  expect(screen.getByText("198.51.100.4").getAttribute("title")).toBe("console/1.0 · request req-7");
  const requested = fetch.mock.calls.map(([input]) => new URL(String(input), "http://localhost"));
  expect(requested.some((url) => url.pathname === "/api/v1/platform/audit-events" && url.searchParams.get("limit") === "50")).toBe(true);
});

it("rotates an ingest token with an overlap and marks the old value as retiring", async () => {
  const old = { ...existing, last_used_at: "2026-10-02T00:00:00Z" };
  let rotated = false;
  const fetch = open("#/settings?tab=tokens", (path, init) => {
    if (path.endsWith("/rotate")) { rotated = true; return respond({ token: { ...existing, id: "t2" }, jwt: "new.jwt.value" }, 201); }
    if (path.endsWith("/ingest-tokens")) return respond({ data: rotated ? [{ ...existing, id: "t2" }, { ...old, replaced_by: "t2" }] : [old] });
    return init ? respond({ data: [] }) : respond({});
  });
  fireEvent.click(await screen.findByRole("button", { name: "Rotate checkout-ingest" }));
  fireEvent.change(screen.getByLabelText("Old value stops"), { target: { value: "72" } });
  fireEvent.click(screen.getByRole("button", { name: "Create new value" }));
  expect(await screen.findByText("new.jwt.value")).toBeTruthy();
  expect(await screen.findByText("RETIRING")).toBeTruthy();
  expect(screen.getAllByRole("button", { name: "Rotate checkout-ingest" })).toHaveLength(1);
  expect(screen.getByText("Never")).toBeTruthy();
  const [path, init] = fetch.mock.calls.find(([url]) => String(url).endsWith("/rotate"))!;
  expect(String(path)).toContain(`/ingest-tokens/${existing.id}/rotate`);
  expect(JSON.parse(String(init!.body))).toEqual({ overlap_hours: 72 });
});

it("sends a finished webhook delivery again, but not one still on its way", async () => {
  const hook = { id: "h1", name: "pager", url: "https://example.com/hook", events: ["incident.opened"], enabled: true, created_at: "2026-10-01T00:00:00Z", updated_at: "2026-10-01T00:00:00Z" };
  const delivery = { webhook_id: "h1", event_type: "incident.opened", attempt: 3, max_attempts: 3, next_attempt_at: "2026-10-01T00:00:00Z", created_at: "2026-10-01T00:00:00Z" };
  const fetch = open("#/settings?tab=webhooks", (path) => {
    if (path.endsWith("/redeliver")) return respond({ error: { code: "DELIVERY_ACTIVE", message: "This delivery is already on its way" } }, 409);
    if (path.endsWith("/deliveries")) return respond({ data: [{ ...delivery, id: "d1", status: "failed" }, { ...delivery, id: "d2", status: "pending" }] });
    return respond({ data: path === "/api/v1/webhooks" ? [hook] : [] });
  });
  fireEvent.click(await screen.findByRole("button", { name: "Deliveries" }));
  const again = await screen.findAllByText("Send again");
  expect(again).toHaveLength(1);
  fireEvent.click(again[0]);
  expect(await screen.findByText("This delivery is already on its way")).toBeTruthy();
  expect(fetch.mock.calls.some(([url, init]) => String(url).endsWith("/webhooks/h1/deliveries/d1/redeliver") && init?.method === "POST")).toBe(true);
});

it("filters the audit log by action, day and person", async () => {
  const event = { id: "e1", actor_user_id: "01900000-0000-7000-8000-0000000000bb", action: "logs.exported", target_type: "export", target_id: "logs", detail: { format: "csv" }, created_at: "2026-10-01T00:00:00Z" };
  const fetch = open("#/settings?tab=audit", (path) => respond({ data: path === "/api/v1/audit-events" ? [event] : [] }));
  const last = () => new URL(String(fetch.mock.calls.filter(([url]) => String(url).startsWith("/api/v1/audit-events")).at(-1)![0]), "http://localhost").searchParams;
  fireEvent.click(await screen.findByRole("button", { name: "user 01900000" }));
  await waitFor(() => expect(last().get("actor")).toBe(event.actor_user_id));
  fireEvent.change(screen.getByLabelText("Action"), { target: { value: "ingest_token." } });
  fireEvent.change(screen.getByLabelText("From day"), { target: { value: "2026-10-01" } });
  fireEvent.click(screen.getByRole("button", { name: "Apply" }));
  await waitFor(() => expect(last().get("action")).toBe("ingest_token."));
  expect(last().get("from")).toBe(new Date("2026-10-01T00:00:00").toISOString());
  expect(last().get("actor")).toBe(event.actor_user_id);
  fireEvent.click(screen.getByRole("button", { name: "Clear" }));
  // The unfiltered trail is cached, so clearing shows it without another request.
  await waitFor(() => expect(screen.queryByRole("button", { name: "Clear" })).toBeNull());
  expect((screen.getByLabelText("From day") as HTMLInputElement).value).toBe("");
});

it("sets up two-step sign-in and shows the recovery codes once", async () => {
  let enabled = false;
  const fetch = open("#/settings?tab=security", (path, init) => {
    const body = init?.body ? JSON.parse(String(init.body)) : {};
    if (path === "/api/v1/auth/refresh" || path === "/api/v1/auth/me") return respond({ ...session, user: { ...session.user, mfa_enabled: enabled }, memberships: [{ project, role: "user" }] });
    if (path === "/api/v1/auth/mfa/setup") return body.password === " right-password " ? respond({ secret: "JBSWY3DPEHPK3PXP", otpauth_url: "otpauth://totp/TracePilot:user?secret=JBSWY3DPEHPK3PXP" }) : respond({ error: { code: "INVALID_CREDENTIALS", message: "current password is incorrect" } }, 401);
    if (path === "/api/v1/auth/mfa/enable") { enabled = true; return respond({ recovery_codes: ["aaaaa-bbbbb", "ccccc-ddddd"] }); }
    if (path === `/api/v1/projects/${project.id}`) return respond({ project, role: "user", environments: [] });
    return respond({ data: [] });
  });
  expect(await screen.findByText("OFF")).toBeTruthy();
  fireEvent.change(screen.getByLabelText("Confirm your password to start"), { target: { value: "wrong" } });
  fireEvent.click(screen.getByRole("button", { name: "Set up two-step sign-in" }));
  expect(await screen.findByText("current password is incorrect")).toBeTruthy();
  // A password is sent as typed, spaces included; a code loses the space the app shows in it.
  fireEvent.change(screen.getByLabelText("Confirm your password to start"), { target: { value: " right-password " } });
  fireEvent.click(screen.getByRole("button", { name: "Set up two-step sign-in" }));
  expect(await screen.findByText("JBSW Y3DP EHPK 3PXP")).toBeTruthy();
  fireEvent.change(screen.getByLabelText(/Enter the 6-digit code/), { target: { value: "123 456" } });
  fireEvent.click(screen.getByRole("button", { name: "Turn on" }));
  expect(await screen.findByText("aaaaa-bbbbb")).toBeTruthy();
  expect(screen.queryByText("JBSW Y3DP EHPK 3PXP")).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "I have stored them" }));
  expect(await screen.findByRole("button", { name: "Turn off two-step sign-in" })).toBeTruthy();
  expect(screen.queryByText("aaaaa-bbbbb")).toBeNull();
  expect(JSON.parse(String(fetch.mock.calls.find(([url]) => String(url).endsWith("/mfa/enable"))![1]!.body))).toEqual({ code: "123456" });
});

it("lets the administrator reset two-step sign-in for someone who lost their phone", async () => {
  const other = { ...session.user, id: "01900000-0000-7000-8000-0000000000c1", email: "lan@example.com", display_name: "Lan", mfa_enabled: true };
  const fetch = open("#/settings?tab=accounts", (path) => {
    if (path === "/api/v1/auth/refresh") return respond({ ...session, user: { ...session.user, platform_admin: true }, memberships: [{ project, role: "owner" }] });
    if (path === "/api/v1/users") return respond({ data: [{ ...session.user, platform_admin: true }, other] });
    if (path.endsWith("/mfa")) return new Response(null, { status: 204 });
    return respond({ data: [] });
  });
  expect(await screen.findByText("2-STEP")).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "Reset two-step sign-in of lan@example.com" }));
  await waitFor(() => expect(fetch.mock.calls.some(([url, init]) => String(url).endsWith(`/users/${other.id}/mfa`) && init?.method === "DELETE")).toBe(true));
});
