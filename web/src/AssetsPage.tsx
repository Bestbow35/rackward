// What the lab owns (M24, decision 0039): purchase, price, warranty, end of
// life, location and spare-parts bin per asset; the lab's total cost; the
// warranties soonest-ending first; the devices with no record yet. Typed in
// here; discovery fills in what it knows (model, serial) as a hint.
import { language, tc, tn, tr } from "./i18n";
import { rich } from "./rich";
import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent } from "react";
import { api, HttpError, money, type Asset, type AssetDevice, type AssetInput, type AssetStatus, type AssetsReport, type DateState } from "./api";
import { Icon } from "./Icons";
import { DraftNote, SaveStatus, useDraft, useSavedValue } from "./autosave";
import { PageBar, PageHeader } from "./Shell";
import { closeTo, href, navigate } from "./route";
import { EndOfLifeCard, EolPill } from "./EndOfLife";
import { forAdmins, useCanEdit } from "./role";

export const statusText: Record<AssetStatus, string> = { in_use: tc("asset", "In use"), spare: tr("Spare"), retired: tr("Retired") };

const relative = new Intl.RelativeTimeFormat(language);

/** "in 12 days", "today", "3 months ago" for a day count. */
export function daysText(n: number | undefined): string {
  if (n === undefined) return "";
  if (n === 0) return tr("today");
  const a = Math.abs(n);
  const unit = a >= 730 ? "year" : a >= 60 ? "month" : "day";
  const count = a >= 730 ? Math.round(a / 365) : a >= 60 ? Math.round(a / 30.4) : a;
  return relative.format(Math.sign(n) * count, unit);
}

export function ageText(months: number | undefined): string {
  if (months === undefined) return "";
  if (months < 1) return tr("new");
  if (months < 24) return tn(months, "{n} mo old", "{n} mo old");
  const years = Math.floor(months / 12);
  return months % 12
    ? tr("{years} yr {months} mo old", { years, months: months % 12 })
    : tr("{years} yr old", { years });
}

const pillClass: Record<DateState, string> = { none: "pill", ok: "pill s-up", ending: "pill warn", ended: "pill s-down" };

/** A warranty's state in words, as a pill. */
export function WarrantyPill({
  state,
  days,
  date,
  what = "warranty",
  relative,
}: {
  state: DateState;
  days?: number;
  date?: string;
  what?: string;
  relative?: boolean; // "for 3 months" instead of the date (the date is shown beside it)
}) {
  const warranty = what === "warranty";
  if (state === "none") return <span className="muted small">{warranty ? tr("no warranty date") : tr("no end-of-life date")}</span>;
  const when = daysText(days);
  const label = state === "ended"
    ? (warranty ? tr("ended {when}", { when }) : tr("past {when}", { when }))
    : state === "ending" && !warranty ? tr("soon {when}", { when })
    : state === "ending" || relative ? tr("ends {when}", { when })
    : tr("until {date}", { date: date ?? "" });
  return <span className={pillClass[state]} title={date}>{label}</span>;
}

const empty: AssetInput = {
  device_id: "",
  name: "",
  status: "in_use",
  vendor: "",
  model: "",
  serial: "",
  quantity: 1,
  purchased: "",
  price_cents: null,
  seller: "",
  warranty_until: "",
  eol: "",
  location: "",
  bin: "",
  note: "",
};

function inputOf(a: Asset): AssetInput {
  return {
    device_id: a.device_id ?? "",
    name: a.name,
    status: a.status,
    vendor: a.vendor ?? "",
    model: a.model ?? "",
    serial: a.serial ?? "",
    quantity: a.quantity,
    purchased: a.purchased ?? "",
    price_cents: a.price_cents ?? null,
    seller: a.seller ?? "",
    warranty_until: a.warranty_until ?? "",
    eol: a.eol ?? "",
    location: a.location ?? "",
    bin: a.bin ?? "",
    note: a.note ?? "",
  };
}

function priceText(cents: number | null): string {
  return cents === null ? "" : String(cents / 100);
}

