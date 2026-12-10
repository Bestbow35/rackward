// Subscribes to /api/stream (SSE). EventSource reconnects by itself and sends
// Last-Event-ID, so the server replays events missed while disconnected.

import { useEffect, useRef, useState } from "react";
import type { ChecksInfo, CycleInfo, EventDTO, LogEntryDTO, WidgetValues } from "./api";
import { noticeBuild } from "./build";

export type StreamState = "connecting" | "live" | "reconnecting";

export function useStream(handlers: {
  onEvents: (e: EventDTO[]) => void;
  onCycle: (c: CycleInfo) => void;
  onChecks?: (c: ChecksInfo) => void; // a service check round ran (M5)
  onAlerts?: () => void; // alert state changed (M6)
  onMedia?: () => void; // a media round finished (M6b)
  onHome?: () => void; // the start page changed (M10)
  onUpdates?: () => void; // online version lookups finished (M19)
  onWidgets?: (w: WidgetValues[]) => void; // home widgets read anew (M32)
  onLogs?: (entries: LogEntryDTO[], more: number) => void; // new log entries (decision 0021)
  onError: () => void;
}) {
  const [state, setState] = useState<StreamState>("connecting");
  const ref = useRef(handlers);
  ref.current = handlers;

  useEffect(() => {
    const es = new EventSource("/api/stream");
    es.addEventListener("hello", (m) => {
      setState("live");
      // After an update the stream reconnects to the new server: load its build.
      try {
        noticeBuild((JSON.parse((m as MessageEvent<string>).data) as { ui?: string }).ui);
      } catch {
        /* ignore a malformed message */
      }
    });
    es.addEventListener("events", (m) => {
      try {
        ref.current.onEvents(JSON.parse((m as MessageEvent<string>).data) as EventDTO[]);
      } catch {
        /* ignore a malformed message */
      }
    });
    es.addEventListener("cycle", (m) => {
      try {
        ref.current.onCycle(JSON.parse((m as MessageEvent<string>).data) as CycleInfo);
      } catch {
        /* ignore */
      }
    });
    es.addEventListener("checks", (m) => {
      try {
        ref.current.onChecks?.(JSON.parse((m as MessageEvent<string>).data) as ChecksInfo);
      } catch {
        /* ignore */
      }
    });
    es.addEventListener("alerts", () => ref.current.onAlerts?.());
    es.addEventListener("media", () => ref.current.onMedia?.());
    es.addEventListener("home", () => ref.current.onHome?.());
    es.addEventListener("updates", () => ref.current.onUpdates?.());
    es.addEventListener("widgets", (m) => {
      try {
        ref.current.onWidgets?.(JSON.parse((m as MessageEvent<string>).data) as WidgetValues[]);
      } catch {
        /* a bad message: the next reload shows the values */
      }
    });
    es.addEventListener("logs", (m) => {
      try {
        const d = JSON.parse((m as MessageEvent<string>).data) as { entries: LogEntryDTO[]; more: number };
        ref.current.onLogs?.(d.entries ?? [], d.more ?? 0);
      } catch {
        /* ignore */
      }
    });
    es.onerror = () => {
      setState("reconnecting");
      ref.current.onError();
    };
    return () => es.close();
  }, []);

  return state;
}
