// Power (M21, decision 0036): what the lab draws and costs, every UPS with its
// battery, runtime and what it powers, the order things go down in a power
// cut, PDUs, smart plugs and servers' own readings. What each UPS, PDU or plug
// powers is typed in here (nothing can discover a power cable).
import { Fragment, useCallback, useEffect, useMemo, useState } from "react";
import { api, HttpError, type PowerChoice, type PowerMeter, type PowerReport, type PowerTarget } from "./api";
import { PageBar, PageHeader } from "./Shell";
import { gearOf, gearOutlets, useGear } from "./gear";
import { href } from "./route";
import { timeAgo } from "./time";
import { useStream } from "./useStream";
import { SaveStatus, useSavedValue } from "./autosave";
import { AdminLink, forAdmins, useCanEdit } from "./role";
import { dateTime } from "./timeFormat";

export function duration(s?: number): string {
  if (s === undefined || s === null) return "";
  const d = Math.round(s);
  if (d >= 3600) return `${Math.floor(d / 3600)} h ${String(Math.floor((d % 3600) / 60)).padStart(2, "0")} min`;
  if (d >= 60) return `${Math.floor(d / 60)} min`;
  return `${d} s`;
}

export function watts(w?: number, estimated?: boolean): string {
  if (w === undefined || w === null) return "";
  const t = w >= 1000 ? `${(w / 1000).toFixed(2)} kW` : `${Math.round(w)} W`;
  return estimated ? `≈ ${t}` : t;
}

function money(v: number, cur: string): string {
  const n = v.toFixed(2);
  if (!cur) return n;
  return cur.length === 1 ? `${cur}${n}` : `${n} ${cur}`;
}

const stateText: Record<string, string> = {
  online: "On mains",
  on_battery: "On battery",
  bypass: "Bypass",
  off: "Output off",
  unknown: "Unknown",
};

function upsLevel(m: PowerMeter): "ok" | "warning" | "danger" {
  if (m.state === "on_battery" || m.state === "off" || m.low_battery) return "danger";
  if (m.state === "bypass" || m.replace_battery || m.overload || m.test_result === "failed") return "warning";
  return "ok";
}

function kindText(m: PowerMeter): string {
  return m.kind === "ups" ? "UPS" : m.kind === "pdu" ? "PDU" : m.kind === "plug" ? "Smart plug" : "Server";
}

function TargetList({ ts }: { ts: PowerTarget[] }) {
  return (
    <ul className="pw-tree">
      {ts.map((t, i) => (
        <li key={`${t.device_id ?? t.rack_item_id}-${i}`}>
          <span className={`dot ${t.up ? "dot-up" : "dot-down"}`} />
          {t.device_id ? <a href={href({ page: "device", id: t.device_id })}>{t.name}</a> : <span>{t.name}</span>}
          {t.outlet && <span className="muted small"> · outlet {t.outlet}</span>}
          {t.watts !== undefined && <span className="pw-w">{watts(t.watts)}</span>}
          {t.children && t.children.length > 0 && <TargetList ts={t.children} />}
        </li>
      ))}
    </ul>
  );
}

