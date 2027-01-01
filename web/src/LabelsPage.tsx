// Printable labels (M24, decision 0039): devices (with a QR code to their
// page), cables (one label per end) and ports, on Brother / Dymo label stock
// or tiled on A4 / Letter. The server lays them out once; this page draws the
// same layout as SVG for the preview, and downloads the PDF to print.
import { tn, tr } from "./i18n";
import { rich } from "./rich";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { api, HttpError, labelsPDF, type Label, type LabelOptions, type LabelRequest, type QRMode } from "./api";
import { Icon } from "./Icons";
import { PageBar, PageHeader } from "./Shell";
import { href, navigate } from "./route";

type Kind = "devices" | "cables" | "ports";

const SIZE_KEY = "rackward.labels.size";
const quiet = 2; // modules of quiet zone in the layout (internal/labels)

// Translate the stock descriptions from internal/labels while retaining the model and dimensions.
export function stockName(name: string): string {
  const match = /^(\S+) ([a-z -]+) (\d+(?: × \d+)? mm)$/.exec(name);
  if (!match) return name;
  const vars = { model: match[1]!, size: match[3]! };
  switch (match[2]) {
    case "tape": return tr("{model} tape {size}", vars);
    case "continuous": return tr("{model} continuous {size}", vars);
    case "multi-purpose": return tr("{model} multi-purpose {size}", vars);
    case "address": return tr("{model} address {size}", vars);
    case "small address": return tr("{model} small address {size}", vars);
    case "large address": return tr("{model} large address {size}", vars);
    default: return name;
  }
}

function load(key: string): string {
  try {
    return localStorage.getItem(key) ?? "";
  } catch {
    return "";
  }
}
function keep(key: string, v: string) {
  try {
    localStorage.setItem(key, v);
  } catch {
    /* private mode */
  }
}

/** One label as the PDF prints it: black on white, millimetres. */
export function LabelSVG({ l, scale }: { l: Label; scale: number }) {
  const qr = useMemo(() => {
    if (!l.qr) return "";
    const { x, y, module: m, rows } = l.qr;
    let d = "";
    rows.forEach((row, r) => {
      for (let c = 0; c < row.length; ) {
        if (row[c] !== "1") {
          c++;
          continue;
        }
        const s = c;
        while (c < row.length && row[c] === "1") c++;
        const px = x + (quiet + s) * m;
        const py = y + (quiet + r) * m;
        d += `M${px.toFixed(3)} ${py.toFixed(3)}h${((c - s) * m).toFixed(3)}v${m.toFixed(3)}h${(-(c - s) * m).toFixed(3)}z`;
      }
    });
    return d;
  }, [l.qr]);
  return (
    <svg
      className="lb-label"
      width={l.w * scale}
      height={l.h * scale}
      viewBox={`0 0 ${l.w} ${l.h}`}
      role="img"
      aria-label={l.lines.map((x) => x.text).join(", ")}
    >
      <rect width={l.w} height={l.h} fill="#fff" />
      {qr && <path d={qr} fill="#000" shapeRendering="crispEdges" />}
      {l.lines.map((ln, i) => (
        <text
          key={i}
          x={ln.x}
          y={ln.y}
          fontSize={ln.size}
          fontWeight={ln.bold ? 700 : 400}
          fontFamily="Helvetica, Arial, sans-serif"
          textLength={ln.width}
          lengthAdjust="spacingAndGlyphs"
          fill="#000"
        >
          {ln.text}
        </text>
      ))}
    </svg>
  );
}

// The cables with an end on one of the devices.
function cablesOf(o: LabelOptions, ids: Set<string>): string[] {
  return o.cables.filter((c) => ids.has(c.a.device_id) || ids.has(c.b.device_id)).map((c) => c.id);
}

