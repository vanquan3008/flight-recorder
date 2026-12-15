import { afterEach, expect, it, vi } from "vitest";
import { parseRetryAfter, retryDelay, shouldRetryQuery } from "./retry";

afterEach(() => vi.restoreAllMocks());

it("honors Retry-After seconds and HTTP dates without treating invalid headers as zero", () => {
  const now = Date.UTC(2026, 11, 13);
  expect(parseRetryAfter("12", now)).toBe(12_000);
  expect(parseRetryAfter(new Date(now + 45_000).toUTCString(), now)).toBe(45_000);
  expect(parseRetryAfter("invalid", now)).toBeUndefined();
  expect(parseRetryAfter(null, now)).toBeUndefined();
  expect(parseRetryAfter("-1", now)).toBeUndefined();
  expect(parseRetryAfter("", now)).toBeUndefined();
});

it("disperses retries while waiting at least the server's requested delay", () => {
  vi.spyOn(Math, "random").mockReturnValueOnce(0).mockReturnValueOnce(1);
  expect(retryDelay(0)).toBe(250);
  expect(retryDelay(0)).toBe(500);
  expect(retryDelay(3, { retryAfterMs: 20_000 })).toBe(20_000);
  expect(shouldRetryQuery(0, { status: 429 })).toBe(true);
  expect(shouldRetryQuery(0, { status: 503 })).toBe(true);
  expect(shouldRetryQuery(0, { status: 403 })).toBe(false);
  expect(shouldRetryQuery(0, { status: 501 })).toBe(false);
  expect(shouldRetryQuery(2, { status: 503 })).toBe(false);
});