function FeedEditor({
  meter,
  rep,
  onClose,
  onSaved,
}: {
  meter: PowerMeter;
  rep: PowerReport;
  onClose: () => void;
  onSaved: () => void;
}) {
  const key = `${meter.kind}:${meter.device_id}/${meter.name}`;
  const ckey = (c: { device_id?: string; rack_item_id?: number }) => (c.device_id ? `d:${c.device_id}` : `i:${c.rack_item_id}`);
  const [sel, setSel] = useState<Record<string, string>>(() => {
    const m: Record<string, string> = {};
    for (const f of rep.feeds) if (f.feed === key) m[ckey(f)] = f.outlet ?? "";
    return m;
  });
  const [q, setQ] = useState("");
  const choices = useMemo(() => {
    const ql = q.trim().toLowerCase();
    return rep.choices
      .filter((c) => c.device_id !== meter.device_id)
      .filter((c) => !ql || c.name.toLowerCase().includes(ql) || (c.rack ?? "").toLowerCase().includes(ql) || sel[ckey(c)] !== undefined)
      .sort((a, b) => Number(sel[ckey(b)] !== undefined) - Number(sel[ckey(a)] !== undefined));
  }, [rep.choices, q, sel, meter.device_id]);
  // What it reports; else the outlets of its exact model, by their printed number (decision 0119).
  const { lib } = useGear();
  const [exact, setExact] = useState<string>();
  const wanted = !meter.outlets?.length && !!meter.device_id && (meter.kind === "ups" || meter.kind === "pdu") ? meter.device_id : "";
  useEffect(() => {
    if (wanted) api.ports(wanted).then((p) => setExact(p.faceplate?.gear), () => undefined); // without it, the outlet is typed
  }, [wanted]);
  const outlets: { id: string; name?: string }[] = meter.outlets?.length ? meter.outlets : gearOutlets(gearOf({ gear: exact }, undefined, lib));
  // Ticks and outlets save by themselves (decision 0075).
  const saver = useSavedValue(
    sel,
    async (v) => {
      const targets = Object.entries(v).map(([k, outlet]) =>
        k.startsWith("d:") ? { device_id: k.slice(2), outlet } : { rack_item_id: Number(k.slice(2)), outlet },
      );
      await api.powerFeeds(key, targets);
      onSaved();
    },
    { delay: 700 },
  );
  const close = () => void saver.flush().then(() => (saver.state === "error" ? undefined : onClose()));
  const toggle = (c: PowerChoice) => {
    const k = ckey(c);
    const n = { ...sel };
    if (n[k] !== undefined) delete n[k];
    else n[k] = "";
    setSel(n);
  };
  return (
    <div className="modal-back" onClick={close}>
      <section className="card modal" onClick={(e) => e.stopPropagation()} role="dialog" aria-label="What it powers">
        <h3>What's plugged into {meter.device_name}?</h3>
        <p className="muted small">
          Tick everything plugged into this {kindText(meter).toLowerCase()}
          {outlets.length > 0 ? ", and the outlet if you know it" : ""}. A PDU or smart plug on it brings what it powers along.
          Nothing can discover a power cable: this is yours to keep right.
        </p>
        <input className="pw-search" placeholder="Search devices and rack items" value={q} onChange={(e) => setQ(e.target.value)} />
        <div className="pw-choices">
          {choices.map((c) => {
            const k = ckey(c);
            const on = sel[k] !== undefined;
            return (
              <div key={k} className={`pw-choice ${on ? "on" : ""}`}>
                <label>
                  <input type="checkbox" checked={on} onChange={() => toggle(c)} /> {c.name}
                  <span className="muted small">
                    {" "}
                    {c.kind}
                    {c.rack ? ` · ${c.rack}` : ""}
                  </span>
                </label>
                {on &&
                  (outlets.length > 0 ? (
                    <select value={sel[k]} onChange={(e) => setSel({ ...sel, [k]: e.target.value })} aria-label="Outlet">
                      <option value="">outlet?</option>
                      {sel[k] && !outlets.some((o) => o.id === sel[k]) && <option value={sel[k]}>{sel[k]}</option>}
                      {outlets.map((o) => (
                        <option key={o.id} value={o.id}>
                          {o.name ? `${o.id}: ${o.name}` : o.id}
                        </option>
                      ))}
                    </select>
                  ) : (
                    <input className="pw-outlet" placeholder="outlet" value={sel[k]} onChange={(e) => setSel({ ...sel, [k]: e.target.value })} />
                  ))}
              </div>
            );
          })}
          {choices.length === 0 && <p className="muted small">Nothing matches.</p>}
        </div>
        <div className="pw-actions">
          <SaveStatus state={saver.state} error={saver.error} />
          <button className="primary" onClick={close}>
            Done
          </button>
        </div>
      </section>
    </div>
  );
}

