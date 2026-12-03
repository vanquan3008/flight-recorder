import { afterEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { App } from "../../app/app";

afterEach(() => {
  cleanup();
  localStorage.clear();
  sessionStorage.clear();
  window.history.replaceState(null, "", "/");
  vi.unstubAllGlobals();
});

it("lists services RED metrics and loads dependencies when inspecting a service", async () => {
  localStorage.setItem("tracepilot-signed-in", "1");
  window.history.pushState(null, "", "/services?range=1h");
  const fetchMock = vi.fn().mockImplementation((input: string) => {
    const url = new URL(input, "http://localhost");
    if (url.pathname === "/api/v1/services") {
      return new Response(JSON.stringify({
        data: [
          { name: "checkout", trace_count: 100, request_count: 150, error_count: 12, error_rate: 0.08, average_latency_nanos: 120e6 },
          { name: "catalog", trace_count: 50, request_count: 80, error_count: 0, error_rate: 0, average_latency_nanos: 35e6 },
        ],
      }), { status: 200 });
    }
    if (url.pathname === "/api/v1/services/checkout/dependencies") {
      return new Response(JSON.stringify({
        service: "checkout",
        dependencies: [{ service_name: "payments", call_count: 140 }],
      }), { status: 200 });
    }
    return new Response(JSON.stringify({ data: [] }), { status: 200 });
  });
  vi.stubGlobal("fetch", fetchMock);
  render(<App />);

  expect(await screen.findByRole("heading", { name: "Service catalog" })).toBeTruthy();
  expect(await screen.findByText("checkout")).toBeTruthy();
  expect(screen.getByText("catalog")).toBeTruthy();

  fireEvent.click(screen.getAllByRole("button", { name: "Inspect" })[0]);
  await waitFor(() => expect(screen.getByText("payments")).toBeTruthy());
  expect(screen.getByText("140 calls")).toBeTruthy();
});

