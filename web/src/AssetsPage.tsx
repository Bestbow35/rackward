// What the lab owns (M24, decision 0039): purchase, price, warranty, end of
// life, location and spare-parts bin per asset; the lab's total cost; the
// warranties soonest-ending first; the devices with no record yet. Typed in
// here; discovery fills in what it knows (model, serial) as a hint.
import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent } from "react";
import { api, HttpError, money, type Asset, type AssetDevice, type AssetInput, type AssetStatus, type AssetsReport, type DateState } from "./api";
import { Icon } from "./Icons";
import { language, t } from "./i18n";
import { DraftNote, SaveStatus, useDraft, useSavedValue } from "./autosave";
import { PageBar, PageHeader } from "./Shell";
import { closeTo, href, navigate } from "./route";
import { EndOfLifeCard, EolPill } from "./EndOfLife";
import { forAdmins, useCanEdit } from "./role";

export const statusText: Record<AssetStatus, string> = { in_use: "In use", spare: "Spare", retired: "Retired" };

const relative = new Intl.RelativeTimeFormat(language);

/** "in 12 days", "today", "3 months ago" for a day count. */
export function daysText(n: number | undefined): string {
  if (n === undefined) return "";
  if (n === 0) return t("today");
  const a = Math.abs(n);
  const unit = a >= 730 ? "year" : a >= 60 ? "month" : "day";
  const count = a >= 730 ? Math.round(a / 365) : a >= 60 ? Math.round(a / 30.4) : a;
  return relative.format(Math.sign(n) * count, unit);
}