const RatedInput = forAdmins(Rated);
function Rated({ meter, onSaved }: { meter: PowerMeter; onSaved: () => void }) {
  const key = `${meter.kind}:${meter.device_id}/${meter.name}`;
  const [v, setV] = useState(meter.rated_set ? String(meter.rated_set) : "");
  const n = Number(v);
  const saver = useSavedValue(v.trim() === "" || !(n > 0) ? null : n, async (w) => {
    await api.powerSettings({ rated: { [key]: w } });
    onSaved();
  }, { delay: 900 });
  const save = () => void saver.flush();
  return (
    <label className="pw-rated small">
      Rated power{" "}
      <input inputMode="numeric" value={v} placeholder={meter.rated_w ? String(meter.rated_w) : "W"} onChange={(e) => setV(e.target.value)} onBlur={save} />{" "}
      W <span className="muted">(on its label; the UPS reports only its load)</span> <SaveStatus state={saver.state} error={saver.error} />
    </label>
  );
}

function UPSCard({ m, onEdit, onSaved }: { m: PowerMeter; onEdit: () => void; onSaved: () => void }) {
  const level = upsLevel(m);
  const edits = useCanEdit();
  return (
    <section className={`card pw-ups pw-${level}`}>
      <header className="pw-ups-head">
        <div>
          <h3>
            {m.device_id ? <a href={href({ page: "device", id: m.device_id })}>{m.device_name}</a> : m.device_name}
            {m.name !== "ups" && <span className="muted"> · {m.name}</span>}
          </h3>
          <div className="muted small">
            {[m.vendor, m.model].filter(Boolean).join(" ")} {m.via && <>· {m.via}</>} · read {timeAgo(m.read_at)}
          </div>
        </div>
        <span className={`ex-level ex-${level}`}>
          {m.low_battery ? "Battery low" : stateText[m.state ?? "unknown"]}
          {m.state === "on_battery" && m.on_battery_s ? ` for ${duration(m.on_battery_s)}` : ""}
        </span>
      </header>
      <div className="pw-figs">
        <div className="pw-fig">
          <span className="pw-fig-v">{m.charge_pct !== undefined ? `${Math.round(m.charge_pct)}%` : "—"}</span>
          <span className="pw-fig-l">battery</span>
          {m.charge_pct !== undefined && (
            <span className="pw-bar">
              <span style={{ width: `${Math.min(100, m.charge_pct)}%` }} />
            </span>
          )}
        </div>
        <div className="pw-fig">
          <span className="pw-fig-v">{m.runtime_s !== undefined ? duration(m.runtime_s) : "—"}</span>
          <span className="pw-fig-l">runtime at this load</span>
        </div>
        <div className="pw-fig">
          <span className="pw-fig-v">{m.load_pct !== undefined ? `${Math.round(m.load_pct)}%` : "—"}</span>
          <span className="pw-fig-l">load{m.draw_w !== undefined && <> · {watts(m.draw_w, m.estimated)}</>}</span>
        </div>
        <div className="pw-fig">
          <span className="pw-fig-v">{m.volts_in !== undefined ? `${Math.round(m.volts_in)} V` : "—"}</span>
          <span className="pw-fig-l">mains in</span>
        </div>
        {m.temp_c !== undefined && (
          <div className="pw-fig">
            <span className="pw-fig-v">{m.temp_c.toFixed(0)} °C</span>
            <span className="pw-fig-l">battery temp.</span>
          </div>
        )}
      </div>
      <div className="pw-notes small">
        {m.replace_battery && <span className="bad">Battery needs replacing. </span>}
        {m.overload && <span className="bad">Overloaded. </span>}
        {m.test_result && (
          <span className={m.test_result === "failed" ? "bad" : "muted"}>
            Last self-test: {m.test_result}
            {m.test_date ? ` (${m.test_date})` : ""}.{" "}
          </span>
        )}
        {m.low_runtime_s !== undefined && <span className="muted">Signals low battery with {duration(m.low_runtime_s)} left.</span>}
      </div>
      {m.watts === undefined && <RatedInput meter={m} onSaved={onSaved} />}

      <div className="pw-cols">
        <div>
          <h4>
            What's on it{" "}
            {edits && (
              <button className="linklike small" onClick={onEdit}>
                {m.powers && m.powers.length > 0 ? "Edit" : "Say what's plugged in"}
              </button>
            )}
          </h4>
          {m.powers && m.powers.length > 0 ? (
            <TargetList ts={m.powers} />
          ) : (
            <p className="muted small">Nobody has said yet.{edits && " Nothing can discover a power cable: tick what's plugged into it."}</p>
          )}
          {m.clients && m.clients.length > 0 && (
            <p className="small muted">Watching it to shut down on low battery: {m.clients.join(", ")}.</p>
          )}
        </div>
        <div>
          <h4>In a power cut</h4>
          {m.shutdown && m.shutdown.length > 0 ? (
            <ol className="pw-steps">
              {m.shutdown.map((s, i) => (
                <li key={i}>
                  <strong>{s.at === "now" ? "At once" : s.after_s !== undefined ? `After ~${duration(s.after_s)}` : s.at}</strong>
                  {s.at !== "now" && s.after_s !== undefined && <span className="muted"> ({s.at})</span>}: {s.what}
                  <div className="small">{s.targets.join(", ")}</div>
                </li>
              ))}
            </ol>
          ) : (
            <p className="muted small">{edits ? "Say what's plugged into it to see the order things go down." : "Not known: nobody has said what's plugged into it."}</p>
          )}
          {(!m.clients || m.clients.length === 0) && m.powers && m.powers.length > 0 && (
            <p className="small muted">
              Nothing is set to shut down cleanly on this UPS's signal (NUT's upsmon, PowerChute, the NAS's UPS service): everything on it
              just loses power when the battery is empty.
            </p>
          )}
        </div>
      </div>
    </section>
  );
}

