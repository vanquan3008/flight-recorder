import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { App } from "../app";

afterEach(() => { cleanup(); sessionStorage.clear(); localStorage.clear(); window.location.hash = ""; vi.unstubAllGlobals(); });

const user = { id: "u1", email: "ann@example.com", display_name: "Ann", platform_admin: true, must_change_password: false, mfa_enabled: false, created_at: "2026-01-01T00:00:00Z" };
const respond = (data: unknown, status = 200) => new Response(JSON.stringify(data), { status });

it("asks for the code only after the password was accepted, then signs in with both", async () => {
  const logins: Array<Record<string, string>> = [];
  vi.stubGlobal("fetch", vi.fn().mockImplementation((input: string, init?: RequestInit) => {
    if (new URL(input, "http://localhost").pathname !== "/api/v1/auth/login") return respond({ data: [] });
    const body = JSON.parse(String(init!.body));
    logins.push(body);
    if (!body.code) return respond({ error: { code: "MFA_REQUIRED", message: "a code from your authenticator app is required" } }, 401);
    if (body.code !== "123456") return respond({ error: { code: "INVALID_MFA_CODE", message: "the code is wrong or was already used" } }, 401);
    return respond({ user: { ...user, mfa_enabled: true }, memberships: [], access_token: "token", expires_at: "2099-01-01T00:00:00Z" });
  }));
  render(<App />);
  expect(screen.queryByLabelText("Code from your authenticator app")).toBeNull();
  fireEvent.change(screen.getByLabelText("Email"), { target: { value: "ann@example.com" } });
  fireEvent.change(screen.getByLabelText("Password"), { target: { value: "a-long-enough-passphrase" } });
  fireEvent.click(screen.getByRole("button", { name: /^Sign in/ }));
  const code = await screen.findByLabelText("Code from your authenticator app");
  expect(screen.queryByRole("alert")).toBeNull();
  await waitFor(() => expect(document.activeElement).toBe(code));
  expect(screen.getByRole("status").textContent).toContain("Password accepted");

  fireEvent.change(code, { target: { value: "000000" } });
  fireEvent.click(screen.getByRole("button", { name: /^Sign in/ }));
  expect(await screen.findByText("the code is wrong or was already used")).toBeTruthy();
  fireEvent.change(code, { target: { value: " 123456 " } });
  fireEvent.click(screen.getByRole("button", { name: /^Sign in/ }));
  expect(await screen.findByRole("button", { name: /Sign out/ })).toBeTruthy();
  expect(logins).toEqual([
    { email: "ann@example.com", password: "a-long-enough-passphrase" },
    { email: "ann@example.com", password: "a-long-enough-passphrase", code: "000000" },
    { email: "ann@example.com", password: "a-long-enough-passphrase", code: "123456" },
  ]);
});

it("holds an account that must turn two-step sign-in on at the setup screen", async () => {
  localStorage.setItem("tracepilot-signed-in", "1");
  window.location.hash = "#/logs";
  let enabled = false;
  const fetch = vi.fn().mockImplementation((input: string) => {
    const path = new URL(input, "http://localhost").pathname;
    if (path === "/api/v1/auth/refresh" || path === "/api/v1/auth/me") return respond({ user: { ...user, mfa_enabled: enabled }, memberships: [], access_token: "token", expires_at: "2099-01-01T00:00:00Z", mfa_setup_required: !enabled });
    if (path === "/api/v1/auth/mfa/setup") return respond({ secret: "JBSWY3DPEHPK3PXP", otpauth_url: "otpauth://totp/x" });
    if (path === "/api/v1/auth/mfa/enable") { enabled = true; return respond({ recovery_codes: ["aaaaa-bbbbb"] }); }
    return respond({ data: [] });
  });
  vi.stubGlobal("fetch", fetch);
  render(<App />);
  expect(await screen.findByText("Your organization requires two-step sign-in. Turn it on to continue.")).toBeTruthy();
  expect(screen.queryByRole("heading", { name: "Log explorer" })).toBeNull();
  expect(fetch.mock.calls.some(([url]) => String(url).includes("/api/v1/logs"))).toBe(false);
  fireEvent.change(screen.getByLabelText("Confirm your password to start"), { target: { value: "a-long-enough-passphrase" } });
  fireEvent.click(screen.getByRole("button", { name: "Set up two-step sign-in" }));
  fireEvent.change(await screen.findByLabelText(/Enter the 6-digit code/), { target: { value: "123456" } });
  fireEvent.click(screen.getByRole("button", { name: "Turn on" }));
  // The session reloads as soon as two-step sign-in is on and the account passes the policy. The codes, shown
  // only once, must stay on screen until the person says they are stored.
  expect(await screen.findByText("aaaaa-bbbbb")).toBeTruthy();
  await waitFor(() => expect(fetch.mock.calls.filter(([url]) => String(url).endsWith("/auth/me")).length).toBeGreaterThan(0));
  await new Promise((resolve) => setTimeout(resolve, 50));
  expect(screen.getByText("aaaaa-bbbbb")).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "I have stored them" }));
  await waitFor(() => expect(screen.queryByText(/requires two-step sign-in/)).toBeNull());
});

it("drops the code step when another address is typed", async () => {
  vi.stubGlobal("fetch", vi.fn().mockImplementation(() => respond({ error: { code: "MFA_REQUIRED", message: "a code is required" } }, 401)));
  render(<App />);
  fireEvent.change(screen.getByLabelText("Email"), { target: { value: "ann@example.com" } });
  fireEvent.change(screen.getByLabelText("Password"), { target: { value: "a-long-enough-passphrase" } });
  fireEvent.click(screen.getByRole("button", { name: /^Sign in/ }));
  await screen.findByLabelText("Code from your authenticator app");
  fireEvent.change(screen.getByLabelText("Email"), { target: { value: "lan@example.com" } });
  expect(screen.queryByLabelText("Code from your authenticator app")).toBeNull();
});
