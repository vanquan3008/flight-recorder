import { expect, it } from "vitest";
import type { LogRecord } from "../../shared/types";
import { formatAttributeFilter, parseAttributeFilter, withAttributeFilter, withoutAttributeFilter } from "./log-attributes";
import { matchesLogFilters } from "./log-model";

it("reads filters as the API does", () => {
  expect(parseAttributeFilter("http.route=/pay?a=b")).toEqual({ key: "http.route", value: "/pay?a=b", exclude: false });
  expect(parseAttributeFilter("user.id!=42 ")).toEqual({ key: "user.id", value: "42 ", exclude: true });
  for (const invalid of ["", "novalue", "=x", "!=x", "key="]) expect(parseAttributeFilter(invalid)).toBeNull();
});

it("refuses attributes that would not survive the round trip", () => {
  expect(formatAttributeFilter({ key: "a", value: "=b", exclude: false })).toBe("a==b");
  for (const [key, value] of [["a=b", "c"], ["a!", "c"], ["a", ""], ["a", "x".repeat(1001)]]) expect(formatAttributeFilter({ key, value, exclude: false })).toBeNull();
});

it("replaces the opposite filter and removes only the named one", () => {
  const params = withAttributeFilter(new URLSearchParams("service=api&attr=a%3D1&attr=b%3D2"), "a!=1");
  expect(params.getAll("attr")).toEqual(["b=2", "a!=1"]);
  expect(withoutAttributeFilter(params, "b=2").toString()).toBe("service=api&attr=a%21%3D1");
});

it("matches live logs against their own and their resource's attributes", () => {
  const log = { event_id: "1", occurred_at: "", service_name: "api", body: "", attributes: { "user.id": "42" }, resource_attributes: { "host.name": "h1" } } as LogRecord;
  const matches = (...filters: string[]) => matchesLogFilters(log, new URLSearchParams(filters.map((filter) => ["attr", filter])));
  expect(matches("user.id=42", "host.name=h1")).toBe(true);
  expect(matches("user.id=42", "host.name=h2")).toBe(false);
  expect(matches("user.id!=42")).toBe(false);
  expect(matches("missing!=x")).toBe(true);
  expect(matches("missing=x")).toBe(false);
});
