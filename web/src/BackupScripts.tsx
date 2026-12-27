// The Backups page's parts for people's own scripts and for restores
// (decision 0157): links a script calls when it finishes, and when a restore
// was last tried.
import { useEffect, useState, type FormEvent } from "react";
import { api, HttpError, type BackupsReport, type CheckIn, type CheckInMade, type DeviceDTO, type RestoreTest } from "./api";
import { every, fairLate, HOW, span, split, stateLevel, stateText, UNITS } from "./checkin";
import { cleanAddress } from "./connect";
import { CodeBlock } from "./CopyButton";
import { Icon } from "./Icons";
import { useCanEdit } from "./role";
import { href, useViewState } from "./route";
import { timeAgo } from "./time";

const said = (x: unknown, otherwise: string) => (x instanceof HttpError ? x.message : otherwise);

function Amount({ label, minutes, onChange }: { label: string; minutes: number; onChange: (m: number) => void }) {
  const [unit, setUnit] = useState(() => split(minutes).unit);
  const [text, setText] = useState(() => String(split(minutes).n));
  const put = (t: string, u: number) => {
    setText(t);
    setUnit(u);
    onChange(Math.round(Number(t) * u) || 0);
  };
  return (
    <label>
      {label}
      <span className="bks-amount">
        <input type="number" min={1} value={text} onChange={(e) => put(e.target.value, unit)} aria-label={label} required />
        <select value={unit} onChange={(e) => put(text, Number(e.target.value))} aria-label={`${label}: unit`}>
          {UNITS.map((u) => (
            <option key={u.min} value={u.min}>
              {u.many}
            </option>
          ))}
        </select>
      </span>
    </label>
  );
}

function CheckInForm({ old, onDone, onCancel }: { old?: CheckIn; onDone: (made?: CheckInMade, name?: string) => void; onCancel: () => void }) {
  const [name, setName] = useState(old?.name ?? "");
  const [device, setDevice] = useState(old?.device_id ?? "");
  const [everyMin, setEvery] = useState(old?.every_min ?? 1440);
  const [late, setLate] = useState(old?.late_min ?? fairLate(1440));
  const [ownLate, setOwnLate] = useState(!!old);
  const [devices, setDevices] = useState<DeviceDTO[]>([]);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  useEffect(() => {
    api
      .deviceList()
      .then((l) => setDevices(l.filter((d) => d.present && ["server", "nas", "router", "client", "other"].includes(d.kind)).sort((a, b) => a.name.localeCompare(b.name))))
      .catch(() => setDevices([])); // it stays a check-in without one
  }, []);
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setErr("");
    const b = { name: name.trim(), device_id: device, every_min: everyMin, late_min: late };
    try {
      if (old) {
        await api.saveCheckIn(old.id, b);
        onDone();
      } else onDone(await api.addCheckIn(b), b.name);
    } catch (x) {
      setErr(said(x, "Could not save it."));
      setBusy(false);
    }
  };
  return (
    <form className="form-grid bks-form" onSubmit={(e) => void submit(e)}>
      <label>
        Name
        <input value={name} onChange={(e) => setName(e.target.value)} maxLength={64} placeholder="Photos to the USB disk" required autoFocus />
      </label>
      <label>
        What it backs up <span className="muted">(a good run then counts as its backup)</span>
        <select value={device} onChange={(e) => setDevice(e.target.value)}>
          <option value="">Nothing on this list</option>
          {old?.device_id && !devices.some((d) => d.id === old.device_id) && <option value={old.device_id}>{old.device_name || "The one set now"}</option>}
          {devices.map((d) => (
            <option key={d.id} value={d.id}>
              {d.name}
            </option>
          ))}
        </select>
      </label>
      <Amount
        label="It runs every"
        minutes={everyMin}
        onChange={(m) => {
          setEvery(m);
          if (!ownLate) setLate(fairLate(m));
        }}
      />
      <Amount key={ownLate ? "own" : late} label="Tell me when it is late by" minutes={late} onChange={(m) => (setOwnLate(true), setLate(m))} />
      {err && (
        <p className="error wide" role="alert">
          {err}
        </p>
      )}
      <div className="form-actions wide">
        <button className="primary" type="submit" disabled={busy || !name.trim()}>
          {old ? "Save" : "Make the link"}
        </button>
        <button type="button" onClick={onCancel}>
          Cancel
        </button>
      </div>
    </form>
  );
}