function History({ rep }: { rep: PowerReport }) {
  const h = rep.history ?? [];
  if (h.length < 2) return null;
  const max = Math.max(...h.map((x) => x.watts), 1);
  const W = 700,
    H = 90;
  const first = new Date(h[0]?.hour ?? 0).getTime();
  const span = Math.max(new Date(h[h.length - 1]?.hour ?? 0).getTime() - first, 3600e3);
  const bw = Math.max(1, (W / (span / 3600e3)) * 0.8);
  return (
    <section className="card">
      <h3>The lab over the last 7 days</h3>
      <svg className="pw-chart" viewBox={`0 0 ${W} ${H + 14}`} role="img" aria-label="Hourly draw, last 7 days">
        {h.map((x) => {
          const t = new Date(x.hour).getTime();
          const bh = (x.watts / max) * H;
          return (
            <rect key={x.hour} x={((t - first) / span) * (W - bw)} y={H - bh} width={bw} height={bh}>
              <title>
                {dateTime(new Date(x.hour))}: {watts(x.watts)}
              </title>
            </rect>
          );
        })}
        <text x={0} y={H + 12} className="pw-axis">
          {new Date(first).toLocaleDateString()}
        </text>
        <text x={W} y={H + 12} textAnchor="end" className="pw-axis">
          peak {watts(max)}
        </text>
      </svg>
    </section>
  );
}

const PriceForm = forAdmins(Price);
function Price({ rep, onSaved }: { rep: PowerReport; onSaved: () => void }) {
  const [price, setPrice] = useState(rep.price_per_kwh ? String(rep.price_per_kwh) : "");
  const [cur, setCur] = useState(rep.currency);
  // Saves by itself (decision 0075).
  const saver = useSavedValue(
    { price_per_kwh: Number(price.replace(",", ".")), currency: cur.trim() },
    async (v) => {
      await api.powerSettings(v);
      onSaved();
    },
    { delay: 900, valid: (v) => Number.isFinite(v.price_per_kwh) && v.price_per_kwh >= 0 },
  );
  const save = (e: React.FormEvent) => {
    e.preventDefault();
    void saver.flush();
  };
  return (
    <form className="pw-price" onSubmit={save}>
      <label className="small">
        Price per kWh <input inputMode="decimal" value={price} placeholder="0.25" onChange={(e) => setPrice(e.target.value)} />
      </label>
      <label className="small">
        Currency <input value={cur} placeholder="€, $, kr" maxLength={8} onChange={(e) => setCur(e.target.value)} />
      </label>
      <SaveStatus state={saver.state} error={saver.error} />
      {saver.invalid && <span className="warn-text small">The price is a number, like 0.25.</span>}
    </form>
  );
}

