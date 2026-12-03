import { afterEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { DataTable, LoadMore } from "./table";
import { useState } from "react";

afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

it("loads another page only when requested, even when the button is in view", () => {
  vi.stubGlobal("IntersectionObserver", class {
    constructor(private callback: IntersectionObserverCallback) {}
    observe() { this.callback([{ isIntersecting: true } as IntersectionObserverEntry], this as unknown as IntersectionObserver); }
    disconnect() {}
  });
  const load = vi.fn();
  render(<LoadMore hasMore loading={false} onClick={load} />);
  expect(load).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", { name: "Load more" }));
  expect(load).toHaveBeenCalledTimes(1);
});

function Toggle() {
  const [open, setOpen] = useState(false);
  return <button type="button" onClick={() => setOpen(!open)}>{open ? "Show less" : "Show all"}</button>;
}

it("keeps expanded content attached to its log when new live rows arrive", () => {
  const { rerender } = render(<DataTable headers={["Body"]} rowKeys={["first"]} rows={[[<Toggle />]]} />);
  fireEvent.click(screen.getByRole("button", { name: /Show all/ }));
  rerender(<DataTable headers={["Body"]} rowKeys={["second", "first"]} rows={[[<Toggle />], [<Toggle />]]} />);
  const rows = screen.getAllByRole("row");
  expect(within(rows[1]).getByRole("button", { name: /Show all/ })).toBeTruthy();
  expect(within(rows[2]).getByRole("button", { name: "Show less" })).toBeTruthy();
});

it("sorts rows descending then ascending when sortValues are supplied", () => {
  render(<DataTable headers={["Service", "Latency"]} sortValues={[["alpha", 20], ["beta", 100]]} rows={[["alpha", "20ms"], ["beta", "100ms"]]} />);
  fireEvent.click(screen.getByRole("button", { name: "Latency" }));
  let rows = screen.getAllByRole("row");
  expect(rows[1].textContent).toContain("beta");
  fireEvent.click(screen.getByRole("button", { name: "Latency" }));
  rows = screen.getAllByRole("row");
  expect(rows[1].textContent).toContain("alpha");
});
