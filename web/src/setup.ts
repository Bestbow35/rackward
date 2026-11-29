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

export interface Progress {
  network: boolean;
  servers: boolean;
  scanned: boolean;
  alerts: boolean;
  done: number;
  total: number;
}

export function progressOf(s: SetupState): Progress {
  const cat = (x: SourceInfo) => s.kinds.find((k) => k.kind === x.kind)?.category ?? "";
  const network = s.sources.some((x) => cat(x) === "network");
  const servers = s.sources.some((x) => cat(x) === "servers" || cat(x) === "storage");
  const scanned = s.sources.some((x) => x.last_run?.ok);
  const alerts = !!s.alerts && s.alerts.targets.length > 0 && s.alerts.rules.length > 0;
  const steps = [network, servers, scanned, alerts];
  return { network, servers, scanned, alerts, done: steps.filter(Boolean).length, total: steps.length };
}

/** Loads what the checklist needs. reload() refetches. */
export function useSetupState(onLoggedOut?: () => void) {
  const [state, setState] = useState<SetupState | null>(null);
  const reload = useCallback(() => {
    Promise.all([
      api.sources().catch((e: unknown) => {
        if (e instanceof HttpError && e.status === 401) throw e;
        return null; // demo: sources are built in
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
          demo: src === null,
        }),
      )
      .catch((e: unknown) => {
        if (e instanceof HttpError && e.status === 401) onLoggedOut?.();
      });
  }, [onLoggedOut]);
  useEffect(reload, [reload]);
  return { state, reload };
}