export function PowerPage({ onLoggedOut }: { onLoggedOut: () => void }) {
  const [rep, setRep] = useState<PowerReport | null>(null);
  const [err, setErr] = useState("");
  const [edit, setEdit] = useState<PowerMeter | null>(null);
  const edits = useCanEdit();
  const load = useCallback(() => {
    api
      .power()
      .then((r) => (setRep(r), setErr("")))
      .catch((x) => {
        if (x instanceof HttpError && x.status === 401) onLoggedOut();
        else setErr(x instanceof HttpError ? x.message : "Could not load the power readings.");
      });
  }, [onLoggedOut]);
  useEffect(load, [load]);
  const stream = useStream({ onCycle: load, onEvents: load, onError: () => undefined });
  const ups = rep?.ups ?? [];
  const meters = rep?.meters ?? [];
  const none = rep && ups.length === 0 && meters.length === 0;
  const onBattery = ups.filter((u) => u.state === "on_battery").length;

  return (
    <div className="page">
      <PageBar stream={stream} current="power" />
      <main className="page-body">
        <PageHeader
          title="Power"
          sub={
            rep && !none && (
              <>
                The lab draws <strong>{watts(rep.lab.watts, rep.lab.estimated)}</strong> now
                {rep.hours_30d > 0 && <> · {rep.kwh_month} kWh a month at the last {Math.max(1, Math.round(rep.hours_30d / 24))} days' average</>}
                {rep.price_per_kwh > 0 && rep.cost_month > 0 && <> · about {money(rep.cost_month, rep.currency)} a month</>}
                {onBattery > 0 && (
                  <>
                    {" · "}
                    <span className="bad">
                      {onBattery} UPS{onBattery === 1 ? "" : "es"} on battery
                    </span>
                  </>
                )}
              </>
            )
          }
        >
          {rep && !none && <PriceForm rep={rep} onSaved={load} />}
        </PageHeader>
        {err && <p className="error">{err}</p>}

        {none && (
          <section className="card">
            <h3>Rackward doesn't read any power yet</h3>
            <p className="muted">
              This page needs a power source: a UPS or PDU with a network card (as an SNMP device), a UPS on a NUT server (TrueNAS, Synology,
              Unraid and OPNsense have one built in), a Shelly or Tasmota smart plug, or a server's management controller (iDRAC, iLO) over
              Redfish. Add one on the <AdminLink to={{ page: "sources", add: "power" }}>Sources</AdminLink> page.
            </p>
            {rep && rep.sources > 0 && (
              <p className="muted small">
                Your SNMP sources are read for a UPS or PDU too; none of them answered as one.
              </p>
            )}
          </section>
        )}

        {ups.map((m) => (
          <UPSCard key={`${m.device_id}/${m.name}`} m={m} onEdit={() => setEdit(m)} onSaved={load} />
        ))}

        {rep && (rep.no_ups ?? []).length > 0 && ups.length > 0 && (
          <section className="card">
            <h3>Not on a UPS</h3>
            <p className="muted small">
              Network gear and servers nobody has put on a UPS: they go off the moment the mains does (or tick them under the UPS that powers
              them).
            </p>
            <p className="small">
              {(rep.no_ups ?? []).map((d, i) => (
                <Fragment key={d.device_id}>
                  {i > 0 && ", "}
                  <a href={href({ page: "device", id: d.device_id ?? "" })}>{d.name}</a>
                </Fragment>
              ))}
            </p>
          </section>
        )}

        {meters.length > 0 && (
          <section className="card ip-card">
            <h3>PDUs, smart plugs and servers</h3>
            <table className="tbl">
              <thead>
                <tr>
                  <th>What</th>
                  <th>Now</th>
                  <th>24 h average</th>
                  <th>Powers</th>
                </tr>
              </thead>
              <tbody>
                {meters.map((m) => (
                  <tr key={`${m.kind}/${m.device_id}/${m.name}`}>
                    <td>
                      <a href={href({ page: "device", id: m.device_id })}>{m.device_name}</a>
                      <div className="muted small">
                        {kindText(m)}
                        {m.model ? ` · ${m.model}` : ""}
                        {m.on === false ? " · relay off" : ""}
                      </div>
                    </td>
                    <td>{watts(m.draw_w, m.estimated) || <span className="muted">—</span>}</td>
                    <td>{watts(m.avg_24h_w)}</td>
                    <td className="small">
                      {m.kind === "server" ? (
                        <span className="muted">its own reading</span>
                      ) : (
                        <>
                          {m.powers && m.powers.length > 0 ? m.powers.map((t) => t.name).join(", ") : <span className="muted">not said</span>}{" "}
                          {edits && (
                            <button className="linklike small" onClick={() => setEdit(m)}>
                              Edit
                            </button>
                          )}
                          {m.outlets && m.outlets.length > 0 && (
                            <div className="muted">
                              {m.outlets
                                .map((o) => `${o.id}${o.name ? ` ${o.name}` : ""}${o.on === false ? " (off)" : o.watts !== undefined ? ` ${watts(o.watts)}` : ""}`)
                                .join(" · ")}
                            </div>
                          )}
                        </>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </section>
        )}

        {rep && (rep.devices ?? []).length > 0 && (
          <section className="card ip-card">
            <h3>Who draws what</h3>
            <table className="tbl">
              <thead>
                <tr>
                  <th>Device</th>
                  <th>Now</th>
                  <th>Rack</th>
                  <th>On a UPS</th>
                </tr>
              </thead>
              <tbody>
                {(rep.devices ?? []).map((d) => (
                  <tr key={d.device_id ?? `i${d.rack_item_id}`}>
                    <td>
                      {d.device_id ? <a href={href({ page: "device", id: d.device_id })}>{d.name}</a> : d.name}
                      <div className="muted small">{d.kind}</div>
                    </td>
                    <td>{watts(d.watts, d.estimated) || <span className="muted">not measured</span>}</td>
                    <td>{d.rack ?? ""}</td>
                    <td>{d.ups && d.ups.length > 0 ? "yes" : <span className="muted">no</span>}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </section>
        )}

        {rep && (rep.racks ?? []).some((r) => r.total.meters > 0) && (
          <section className="card ip-card">
            <h3>Racks</h3>
            <table className="tbl">
              <thead>
                <tr>
                  <th>Rack</th>
                  <th>Now</th>
                  <th>Not measured</th>
                </tr>
              </thead>
              <tbody>
                {(rep.racks ?? []).map((r) => (
                  <tr key={r.id}>
                    <td>
                      <a href={href({ page: "racks", rack: r.id })}>{r.name}</a>
                    </td>
                    <td>{r.total.meters > 0 ? watts(r.total.watts, r.total.estimated) : <span className="muted">—</span>}</td>
                    <td className="small muted">{r.unmeasured > 0 ? `${r.unmeasured} of ${r.items} items` : ""}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </section>
        )}

        {rep && <History rep={rep} />}
        {rep && !none && (
          <p className="muted small pw-foot">
            Totals count each watt once: a PDU or plug on a UPS is inside the UPS's figure, a server on a measured outlet inside that
            outlet's. ≈ marks a UPS's load × its rated power. Hourly averages only, kept a year.
          </p>
        )}
        {edit && rep && <FeedEditor meter={edit} rep={rep} onClose={() => setEdit(null)} onSaved={load} />}
      </main>
    </div>
  );
}
