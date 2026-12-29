// Subscribes to /api/stream (SSE). EventSource reconnects by itself and sends
// Last-Event-ID, so the server replays events missed while disconnected; live.ts
// opens it again when it gives up. After any break the page reads its data anew.

import { useEffect, useRef, useState } from "react";
import { api, type ChecksInfo, type CycleInfo, type EventDTO, type LogEntryDTO, type WidgetValues } from "./api";
import { refreshAbout } from "./aboutData";
import { noticeBuild } from "./build";
import { keepLive, signedOut } from "./live";

export type StreamState = "connecting" | "live" | "reconnecting";

export function useStream(handlers: {
  onEvents: (e: EventDTO[]) => void;
  onCycle: (c?: CycleInfo) => void; // none after a break: read again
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
    // What a page reads on any message, each once: some were missed.
    const again = () => {
      const h = ref.current;
      refreshAbout().catch(() => undefined);
      const read = new Set<(() => void) | undefined>([h.onCycle as () => void, h.onAlerts, h.onMedia, h.onHome, h.onUpdates]);
      read.forEach((f) => f?.());
      if (!read.has(h.onEvents as unknown as () => void)) h.onEvents([]);
      h.onLogs?.([], 0);
    };
    const open = () => {
      const es = new EventSource("/api/stream");
      es.addEventListener("hello", (m) => {
        setState("live");
        if (keeper.hello()) again();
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
      es.addEventListener("updates", () => {
        // A newer Rackward may be what was found: its banner shows on every page (decision 0177).
        refreshAbout().catch(() => undefined);
        ref.current.onUpdates?.();
      });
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
      return es;
    };
    const keeper = keepLive({
      open,
      signedIn: () => api.session().then((x) => x.authenticated),
      onDown: () => {
        setState("reconnecting");
        ref.current.onError();
      },
      onSignedOut: signedOut,
    });
    return keeper.stop;
  }, []);

  return state;
}