export function LabelsPage({ device, kind, onLoggedOut }: { device?: string; kind?: Kind; onLoggedOut: () => void }) {
  const [opt, setOpt] = useState<LabelOptions | null>(null);
  const [err, setErr] = useState("");
  const tab = kind ?? "devices";
  const [devs, setDevs] = useState<Set<string>>(() => new Set(device && kind !== "ports" ? [device] : []));
  const [cables, setCables] = useState<Set<string>>(new Set());
  const [withCables, setWithCables] = useState(true); // ticking a device ticks its cables
  const [ports, setPorts] = useState<Set<string>>(new Set());
  const [portDev, setPortDev] = useState(device ?? "");
  const [q, setQ] = useState("");
  const [guests, setGuests] = useState(false);
  const [size, setSize] = useState(() => load(SIZE_KEY) || "dk-11201");
  const [cw, setCw] = useState("62");
  const [ch, setCh] = useState("29");
  const [qrMode, setQrMode] = useState<QRMode>("devices");
  const [sheet, setSheet] = useState("");
  const [base, setBase] = useState(window.location.origin);
  const [labels, setLabels] = useState<Label[]>([]);
  const [lerr, setLerr] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    api
      .labelOptions()
      .then((o) => {
        setOpt(o);
        // Opened from a device's page: its cables come ticked with it.
        if (device && (!kind || kind === "devices")) setCables(new Set(cablesOf(o, new Set([device]))));
        // Ports for one device: all of them ticked.
        if (device && kind === "ports") setPorts(new Set((o.ports[device] ?? []).map((p) => `${device}|${p.iface}`)));
        if (!device) setPortDev(o.devices.find((d) => (o.ports[d.id] ?? []).length > 0)?.id ?? "");
      })
      .catch((x: unknown) => {
        if (x instanceof HttpError && x.status === 401) onLoggedOut();
        else setErr(x instanceof HttpError ? x.message : tr("Could not load what can be labelled."));
      });
  }, [device, kind, onLoggedOut]);

  const req: LabelRequest = useMemo(
    () => ({
      size,
      w: size === "custom" ? Number(cw) : undefined,
      h: size === "custom" ? Number(ch) : undefined,
      sheet: sheet || undefined,
      qr: qrMode,
      base: opt?.base ? undefined : base,
      devices: [...devs],
      cables: [...cables],
      ports: [...ports],
    }),
    [size, cw, ch, sheet, qrMode, base, opt?.base, devs, cables, ports],
  );
  const count = devs.size + 2 * cables.size + ports.size;

  // The preview follows every change, a moment after it.
  const seq = useRef(0);
  useEffect(() => {
    if (!opt) return;
    if (count === 0) {
      setLabels([]);
      setLerr("");
      return;
    }
    const n = ++seq.current;
    const t = window.setTimeout(() => {
      api
        .labels(req)
        .then((ls) => n === seq.current && (setLabels(ls), setLerr("")))
        .catch((x: unknown) => n === seq.current && setLerr(x instanceof HttpError ? x.message : tr("Could not lay out the labels.")));
    }, 250);
    return () => window.clearTimeout(t);
  }, [req, opt, count]);

  const download = useCallback(async () => {
    setBusy(true);
    setLerr("");
    try {
      const blob = await labelsPDF(req);
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = `rackward-labels-${new Date().toISOString().slice(0, 10)}.pdf`;
      document.body.appendChild(a);
      a.click();
      a.remove();
      window.setTimeout(() => URL.revokeObjectURL(url), 10000);
    } catch (x) {
      setLerr(x instanceof HttpError ? x.message : tr("Could not make the PDF."));
    } finally {
      setBusy(false);
    }
  }, [req]);

  const t = q.trim().toLowerCase();
  const devList = useMemo(
    () =>
      (opt?.devices ?? []).filter(
        (d) => (guests || !d.guest || devs.has(d.id)) && (!t || [d.name, d.model, d.address, d.location].some((x) => x?.toLowerCase().includes(t))),
      ),
    [opt, guests, devs, t],
  );
  const cableList = useMemo(
    () =>
      (opt?.cables ?? []).filter(
        (c) => !t || [c.a.device, c.a.port, c.b.device, c.b.port, c.tag].some((x) => x?.toLowerCase().includes(t)),
      ),
    [opt, t],
  );
  const portList = useMemo(() => (opt?.ports[portDev] ?? []).filter((p) => !t || [p.port, p.peer].some((x) => x?.toLowerCase().includes(t))), [opt, portDev, t]);
  const portDevices = useMemo(() => (opt?.devices ?? []).filter((d) => (opt?.ports[d.id] ?? []).length > 0), [opt]);

  const toggle = (set: Set<string>, setter: (s: Set<string>) => void, id: string) => {
    const n = new Set(set);
    if (n.has(id)) n.delete(id);
    else n.add(id);
    setter(n);
  };
  const all = (set: Set<string>, setter: (s: Set<string>) => void, ids: string[], on: boolean) => {
    const n = new Set(set);
    for (const id of ids) {
      if (on) n.add(id);
      else n.delete(id);
    }
    setter(n);
  };

  // Ticking a device ticks the cables plugged into it; unticking it unticks
  // them, unless another ticked device holds the other end. Single cables can
  // still be ticked or unticked afterwards.
  const pickDevices = (next: Set<string>) => {
    setDevs(next);
    if (!withCables || !opt) return;
    const added = new Set([...next].filter((id) => !devs.has(id)));
    const removed = new Set([...devs].filter((id) => !next.has(id)));
    const keep = new Set(cablesOf(opt, next));
    const n = new Set(cables);
    for (const id of cablesOf(opt, removed)) if (!keep.has(id)) n.delete(id);
    for (const id of cablesOf(opt, added)) n.add(id);
    setCables(n);
  };
  const toggleWithCables = (on: boolean) => {
    setWithCables(on);
    if (opt) all(cables, setCables, cablesOf(opt, devs), on);
  };

  const brands = useMemo(() => {
    const m = new Map<string, LabelOptions["sizes"]>();
    for (const s of opt?.sizes ?? []) m.set(s.brand, [...(m.get(s.brand) ?? []), s]);
    return [...m.entries()];
  }, [opt]);
  const warn = labels.find((l) => l.warning)?.warning;
  const scale = Math.min(5, 360 / Math.max(...labels.map((l) => l.w), 1));

  return (
    <div className="page">
      <PageBar current="labels" />
      <main className="page-body">
        <PageHeader
          title={tr("Labels")}
          sub={tr("Devices with a QR code to their page, both ends of a cable, ports. Brother and Dymo sizes, or a sheet.")}
        >
          <button className="primary" onClick={download} disabled={count === 0 || busy || !!lerr}>
            <Icon name="download" size={16} /> PDF{count > 0 && ` (${count})`}
          </button>
        </PageHeader>
        {err && <p className="error">{err}</p>}
        {!opt && !err && <p className="muted">{tr("Loading…")}</p>}
        {opt && (
          <div className="lb-body">
            <section className="card lb-pick">
              <div className="seg" role="tablist" aria-label={tr("What to label")}>
                {(
                  [
                    ["devices", tr("Devices"), devs.size],
                    ["cables", tr("Cables"), cables.size],
                    ["ports", tr("Ports"), ports.size],
                  ] as const
                ).map(([k, txt, n]) => (
                  <button key={k} role="tab" aria-selected={tab === k} aria-pressed={tab === k} onClick={() => navigate({ page: "labels", device, kind: k })}>
                    {txt}
                    {n > 0 && <span className="lb-n">{n}</span>}
                  </button>
                ))}
              </div>
              <label className="search-box">
                <Icon name="search" size={15} />
                <input value={q} onChange={(e) => setQ(e.target.value)} placeholder={tr("Filter")} aria-label={tr("Filter")} />
              </label>
              {tab === "devices" && (
                <>
                  <div className="lb-bulk small">
                    <button className="linklike small" onClick={() => pickDevices(new Set([...devs, ...devList.map((d) => d.id)]))}>
                      {tr("Tick all shown")}
                    </button>
                    <button className="linklike small" onClick={() => pickDevices(new Set())}>
                      {tr("None")}
                    </button>
                    <label>
                      <input type="checkbox" checked={withCables} onChange={(e) => toggleWithCables(e.target.checked)} /> {tr("and their cables")}
                    </label>
                    <label>
                      <input type="checkbox" checked={guests} onChange={(e) => setGuests(e.target.checked)} /> {tr("VMs and containers")}
                    </label>
                  </div>
                  <ul className="plain lb-list">
                    {devList.map((d) => (
                      <li key={d.id}>
                        <label>
                          <input type="checkbox" checked={devs.has(d.id)} onChange={() => toggle(devs, pickDevices, d.id)} />
                          <span>
                            <strong>{d.name}</strong>
                            <span className="small muted"> {[d.model, d.address, d.location].filter(Boolean).join(" · ")}</span>
                          </span>
                        </label>
                      </li>
                    ))}
                  </ul>
                </>
              )}
              {tab === "cables" && (
                <>
                  <div className="lb-bulk small">
                    <button className="linklike small" onClick={() => all(cables, setCables, cableList.map((c) => c.id), true)}>
                      {tr("Tick all shown")}
                    </button>
                    <button className="linklike small" onClick={() => setCables(new Set())}>
                      {tr("None")}
                    </button>
                    <span className="muted">{tr("Two labels per cable, one for each end.")}</span>
                  </div>
                  {cableList.length === 0 && <p className="small muted">{tr("No cables known yet: they come from discovery and the racks.")}</p>}
                  <ul className="plain lb-list">
                    {cableList.map((c) => (
                      <li key={c.id}>
                        <label>
                          <input type="checkbox" checked={cables.has(c.id)} onChange={() => toggle(cables, setCables, c.id)} />
                          <span>
                            {c.a.device}
                            {c.a.port && <span className="muted"> · {c.a.port}</span>} ↔ {c.b.device}
                            {c.b.port && <span className="muted"> · {c.b.port}</span>}
                            <span className="small muted">
                              {" "}
                              #{c.tag}
                              {c.speed && ` · ${c.speed}`}
                              {c.source === "rack" && " " + tr("· drawn in a rack")}
                            </span>
                          </span>
                        </label>
                      </li>
                    ))}
                  </ul>
                </>
              )}
              {tab === "ports" && (
                <>
                  <label className="lb-portdev">
                    {tr("Device")}{" "}
                    <select value={portDev} onChange={(e) => setPortDev(e.target.value)}>
                      {portDevices.map((d) => (
                        <option key={d.id} value={d.id}>
                          {d.name}
                        </option>
                      ))}
                    </select>
                  </label>
                  <div className="lb-bulk small">
                    <button className="linklike small" onClick={() => all(ports, setPorts, portList.map((p) => `${portDev}|${p.iface}`), true)}>
                      {tr("Tick all shown")}
                    </button>
                    <button className="linklike small" onClick={() => setPorts(new Set())}>
                      {tr("None")}
                    </button>
                  </div>
                  <ul className="plain lb-list">
                    {portList.map((p) => {
                      const id = `${portDev}|${p.iface}`;
                      return (
                        <li key={id}>
                          <label>
                            <input type="checkbox" checked={ports.has(id)} onChange={() => toggle(ports, setPorts, id)} />
                            <span>
                              {p.port}
                              <span className="small muted"> {p.peer ? tr("to {name}", { name: p.peer }) : tr("nothing known plugged in")}</span>
                            </span>
                          </label>
                        </li>
                      );
                    })}
                  </ul>
                </>
              )}
            </section>

            <section className="lb-side">
              <div className="card lb-settings">
                <label>
                  {tr("Label")}
                  <select value={size} onChange={(e) => (setSize(e.target.value), keep(SIZE_KEY, e.target.value))}>
                    {brands.map(([b, ss]) => (
                      <optgroup key={b} label={b}>
                        {ss.map((s) => (
                          <option key={s.id} value={s.id}>
                            {stockName(s.name)}
                          </option>
                        ))}
                      </optgroup>
                    ))}
                    <option value="custom">{tr("Custom size…")}</option>
                  </select>
                </label>
                {size === "custom" && (
                  <span className="lb-custom">
                    <input className="num" inputMode="decimal" value={ch} onChange={(e) => setCh(e.target.value)} aria-label={tr("Height (mm)")} /> ×{" "}
                    <input className="num" inputMode="decimal" value={cw} onChange={(e) => setCw(e.target.value)} aria-label={tr("Width (mm)")} /> mm
                  </span>
                )}
                <label>
                  {tr("QR code")}
                  <span className="seg" role="group" aria-label={tr("QR code")}>
                    {(
                      [
                        ["devices", tr("Device labels")],
                        ["all", tr("Every label")],
                        ["none", tr("None")],
                      ] as const
                    ).map(([k, txt]) => (
                      <button key={k} type="button" aria-pressed={qrMode === k} onClick={() => setQrMode(k)}>
                        {txt}
                      </button>
                    ))}
                  </span>
                </label>
                <label>
                  {tr("Print on")}
                  <select value={sheet} onChange={(e) => setSheet(e.target.value)}>
                    <option value="">{tr("A label printer (one page per label)")}</option>
                    <option value="a4">{tr("A4 paper or label sheet, cut out")}</option>
                    <option value="letter">{tr("Letter paper, cut out")}</option>
                  </select>
                </label>
                {qrMode !== "none" && (
                  <label>
                    {tr("QR codes open")}
                    {opt.base ? (
                      <span className="mono small">{opt.base}</span>
                    ) : (
                      <input value={base} onChange={(e) => setBase(e.target.value)} placeholder="https://rackward.lan" />
                    )}
                    <span className="small muted">
                      {opt.base ? tr("From server.base_url.") : tr("The address your phone reaches Rackward at. Set server.base_url to fix it.")}
                    </span>
                  </label>
                )}
              </div>
              <div className="card lb-preview">
                <h3>{tr("Preview")}</h3>
                {count === 0 && <p className="small muted">{tr("Tick what to label on the left.")}</p>}
                {lerr && <p className="error small">{lerr}</p>}
                {warn && (
                  <p className="small warn-text">
                    <Icon name="info" size={14} /> {warn}
                  </p>
                )}
                <div className="lb-grid">
                  {labels.slice(0, 60).map((l, i) => (
                    <LabelSVG key={l.ref + i} l={l} scale={scale} />
                  ))}
                </div>
                {labels.length > 60 && <p className="small muted">{tn(labels.length - 60, "…and {n} more in the PDF.", "…and {n} more in the PDF.")}</p>}
                <p className="small muted">
                  {tr("Print at 100 % (actual size). On a label printer, pick the matching paper size in the print dialog. Each QR code opens the device's page in Rackward (sign-in first if needed).")}{" "}
                  {rich("{assets} keeps purchases and warranties.", { assets: <a href={href({ page: "assets" })}>{tr("Assets")}</a> })}
                </p>
              </div>
            </section>
          </div>
        )}
      </main>
    </div>
  );
}
