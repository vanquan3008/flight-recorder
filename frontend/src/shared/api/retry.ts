type RetryFailure = { status?: number; retryAfterMs?: number };

export function parseRetryAfter(value: string | null, now = Date.now()): number | undefined {
  if (!value?.trim()) return undefined;
  const seconds = /^\d+$/.test(value.trim()) ? Number(value) : undefined;
  const delay = seconds === undefined ? Date.parse(value) - now : seconds * 1000;
  return Number.isFinite(delay) && delay >= 0 ? Math.min(delay, 2_147_483_647) : undefined;
}

export function shouldRetryQuery(count: number, error: unknown): boolean {
  const status = (error as RetryFailure | undefined)?.status;
  return count < 2 && status !== 501 && (status === undefined || status === 429 || status >= 500);
}

export function retryDelay(attempt: number, error?: unknown, base = 500, ceiling = 3000): number {
  const bound = Math.min(base * 2 ** Math.min(attempt, 16), ceiling);
  const jitter = bound / 2 + Math.random() * bound / 2;
  return Math.max(jitter, (error as RetryFailure | undefined)?.retryAfterMs ?? 0);
}
