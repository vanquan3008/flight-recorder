import { useQueryClient } from "@tanstack/react-query";
import { createContext, type ReactNode, useCallback, useContext, useEffect, useRef, useState } from "react";
import type { LiveIncidentEvent } from "../types";
import { useLiveStream } from "./live-stream";

type LiveAlertsState = {
  alerts: LiveIncidentEvent[];
  unreadCount: number;
  connected: boolean;
  markAllRead: () => void;
  clearAlerts: () => void;
};

const LiveAlertsContext = createContext<LiveAlertsState>({
  alerts: [],
  unreadCount: 0,
  connected: false,
  markAllRead: () => undefined,
  clearAlerts: () => undefined,
});

const maxAlerts = 20;

export function LiveAlertsProvider({
  enabled,
  credential,
  scopeKey,
  children,
}: {
  enabled: boolean;
  credential: string;
  scopeKey: string;
  children: ReactNode;
}) {
  const queryClient = useQueryClient();
  const [alerts, setAlerts] = useState<LiveIncidentEvent[]>([]);
  const [unreadCount, setUnreadCount] = useState(0);
  const invalidateTimer = useRef(0);

  useEffect(() => {
    setAlerts([]);
    setUnreadCount(0);
    return () => window.clearTimeout(invalidateTimer.current);
  }, [scopeKey]);

  const onIncident = useCallback(
    (raw: Record<string, unknown>) => {
      const event: LiveIncidentEvent = {
        event_id: String(raw.event_id ?? `${Date.now()}`),
        service_name: String(raw.service_name ?? "unknown"),
        title: String(raw.title ?? "Failure signal"),
        severity: String(raw.severity ?? "ERROR"),
        error_type: typeof raw.error_type === "string" ? raw.error_type : undefined,
        error_message: typeof raw.error_message === "string" ? raw.error_message : undefined,
        occurred_at: String(raw.occurred_at ?? new Date().toISOString()),
        trace_id: typeof raw.trace_id === "string" ? raw.trace_id : undefined,
      };
      setAlerts((prev) => {
        if (prev.some((item) => item.event_id === event.event_id)) return prev;
        return [event, ...prev].slice(0, maxAlerts);
      });
      setUnreadCount((count) => Math.min(maxAlerts, count + 1));
      window.clearTimeout(invalidateTimer.current);
      invalidateTimer.current = window.setTimeout(() => {
        void queryClient.invalidateQueries({ queryKey: ["incidents"] });
        void queryClient.invalidateQueries({ queryKey: ["overview"] });
      }, 1500);
    },
    [queryClient],
  );

  const { connected } = useLiveStream({ enabled, credential, onIncident });
  const markAllRead = useCallback(() => setUnreadCount(0), []);
  const clearAlerts = useCallback(() => {
    setAlerts([]);
    setUnreadCount(0);
  }, []);

  return (
    <LiveAlertsContext.Provider value={{ alerts, unreadCount, connected, markAllRead, clearAlerts }}>
      {children}
    </LiveAlertsContext.Provider>
  );
}

export const useLiveAlerts = () => useContext(LiveAlertsContext);

