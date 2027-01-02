// Power (M21, decision 0036): what the lab draws and costs, every UPS with its
// battery, runtime and what it powers, the order things go down in a power
// cut, PDUs, smart plugs and servers' own readings. What each UPS, PDU or plug
// powers is typed in here (nothing can discover a power cable).
import { dateLocale, t, tc, tn } from "./i18n";
import { rich } from "./rich";
import { kindLabel } from "./DeviceNodeView";
import { kindNames } from "./hardware";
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

const powerKinds: Record<string, string> = { ...kindNames, ...kindLabel };
const testResult: Record<string, string> = { passed: tc("self-test", "passed"), failed: tc("self-test", "failed"), "in progress": t("in progress") };
const stepText: Record<string, string> = {
  "at low battery": t("at low battery"),
  "when the battery is empty": t("when the battery is empty"),
  "not on a UPS: off at once": t("not on a UPS: off at once"),
  "guests on those hosts stop first": t("guests on those hosts stop first"),
  "machines watching this UPS shut down": t("machines watching this UPS shut down"),
  "everything else on it loses power": t("everything else on it loses power"),
};

export const stateText: Record<string, string> = {
  online: t("On mains"),
  on_battery: t("On battery"),
  bypass: t("Bypass"),
  off: t("Output off"),
  unknown: tc("UPS", "Unknown"),
};

function upsLevel(m: PowerMeter): "ok" | "warning" | "danger" {
  if (m.state === "on_battery" || m.state === "off" || m.low_battery) return "danger";
  if (m.state === "bypass" || m.replace_battery || m.overload || m.test_result === "failed") return "warning";
  return "ok";
}

function kindText(m: PowerMeter): string {
  return m.kind === "ups" ? t("UPS") : m.kind === "pdu" ? t("PDU") : m.kind === "plug" ? t("Smart plug") : t("Server");
}

