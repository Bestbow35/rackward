// What's set up so far (decision 0027), for Get started and the sidebar's
// progress badge: sources by category, a finished scan, alert targets + rules.
import { useCallback, useEffect, useState } from "react";
import { api, HttpError, type AlertList, type SourceInfo, type SourceKind } from "./api";

export interface SetupState {
  sources: SourceInfo[];
  kinds: SourceKind[];
  alerts: AlertList | null;
  mediaApps: number;
  demo: boolean; // sources are built in (serve --demo)
}

/** The steps that can be skipped; the server knows the same names (internal/api/settings.go). */
export type SkippableStep = "network" | "servers" | "alerts";

export interface Progress {
  network: boolean;
  servers: boolean;
  scanned: boolean;
  alerts: boolean;
  done: number;
  total: number;
}

// Listed with the network or the servers, but they only add names, addresses or printers: with nothing else connected
// there's no router, switch or server yet, so they don't finish that step.
const extrasOnly = new Set(["pihole", "adguard", "technitium", "telltaledns", "kea", "headscale", "netbird", "cups", "crowdsec"]);

/** The category whose step this source finishes, "" for none. */
export function stepCategory(s: SetupState, x: SourceInfo): string {
  return extrasOnly.has(x.kind) ? "" : (s.kinds.find((k) => k.kind === x.kind)?.category ?? "");
}

/** A skipped step doesn't count, unless it's done anyway. */
export function progressOf(s: SetupState, skipped: readonly string[] = []): Progress {
  const cat = (x: SourceInfo) => stepCategory(s, x);
  // The demo's sources are built in, so those steps are done.
  const network = s.demo || s.sources.some((x) => cat(x) === "network");
  const servers = s.demo || s.sources.some((x) => cat(x) === "servers" || cat(x) === "storage");
  const scanned = s.demo || s.sources.some((x) => x.last_run?.ok);
  const alerts = !!s.alerts && s.alerts.targets.length > 0 && (s.alerts.rules.length > 0 || !!s.alerts.chosen);
  const steps = Object.entries({ network, servers, scanned, alerts }).filter(([step, done]) => done || !skipped.includes(step));
  return { network, servers, scanned, alerts, done: steps.filter(([, done]) => done).length, total: steps.length };
}

/** Loads what the checklist needs. reload() refetches. on: false loads nothing (a view-only user sets nothing up). */
export function useSetupState(onLoggedOut?: () => void, demo = false, on = true) {
  const [state, setState] = useState<SetupState | null>(null);
  const reload = useCallback(() => {
    if (!on) return;
    Promise.all([
      demo
        ? null // the demo's sources are built in; asking answers 503
        : api.sources().catch((e: unknown) => {
            if (e instanceof HttpError && e.status === 401) throw e;
            return null;
          }),
      api.alerts(1).catch(() => null),
      api.mediaApps().catch(() => null),
    ])
      .then(([src, alerts, media]) =>
        setState({
          sources: src?.sources ?? [],
          kinds: src?.kinds ?? [],
          alerts,
          mediaApps: media?.apps.length ?? 0,
          demo,
        }),
      )
      .catch((e: unknown) => {
        if (e instanceof HttpError && e.status === 401) onLoggedOut?.();
      });
  }, [onLoggedOut, demo, on]);
  useEffect(reload, [reload]);
  return { state, reload };
}