export function ageText(months: number | undefined): string {
  if (months === undefined) return "";
  if (months < 1) return "new";
  if (months < 24) return `${months} mo old`;
  return `${Math.floor(months / 12)} yr ${months % 12 ? `${months % 12} mo ` : ""}old`;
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
  if (state === "none") return <span className="muted small">no {what} date</span>;
  const word = state === "ended" ? (what === "warranty" ? "ended" : "past") : state === "ending" ? (what === "warranty" ? "ends" : "soon") : "until";
  return (
    <span className={pillClass[state]} title={date}>
      {state !== "ok" ? `${word} ${daysText(days)}` : relative ? `ends ${daysText(days)}` : `${word} ${date}`}
    </span>
  );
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
      aria-label="Location"
      placeholder={mounted ?? "Closet, rack 01, office…"}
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
        aria-label="Location"
      >
        <option value="">{mounted ? `Where it's mounted (${mounted})` : "Not set"}</option>
        {racks.length > 0 && <optgroup label="Racks">{racks.map(option)}</optgroup>}
        {others.length > 0 && <optgroup label="Already used">{others.map(option)}</optgroup>}
        <option value={otherPlace}>Somewhere else…</option>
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
    if (saver.state === "error" && !window.confirm(`The last change wasn't saved (${saver.error}). Close anyway?`)) return;
    if (saver.invalid && saver.changed && idRef.current && !window.confirm("It has no name or a price that isn't a number, so the last change isn't saved. Close anyway?"))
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
    if (!asset || !window.confirm(`Remove the record of ${asset.name}? The device itself stays in the inventory.`)) return;
    await saver.drop();
    try {
      await api.removeAsset(asset.id);
      onDone(true);
    } catch (x) {
      saver.queue(); // it stays, so what was changed in it does too
      setErr(x instanceof HttpError ? x.message : "Could not remove it.");
    }
  };

  return (
    <div className="modal-back" onClick={() => void close()}>
      <section className="card modal as-modal" onClick={(e) => e.stopPropagation()} role="dialog" aria-label="Asset">
        <h3>{asset || createdId ? `Edit ${f.name || "the asset"}` : "Add an asset"}</h3>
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
            Device
            <select value={f.device_id} onChange={(e) => pickDevice(e.target.value)}>
              <option value="">Not in the inventory (a spare part, a cable box, a rack…)</option>
              {devices.map((d) => (
                <option key={d.id} value={d.id}>
                  {d.name}
                  {d.present ? "" : " (gone)"}
                </option>
              ))}
            </select>
          </label>
          <label>
            Name
            <input value={f.name} onChange={(e) => set("name", e.target.value)} maxLength={200} required autoFocus={!asset} />
          </label>
          <label>
            Status
            <span className="seg" role="group" aria-label="Status">
              {(["in_use", "spare", "retired"] as const).map((s) => (
                <button key={s} type="button" aria-pressed={f.status === s} onClick={() => set("status", s)}>
                  {statusText[s]}
                </button>
              ))}
            </span>
          </label>
          <label>
            Vendor
            <input value={f.vendor} onChange={(e) => set("vendor", e.target.value)} maxLength={200} placeholder={dev?.vendor} />
          </label>
          <label>
            Model
            <input value={f.model} onChange={(e) => set("model", e.target.value)} maxLength={200} placeholder={dev?.model} />
          </label>
          <label>
            Serial number
            <input value={f.serial} onChange={(e) => set("serial", e.target.value)} maxLength={200} placeholder={dev?.serial} />
          </label>
          <label>
            Quantity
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
            Purchased
            <input type="date" value={f.purchased} onChange={(e) => set("purchased", e.target.value)} />
          </label>
          <label>
            <span>
              Price {currency && <span className="muted">({currency}, each)</span>}
            </span>
            <input inputMode="decimal" value={price} onChange={(e) => setPrice(e.target.value)} placeholder="459.90" />
          </label>
          <label>
            Bought from
            <input value={f.seller} onChange={(e) => set("seller", e.target.value)} maxLength={200} />
          </label>
          <label>
            <span>
              Warranty until <span className="muted">(the last day covered)</span>
            </span>
            <input type="date" value={f.warranty_until} onChange={(e) => set("warranty_until", e.target.value)} />
            {f.purchased && (
              <span className="as-quick small">
                {[1, 2, 3, 5].map((y) => (
                  <button key={y} type="button" className="linklike small" onClick={() => set("warranty_until", addYears(f.purchased, y))}>
                    +{y} yr
                  </button>
                ))}
              </span>
            )}
          </label>
          <label>
            <span>
              End of life <span className="muted">(no more updates or support)</span>
            </span>
            <input type="date" value={f.eol} onChange={(e) => set("eol", e.target.value)} />
          </label>
          <label>
            Location
            <LocationField value={f.location} used={places} mounted={dev?.location} onChange={(v) => set("location", v)} />
          </label>
          <label>
            Spare-parts bin
            <input value={f.bin} onChange={(e) => set("bin", e.target.value)} maxLength={200} placeholder="Drawer A" />
          </label>
          <label className="wide">
            Note
            <textarea value={f.note} onChange={(e) => set("note", e.target.value)} maxLength={2000} rows={2} placeholder="Order number, RMA, what it was bought for…" />
          </label>
          {err && <p className="error wide">{err}</p>}
          <div className="form-actions wide">
            <button className="primary" type="submit">
              Done
            </button>
            {!asset && (
              <button type="button" onClick={() => void discard()} title="Close without keeping it, and forget what was typed">
                Discard
              </button>
            )}
            <SaveStatus state={saver.state} error={saver.error} />
            {Number.isNaN(cents) ? (
              <span className="warn-text small">The price is a number, like 459 or 459.90; not saved until it is.</span>
            ) : (
              !f.name.trim() && <span className="muted small">{asset ? "Not saved until it has a name." : "Added by itself once it has a name."}</span>
            )}
            <span className="spacer" />
            {asset && (
              <button type="button" className="danger" onClick={remove}>
                <Icon name="trash" size={15} /> Remove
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
        else setErr(x instanceof HttpError ? x.message : "Could not load the assets.");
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
          title="Assets"
          sub={
            rep
              ? `${rep.items.length} records · ${tot!.owned.units} things owned · warnings ${rep.warranty_window_days} days before a warranty ends`
              : "Purchases, warranties, end of life, where things are and what's in the spare-parts bins."
          }
        >
          {edits && (
            <>
              <a className="button" href={href({ page: "labels" })}>
                <Icon name="tag" size={16} /> Labels
              </a>
              <button className="primary" onClick={() => navigate({ page: "assets", device: "" })}>
                <Icon name="plus" size={16} /> Add asset
              </button>
            </>
          )}
        </PageHeader>
        {err && <p className="error">{err}</p>}
        {!rep && !err && <p className="muted">Loading…</p>}
        {rep && tot && (
          <>
            <div className="pw-figs">
              <div className="pw-fig">
                <span className="pw-fig-v">{money(tot.owned.cents, cur)}</span>
                <span className="pw-fig-l">
                  the lab: in use + spares{tot.owned.unpriced > 0 && ` · ${tot.owned.unpriced} without a price`}
                </span>
              </div>
              <div className="pw-fig">
                <span className="pw-fig-v">{money(tot.in_use.cents, cur)}</span>
                <span className="pw-fig-l">in use · {tot.in_use.count} records</span>
              </div>
              <div className="pw-fig">
                <span className="pw-fig-v">{money(tot.spare.cents, cur)}</span>
                <span className="pw-fig-l">spares · {tot.spare.units} parts</span>
              </div>
              <div className="pw-fig">
                <span className="pw-fig-v">{money(tot.retired.cents, cur)}</span>
                <span className="pw-fig-l">retired · {tot.retired.count}</span>
              </div>
              <div className="pw-fig">
                <span className={`pw-fig-v ${rep.counts.warranty_ending ? "warn-text" : ""}`}>{rep.counts.warranty_ending}</span>
                <span className="pw-fig-l">
                  warranties ending · {rep.counts.warranty_active} active, {rep.counts.warranty_ended} ended
                </span>
              </div>
              <div className="pw-fig">
                <span className={`pw-fig-v ${rep.counts.eol_past ? "bad" : ""}`}>{rep.counts.eol_soon + rep.counts.eol_past}</span>
                <span className="pw-fig-l">
                  end of life · {rep.counts.eol_past} past, {rep.counts.eol_soon} within 6 months
                  {rep.counts.eol_accepted > 0 && `, ${rep.counts.eol_accepted} accepted`}
                </span>
              </div>
            </div>

            {rep.items.length === 0 && (
              <div className="callout">
                <Icon name="box" />
                <div>
                  <p>
                    <strong>Nothing recorded yet.</strong>{edits && <> Add what you paid, when, and until when it's under warranty: Rackward adds up the lab's
                    cost and tells you (<code>warranty_ending</code>) {rep.warranty_window_days} days before a warranty ends.</>}
                  </p>
                  {edits && <p className="small muted">Devices found by discovery are listed below, ready to fill in.</p>}
                </div>
              </div>
            )}

            {rep.warranties.length > 0 && (
              <section className="card ip-card">
                <h3>Warranties</h3>
                <p className="small muted">Soonest end first. Retired things are left out.</p>
                <table className="tbl">
                  <thead>
                    <tr>
                      <th>Asset</th>
                      <th>Warranty</th>
                      <th>Until</th>
                      <th>End of life</th>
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
              <h3>Everything</h3>
              <div className="as-tools">
                <span className="seg" role="group" aria-label="Show">
                  {(
                    [
                      ["owned", "Owned"],
                      ["in_use", "In use"],
                      ["spare", "Spares"],
                      ["retired", "Retired"],
                      ["all", "All"],
                    ] as const
                  ).map(([k, t]) => (
                    <button key={k} aria-pressed={filter === k} onClick={() => setFilter(k)}>
                      {t}
                    </button>
                  ))}
                </span>
                <label className="search-box">
                  <Icon name="search" size={15} />
                  <input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Name, model, serial, location, bin…" aria-label="Search" />
                </label>
              </div>
              {shown.length === 0 ? (
                <p className="muted small as-none">Nothing here.</p>
              ) : (
                <div className="as-scroll">
                  <table className="tbl">
                    <thead>
                      <tr>
                        <th>Asset</th>
                        <th>Status</th>
                        <th>Purchased</th>
                        <th className="num">Price</th>
                        <th>Warranty</th>
                        <th>Where</th>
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
                            {a.bin && <div className="muted">bin {a.bin}</div>}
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
                  <h3>Spare-parts bins</h3>
                  <ul className="plain as-groups">
                    {rep.bins.map((g) => (
                      <li key={g.name || "-"}>
                        <strong>{g.name || <span className="muted">No bin</span>}</strong>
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
                  <h3>By location</h3>
                  <table className="tbl">
                    <tbody>
                      {rep.locations.map((g) => (
                        <tr key={g.name || "-"}>
                          <td>{g.name || <span className="muted">not recorded</span>}</td>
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
                <h3>Not recorded yet</h3>
                <p className="small muted">Devices found by discovery with no purchase or warranty recorded.</p>
                <ul className="plain as-untracked">
                  {rep.untracked.map((d) => (
                    <li key={d.id}>
                      <a href={href({ page: "device", id: d.id })}>{d.name}</a>
                      <span className="small muted">{[d.kind, d.model].filter(Boolean).join(" · ")}</span>
                      {edits && (
                        <button className="linklike small" onClick={() => navigate({ page: "assets", device: d.id })}>
                          Add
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
      {a.device_gone && <span className="badge as-badge">gone</span>}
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
      <h3>Settings</h3>
      <form className="as-settings" onSubmit={save}>
        <label>
          Currency <span className="muted small">(shared with Power)</span>
          <input value={cur} onChange={(e) => setCur(e.target.value)} maxLength={8} placeholder="EUR" />
        </label>
        <label>
          Warn before a warranty ends <span className="muted small">(days)</span>
          <input type="number" min={1} max={365} value={days} onChange={(e) => setDays(e.target.value)} className="num" />
        </label>
        <SaveStatus state={saver.state} error={saver.error} />
        {saver.invalid && <span className="warn-text small">Not saved until there's a currency and 1 to 365 days.</span>}
      </form>
      <p className="small muted">
        A warranty inside this window raises <code>warranty_ending</code> once per date: it shows in Logs and can be sent by an alert rule
        (Alerts › Set up).
      </p>
    </section>
  );
}