function TargetList({ ts }: { ts: PowerTarget[] }) {
  return (
    <ul className="pw-tree">
      {ts.map((target, i) => (
        <li key={`${target.device_id ?? target.rack_item_id}-${i}`}>
          <span className={`dot ${target.up ? "dot-up" : "dot-down"}`} />
          {target.device_id ? <a href={href({ page: "device", id: target.device_id })}>{target.name}</a> : <span>{target.name}</span>}
          {target.outlet && <span className="muted small"> · {t("outlet {name}", { name: target.outlet })}</span>}
          {target.watts !== undefined && <span className="pw-w">{watts(target.watts)}</span>}
          {target.children && target.children.length > 0 && <TargetList ts={target.children} />}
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
      <section className="card modal" onClick={(e) => e.stopPropagation()} role="dialog" aria-label={t("What it powers")}>
        <h3>{t("What's plugged into {device}?", { device: meter.device_name })}</h3>
        <p className="muted small">
          {outlets.length > 0
            ? t("Tick everything plugged into this device, and the outlet if you know it.")
            : t("Tick everything plugged into this device.")}{" "}
          {t("A PDU or smart plug on it brings what it powers along. Nothing can discover a power cable: this is yours to keep right.")}
        </p>
        <input className="pw-search" placeholder={t("Search devices and rack items")} value={q} onChange={(e) => setQ(e.target.value)} />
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
                    {powerKinds[c.kind] ?? c.kind}
                    {c.rack ? ` · ${c.rack}` : ""}
                  </span>
                </label>
                {on &&
                  (outlets.length > 0 ? (
                    <select value={sel[k]} onChange={(e) => setSel({ ...sel, [k]: e.target.value })} aria-label={t("Outlet")}>
                      <option value="">{t("outlet?")}</option>
                      {sel[k] && !outlets.some((o) => o.id === sel[k]) && <option value={sel[k]}>{sel[k]}</option>}
                      {outlets.map((o) => (
                        <option key={o.id} value={o.id}>
                          {o.name ? `${o.id}: ${o.name}` : o.id}
                        </option>
                      ))}
                    </select>
                  ) : (
                    <input className="pw-outlet" placeholder={t("outlet")} value={sel[k]} onChange={(e) => setSel({ ...sel, [k]: e.target.value })} />
                  ))}
              </div>
            );
          })}
          {choices.length === 0 && <p className="muted small">{t("Nothing matches.")}</p>}
        </div>
        <div className="pw-actions">
          <SaveStatus state={saver.state} error={saver.error} />
          <button className="primary" onClick={close}>
            {t("Done")}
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
      {t("Rated power")}{" "}
      <input inputMode="numeric" value={v} placeholder={meter.rated_w ? String(meter.rated_w) : "W"} onChange={(e) => setV(e.target.value)} onBlur={save} />{" "}
      W <span className="muted">{t("(on its label; the UPS reports only its load)")}</span> <SaveStatus state={saver.state} error={saver.error} />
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
            {[m.vendor, m.model].filter(Boolean).join(" ")} {m.via && <>· {m.via}</>} · {t("read {when}", { when: timeAgo(m.read_at) })}
          </div>
        </div>
        <span className={`ex-level ex-${level}`}>
          {m.low_battery ? t("Battery low") : stateText[m.state ?? "unknown"]}
          {m.state === "on_battery" && m.on_battery_s ? ` ${t("for {duration}", { duration: duration(m.on_battery_s) })}` : ""}
        </span>
      </header>
      <div className="pw-figs">
        <div className="pw-fig">
          <span className="pw-fig-v">{m.charge_pct !== undefined ? `${Math.round(m.charge_pct)}%` : "—"}</span>
          <span className="pw-fig-l">{t("battery")}</span>
          {m.charge_pct !== undefined && (
            <span className="pw-bar">
              <span style={{ width: `${Math.min(100, m.charge_pct)}%` }} />
            </span>
          )}
        </div>
        <div className="pw-fig">
          <span className="pw-fig-v">{m.runtime_s !== undefined ? duration(m.runtime_s) : "—"}</span>
          <span className="pw-fig-l">{t("runtime at this load")}</span>
        </div>
        <div className="pw-fig">
          <span className="pw-fig-v">{m.load_pct !== undefined ? `${Math.round(m.load_pct)}%` : "—"}</span>
          <span className="pw-fig-l">{tc("UPS", "load")}{m.draw_w !== undefined && <> · {watts(m.draw_w, m.estimated)}</>}</span>
        </div>
        <div className="pw-fig">
          <span className="pw-fig-v">{m.volts_in !== undefined ? `${Math.round(m.volts_in)} V` : "—"}</span>
          <span className="pw-fig-l">{t("mains in")}</span>
        </div>
        {m.temp_c !== undefined && (
          <div className="pw-fig">
            <span className="pw-fig-v">{m.temp_c.toFixed(0)} °C</span>
            <span className="pw-fig-l">{t("battery temp.")}</span>
          </div>
        )}
      </div>
      <div className="pw-notes small">
        {m.replace_battery && <span className="bad">{t("Battery needs replacing.")} </span>}
        {m.overload && <span className="bad">{t("Overloaded.")} </span>}
        {m.test_result && (
          <span className={m.test_result === "failed" ? "bad" : "muted"}>
            {t("Last self-test: {result}", { result: testResult[m.test_result] ?? m.test_result })}
            {m.test_date ? ` (${m.test_date})` : ""}.{" "}
          </span>
        )}
        {m.low_runtime_s !== undefined && <span className="muted">{t("Signals low battery with {duration} left.", { duration: duration(m.low_runtime_s) })}</span>}
      </div>
      {m.watts === undefined && <RatedInput meter={m} onSaved={onSaved} />}

      <div className="pw-cols">
        <div>
          <h4>
            {t("What's on it")}{" "}
            {edits && (
              <button className="linklike small" onClick={onEdit}>
                {m.powers && m.powers.length > 0 ? t("Edit") : t("Say what's plugged in")}
              </button>
            )}
          </h4>
          {m.powers && m.powers.length > 0 ? (
            <TargetList ts={m.powers} />
          ) : (
            <p className="muted small">{t("Nobody has said yet.")}{edits && <> {t("Nothing can discover a power cable: tick what's plugged into it.")}</>}</p>
          )}
          {m.clients && m.clients.length > 0 && (
            <p className="small muted">{t("Watching it to shut down on low battery: {clients}.", { clients: m.clients.join(", ") })}</p>
          )}
        </div>
        <div>
          <h4>{t("In a power cut")}</h4>
          {m.shutdown && m.shutdown.length > 0 ? (
            <ol className="pw-steps">
              {m.shutdown.map((s, i) => (
                <li key={i}>
                  <strong>{s.at === "now" ? t("At once") : s.after_s !== undefined ? t("After ~{duration}", { duration: duration(s.after_s) }) : (stepText[s.at] ?? s.at)}</strong>
                  {s.at !== "now" && s.after_s !== undefined && <span className="muted"> ({stepText[s.at] ?? s.at})</span>}: {stepText[s.what] ?? s.what}
                  <div className="small">{s.targets.join(", ")}</div>
                </li>
              ))}
            </ol>
          ) : (
            <p className="muted small">{edits ? t("Say what's plugged into it to see the order things go down.") : t("Not known: nobody has said what's plugged into it.")}</p>
          )}
          {(!m.clients || m.clients.length === 0) && m.powers && m.powers.length > 0 && (
            <p className="small muted">
              {t("Nothing is set to shut down cleanly on this UPS's signal (NUT's upsmon, PowerChute, the NAS's UPS service): everything on it just loses power when the battery is empty.")}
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
      <h3>{t("The lab over the last 7 days")}</h3>
      <svg className="pw-chart" viewBox={`0 0 ${W} ${H + 14}`} role="img" aria-label={t("Hourly draw, last 7 days")}>
        {h.map((x) => {
          const t = new Date(x.hour).getTime();
          const bh = (x.watts / max) * H;
          return (
            <rect key={x.hour} x={((t - first) / span) * (W - bw)} y={H - bh} width={bw} height={bh}>
              <title>
                {dateTime(new Date(x.hour), undefined, dateLocale)}: {watts(x.watts)}
              </title>
            </rect>
          );
        })}
        <text x={0} y={H + 12} className="pw-axis">
          {new Date(first).toLocaleDateString(dateLocale)}
        </text>
        <text x={W} y={H + 12} textAnchor="end" className="pw-axis">
          {t("peak {power}", { power: watts(max) })}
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
        {t("Price per kWh")} <input inputMode="decimal" value={price} placeholder="0.25" onChange={(e) => setPrice(e.target.value)} />
      </label>
      <label className="small">
        {t("Currency")} <input value={cur} placeholder="€, $, kr" maxLength={8} onChange={(e) => setCur(e.target.value)} />
      </label>
      <SaveStatus state={saver.state} error={saver.error} />
      {saver.invalid && <span className="warn-text small">{t("The price is a number, like 0.25.")}</span>}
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
        else setErr(x instanceof HttpError ? x.message : t("Could not load the power readings."));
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
          title={t("Power")}
          sub={
            rep && !none && (
              <>
                {rich("The lab draws {power} now", { power: <strong>{watts(rep.lab.watts, rep.lab.estimated)}</strong> })}
                {rep.hours_30d > 0 && <> · {tn(Math.max(1, Math.round(rep.hours_30d / 24)), "{kwh} kWh a month at the last {n} day's average", "{kwh} kWh a month at the last {n} days' average", { kwh: rep.kwh_month })}</>}
                {rep.price_per_kwh > 0 && rep.cost_month > 0 && <> · {t("about {cost} a month", { cost: money(rep.cost_month, rep.currency) })}</>}
                {onBattery > 0 && (
                  <>
                    {" · "}
                    <span className="bad">
                      {tn(onBattery, "{n} UPS on battery", "{n} UPSes on battery")}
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
            <h3>{t("Rackward doesn't read any power yet")}</h3>
            <p className="muted">
              {rich("This page needs a power source: a UPS or PDU with a network card (as an SNMP device), a UPS on a NUT server (TrueNAS, Synology, Unraid and OPNsense have one built in), a Shelly or Tasmota smart plug, or a server's management controller (iDRAC, iLO) over Redfish. Add one on the {sources} page.", {
                sources: <AdminLink to={{ page: "sources", add: "power" }}>{t("Sources")}</AdminLink>,
              })}
            </p>
            {rep && rep.sources > 0 && (
              <p className="muted small">
                {t("Your SNMP sources are read for a UPS or PDU too; none of them answered as one.")}
              </p>
            )}
          </section>
        )}

        {ups.map((m) => (
          <UPSCard key={`${m.device_id}/${m.name}`} m={m} onEdit={() => setEdit(m)} onSaved={load} />
        ))}

        {rep && (rep.no_ups ?? []).length > 0 && ups.length > 0 && (
          <section className="card">
            <h3>{t("Not on a UPS")}</h3>
            <p className="muted small">
              {t("Network gear and servers nobody has put on a UPS: they go off the moment the mains does (or tick them under the UPS that powers them).")}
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
            <h3>{t("PDUs, smart plugs and servers")}</h3>
            <table className="tbl">
              <thead>
                <tr>
                  <th>{tc("meter", "What")}</th>
                  <th>{t("Now")}</th>
                  <th>{t("24 h average")}</th>
                  <th>{t("Powers")}</th>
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
                        {m.on === false ? ` · ${t("relay off")}` : ""}
                      </div>
                    </td>
                    <td>{watts(m.draw_w, m.estimated) || <span className="muted">—</span>}</td>
                    <td>{watts(m.avg_24h_w)}</td>
                    <td className="small">
                      {m.kind === "server" ? (
                        <span className="muted">{t("its own reading")}</span>
                      ) : (
                        <>
                          {m.powers && m.powers.length > 0 ? m.powers.map((target) => target.name).join(", ") : <span className="muted">{t("not said")}</span>}{" "}
                          {edits && (
                            <button className="linklike small" onClick={() => setEdit(m)}>
                              {t("Edit")}
                            </button>
                          )}
                          {m.outlets && m.outlets.length > 0 && (
                            <div className="muted">
                              {m.outlets
                                .map((o) => `${o.id}${o.name ? ` ${o.name}` : ""}${o.on === false ? ` (${tc("outlet", "off")})` : o.watts !== undefined ? ` ${watts(o.watts)}` : ""}`)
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
            <h3>{t("Who draws what")}</h3>
            <table className="tbl">
              <thead>
                <tr>
                  <th>{t("Device")}</th>
                  <th>{t("Now")}</th>
                  <th>{t("Rack")}</th>
                  <th>{t("On a UPS")}</th>
                </tr>
              </thead>
              <tbody>
                {(rep.devices ?? []).map((d) => (
                  <tr key={d.device_id ?? `i${d.rack_item_id}`}>
                    <td>
                      {d.device_id ? <a href={href({ page: "device", id: d.device_id })}>{d.name}</a> : d.name}
                      <div className="muted small">{powerKinds[d.kind] ?? d.kind}</div>
                    </td>
                    <td>{watts(d.watts, d.estimated) || <span className="muted">{t("not measured")}</span>}</td>
                    <td>{d.rack ?? ""}</td>
                    <td>{d.ups && d.ups.length > 0 ? t("yes") : <span className="muted">{t("no")}</span>}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </section>
        )}

        {rep && (rep.racks ?? []).some((r) => r.total.meters > 0) && (
          <section className="card ip-card">
            <h3>{t("Racks")}</h3>
            <table className="tbl">
              <thead>
                <tr>
                  <th>{t("Rack")}</th>
                  <th>{t("Now")}</th>
                  <th>{t("Not measured")}</th>
                </tr>
              </thead>
              <tbody>
                {(rep.racks ?? []).map((r) => (
                  <tr key={r.id}>
                    <td>
                      <a href={href({ page: "racks", rack: r.id })}>{r.name}</a>
                    </td>
                    <td>{r.total.meters > 0 ? watts(r.total.watts, r.total.estimated) : <span className="muted">—</span>}</td>
                    <td className="small muted">{r.unmeasured > 0 ? tn(r.items, "{count} of {n} item", "{count} of {n} items", { count: r.unmeasured }) : ""}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </section>
        )}

        {rep && <History rep={rep} />}
        {rep && !none && (
          <p className="muted small pw-foot">
            {t("Totals count each watt once: a PDU or plug on a UPS is inside the UPS's figure, a server on a measured outlet inside that outlet's. ≈ marks a UPS's load × its rated power. Hourly averages only, kept a year.")}
          </p>
        )}
        {edit && rep && <FeedEditor meter={edit} rep={rep} onClose={() => setEdit(null)} onSaved={load} />}
      </main>
    </div>
  );
}
