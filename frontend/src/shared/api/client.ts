import { useInfiniteQuery } from "@tanstack/react-query";
import type { QueryKey } from "@tanstack/react-query";
import type { SessionView } from "../session";
import type { Page } from "../types";
import { parseRetryAfter } from "./retry";

// Empty uses same-origin (Vite proxy); set VITE_API_BASE_URL when hosted separately.
const apiBase = (import.meta.env.VITE_API_BASE_URL ?? "").replace(/\/$/, "");

export class APIError extends Error {
  constructor(
    readonly status: number,
    message: string,
    readonly code?: string,
    readonly retryAfterMs?: number,
  ) {
    super(message);
  }
}

// Credential marker; the actual token lives in module memory only.
export const sessionCredential = "session";

type RequestContext = { token: string; project: string; environment: string };
let requestContext: RequestContext = { token: "", project: "", environment: "" };
let refreshListener: ((view: SessionView) => void) | undefined;
let unauthorizedListener: (() => void) | undefined;

export function setAccessToken(token: string) {
  requestContext = { ...requestContext, token };
}

export function setProjectContext(next: { project: string; environment?: string }) {
  requestContext = { ...requestContext, project: next.project, environment: next.environment ?? "" };
}

export function onSessionRefreshed(listener: ((view: SessionView) => void) | undefined) {
  refreshListener = listener;
}

export function onUnauthorized(listener: (() => void) | undefined) {
  unauthorizedListener = listener;
}

const authPrefix = "/api/v1/auth/";
const confirmationFailures = new Set(["INVALID_CREDENTIALS", "INVALID_MFA_CODE", "MFA_REQUIRED"]);

function buildRequest(path: string, init: RequestInit, signedIn: boolean, context = requestContext): RequestInit {
  const headers = new Headers(init.headers);
  if (signedIn && context.token) {
    headers.set("Authorization", `Bearer ${context.token}`);
    if (context.project) headers.set("X-Project-ID", context.project);
    if (context.environment) headers.set("X-Environment", context.environment);
  }
  if (init.body) headers.set("Content-Type", "application/json");
  const options: RequestInit = { ...init, headers };
  if (path.startsWith(authPrefix)) {
    // Scope refresh cookies and CSRF header strictly to auth routes.
    headers.set("X-TracePilot-Refresh", "1");
    options.credentials = "include";
  }
  return options;
}

let refreshing: Promise<SessionView | null> | undefined;

// Cross-tab Web Lock serializes refresh cookie rotation so waking tabs don't reuse stale tokens.
const refreshLock = "tracepilot-refresh";

function requestRefresh(): Promise<Response> {
  return fetch(`${apiBase}${authPrefix}refresh`, buildRequest(`${authPrefix}refresh`, { method: "POST" }, false));
}

export function refreshAccess(): Promise<SessionView | null> {
  refreshing ??= (async () => {
    try {
      const locks = typeof navigator === "undefined" ? undefined : navigator.locks;
      const response = locks ? await locks.request(refreshLock, requestRefresh) : await requestRefresh();
      if (!response.ok) return null;
      const view = (await response.json()) as SessionView;
      if (view.access_token) setAccessToken(view.access_token);
      refreshListener?.(view);
      return view;
    } catch {
      return null;
    } finally {
      refreshing = undefined;
    }
  })();
  return refreshing;
}

async function failure(response: Response): Promise<APIError> {
  let body: { error?: { code?: string; message?: string } } | undefined;
  try {
    body = await response.json();
  } catch {
    // Status text is a useful fallback for a proxy or non-JSON response.
  }
  return new APIError(response.status, body?.error?.message || `Request failed (${response.status})`, body?.error?.code, parseRetryAfter(response.headers?.get("Retry-After") ?? null));
}

/** Includes scope and token refresh for JSON requests and streaming responses. */
export async function apiResponse(
  path: string,
  credential: string,
  init: RequestInit = {},
): Promise<Response> {
  const context = requestContext;
  let response = await fetch(apiBase + path, buildRequest(path, init, Boolean(credential), context));
  // An access token lasts minutes. When the server says it ran out, refresh once and repeat the call.
  if (response.status === 401 && credential && path !== `${authPrefix}refresh`) {
    let code = (await response.clone().json().catch(() => undefined))?.error?.code;
    if (code === "TOKEN_EXPIRED" && (await refreshAccess())) {
      init.signal?.throwIfAborted();
      response = await fetch(apiBase + path, buildRequest(path, init, true, { ...context, token: requestContext.token }));
      code = response.status === 401 ? (await response.clone().json().catch(() => undefined))?.error?.code : undefined;
    }
    // A mistyped password or code on a confirmation form is refused with 401 too; the session itself is still good.
    if (response.status === 401 && !confirmationFailures.has(code)) unauthorizedListener?.();
  }
  if (!response.ok) throw await failure(response);
  return response;
}

export async function api<T>(path: string, credential: string, init: RequestInit = {}): Promise<T> {
  const response = await apiResponse(path, credential, init);
  if (response.status === 204) return undefined as T;
  return response.json() as Promise<T>;
}

export function requestScopeKey(): string {
  return `${requestContext.project}:${requestContext.environment}`;
}

function pageURL(path: string, cursor: string): string {
  if (!cursor) return path;
  const url = new URL(path, window.location.origin);
  url.searchParams.set("cursor", cursor);
  return `${url.pathname}${url.search}`;
}

export function usePagedQuery<T>(key: QueryKey, path: string, credential: string, enabled = true) {
  const query = useInfiniteQuery({
    queryKey: [...key, requestScopeKey(), path],
    enabled: Boolean(credential) && enabled,
    initialPageParam: "",
    queryFn: ({ pageParam, signal }) =>
      api<Page<T>>(pageURL(path, pageParam), credential, { signal }),
    getNextPageParam: (lastPage, pages) => pages.length < 20 ? lastPage.next_cursor || undefined : undefined,
    // New filters keep the earlier rows on screen until theirs arrive, but never those of another list or project.
    placeholderData: (previous, previousQuery) =>
      JSON.stringify(previousQuery?.queryKey.slice(0, -1)) === JSON.stringify([...key, requestScopeKey()]) ? previous : undefined,
  });
  return { ...query, hasNextPage: query.hasNextPage && !query.isPlaceholderData, limitReached: Boolean(query.data?.pages.length === 20 && query.data.pages.at(-1)?.next_cursor) };
}

export function pageItems<T>(pages: Page<T>[] | undefined) {
  return pages?.flatMap((page) => page.data) ?? [];
}
