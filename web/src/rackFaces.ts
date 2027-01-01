import { useEffect, useMemo, useState } from "react";
import { api, type Ports, type RackItem } from "./api";

// Missing means pending, null means the request failed and the normal fallback can be used.
type Readings = ReadonlyMap<string, Ports | null>;

/** Retain the last drawing during a refresh, dropping devices no longer in these racks. */
export function rackReadings(ids: string[], previous: Readings, received: Readings) {
  const next = new Map<string, Ports | null>();
  for (const id of ids) {
    const value = received.has(id) ? received.get(id) : previous.get(id);
    if (value !== undefined) next.set(id, value);
  }
  return next;
}

/** Release each face as its ports arrive, with at most one update per frame. */
export function useRackPorts(linked: string, scan: number) {
  const [results, setResults] = useState<Readings>(new Map());
  useEffect(() => {
    const ids = linked ? linked.split(",") : [];
    const received = new Map<string, Ports | null>();
    let alive = true;
    let frame = 0;
    const publish = () => {
      frame = 0;
      const batch = new Map(received);
      received.clear();
      setResults((old) => rackReadings(ids, old, batch));
    };
    if (!ids.length) publish();
    for (const id of ids) {
      void api.ports(id).catch(() => null).then((ports) => {
        if (!alive) return;
        received.set(id, ports);
        if (!frame) frame = requestAnimationFrame(publish);
      });
    }
    return () => {
      alive = false;
      cancelAnimationFrame(frame);
    };
  }, [linked, scan]);
  const live = useMemo(() => new Map([...results].filter((x): x is [string, Ports] => x[1] !== null)), [results]);
  return { live, results };
}

interface FaceData {
  nodesReady: boolean;
  results: Readings;
  gearPending: boolean;
  netBoxPending: boolean;
  models: ReadonlyMap<string, unknown>;
}

export function awaitingFace(it: Pick<RackItem, "device_id" | "gear">, ports: number, data: FaceData) {
  if (it.gear && data.gearPending) return true;
  if (it.gear?.startsWith("nb/") && data.netBoxPending && !data.models.has(it.gear)) return true;
  return !!it.device_id && (!data.nodesReady || (ports > 0 && !data.results.has(it.device_id)));
}