function LinkMade({ made, name, onClose }: { made: CheckInMade; name: string; onClose: () => void }) {
  const [address, setAddress] = useState(made.base || window.location.origin);
  const [how, setHow] = useState<(typeof HOW)[number]["id"]>("script");
  const link = (cleanAddress(address) || window.location.origin) + made.path;
  const h = HOW.find((x) => x.id === how) ?? HOW[0];
  return (
    <div className="bks-made" role="status">
      <p>
        <strong>Copy the link for &quot;{name}&quot; now: it is shown once.</strong> All it can do is say that this script ran. Opening it in a browser counts as a run too.
      </p>
      <label className="bks-address">
        Rackward&apos;s address, as the script reaches it
        <input value={address} onChange={(e) => setAddress(e.target.value)} spellCheck={false} />
      </label>
      {/^https?:\/\/(localhost|127\.)/.test(address) && <p className="warn-text small">This address only works on the machine Rackward runs on.</p>}
      <span className="seg" role="group" aria-label="Where it goes">
        {HOW.map((x) => (
          <button key={x.id} aria-pressed={how === x.id} onClick={() => setHow(x.id)}>
            {x.label}
          </button>
        ))}
      </span>
      <CodeBlock code={h.code(link)} />
      <p className="muted small">
        {h.note} Any other program can open the link as it is after a good run, and with <code>/fail</code> behind it after a bad one.
      </p>
      <button className="primary" onClick={onClose}>
        <Icon name="check" size={15} /> I&apos;ve copied it
      </button>
    </div>
  );
}

export function CheckInsCard({ list, reload }: { list: CheckIn[]; reload: () => void }) {
  const edits = useCanEdit();
  const [form, open, close] = useViewState("checkin", 0); // 0 = closed, -1 = a new one, else the one being changed
  const [made, setMade] = useState<{ made: CheckInMade; name: string } | null>(null);
  const [err, setErr] = useState("");
  const act = async (what: Promise<unknown>, otherwise: string) => {
    setErr("");
    try {
      await what;
    } catch (x) {
      setErr(said(x, otherwise));
    }
    reload();
  };
  const again = (c: CheckIn) => {
    if (!window.confirm(`Make a new link for "${c.name}"? The old one stops working at once.`)) return;
    void act(api.newCheckInLink(c.id).then((m) => setMade({ made: m, name: c.name })), "Could not make a new link.");
  };
  const remove = (c: CheckIn) => {
    if (!window.confirm(`Remove "${c.name}"? Its link stops working, and nobody is told when the script stops running.`)) return;
    void act(api.deleteCheckIn(c.id), "Could not remove it.");
  };
  if (!edits && list.length === 0) return null;
  return (
    <section className="card bks" aria-labelledby="bks-scripts">
      <div className="bks-head">
        <h3 id="bks-scripts">Your own scripts</h3>
        {edits && form !== -1 && !made && (
          <button onClick={() => open(-1)}>
            <Icon name="plus" size={15} /> Add a script
          </button>
        )}
      </div>
      {(list.length === 0 || form === -1) && !made && (
        <p className="muted bks-intro">
          rsync, restic, Borg, rclone or anything else: the script calls a link when it finishes. You are told when it says it failed, and when the call doesn&apos;t come.
        </p>
      )}
      {err && (
        <p className="error" role="alert">
          {err}
        </p>
      )}
      {form === -1 && !made && (
        <CheckInForm
          onCancel={close}
          onDone={(m, name) => {
            close();
            if (m) setMade({ made: m, name: name ?? "" });
            reload();
          }}
        />
      )}
      {made && <LinkMade made={made.made} name={made.name} onClose={() => setMade(null)} />}
      {list.length > 0 && (
        <table className="tbl bks-tbl">
          <thead>
            <tr>
              <th aria-label="State" />
              <th>Script</th>
              <th>Last call</th>
              <th>Last good run</th>
              {edits && <th aria-label="Actions" />}
            </tr>
          </thead>
          <tbody>
            {list.map((c) =>
              form === c.id ? (
                <tr key={c.id}>
                  <td colSpan={5}>
                    <CheckInForm old={c} onCancel={close} onDone={() => (close(), reload())} />
                  </td>
                </tr>
              ) : (
                <tr key={c.id} className={stateLevel[c.state] === "danger" ? "row-down" : ""}>
                  <td>
                    <span className={`ex-level ex-${stateLevel[c.state]}`}>{stateText[c.state]}</span>
                  </td>
                  <td>
                    {c.name}
                    <div className="muted small">
                      {every(c.every_min)}
                      {c.device_id && c.device_name && (
                        <>
                          {" · backs up "}
                          <a href={href({ page: "device", id: c.device_id })}>{c.device_name}</a>
                        </>
                      )}
                    </div>
                  </td>
                  <td>
                    {c.last_at ? timeAgo(c.last_at) : <span className="muted">none yet</span>}
                    {c.state === "late" && <div className="small bad">due {timeAgo(c.due_at)}</div>}
                    {c.last_status === "failed" && (
                      <div className="small bad">said it failed{(c.last_code ?? 0) > 0 && ` (exit code ${c.last_code})`}</div>
                    )}
                    {c.state === "waiting" && <div className="small muted">told if none comes in {span(c.every_min + c.late_min)}</div>}
                  </td>
                  <td>{c.last_ok ? timeAgo(c.last_ok) : <span className="muted">none yet</span>}</td>
                  {edits && (
                    <td className="bks-act">
                      <button className="linklike small" onClick={() => open(c.id)} aria-label={`Change ${c.name}`}>
                        Change
                      </button>
                      <button className="linklike small" onClick={() => again(c)} aria-label={`New link for ${c.name}`}>
                        New link
                      </button>
                      <button className="linklike small" onClick={() => remove(c)} aria-label={`Remove ${c.name}`}>
                        Remove
                      </button>
                    </td>
                  )}
                </tr>
              ),
            )}
          </tbody>
        </table>
      )}
    </section>
  );
}

