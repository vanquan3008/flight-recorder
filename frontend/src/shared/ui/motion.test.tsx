import { act, cleanup, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { ActivePill, crossfade, usePresence } from "./motion";

function Menu({ open }: { open: boolean }) {
  const { mounted, closing } = usePresence(open, 150);
  return mounted ? <div role="menu" {...closing}>Items</div> : null;
}

beforeEach(() => { vi.useFakeTimers(); });
afterEach(() => { cleanup(); vi.useRealTimers(); vi.unstubAllGlobals(); Reflect.deleteProperty(Element.prototype, "animate"); Reflect.deleteProperty(document, "startViewTransition"); });

const allowAnimation = () => { Object.defineProperty(Element.prototype, "animate", { configurable: true, writable: true, value: vi.fn() }); };

it("keeps a closing menu for its animation, out of reach, then removes it", () => {
  allowAnimation();
  const { rerender } = render(<Menu open />);
  rerender(<Menu open={false} />);
  expect(screen.queryByRole("menu")).toBeNull();
  expect(screen.getByText("Items").hasAttribute("inert")).toBe(true);
  act(() => { vi.advanceTimersByTime(150); });
  expect(screen.queryByText("Items")).toBeNull();
});

it("keeps a menu that is opened again before it has gone", () => {
  allowAnimation();
  const { rerender } = render(<Menu open />);
  rerender(<Menu open={false} />);
  act(() => { vi.advanceTimersByTime(100); });
  rerender(<Menu open />);
  act(() => { vi.advanceTimersByTime(500); });
  expect(screen.getByRole("menu").hasAttribute("inert")).toBe(false);
});

it("removes a menu at once for people who prefer less motion", () => {
  allowAnimation();
  vi.stubGlobal("matchMedia", (query: string) => ({ matches: query.includes("reduce"), addEventListener: () => undefined, removeEventListener: () => undefined }));
  const { rerender } = render(<Menu open />);
  rerender(<Menu open={false} />);
  expect(screen.queryByText("Items")).toBeNull();
});

it("slides the highlight from the last active item to the next, without animating the first placement", () => {
  allowAnimation();
  const left = vi.spyOn(HTMLElement.prototype, "offsetLeft", "get").mockImplementation(function (this: HTMLElement) { return this.textContent === "Two" ? 40 : 0; });
  const width = vi.spyOn(HTMLElement.prototype, "offsetWidth", "get").mockReturnValue(40);
  const height = vi.spyOn(HTMLElement.prototype, "offsetHeight", "get").mockReturnValue(20);
  const tabs = (active: string) => <div><ActivePill watch={active} />{["One", "Two"].map((name) => <button key={name} data-active={name === active}>{name}</button>)}</div>;
  const { container, rerender } = render(tabs("One"));
  expect(Element.prototype.animate).not.toHaveBeenCalled();
  rerender(tabs("Two"));
  expect(container.querySelector<HTMLElement>(".active-pill")!.style.transform).toContain("40px");
  expect(Element.prototype.animate).toHaveBeenCalledOnce();
  for (const spy of [left, width, height]) spy.mockRestore();
});

it("changes the theme with and without view transitions", () => {
  const apply = vi.fn();
  crossfade(apply);
  const start = vi.fn((change: () => void) => change());
  Object.defineProperty(document, "startViewTransition", { configurable: true, value: start });
  crossfade(apply);
  expect(apply).toHaveBeenCalledTimes(2);
  expect(start).toHaveBeenCalledOnce();
});
