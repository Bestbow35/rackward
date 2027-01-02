// What pointing at a cable in the racks says (decision 0113): the whole run it belongs to, end to end, step by step.
import type { TopoLink, TopoNode } from "./api";
import { cableHex, colorNames, speedText } from "./cables";
import { t, tn } from "./i18n";
import { sourceName, type Wire } from "./RackCables";
import { farEnd, linkOfRun, type Run, type Stop } from "./rackView";

export interface RunNames {
  name: (item: number) => string;
  port: (item: number, port: string) => string;
  panelID: (item: number) => string;
  where: (item: number) => string; // "rack-01 · U9", "Living room · TV stand"
  device: (item: number) => string | undefined;
  byId: Map<string, TopoNode>;
  links: TopoLink[];
}

/** "blue copper cable". */
function cableWords(media: string, colorKey: string): string {
  const color = colorKey && colorNames[colorKey];
  if (media === "copper") return color ? t("{color} copper cable", { color }) : t("copper cable");
  if (media === "fiber") return color ? t("{color} fiber cable", { color }) : t("fiber cable");
  if (media === "dac") return color ? t("{color} DAC cable", { color }) : t("DAC cable");
  return color ? t("{color} cable", { color }) : t("cable");
}
const back = (port?: string) => !!port && /^r\d+$/.test(port);

/** Where a run that leaves the rack ends up: what was typed, and the device and port discovery sees at that end. */
function outside(run: Run, s: Stop, n: RunNames): { name: string; port: string } {
  const far = farEnd(run, linkOfRun(run, n.links, n.device), n.device);
  const dev = far && n.byId.get(far.device_id)?.name;
  const typed = s.exit || dev || t("somewhere outside the rack");
  const more = dev && !typed.toLowerCase().includes(dev.toLowerCase()) ? dev : "";
  return { name: typed, port: [more, far?.interface].filter(Boolean).join(" ") };
}

function endName(run: Run, s: Stop, n: RunNames): string {
  if (s.item === undefined) return outside(run, s, n).name;
  return `${n.name(s.item)} ${n.port(s.item, (s.in ?? s.out)!)}`;
}

/** The run in one line: "sw-01 port 3 → patch-01 port 3 → office wall jack 12". */
export const runText = (run: Run, n: RunNames) => run.stops.map((s) => endName(run, s, n)).join(" → ");

function through(s: Stop, panelID: string): string {
  const num = panelID + (s.in ?? s.out)!.replace(/^r/, "");
  if (s.in && s.out) return back(s.in) ? t("in at the back of port {n}, out at the front", { n: num }) : t("in at the front of port {n}, out at the back", { n: num });
  return back(s.in ?? s.out) ? t("back of port {n} · nothing on the other side yet", { n: num }) : t("front of port {n} · nothing on the other side yet", { n: num });
}

function legText(w: Wire): string {
  if (!w.cable) return t("Link {source}. How the cable runs isn't filled in.", { source: sourceName[w.link?.source ?? ""] ?? t("found by a scan") });
  const color = w.cable.color in cableHex ? w.cable.color : "";
  const what = cableWords(w.media, color);
  return [what[0]!.toUpperCase() + what.slice(1), w.rear ? t("behind the rack") : "", w.cable.label ? `“${w.cable.label}”` : ""].filter(Boolean).join(" · ");
}

/** A run step by step: each stop with its port, and the cable to the next. */
export function RunSteps({ run, names: n, panels }: { run: Run; names: RunNames; panels: Set<number> }) {
  return (
    <ol className="rr-steps">
      {run.stops.map((s, i) => {
        const leg = run.legs[i];
        const out = s.item === undefined ? outside(run, s, n) : undefined;
        return (
          <li key={i}>
            <span className="rr-stop">
              <strong>{out ? out.name : n.name(s.item!)}</strong>
              <span className="muted">{!out ? n.where(s.item!) : s.room ? t("not said where in the room") : t("outside the rack")}</span>
            </span>
            {(!out || out.port) && <span className="rr-port">{out ? out.port : panels.has(s.item!) ? through(s, n.panelID(s.item!)) : n.port(s.item!, (s.in ?? s.out)!)}</span>}
            {leg && (
              <span className={`rr-leg ${leg.cable ? "" : "found"}`} style={{ ["--cc" as string]: leg.physical }}>
                {legText(leg)}
              </span>
            )}
          </li>
        );
      })}
    </ol>
  );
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
        {[down ? t("Link down") : idle ? t("No link right now") : up ? t("Link up") : "", speed ? speedText(speed) : t("speed unknown"), cables > 1 ? tn(cables, "{n} cable", "{n} cables") : ""].filter(Boolean).join(" · ")}
      </p>
      <RunSteps run={run} names={n} panels={panels} />
      {note && <p className="rr-foot">{note}</p>}
      {more > 0 && <p className="rr-foot">{tn(more, "Another cable runs here too. Point at a port to pick one.", "{n} more cables run here too. Point at a port to pick one.")}</p>}
      {hint && <p className="rr-foot">{hint}</p>}
    </>
  );
}
