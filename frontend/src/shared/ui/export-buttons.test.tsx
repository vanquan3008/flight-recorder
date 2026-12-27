import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { countRows } from "../api/download";
import { ExportButtons } from "./export-buttons";

afterEach(() => { cleanup(); vi.unstubAllGlobals(); vi.restoreAllMocks(); });

function show(answer: () => Response | Promise<Response>) {
  const fetch = vi.fn().mockImplementation(async () => answer());
  vi.stubGlobal("fetch", fetch);
  const saved: string[] = [];
  Object.assign(URL, { createObjectURL: () => "blob:export", revokeObjectURL: () => undefined });
  vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (this: HTMLAnchorElement) { saved.push(this.download); });
  render(<QueryClientProvider client={new QueryClient()}><ExportButtons path="/api/v1/logs/export?limit=50&attr=a%3D1&attr=b%3D2" name="logs" credential="session" /></QueryClientProvider>);
  return { fetch, saved };
}

it("asks for every row, not the page size of the list", async () => {
  const { fetch, saved } = show(() => new Response('created,body\n1,"two\nlines, ""quoted"""\n2,x\n'));
  fireEvent.click(screen.getByRole("button", { name: "Export logs as CSV" }));
  expect(await screen.findByText("Saved 2 rows.")).toBeTruthy();
  const query = new URL(String(fetch.mock.calls[0][0]), "http://localhost").searchParams;
  expect(query.getAll("limit")).toEqual(["50000"]);
  expect(query.get("format")).toBe("csv");
  expect(query.getAll("attr")).toEqual(["a=1", "b=2"]);
  expect(saved[0]).toMatch(/^logs-.*\.csv$/);
});

it("says when the limit cut the export short", async () => {
  show(() => new Response("{}\n".repeat(50_000)));
  fireEvent.click(screen.getByRole("button", { name: "Export logs as NDJSON" }));
  expect(await screen.findByText(/Saved the newest 50,000 rows, the limit/)).toBeTruthy();
});

it("saves nothing when the download breaks off", async () => {
  const { saved } = show(() => new Response(new ReadableStream({ pull(controller) { controller.error(new TypeError("network error")); } })));
  fireEvent.click(screen.getByRole("button", { name: "Export logs as CSV" }));
  expect(await screen.findByText(/Export failed/)).toBeTruthy();
  expect(saved).toEqual([]);
});

it("counts records rather than lines", () => {
  const bytes = (text: string) => new TextEncoder().encode(text);
  expect(countRows(bytes('a,b\n"x\ny",1\n'), true)).toBe(1);
  expect(countRows(bytes('{"a":"\\""}\n{}\n'), false)).toBe(2);
  expect(countRows(bytes(""), true)).toBe(0);
});

it("ends the download when the page is left", async () => {
  let signal: AbortSignal | undefined;
  vi.stubGlobal("fetch", vi.fn().mockImplementation((_url: string, init?: RequestInit) => { signal = init?.signal ?? undefined; return new Promise(() => undefined); }));
  const view = render(<QueryClientProvider client={new QueryClient()}><ExportButtons path="/api/v1/logs/export" name="logs" credential="session" /></QueryClientProvider>);
  fireEvent.click(screen.getByRole("button", { name: "Export logs as CSV" }));
  await vi.waitFor(() => expect(signal).toBeDefined());
  view.unmount();
  expect(signal?.aborted).toBe(true);
});
