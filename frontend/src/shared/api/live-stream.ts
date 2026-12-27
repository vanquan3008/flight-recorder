import { useEffect, useRef, useState } from "react";
import type { LogRecord } from "../types";
import { APIError, apiResponse, requestScopeKey } from "./client";
import { retryDelay } from "./retry";

type LiveStreamOptions = {
  enabled: boolean;
  credential: string;
  onLog?: (log: LogRecord) => void;
  onIncident?: (incident: Record<string, unknown>) => void;
  onGap?: (reason?: "connected" | "gap") => void;
};

export function useLiveStream({ enabled, credential, onLog, onIncident, onGap }: LiveStreamOptions) {
  const [connected, setConnected] = useState(false);
  const [error, setError] = useState<Error | null>(null);
  const scope = requestScopeKey();
  const onLogRef = useRef(onLog);
  const onIncidentRef = useRef(onIncident);
  const onGapRef = useRef(onGap);
  onLogRef.current = onLog;
  onIncidentRef.current = onIncident;
  onGapRef.current = onGap;

  useEffect(() => {
    if (!enabled || !credential) {
      setConnected(false);
      setError(null);
      return;
    }

    const abortController = new AbortController();
    let isCancelled = false;
    let retryTimer = 0;
    let wakeRetry: (() => void) | undefined;
    let failures = 0;
    setError(null);

    async function connect() {
      while (!isCancelled) {
        let reconnectError: unknown;
        try {
          const response = await apiResponse("/api/v1/live/stream", credential, {
            headers: {
              Accept: "text/event-stream",
            },
            signal: abortController.signal,
          });
          if (isCancelled) return;

          if (!response.body) throw new Error("The live stream has no response body.");
          {
            setConnected(true);
            setError(null);
            const connectedAt = Date.now();
            onGapRef.current?.("connected");
            const reader = response.body.getReader();
            const decoder = new TextDecoder();
            let buffer = "";

            while (!isCancelled) {
              const { done, value } = await reader.read();
              if (isCancelled) return;
              if (done) break;

              buffer = (buffer + decoder.decode(value, { stream: true })).replace(/\r\n/g, "\n");
              const blocks = buffer.split("\n\n");
              buffer = blocks.pop() || "";

              for (const block of blocks) {
                const dataLines = block
                  .split("\n")
                  .filter((line) => line.startsWith("data:"))
                  .map((line) => line.slice(5).trimStart());
                if (dataLines.length > 0) {
                  try {
                    const parsed = JSON.parse(dataLines.join("\n"));
                    if (parsed.type === "log" && onLogRef.current) {
                      onLogRef.current(parsed.payload as LogRecord);
                    } else if (parsed.type === "incident" && onIncidentRef.current) {
                      onIncidentRef.current(parsed.payload as Record<string, unknown>);
                    } else if (parsed.type === "gap") {
                      onGapRef.current?.("gap");
                    }
                  } catch {
                    // Ignore heartbeats or invalid JSON chunks
                  }
                }
              }
            }
            if (Date.now() - connectedAt >= 30_000) failures = 0;
          }
        } catch (err: unknown) {
          reconnectError = err;
          if (isCancelled || (err instanceof DOMException && err.name === "AbortError")) return;
          setConnected(false);
          setError(err instanceof Error ? err : new Error("The live stream disconnected."));
          if (err instanceof APIError && err.status >= 400 && err.status < 500 && err.status !== 429) return;
        }

        setConnected(false);
        if (isCancelled) return;
        await new Promise<void>((resolve) => {
          wakeRetry = resolve;
          retryTimer = window.setTimeout(resolve, retryDelay(failures++, reconnectError, 1_000, 15_000));
        });
      }
    }

    void connect();

    return () => {
      isCancelled = true;
      window.clearTimeout(retryTimer);
      wakeRetry?.();
      abortController.abort();
      setConnected(false);
    };
  }, [enabled, credential, scope]);

  return { connected, error };
}
