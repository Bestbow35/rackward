// What pointing at a cable in the racks says (decision 0113): the whole run it belongs to, end to end, step by step.
import type { TopoLink, TopoNode } from "./api";
import { cableHex, speedText } from "./cables";
import { sourceName, type Wire } from "./RackCables";
import { farEnd, linkOfRun, type Run, type Stop } from "./rackView";

export interface RunNames {
  name: (item: number) => string;
  port: (item: number, port: string) => string;
  where: (item: number) => string; // "rack-01 · U9"
  device: (item: number) => string | undefined;
  byId: Map<string, TopoNode>;
  links: TopoLink[];
}

const mediaWord: Record<string, string> = { copper: "copper", fiber: "fiber", dac: "DAC" };
const back = (port?: string) => !!port && /^r\d+$/.test(port);

/** Where a run that leaves the rack ends up: what was typed, and the device and port discovery sees at that end. */
function outside(run: Run, s: Stop, n: RunNames): { name: string; port: string } {
  const far = farEnd(run, linkOfRun(run, n.links, n.device), n.device);
  const dev = far && n.byId.get(far.device_id)?.name;
  const typed = s.exit || dev || "somewhere outside the rack";
  const more = dev && !typed.toLowerCase().includes(dev.toLowerCase()) ? dev : "";
  return { name: typed, port: [more, far?.interface].filter(Boolean).join(" ") };
}

function endName(run: Run, s: Stop, n: RunNames): string {
  if (s.item === undefined) return outside(run, s, n).name;
  return `${n.name(s.item)} ${n.port(s.item, (s.in ?? s.out)!)}`;
}

/** The run in one line: "sw-01 port 3 → patch-01 port 3 → office wall jack 12". */
export const runText = (run: Run, n: RunNames) => run.stops.map((s) => endName(run, s, n)).join(" → ");

function through(s: Stop): string {
  const num = (s.in ?? s.out)!.replace(/^r/, "");
  if (s.in && s.out) return back(s.in) ? `in at the back of port ${num}, out at the front` : `in at the front of port ${num}, out at the back`;
  return `${back(s.in ?? s.out) ? "back" : "front"} of port ${num} · nothing on the other side yet`;
}

function legText(w: Wire): string {
  if (!w.cable) return `Link ${sourceName[w.link?.source ?? ""] ?? "found by a scan"}. How the cable runs isn't filled in.`;
  const color = w.cable.color in cableHex ? w.cable.color : "";
  const what = [color, mediaWord[w.media], "cable"].filter(Boolean).join(" ");
  return [what[0]!.toUpperCase() + what.slice(1), w.rear ? "behind the rack" : "", w.cable.label ? `“${w.cable.label}”` : ""].filter(Boolean).join(" · ");
}

export function RunCard({ run, names: n, panels, more, note, hint }: {
  run: Run;
  names: RunNames;
  panels: Set<number>;
  more: number; // other cables drawn at the same spot
  note?: string; // what the port pointed at says about itself
  hint?: string;
}) {
  const speed = run.legs.find((w) => w.speed)?.speed ?? 0;
  const link = linkOfRun(run, n.links, n.device);
  const down = run.legs.some((w) => w.down) || link?.status === "down";
  const idle = !down && run.legs.some((w) => w.idle);
  const up = !down && !idle && !!link;
  const first = run.stops[0]!;
  const last = run.stops[run.stops.length - 1]!;
  const cables = run.legs.filter((w) => w.cable).length;
  return (
    <>
      <p className="rr-head">
        {endName(run, first, n)} <span className="muted">→</span> {endName(run, last, n)}
      </p>
      <p className="rr-sub">
        <span className={`dot dot-${down ? "down" : up ? "up" : "unknown"}`} />
        {[down ? "Link down" : idle ? "No link right now" : up ? "Link up" : "", speed ? speedText(speed) : "speed unknown", cables > 1 ? `${cables} cables` : ""].filter(Boolean).join(" · ")}
      </p>
      <ol className="rr-steps">
        {run.stops.map((s, i) => {
          const leg = run.legs[i];
          const out = s.item === undefined ? outside(run, s, n) : undefined;
          return (
            <li key={i}>
              <span className="rr-stop">
                <strong>{out ? out.name : n.name(s.item!)}</strong>
                <span className="muted">{out ? "outside the rack" : n.where(s.item!)}</span>
              </span>
              {(!out || out.port) && <span className="rr-port">{out ? out.port : panels.has(s.item!) ? through(s) : n.port(s.item!, (s.in ?? s.out)!)}</span>}
              {leg && (
                <span className={`rr-leg ${leg.cable ? "" : "found"}`} style={{ ["--cc" as string]: leg.physical }}>
                  {legText(leg)}
                </span>
              )}
            </li>
          );
        })}
      </ol>
      {note && <p className="rr-foot">{note}</p>}
      {more > 0 && <p className="rr-foot">{more === 1 ? "Another cable runs" : `${more} more cables run`} here too. Point at a port to pick one.</p>}
      {hint && <p className="rr-foot">{hint}</p>}
    </>
  );
}