const today = () => new Date().toLocaleDateString("sv"); // YYYY-MM-DD, local
const day = (iso: string) => new Date(iso + "T12:00:00").toLocaleDateString(undefined, { day: "numeric", month: "short", year: "numeric" });

function RestoreForm({ x, onDone, onCancel }: { x: RestoreTest; onDone: () => void; onCancel: () => void }) {
  const [tested, setTested] = useState(today());
  const [note, setNote] = useState(x.note ?? "");
  const [err, setErr] = useState("");
  const save = (date: string) =>
    void api
      .saveRestoreTest({ key: x.key, tested: date, note: date ? note.trim() : "" })
      .then(onDone)
      .catch((e: unknown) => setErr(said(e, "Could not save it.")));
  return (
    <form
      className="bks-restore"
      onSubmit={(e) => {
        e.preventDefault();
        save(tested);
      }}
    >
      <label>
        Tried on
        <input type="date" value={tested} max={today()} onChange={(e) => setTested(e.target.value)} required />
      </label>
      <label className="bks-note">
        Note
        <input value={note} onChange={(e) => setNote(e.target.value)} maxLength={500} placeholder="What came back, how long it took" autoFocus />
      </label>
      <button className="primary" type="submit">
        Save
      </button>
      <button type="button" onClick={onCancel}>
        Cancel
      </button>
      {x.tested && (
        <button type="button" className="linklike small" onClick={() => save("")}>
          Never tried after all
        </button>
      )}
      {err && (
        <p className="error" role="alert">
          {err}
        </p>
      )}
    </form>
  );
}

const reminders = [
  { days: 90, label: "after 3 months" },
  { days: 180, label: "after half a year" },
  { days: 365, label: "after a year" },
  { days: 0, label: "never" },
];

export function RestoresCard({ rep, system, reload }: { rep: BackupsReport; system: (kind: string) => string; reload: () => void }) {
  const edits = useCanEdit();
  const [form, open, close] = useViewState("restore", "");
  const [err, setErr] = useState("");
  if (rep.restores.length === 0) return null;
  const choices = reminders.some((r) => r.days === rep.restore_days) ? reminders : [...reminders, { days: rep.restore_days, label: `after ${rep.restore_days} days` }];
  const remind = (days: number) => {
    setErr("");
    api
      .setRestoreDays(days)
      .then(reload)
      .catch((e: unknown) => setErr(said(e, "Could not save the reminder.")));
  };
  return (
    <section className="card bks" aria-labelledby="bks-restores">
      <div className="bks-head">
        <h3 id="bks-restores">Restores you have tried</h3>
        {edits && (
          <label className="bks-remind small">
            Remind me
            <select value={rep.restore_days} onChange={(e) => remind(Number(e.target.value))}>
              {choices.map((r) => (
                <option key={r.days} value={r.days}>
                  {r.label}
                </option>
              ))}
            </select>
          </label>
        )}
      </div>
      <p className="muted bks-intro">Only a restore shows that a backup works. Bring one file or one machine back now and then, and write it down here.</p>
      {err && (
        <p className="error" role="alert">
          {err}
        </p>
      )}
      <table className="tbl bks-tbl">
        <thead>
          <tr>
            <th>Backups on</th>
            <th>Last tried</th>
            <th>Note</th>
            {edits && <th aria-label="Actions" />}
          </tr>
        </thead>
        <tbody>
          {rep.restores.map((x) =>
            form === x.key ? (
              <tr key={x.key}>
                <td colSpan={4}>
                  <strong>{x.name}</strong>
                  <RestoreForm x={x} onCancel={close} onDone={() => (close(), reload())} />
                </td>
              </tr>
            ) : (
              <tr key={x.key} className={x.over ? "row-warn" : ""}>
                <td>
                  {x.device_id ? <a href={href({ page: "device", id: x.device_id })}>{x.name}</a> : x.name}
                  <div className="muted small">{system(x.kind)}</div>
                </td>
                <td>
                  {x.tested ? day(x.tested) : <span className="muted">never</span>}
                  {x.over && <div className="small warn-text">time to try one</div>}
                </td>
                <td className="small">{x.note}</td>
                {edits && (
                  <td className="bks-act">
                    <button className="linklike small" onClick={() => open(x.key)} aria-label={`Write down a restore from ${x.name}`}>
                      I tried one
                    </button>
                  </td>
                )}
              </tr>
            ),
          )}
        </tbody>
      </table>
    </section>
  );
}