/** Parses "1234.5" or "1 234,50" into cents; null = empty; NaN = not a number. */
function parsePrice(s: string): number | null {
  const t = s.replace(/[\s']/g, "").replace(",", ".");
  if (t === "") return null;
  const n = Number(t);
  return Number.isFinite(n) && n >= 0 ? Math.round(n * 100) : NaN;
}

function addYears(date: string, years: number): string {
  const d = new Date(date + "T12:00:00");
  if (Number.isNaN(d.getTime())) return "";
  d.setFullYear(d.getFullYear() + years);
  d.setDate(d.getDate() - 1); // the last day covered
  return d.toISOString().slice(0, 10);
}

const otherPlace = "\u0000other"; // not a location anyone can type

// Where an asset is: one of the racks, a place already recorded, or any text.
// With neither racks nor places yet, it's a plain text field.
function LocationField({
  value,
  used,
  mounted,
  onChange,
}: {
  value: string;
  used: string[]; // locations recorded on any asset
  mounted?: string; // where the device sits in a rack, if it does
  onChange: (v: string) => void;
}) {
  const [racks, setRacks] = useState<string[]>([]);
  const [custom, setCustom] = useState(false);
  useEffect(() => {
    api
      .racks()
      .then((r) => setRacks([...new Set([...r.racks, ...(r.rooms ?? [])].map((x) => x.name))]))
      .catch(() => setRacks([])); // the other places are still offered
  }, []);
  const others = used.filter((l) => !racks.includes(l));
  const listed = racks.includes(value) || others.includes(value);
  const input = (
    <input
      value={value}
      onChange={(e) => onChange(e.target.value)}
      maxLength={200}
      aria-label={tr("Location")}
      placeholder={mounted ?? tr("Closet, rack 01, office…")}
      autoFocus={custom}
    />
  );
  if (racks.length === 0 && others.length === 0) return input;
  const typing = custom || (value !== "" && !listed);
  const option = (l: string) => (
    <option key={l} value={l}>
      {l}
    </option>
  );
  return (
    <>
      <select
        value={typing ? otherPlace : value}
        onChange={(e) => {
          const other = e.target.value === otherPlace;
          setCustom(other);
          onChange(other ? "" : e.target.value);
        }}
        aria-label={tr("Location")}
      >
        <option value="">{mounted ? tr("Where it's mounted ({location})", { location: mounted }) : tr("Not set")}</option>
        {racks.length > 0 && <optgroup label={tr("Racks")}>{racks.map(option)}</optgroup>}
        {others.length > 0 && <optgroup label={tr("Already used")}>{others.map(option)}</optgroup>}
        <option value={otherPlace}>{tr("Somewhere else…")}</option>
      </select>
      {typing && input}
    </>
  );
}

function AssetForm({
  asset,
  start,
  devices,
  places,
  currency,
  onDone,
}: {
  asset: Asset | null;
  start: AssetInput;
  devices: AssetDevice[];
  places: string[];
  currency: string;
  onDone: (changed: boolean) => void;
}) {
  const [f, setF] = useState<AssetInput>(start);
  const [price, setPrice] = useState(priceText(start.price_cents));
  const [err, setErr] = useState("");
  const dev = devices.find((d) => d.id === f.device_id);
  const set = <K extends keyof AssetInput>(k: K, v: AssetInput[K]) => setF((x) => ({ ...x, [k]: v }));

  const pickDevice = (id: string) => {
    const d = devices.find((x) => x.id === id);
    setF((x) => ({ ...x, device_id: id, quantity: id ? 1 : x.quantity, name: d && (!x.name || x.name === dev?.name) ? d.name : x.name }));
  };

  // It saves by itself (decision 0075): a new one is added once it has a name, then saved like any other. Until then
  // what was typed is a draft in this browser.
  const idRef = useRef(asset?.id ?? 0);
  const [createdId, setCreatedId] = useState(0);
  const changed = useRef(false);
  const cents = parsePrice(price);
  const draft = useDraft(asset || createdId ? null : `asset-new:${start.device_id}`, { f, price }, (d) => {
    setF(d.f);
    setPrice(d.price);
  });
  const draftClear = useRef(draft.clear);
  draftClear.current = draft.clear;
  const saver = useSavedValue(
    { ...f, price_cents: cents },
    async (body) => {
      if (idRef.current) await api.saveAsset(idRef.current, body);
      else {
        const r = await api.addAsset(body);
        idRef.current = r.id;
        draftClear.current();
        setCreatedId(r.id);
      }
      changed.current = true;
    },
    { delay: 800, valid: (b) => b.name.trim() !== "" && !Number.isNaN(b.price_cents) },
  );
  const close = async () => {
    await saver.flush();
    if (saver.state === "error" && !window.confirm(tr("The last change wasn't saved ({error}). Close anyway?", { error: saver.error }))) return;
    if (saver.invalid && saver.changed && idRef.current && !window.confirm(tr("It has no name or a price that isn't a number, so the last change isn't saved. Close anyway?")))
      return;
    onDone(changed.current);
  };
  const submit = (e: FormEvent) => {
    e.preventDefault();
    void close();
  };
  const discard = async () => {
    draft.clear();
    await saver.drop();
    if (idRef.current && !asset) {
      try {
        await api.removeAsset(idRef.current);
      } catch {
        /* it stays; the list shows it */
      }
      onDone(true);
      return;
    }
    onDone(changed.current);
  };
  const remove = async () => {
    if (!asset || !window.confirm(tr("Remove the record of {name}? The device itself stays in the inventory.", { name: asset.name }))) return;
    await saver.drop();
    try {
      await api.removeAsset(asset.id);
      onDone(true);
    } catch (x) {
      saver.queue(); // it stays, so what was changed in it does too
      setErr(x instanceof HttpError ? x.message : tr("Could not remove it."));
    }
  };

  return (
    <div className="modal-back" onClick={() => void close()}>
      <section className="card modal as-modal" onClick={(e) => e.stopPropagation()} role="dialog" aria-label={tr("Asset")}>
        <h3>{asset || createdId ? (f.name ? tr("Edit {name}", { name: f.name }) : tr("Edit the asset")) : tr("Add an asset")}</h3>
        {draft.restored && (
          <DraftNote
            onDiscard={() => {
              draft.clear();
              setF(start);
              setPrice(priceText(start.price_cents));
            }}
          />
        )}
        <form className="form-grid" onSubmit={submit}>
          <label className="wide">
            {tr("Device")}
            <select value={f.device_id} onChange={(e) => pickDevice(e.target.value)}>
              <option value="">{tr("Not in the inventory (a spare part, a cable box, a rack…)")}</option>
              {devices.map((d) => (
                <option key={d.id} value={d.id}>
                  {d.name}
                  {d.present ? "" : " " + tr("(gone)")}
                </option>
              ))}
            </select>
          </label>
          <label>
            {tr("Name")}
            <input value={f.name} onChange={(e) => set("name", e.target.value)} maxLength={200} required autoFocus={!asset} />
          </label>
          <label>
            {tr("Status")}
            <span className="seg" role="group" aria-label={tr("Status")}>
              {(["in_use", "spare", "retired"] as const).map((s) => (
                <button key={s} type="button" aria-pressed={f.status === s} onClick={() => set("status", s)}>
                  {statusText[s]}
                </button>
              ))}
            </span>
          </label>
          <label>
            {tr("Vendor")}
            <input value={f.vendor} onChange={(e) => set("vendor", e.target.value)} maxLength={200} placeholder={dev?.vendor} />
          </label>
          <label>
            {tr("Model")}
            <input value={f.model} onChange={(e) => set("model", e.target.value)} maxLength={200} placeholder={dev?.model} />
          </label>
          <label>
            {tr("Serial number")}
            <input value={f.serial} onChange={(e) => set("serial", e.target.value)} maxLength={200} placeholder={dev?.serial} />
          </label>
          <label>
            {tr("Quantity")}
            <input
              type="number"
              min={1}
              max={100000}
              value={f.quantity}
              disabled={!!f.device_id}
              onChange={(e) => set("quantity", Math.max(1, Number(e.target.value) || 1))}
            />
          </label>
          <label>
            {tr("Purchased")}
            <input type="date" value={f.purchased} onChange={(e) => set("purchased", e.target.value)} />
          </label>
          <label>
            <span>
              {tr("Price")} {currency && <span className="muted">{tr("({currency}, each)", { currency })}</span>}
            </span>
            <input inputMode="decimal" value={price} onChange={(e) => setPrice(e.target.value)} placeholder="459.90" />
          </label>
          <label>
            {tr("Bought from")}
            <input value={f.seller} onChange={(e) => set("seller", e.target.value)} maxLength={200} />
          </label>
          <label>
            <span>
              {tr("Warranty until")} <span className="muted">{tr("(the last day covered)")}</span>
            </span>
            <input type="date" value={f.warranty_until} onChange={(e) => set("warranty_until", e.target.value)} />
            {f.purchased && (
              <span className="as-quick small">
                {[1, 2, 3, 5].map((y) => (
                  <button key={y} type="button" className="linklike small" onClick={() => set("warranty_until", addYears(f.purchased, y))}>
                    +{tn(y, "{n} yr", "{n} yr")}
                  </button>
                ))}
              </span>
            )}
          </label>
          <label>
            <span>
              {tr("End of life")} <span className="muted">{tr("(no more updates or support)")}</span>
            </span>
            <input type="date" value={f.eol} onChange={(e) => set("eol", e.target.value)} />
          </label>
          <label>
            {tr("Location")}
            <LocationField value={f.location} used={places} mounted={dev?.location} onChange={(v) => set("location", v)} />
          </label>
          <label>
            {tr("Spare-parts bin")}
            <input value={f.bin} onChange={(e) => set("bin", e.target.value)} maxLength={200} placeholder={tr("Drawer A")} />
          </label>
          <label className="wide">
            {tr("Note")}
            <textarea value={f.note} onChange={(e) => set("note", e.target.value)} maxLength={2000} rows={2} placeholder={tr("Order number, RMA, what it was bought for…")} />
          </label>
          {err && <p className="error wide">{err}</p>}
          <div className="form-actions wide">
            <button className="primary" type="submit">
              {tr("Done")}
            </button>
            {!asset && (
              <button type="button" onClick={() => void discard()} title={tr("Close without keeping it, and forget what was typed")}>
                {tr("Discard")}
              </button>
            )}
            <SaveStatus state={saver.state} error={saver.error} />
            {Number.isNaN(cents) ? (
              <span className="warn-text small">{tr("The price is a number, like 459 or 459.90; not saved until it is.")}</span>
            ) : (
              !f.name.trim() && <span className="muted small">{asset ? tr("Not saved until it has a name.") : tr("Added by itself once it has a name.")}</span>
            )}
            <span className="spacer" />
            {asset && (
              <button type="button" className="danger" onClick={remove}>
                <Icon name="trash" size={15} /> {tr("Remove")}
              </button>
            )}
          </div>
        </form>
      </section>
    </div>
  );
}

type Filter = "owned" | AssetStatus | "all";

export function AssetsPage({ id, device, onLoggedOut }: { id?: number; device?: string; onLoggedOut: () => void }) {
  const edits = useCanEdit();
  const [rep, setRep] = useState<AssetsReport | null>(null);
  const [err, setErr] = useState("");
  const [filter, setFilter] = useState<Filter>("owned");
  const [q, setQ] = useState("");
  const load = useCallback(() => {
    api
      .assets()
      .then((r) => (setRep(r), setErr("")))
      .catch((x: unknown) => {
        if (x instanceof HttpError && x.status === 401) onLoggedOut();
        else setErr(x instanceof HttpError ? x.message : tr("Could not load the assets."));
      });
  }, [onLoggedOut]);
  useEffect(load, [load]);

  const byId = useMemo(() => new Map((rep?.items ?? []).map((a) => [a.id, a])), [rep]);
  const editing = id !== undefined ? byId.get(id) : undefined;
  const newFor = device !== undefined ? device : undefined;
  const closeForm = (changed: boolean) => {
    closeTo({ page: "assets" });
    if (changed) load();
  };

  const shown = useMemo(() => {
    const t = q.trim().toLowerCase();
    return (rep?.items ?? []).filter((a) => {
      if (filter === "owned" && a.status === "retired") return false;
      if (filter !== "owned" && filter !== "all" && a.status !== filter) return false;
      if (!t) return true;
      return [a.name, a.device_name, a.vendor, a.model, a.serial, a.location, a.bin, a.seller, a.note].some((x) => x?.toLowerCase().includes(t));
    });
  }, [rep, filter, q]);

  const cur = rep?.currency ?? "";
  const tot = rep?.totals;
  const startFor = (devId: string): AssetInput => {
    const d = rep?.devices.find((x) => x.id === devId);
    return d ? { ...empty, device_id: d.id, name: d.name } : { ...empty };
  };

  return (
    <div className="page">
      <PageBar current="assets" />
      <main className="page-body">
        <PageHeader
          title={tr("Assets")}
          sub={
            rep
              ? tr("{records} · {owned} · warnings {days} before a warranty ends", {
                  records: tn(rep.items.length, "{n} record", "{n} records"),
                  owned: tn(tot!.owned.units, "{n} thing owned", "{n} things owned"),
                  days: tn(rep.warranty_window_days, "{n} day", "{n} days"),
                })
              : tr("Purchases, warranties, end of life, where things are and what's in the spare-parts bins.")
          }
        >
          {edits && (
            <>
              <a className="button" href={href({ page: "labels" })}>
                <Icon name="tag" size={16} /> {tr("Labels")}
              </a>
              <button className="primary" onClick={() => navigate({ page: "assets", device: "" })}>
                <Icon name="plus" size={16} /> {tr("Add asset")}
              </button>
            </>
          )}
        </PageHeader>
        {err && <p className="error">{err}</p>}
        {!rep && !err && <p className="muted">{tr("Loading…")}</p>}
        {rep && tot && (
          <>
            <div className="pw-figs">
              <div className="pw-fig">
                <span className="pw-fig-v">{money(tot.owned.cents, cur)}</span>
                <span className="pw-fig-l">
                  {tr("the lab: in use + spares")}{tot.owned.unpriced > 0 && " · " + tr("{n} without a price", { n: tot.owned.unpriced })}
                </span>
              </div>
              <div className="pw-fig">
                <span className="pw-fig-v">{money(tot.in_use.cents, cur)}</span>
                <span className="pw-fig-l">{tr("in use ·")} {tn(tot.in_use.count, "{n} record", "{n} records")}</span>
              </div>
              <div className="pw-fig">
                <span className="pw-fig-v">{money(tot.spare.cents, cur)}</span>
                <span className="pw-fig-l">{tr("spares ·")} {tn(tot.spare.units, "{n} part", "{n} parts")}</span>
              </div>
              <div className="pw-fig">
                <span className="pw-fig-v">{money(tot.retired.cents, cur)}</span>
                <span className="pw-fig-l">{tr("retired ·")} {tot.retired.count}</span>
              </div>
              <div className="pw-fig">
                <span className={`pw-fig-v ${rep.counts.warranty_ending ? "warn-text" : ""}`}>{rep.counts.warranty_ending}</span>
                <span className="pw-fig-l">
                  {tr("warranties ending ·")} {tn(rep.counts.warranty_active, "{n} active warranty", "{n} active warranties")}, {tn(rep.counts.warranty_ended, "{n} ended warranty", "{n} ended warranties")}
                </span>
              </div>
              <div className="pw-fig">
                <span className={`pw-fig-v ${rep.counts.eol_past ? "bad" : ""}`}>{rep.counts.eol_soon + rep.counts.eol_past}</span>
                <span className="pw-fig-l">
                  {tr("end of life ·")} {tr("{past} past, {soon} within 6 months", { past: rep.counts.eol_past, soon: rep.counts.eol_soon })}
                  {rep.counts.eol_accepted > 0 && ", " + tn(rep.counts.eol_accepted, "{n} accepted end date", "{n} accepted end dates")}
                </span>
              </div>
            </div>

            {rep.items.length === 0 && (
              <div className="callout">
                <Icon name="box" />
                <div>
                  <p>
                    <strong>{tr("Nothing recorded yet.")}</strong>{edits && <> {rich("Add what you paid, when, and until when it's under warranty: Rackward adds up the lab's cost and tells you ({event}) {days} before a warranty ends.", {
                      event: <code>warranty_ending</code>, days: tn(rep.warranty_window_days, "{n} day", "{n} days"),
                    })}</>}
                  </p>
                  {edits && <p className="small muted">{tr("Devices found by discovery are listed below, ready to fill in.")}</p>}
                </div>
              </div>
            )}

            {rep.warranties.length > 0 && (
              <section className="card ip-card">
                <h3>{tr("Warranties")}</h3>
                <p className="small muted">{tr("Soonest end first. Retired things are left out.")}</p>
                <table className="tbl">
                  <thead>
                    <tr>
                      <th>{tr("Asset")}</th>
                      <th>{tr("Warranty")}</th>
                      <th>{tr("Until")}</th>
                      <th>{tr("End of life")}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {rep.warranties.map((wid) => {
                      const a = byId.get(wid)!;
                      return (
                        <tr key={wid} className={a.warranty === "ending" ? "row-warn" : a.warranty === "ended" ? "row-down" : ""}>
                          <td>
                            <AssetName a={a} />
                          </td>
                          <td>
                            <WarrantyPill state={a.warranty} days={a.warranty_days} date={a.warranty_until} relative />
                          </td>
                          <td className="mono small">{a.warranty_until}</td>
                          <td>{a.eol ? <EolPill a={a} /> : <span className="muted">—</span>}</td>
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              </section>
            )}

            <EndOfLifeCard items={rep.end_of_life.map((id) => byId.get(id)!)} name={(a) => <AssetName a={a} />} onChanged={load} />

            <section className="card ip-card">
              <h3>{tr("Everything")}</h3>
              <div className="as-tools">
                <span className="seg" role="group" aria-label={tr("Show")}>
                  {(
                    [
                      ["owned", tr("Owned")],
                      ["in_use", tc("asset", "In use")],
                      ["spare", tr("Spares")],
                      ["retired", tr("Retired")],
                      ["all", tr("All")],
                    ] as const
                  ).map(([k, t]) => (
                    <button key={k} aria-pressed={filter === k} onClick={() => setFilter(k)}>
                      {t}
                    </button>
                  ))}
                </span>
                <label className="search-box">
                  <Icon name="search" size={15} />
                  <input value={q} onChange={(e) => setQ(e.target.value)} placeholder={tr("Name, model, serial, location, bin…")} aria-label={tr("Search")} />
                </label>
              </div>
              {shown.length === 0 ? (
                <p className="muted small as-none">{tr("Nothing here.")}</p>
              ) : (
                <div className="as-scroll">
                  <table className="tbl">
                    <thead>
                      <tr>
                        <th>{tr("Asset")}</th>
                        <th>{tr("Status")}</th>
                        <th>{tr("Purchased")}</th>
                        <th className="num">{tr("Price")}</th>
                        <th>{tr("Warranty")}</th>
                        <th>{tr("Where")}</th>
                      </tr>
                    </thead>
                    <tbody>
                      {shown.map((a) => (
                        <tr key={a.id} className={edits ? "clickable" : ""} onClick={edits ? () => navigate({ page: "assets", id: a.id }) : undefined}>
                          <td>
                            <AssetName a={a} />
                            {(a.model || a.discovered?.model) && <div className="small muted">{[a.vendor || a.discovered?.vendor, a.model || a.discovered?.model].filter(Boolean).join(" ")}</div>}
                          </td>
                          <td>{statusText[a.status]}</td>
                          <td className="small">
                            {a.purchased || <span className="muted">—</span>}
                            {a.age_months !== undefined && <div className="muted">{ageText(a.age_months)}</div>}
                          </td>
                          <td className="num">
                            {money(a.total_cents, cur)}
                            {a.quantity > 1 && a.price_cents !== undefined && (
                              <div className="small muted">
                                {a.quantity} × {money(a.price_cents, "")}
                              </div>
                            )}
                          </td>
                          <td>
                            <WarrantyPill state={a.warranty} days={a.warranty_days} date={a.warranty_until} />
                          </td>
                          <td className="small">
                            {a.location || a.rack || <span className="muted">—</span>}
                            {a.bin && <div className="muted">{tr("bin {bin}", { bin: a.bin })}</div>}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </section>

            <div className="as-cols">
              {rep.bins.length > 0 && (
                <section className="card">
                  <h3>{tr("Spare-parts bins")}</h3>
                  <ul className="plain as-groups">
                    {rep.bins.map((g) => (
                      <li key={g.name || "-"}>
                        <strong>{g.name || <span className="muted">{tr("No bin")}</span>}</strong>
                        <ul className="plain small">
                          {g.items.map((i) => {
                            const a = byId.get(i)!;
                            return (
                              <li key={i}>
                                {a.quantity > 1 && <span className="mono">{a.quantity} × </span>}
                                {edits ? <a href={href({ page: "assets", id: i })}>{a.name}</a> : a.name}
                              </li>
                            );
                          })}
                        </ul>
                      </li>
                    ))}
                  </ul>
                </section>
              )}
              {rep.locations.length > 0 && (
                <section className="card">
                  <h3>{tr("By location")}</h3>
                  <table className="tbl">
                    <tbody>
                      {rep.locations.map((g) => (
                        <tr key={g.name || "-"}>
                          <td>{g.name || <span className="muted">{tr("not recorded")}</span>}</td>
                          <td className="num small">{g.cost.units}</td>
                          <td className="num">{money(g.cost.cents, cur)}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </section>
              )}
            </div>

            {rep.untracked.length > 0 && (
              <section className="card">
                <h3>{tr("Not recorded yet")}</h3>
                <p className="small muted">{tr("Devices found by discovery with no purchase or warranty recorded.")}</p>
                <ul className="plain as-untracked">
                  {rep.untracked.map((d) => (
                    <li key={d.id}>
                      <a href={href({ page: "device", id: d.id })}>{d.name}</a>
                      <span className="small muted">{[d.kind, d.model].filter(Boolean).join(" · ")}</span>
                      {edits && (
                        <button className="linklike small" onClick={() => navigate({ page: "assets", device: d.id })}>
                          {tr("Add")}
                        </button>
                      )}
                    </li>
                  ))}
                </ul>
              </section>
            )}

            <Settings rep={rep} onSaved={load} />
          </>
        )}
        {rep && edits && (editing || newFor !== undefined) && (
          <AssetForm
            key={editing ? `e${editing.id}` : `n${newFor}`}
            asset={editing ?? null}
            start={editing ? inputOf(editing) : startFor(newFor ?? "")}
            devices={rep.devices}
            places={[...new Set(rep.items.flatMap((a) => (a.location ? [a.location] : [])))].sort((a, b) => a.localeCompare(b))}
            currency={cur}
            onDone={closeForm}
          />
        )}
      </main>
    </div>
  );
}

function AssetName({ a }: { a: Asset }) {
  return (
    <>
      {a.device_id && !a.device_gone ? <a href={href({ page: "device", id: a.device_id })}>{a.name}</a> : <span>{a.name}</span>}
      {a.device_gone && <span className="badge as-badge">{tr("gone")}</span>}
      {a.quantity > 1 && <span className="muted small"> × {a.quantity}</span>}
    </>
  );
}

const Settings = forAdmins(MoneyAndReminders);
function MoneyAndReminders({ rep, onSaved }: { rep: AssetsReport; onSaved: () => void }) {
  const [cur, setCur] = useState(rep.currency);
  const [days, setDays] = useState(String(rep.warranty_window_days));
  // Saves by itself (decision 0075).
  const saver = useSavedValue(
    { currency: cur, warranty_window_days: Number(days) },
    async (v) => {
      await api.assetSettings(v);
      onSaved();
    },
    { delay: 900, valid: (v) => v.currency.trim() !== "" && v.warranty_window_days >= 1 && v.warranty_window_days <= 365 },
  );
  const save = (e: FormEvent) => {
    e.preventDefault();
    void saver.flush();
  };
  return (
    <section className="card">
      <h3>{tr("Settings")}</h3>
      <form className="as-settings" onSubmit={save}>
        <label>
          {tr("Currency")} <span className="muted small">{tr("(shared with Power)")}</span>
          <input value={cur} onChange={(e) => setCur(e.target.value)} maxLength={8} placeholder="EUR" />
        </label>
        <label>
          {tr("Warn before a warranty ends")} <span className="muted small">{tr("(days)")}</span>
          <input type="number" min={1} max={365} value={days} onChange={(e) => setDays(e.target.value)} className="num" />
        </label>
        <SaveStatus state={saver.state} error={saver.error} />
        {saver.invalid && <span className="warn-text small">{tr("Not saved until there's a currency and 1 to 365 days.")}</span>}
      </form>
      <p className="small muted">
        {rich("A warranty inside this window raises {event} once per date: it shows in Logs and can be sent by an alert rule (Alerts › Set up).", { event: <code>warranty_ending</code> })}
      </p>
    </section>
  );
}
