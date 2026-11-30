import { expect, it } from "vitest";
import type { LogRecord } from "../../shared/types";
import { compareLogs, matchesLogFilters, mergeLogs } from "./log-model";

const log: LogRecord = {
  event_id: "e1",
  occurred_at: "2026-10-01T00:00:00Z",
  service_name: "checkout",
  severity_text: "ERROR",
  trace_id: "trace",
  span_id: "span",
  body: { message: "Payment failed" },
  resource_attributes: {},
};

it("applies every explorer filter to live events", () => {
  const params = new URLSearchParams({
    service: "checkout",
    severity: "ERROR",
    traceId: "trace",
    spanId: "span",
    search: "payment",
  });
  expect(matchesLogFilters(log, params)).toBe(true);
  expect(matchesLogFilters(log, new URLSearchParams({ ...Object.fromEntries(params), traceId: "TRACE", spanId: "SPAN" }))).toBe(true);

  for (const field of ["service", "severity", "traceId", "spanId", "search"]) {
    const changed = new URLSearchParams(params);
    changed.set(field, "does-not-match");
    expect(matchesLogFilters(log, changed), field).toBe(false);
  }
});

it("shows a persisted event once when it is also received live", () => {
  const other = { ...log, event_id: "e2" };
  expect(mergeLogs([log], [log, other]).map((item) => item.event_id)).toEqual(["e1", "e2"]);
});

it("keeps the complete historical record when live and stored copies overlap", () => {
  const full = { ...log, attributes: { "exception.type": "Timeout" }, dropped_attributes_count: 2 };
  expect(mergeLogs([log], [full])).toEqual([full]);
});

it("orders reconciled logs by nanoseconds with or without fractional seconds", () => {
  const times = ["2026-10-01T00:00:00Z", "2026-10-01T00:00:00.000000002Z", "2026-10-01T00:00:00.000000001Z"];
  expect(times.map((occurred_at) => ({ ...log, occurred_at })).sort(compareLogs).map((item) => item.occurred_at)).toEqual([times[1], times[2], times[0]]);
});

it("filters live logs by the same normalized severity groups as historical logs", () => {
  for (const [text, number, filter, matches] of [
    ["Error", 0, "ERROR", true],
    ["ERROR4", 0, "ERROR", true],
    ["WARNING", 0, "WARN", true],
    ["Error", 9, "ERROR", false],
    ["custom", 20, "ERROR", true],
    ["FATAL", 24, "ERROR", false],
    ["ERROR2", 0, "error4", true],
    ["", 0, "INFO", true],
    ["custom", 20, "CUSTOM", true],
  ] as const) {
    expect(
      matchesLogFilters(
        { ...log, severity_text: text, severity_number: number },
        new URLSearchParams({ severity: filter }),
      ),
    ).toBe(matches);
  }
});
