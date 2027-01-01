// A Home card's drawer (decision 0073): its name, description, group, width,
// favourite and hidden switches, icon and widgets (a link's too). Every change shows on the
// card at once and is saved a moment later; a widget's values show on the card
// as soon as a test reads them. Replaces the card's inline editor (M10, M32).
import { useEffect, useRef, useState, type ReactNode } from "react";
import { api, type CardLine, type HomeTile, type LinkGuess, type SourceOffer, type WidgetConfig, type WidgetDefs, type WidgetValues } from "./api";
import { CardWidgets, credentialsNote, IconPicker, WidgetEditor } from "./HomeWidgets";
import { Choice, ColorSwatches, Drawer, errText, SaveStatus, Toggle, useAutosave } from "./HomeDrawer";
import { DraftNote, useDraft } from "./autosave";
import { ownCard, removal, withLine, type TilePatch } from "./homeModel";
import { tn, tr } from "./i18n";
import { Icon } from "./Icons";
import { rich } from "./rich";
import { href } from "./route";

const validURL = (u: string) => /^https?:\/\/\S+$/i.test(u.trim());

export function GroupPicker({ value, groups, onChange }: { value: string; groups: string[]; onChange: (g: string) => void }) {
  const all = groups.includes(value) ? groups : [...groups, value];
  const [own, setOwn] = useState(false);
  const [typed, setTyped] = useState("");
  const done = () => {
    const g = typed.trim();
    if (g) onChange(g);
    setOwn(false);
    setTyped("");
  };
  if (own) {
    return (
      <span className="hd-inline">
        <input value={typed} onChange={(e) => setTyped(e.target.value)} onBlur={done} maxLength={40} placeholder={tr("Family")} autoFocus
          onKeyDown={(e) => {
            if (e.key === "Enter") (e.preventDefault(), done());
            if (e.key === "Escape") (e.preventDefault(), e.stopPropagation(), setOwn(false));
          }} aria-label={tr("The new group's name")} />
        <span className="muted small">{tr("Enter to make it")}</span>
      </span>
    );
  }
  return (
    <select value={value} onChange={(e) => (e.target.value === "\u0000new" ? setOwn(true) : onChange(e.target.value))} aria-label={tr("Group")}>
      {all.map((c) => (
        <option key={c}>{c}</option>
      ))}
      <option value={"\u0000new"}>{tr("A new group…")}</option>
    </select>
  );
}

/** What a container's homepage.* labels suggest (M36): applied only when asked. */
function LabelSuggestions({ t, defs, onPatch, onChanged }: {
  t: HomeTile;
  defs: WidgetDefs | null;
  onPatch: (p: TilePatch, delay?: number) => void;
  onChanged: () => void;
}) {
  const [widget, setWidget] = useState<number | null>(null);
  const s = t.suggest;
  if (!s) return null;
  const parts = [s.name && tr("the name {name}", { name: s.name }), s.group && tr("the group {group}", { group: s.group }), s.description && tr("a description"), s.icon && tr("the icon {icon}", { icon: s.icon })]
    .filter(Boolean)
    .join(", ");
  const apply = () =>
    onPatch({
      ...(s.name ? { name: s.name } : {}),
      ...(s.group ? { category: s.group } : {}),
      ...(s.description ? { description: s.description } : {}),
      ...(s.icon ? { icon: s.icon } : {}),
    });
  const w = widget !== null ? s.widgets[widget] : undefined;
  return (
    <section className="hd-sec hd-suggest">
      <h3>
        <Icon name="tag" size={14} /> {tr("The container's labels suggest")}
      </h3>
      {parts && (
        <p className="hd-inline">
          <span className="small">{parts}</span>
          <button type="button" onClick={apply}>
            {tr("Use them")}
          </button>
        </p>
      )}
      {defs &&
        s.widgets.map((x, i) =>
          x.slug && !x.problem ? (
            <button key={i} type="button" onClick={() => setWidget(i)}>
              <Icon name="plus" size={14} /> {x.missing?.length ? tr("The {name} widget (type its key)", { name: x.name ?? x.type }) : tr("The {name} widget", { name: x.name ?? x.type })}
            </button>
          ) : (
            <p key={i} className="muted small">
              {x.type}: {x.problem}
            </p>
          ),
        )}
      {w && defs && (
        <WidgetEditor t={t} defs={defs} preset={{ slug: w.slug, url: w.url, settings: w.settings, fields: w.fields }}
          onClose={() => setWidget(null)} onSaved={onChanged} />
      )}
    </section>
  );
}

export function CardDrawer({ t, groups, byDevice, defs, configs, setup, status, layout, onPatch, onReset, onRemove, onPreview, onChanged, onClose }: {
  t: HomeTile;
  /** The layout being edited, when Home has more than one (decision 0109). */
  layout?: string;
  /** Every group a card can go in (by kind). */
  groups: string[];
  byDevice: boolean;
  defs: WidgetDefs | null;
  configs: WidgetConfig[];
  /** The widget kind to set up first, on a card just added for it (decision 0101). */
  setup?: string;
  status: ReactNode;
  onPatch: (p: TilePatch, delay?: number) => void;
  /** Forget every change (a found card). */
  onReset: () => Promise<void>;
  /** Take the card off Home: what that means depends on the card (removal). */
  onRemove: () => Promise<void>;
  onPreview: (id: number, v: WidgetValues | null) => void;
  onChanged: () => void;
  onClose: () => void;
}) {
  const link = ownCard(t);
  const bare = t.kind === "card"; // no address: it only holds widgets
  const noun = link && !bare ? "link" : "card";
  const how = removal(t);
  const [name, setName] = useState(t.renamed || link ? t.name : "");
  const [desc, setDesc] = useState(t.description ?? "");
  const [url, setUrl] = useState(t.url);
  // A bare address (an IP and port) is looked up, then saved with its http:// or https://.
  const look = useLinkGuess(url, link && !!url.trim() && !validURL(url), t.key);
  useEffect(() => {
    if (!look.guess) return;
    setUrl(look.guess.url);
    onPatch({ url: look.guess.url }, 0);
  }, [look.guess]); // eslint-disable-line react-hooks/exhaustive-deps
  const offer = useTileSource(t);
  const [confirm, setConfirm] = useState<"" | "reset" | "remove">("");
  const [err, setErr] = useState("");
  const sub = [t.app_name && t.app_name !== t.name ? t.app_name : "", t.device_name, t.address].filter((x, i, a) => x && a.indexOf(x) === i).join(" · ");
  const act = async () => {
    try {
      await (confirm === "remove" ? onRemove() : onReset());
    } catch (x) {
      setConfirm("");
      setErr(errText(x, confirm === "remove" ? noun === "link" ? tr("Could not remove the link.") : tr("Could not remove the card.") : tr("Could not reset the card.")));
    }
  };
  const ask =
    confirm === "reset"
      ? tr("Forget every change to this card?")
      : how === "check"
        ? tr("Nothing answers there now. Remove it with its check, history and widgets? If it answers again, it comes back.")
        : how === "hide"
          ? layout ? tr("Take it off the {layout} layout? Rackward keeps checking the app, and the card waits under Hidden.", { layout }) : tr("Take it off Home? Rackward keeps checking the app, and the card waits under Hidden.")
          : noun === "link" ? (t.widgets.length ? tr("Remove this link and its widgets?") : tr("Remove this link?")) : t.widgets.length ? tr("Remove this card and its widgets?") : tr("Remove this card?");
  const widgets = (
    <section className="hd-sec">
      <h3>{tr("Widgets")}</h3>
      {defs ? (
        <CardWidgets t={t} defs={defs} configs={configs} setup={setup} onChanged={onChanged} onPreview={onPreview} />
      ) : (
        <p className="muted small">{tr("Loading the widget kinds…")}</p>
      )}
    </section>
  );
  return (
    <Drawer title={t.name} sub={sub || (bare ? tr("A card you added") : link ? tr("A link you added") : undefined)} status={status} onClose={onClose}
      footer={
        <>
          <button type="button" className="primary" onClick={onClose}>
            {tr("Done")}
          </button>
          <span className="spacer" />
          {confirm ? (
            <>
              <span className="small">{ask}</span>
              <button type="button" className="danger" onClick={() => void act()}>
                {confirm === "reset" ? tr("Reset") : tr("Remove")}
              </button>
              <button type="button" onClick={() => setConfirm("")}>
                {tr("Keep")}
              </button>
            </>
          ) : (
            <>
              {!link && (
                <button type="button" onClick={() => setConfirm("reset")}
                  title={tr("Its name, group, description, icon, width, favourite and hidden switches back to what Rackward found")}>
                  {tr("Reset card")}
                </button>
              )}
              {how && (
                <button type="button" className="danger" onClick={() => setConfirm("remove")}>
                  <Icon name="trash" size={14} /> {noun === "link" ? tr("Remove link") : tr("Remove card")}
                </button>
              )}
            </>
          )}
        </>
      }>
      {layout && (
        <p className="muted small hl-note">
          <Icon name="layout" size={13} />{" "}
          {link
            ? tr("Its group, width, place, favourite and hidden are the {layout} layout's. Its name, icon, colour, description, lines and widgets are the same on every layout, and removing it removes it from all of them.", { layout })
            : tr("Its group, width, place, favourite and hidden are the {layout} layout's. Its name, icon, colour, description, lines and widgets are the same on every layout.", { layout })}
        </p>
      )}
      {bare && widgets}
      <section className="hd-sec">
        <label className="hd-field-col">
          {tr("Name")}
          <input value={name} onChange={(e) => (setName(e.target.value), onPatch({ name: e.target.value }, 500))} maxLength={80}
            placeholder={t.app_name || t.name} required={link} />
          {!link && !name && <span className="muted small">{tr("Empty: the name Rackward found.")}</span>}
        </label>
        <label className="hd-field-col">
          {tr("Description")} <span className="muted small">{tr("shown under the name; the address stays below it")}</span>
          <input value={desc} onChange={(e) => (setDesc(e.target.value), onPatch({ description: e.target.value }, 500))} maxLength={200}
            placeholder={t.device_name || tr("optional")} />
        </label>
        {link && (
          <label className="hd-field-col">
            {tr("Address")}{bare && <span className="muted small">{tr("optional: what the card opens when clicked")}</span>}
            <input value={url} inputMode="url" maxLength={2000} placeholder="https://"
              onChange={(e) => {
                setUrl(e.target.value);
                if (validURL(e.target.value)) onPatch({ url: e.target.value.trim() }, 700);
              }} />
            {url && !validURL(url) && <GuessLine {...look} />}
          </label>
        )}
        <div className="hd-field-col">
          {tr("Group")}{byDevice && <span className="muted small"> {tr("when Home is grouped by kind")}</span>}
          <GroupPicker value={t.category} groups={groups} onChange={(category) => onPatch({ category })} />
        </div>
      </section>
      {offer && <SourceOfferLine offer={offer} />}

      <section className="hd-sec">
        <h3>{tr("On the page")}</h3>
        <div className="hd-field">
          <span className="hd-label">{tr("Width")}</span>
          <Choice label={tr("Width")} value={Math.max(1, t.span ?? 0)} onChange={(v) => onPatch({ span: v > 1 ? v : 0 })}
            options={[1, 2, 3, 4].map((n) => ({ value: n, label: n === 1 ? tr("Normal") : `${n}×`, title: tn(n, "{n} column", "{n} columns") }))} />
        </div>
        <div className="hd-field-col">
          {tr("Colour")}
          <ColorSwatches label={tr("The card's colour")} noneLabel={tr("The page's card colour")} value={t.color ?? ""}
            onChange={(v) => onPatch({ color: v, color_style: v ? t.color_style || "" : "" }, 250)} />
        </div>
        {t.color && (
          <div className="hd-field">
            <span className="hd-label">{tr("Style")}</span>
            <Choice label={tr("How the colour is laid on")} value={t.color_style || ""} onChange={(v) => onPatch({ color_style: v })}
              options={[
                { value: "", label: tr("Tint"), title: tr("A touch of the colour over the card") },
                { value: "gradient", label: tr("Gradient"), title: tr("Fades from the colour into the card") },
                { value: "solid", label: tr("Solid"), title: tr("The colour itself; the text turns black or white to stay readable") },
              ]} />
          </div>
        )}
        <CardLines t={t} onPatch={onPatch} />
        <p className="muted small hd-tip">{tr("Tip: drag a card's bottom-right corner to make it wider, or drag the card itself to move it.")}</p>
        <Toggle checked={t.pinned} onChange={(v) => onPatch({ pinned: v })}>
          <Icon name="pin" size={14} /> {tr("In Favorites, at the top")}
        </Toggle>
        <Toggle checked={t.hidden} onChange={(v) => onPatch({ hidden: v })} title={t.auto_hidden ? tr("Hidden at first: Rackward thinks it's a metrics endpoint") : undefined}>
          <Icon name="eyeOff" size={14} /> {tr("Hidden")}
        </Toggle>
      </section>

      <section className="hd-sec">
        <IconPicker t={t} choice={t.icon_choice ?? ""} onChanged={onChanged}
          onChoice={(icon, hit) => onPatch({ icon, iconURL: hit?.url, iconDark: hit?.url_dark })} />
      </section>

      {!bare && widgets}
      <LabelSuggestions t={t} defs={defs} onPatch={onPatch} onChanged={onChanged} />
      {err && <p className="error small">{err}</p>}
    </Drawer>
  );
}

/** Whether the card's app can be read as a source or a media app, and
 * whether one reads its address already (decision 0079). */
/** The lines under a card's name (decision 0104): each as the page says, or this card's own choice. Only the
 * lines this card has are offered. */
function CardLines({ t, onPatch }: { t: HomeTile; onPatch: (p: TilePatch, delay?: number) => void }) {
  const lines: { k: CardLine; label: string; has: boolean }[] = [
    { k: "address", label: tr("Address"), has: !!(t.url || t.address) },
    { k: "device", label: tr("Device"), has: !!t.device_name && t.device_name.toLowerCase() !== t.name.toLowerCase() },
    { k: "guest", label: tr("Guest line"), has: !!t.guest },
    { k: "description", label: tr("Description"), has: true },
  ];
  const v = (k: CardLine) => (t.show?.[k] === undefined ? "page" : t.show[k] ? "on" : "off");
  return (
    <>
      {lines
        .filter((l) => l.has)
        .map((l) => (
          <div className="hd-field" key={l.k}>
            <span className="hd-label">{l.label}</span>
            <Choice label={tr("{line} on this card", { line: l.label })} value={v(l.k)}
              onChange={(c) => onPatch({ show: withLine(t.show, l.k, c === "page" ? undefined : c === "on") })}
              options={[
                { value: "page", label: tr("As the page"), title: tr("Page settings decide") },
                { value: "on", label: tr("Show") },
                { value: "off", label: tr("Hide") },
              ]} />
          </div>
        ))}
    </>
  );
}

function useTileSource(t: HomeTile): SourceOffer | null {
  const [offer, setOffer] = useState<SourceOffer | null>(null);
  useEffect(() => {
    setOffer(null);
    if (!t.app || !t.url) return;
    let live = true;
    api
      .tileSource(t.key)
      .then((o) => live && setOffer(o))
      .catch(() => undefined); // only an offer: nothing to say when it can't be had
    return () => {
      live = false;
    };
  }, [t.key, t.app, t.url]);
  return offer;
}

/** "Rackward can also read this as a source": a link to its form with the
 * address filled in, or which source reads it already (decision 0079). */
function SourceOfferLine({ offer }: { offer: SourceOffer }) {
  if (offer.already) {
    return (
      <p className="muted small hd-inline link-source">
        <Icon name="check" size={12} />{" "}
        {offer.media
          ? tr("Rackward reads it as a media app too ({name}), so what it knows shows up across Rackward, not only on this card.", { name: offer.already })
          : tr("Rackward reads it as a source too ({name}), so what it knows shows up across Rackward, not only on this card.", { name: offer.already })}
      </p>
    );
  }
  const to = offer.media ? href({ page: "media", add: offer.kind, url: offer.url }) : href({ page: "sources", add: offer.kind, url: offer.url });
  return (
    <section className="hd-sec">
      <div className="callout link-source" role="note">
        <Icon name={offer.media ? "media" : "sources"} />
        <div>
          <p className="small">
            <strong>{offer.media ? tr("Rackward can also read {app} as a media app.", { app: offer.label }) : tr("Rackward can also read {app} as a source.", { app: offer.label })}</strong>{" "}
            {offer.media
              ? tr("It then joins the Media page: its queue, health and what it holds.")
              : tr("What it knows then shows up on Rackward's other pages too, not only on this card.")}{" "}
            {tr("Its form opens with this address filled in; you add a read-only login or key, with steps beside it.")}
          </p>
          <a className="button small" href={to}>
            <Icon name="plus" size={12} /> {offer.media ? tr("Set it up as a media app") : tr("Set it up as a source")}
          </a>
        </div>
      </div>
    </section>
  );
}

/** What a typed or pasted address is, looked up a moment after the typing
 * stops (decision 0077). Off: nothing is looked up. */
function useLinkGuess(address: string, on: boolean, except?: string) {
  const [guess, setGuess] = useState<LinkGuess | null>(null);
  const [busy, setBusy] = useState(false);
  const [bad, setBad] = useState("");
  useEffect(() => {
    const a = address.trim();
    setGuess(null);
    setBad("");
    if (!on || !a) {
      setBusy(false);
      return;
    }
    let live = true;
    setBusy(true);
    const id = window.setTimeout(() => {
      api
        .identifyLink(a, except)
        .then((g) => live && setGuess(g))
        .catch((x) => live && setBad(errText(x, tr("Not an address Rackward can open."))))
        .finally(() => live && setBusy(false));
    }, 600);
    return () => {
      live = false;
      window.clearTimeout(id);
    };
  }, [address, on, except]);
  return { guess, busy, bad };
}

/** One line under the address: what the lookup found. */
function GuessLine({ guess, busy, bad, onOpen, onMove, moveTo }: ReturnType<typeof useLinkGuess> & {
  onOpen?: (key: string) => void;
  /** Put the card the address already has in the chosen group instead. */
  onMove?: (key: string) => void;
  moveTo?: string;
}) {
  if (busy) return <span className="muted small">{tr("Opening it to see what it is…")}</span>;
  if (bad) return <span className="warn-text small">{bad}</span>;
  if (!guess) return null;
  const ex = guess.existing;
  const openIt = (key: string) => (
    <button type="button" className="linklike" onClick={() => onOpen?.(key)}>
      {tr("Open that card")}
    </button>
  );
  const already = ex && (
    <span className="link-guess-note warn-text">
      <Icon name="info" size={12} />
      <span>
        {rich("Already on Home as {card}.", {
          card: (
            <>
              <strong>{ex.name}</strong>
              {ex.hidden ? ` ${tr("(hidden)")}` : ""}
            </>
          ),
        })}{" "}
        {onOpen ? (
          <>
            {onMove
              ? rich("{open} or {move}.", {
                open: openIt(ex.key),
                move: (
                  <button type="button" className="linklike" onClick={() => onMove(ex.key)}>
                    {tr("move it to {group}", { group: moveTo ?? "" })}
            </button>
                ),
              })
              : rich("{open}.", { open: openIt(ex.key) })}{" "}
            {rich("{add} makes a second card for it.", { add: <em>{tr("Add the link")}</em> })}
          </>
        ) : (
          tr("This link would be a second card for it.")
        )}
      </span>
    </span>
  );
  const at = guess.url.replace(/^https?:\/\//i, "").replace(/\/$/, "");
  if (guess.app_name) {
    return (
      <span className="link-guess small">
        {guess.icon && (
          <span className="tile-icon tile-icon-themed link-guess-icon" aria-hidden="true"
            style={{ "--icon-light": `url("${guess.icon}")`, "--icon-dark": `url("${guess.icon_dark || guess.icon}")` } as React.CSSProperties} />
        )}
        <span>
          <strong>{guess.app_name}</strong>
          {guess.answered ? ` ${tr("answered at {url}", { url: guess.url })}` : ` ${tr("(going by its name: couldn't open {url})", { url: at })}`}
          {guess.widget && (
            <span className={`link-guess-note ${guess.widget.credentials === "required" ? "warn-text" : "muted"}`}>
              <Icon name={guess.widget.credentials === "required" ? "lock" : "check"} size={12} />
              <span>
                {credentialsNote(guess.app_name, guess.widget)}
                {guess.widget.credentials !== "none" && ` ${tr("You add them in More settings → Widgets once the link is added.")}`}
              </span>
            </span>
          )}
          {already}
          {guess.source && !guess.source.already && (
            <span className="link-guess-note muted">
              <Icon name={guess.source.media ? "media" : "sources"} size={12} />
              <span>
                {guess.source.media
                  ? tr("Rackward can also read it as a media app: its card offers to set that up once the link is added.")
                  : tr("Rackward can also read it as a source: its card offers to set that up once the link is added.")}
              </span>
            </span>
          )}
        </span>
      </span>
    );
  }
  if (guess.answered) {
    return (
      <span className="muted small">
        {guess.title
          ? tr("Something answered at {url} (“{title}”), but it isn't an app Rackward knows: give it a name, and pick its icon once it's added.", { url: guess.url, title: guess.title })
          : tr("Something answered at {url}, but it isn't an app Rackward knows: give it a name, and pick its icon once it's added.", { url: guess.url })}
        {already}
      </span>
    );
  }
  return (
    <span className="warn-text small">
      {guess.error ? tr("Couldn't open {url}: {error}.", { url: at, error: guess.error }) : tr("Pages aren't opened on this server.")}{" "}
      {tr("It's saved as {url}; give it a name.", { url: guess.url })}
      {already}
    </span>
  );
}

type NewLink = { addr: string; name: string; url: string; cat: string; pinned: boolean };

/** "Add a link": a card of your own, in a group. Opens its card once added. */
export function AddLinkDrawer({ groups, group, groupOf, onMove, onAdded, onCreated, onClose }: {
  groups: string[];
  group?: string;
  /** The group a card is in. */
  groupOf: (key: string) => string | undefined;
  /** Put a card Home already has in a group, and open it. */
  onMove: (key: string, group: string) => void;
  /** Add the link was clicked: open the link's own editor. */
  onAdded: (key: string) => void;
  /** The link was added by itself (decision 0075): show it on the page. */
  onCreated: (key: string) => void;
  onClose: () => void;
}) {
  const startCat = group || groups[0] || "Other";
  const blankLink: NewLink = { addr: "", name: "", url: "", cat: startCat, pinned: false };
  const [v, setV] = useState(blankLink);
  const vRef = useRef(v);
  const [err, setErr] = useState("");
  const keyRef = useRef("");
  const [created, setCreated] = useState("");
  const discarded = useRef(false);
  const cb = useRef({ onCreated });
  cb.current = { onCreated };
  const draft = useDraft(created ? null : "link-new", v, (d) => {
    const x = { ...blankLink, ...d, addr: d.addr ?? d.url ?? "" };
    vRef.current = x;
    setV(x);
  });
  const draftClear = useRef(draft.clear);
  draftClear.current = draft.clear;
  const valid = (x: NewLink) => !!x.name.trim() && validURL(x.url);
  // A link is added once it has a name and an address, then saves itself like any card.
  // An address that already has a card isn't added by itself: only when
  // "Add the link" asks for a second card.
  const dupe = useRef({ existing: false, ok: false, looking: false });
  const saver = useAutosave(async () => {
    const x = vRef.current;
    if (discarded.current || !valid(x)) return;
    if (!keyRef.current && !dupe.current.ok && (dupe.current.existing || dupe.current.looking)) return; // saved once the lookup is in
    const body = { name: x.name.trim(), url: x.url.trim(), category: x.cat, pinned: x.pinned };
    if (keyRef.current) {
      await api.saveTile(keyRef.current, { ...body, hidden: null });
    } else {
      const r = await api.addLink(body);
      keyRef.current = r.key;
      draftClear.current();
      setCreated(r.key);
    }
    setErr("");
    cb.current.onCreated(keyRef.current);
  }, 600);
  const set = (p: Partial<NewLink>, delay?: number) => {
    const n = { ...vRef.current, ...p };
    vRef.current = n;
    setV(n);
    saver.queue(delay);
  };
  const look = useLinkGuess(v.addr, true);
  dupe.current.existing = !!look.guess?.existing;
  dupe.current.looking = look.busy;
  useEffect(() => {
    if (look.bad) saver.queue(0); // nothing to wait for
  }, [look.bad]); // eslint-disable-line react-hooks/exhaustive-deps
  // What the lookup found fills the name and group, unless they were typed or chosen.
  const auto = useRef({ name: "", cat: "" });
  useEffect(() => {
    const g = look.guess;
    if (!g) return;
    const cur = vRef.current;
    const p: Partial<NewLink> = { url: g.url };
    if (g.name && (!cur.name.trim() || cur.name === auto.current.name)) {
      p.name = g.name;
      auto.current.name = g.name;
    }
    if (!group && g.category && (cur.cat === startCat || cur.cat === auto.current.cat)) {
      p.cat = g.category;
      auto.current.cat = g.category;
    }
    set(p, 0);
  }, [look.guess]); // eslint-disable-line react-hooks/exhaustive-deps
  const add = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!valid(vRef.current)) {
      setErr(look.busy ? tr("Still looking the address up: a moment.") : tr("A link needs an address and a name. What you typed is kept."));
      return;
    }
    dupe.current.ok = true;
    saver.queue(0);
    await saver.flush();
    if (keyRef.current) onAdded(keyRef.current);
  };
  const openExisting = (key: string) => {
    discarded.current = true;
    draft.clear();
    onAdded(key);
  };
  const moveExisting = (key: string) => {
    discarded.current = true;
    draft.clear();
    onMove(key, vRef.current.cat);
  };
  const close = async () => {
    await saver.flush();
    onClose();
  };
  const discard = async () => {
    discarded.current = true;
    draft.clear();
    await saver.drop();
    // It was being added at that moment.
    const key = keyRef.current;
    if (key) await api.resetTile(key).then(() => cb.current.onCreated(key), () => undefined);
    onClose();
  };
  return (
    <Drawer title={created ? v.name || tr("Link") : tr("Add a link")} sub={tr("A card of your own, for anything Rackward doesn't find.")}
      status={<SaveStatus state={saver.state} error={saver.error} />} onClose={() => void close()}
      footer={
        created ? (
          <>
            <button type="button" className="primary" onClick={() => void close()}>
              {tr("Done")}
            </button>
            <span className="spacer" />
            <button type="button" onClick={() => onAdded(created)} title={tr("Its icon, widgets, description, width and colour")}>
              {tr("More settings")}
            </button>
          </>
        ) : (
          <>
            <button type="submit" form="link-new" className="primary" disabled={saver.state === "saving"}>
              {tr("Add the link")}
            </button>
            <button type="button" onClick={() => void discard()} title={tr("Close without adding it, and forget what was typed")}>
              {tr("Discard")}
            </button>
            <span className="muted small">
              {look.guess?.existing
                ? tr("Already on Home: Add the link only for a second card")
                : valid(v)
                  ? tr("Adding…")
                  : tr("Added by itself once it has an address and a name")}
            </span>
          </>
        )
      }>
      {draft.restored && (
        <DraftNote
          onDiscard={() => {
            draft.clear();
            auto.current = { name: "", cat: "" };
            vRef.current = blankLink;
            setV(blankLink);
          }}
        />
      )}
      <div className="hd-sec link-howto small">
        <p>
          <strong>{tr("Paste an address and Rackward fills in the rest.")}</strong>{" "}
          {rich("An IP with its port ({ip}), a name ({name}) or a full {https} address all work.", { ip: <code>10.0.0.20:8123</code>, name: <code>nas.lan</code>, https: <code>https://</code> })}
        </p>
        <p className="muted">
          {rich("Rackward opens the page to see what app it is, then names the card, puts it in that app's group and gives it the app's icon. Once it's added, {more} offers the app's widget. Change anything it filled in; what you type yourself is kept. Only addresses on your own network are opened: a site on the internet is never contacted, so name it yourself.", { more: <em>{tr("More settings")}</em> })}
        </p>
      </div>
      <form id="link-new" className="hd-form" onSubmit={add}>
        <label className="hd-field-col">
          {tr("Address")}
          <input value={v.addr} onChange={(e) => set({ addr: e.target.value, url: validURL(e.target.value) ? e.target.value.trim() : vRef.current.url }, 900)}
            required maxLength={2000} placeholder="10.0.0.20:8123" inputMode="url" autoFocus />
          <GuessLine {...look} onOpen={created ? undefined : openExisting} moveTo={v.cat}
            onMove={look.guess?.existing && (groupOf(look.guess.existing.key) !== v.cat || look.guess.existing.hidden) ? moveExisting : undefined} />
        </label>
        <label className="hd-field-col">
          {tr("Name")}
          <input value={v.name} onChange={(e) => set({ name: e.target.value }, 700)} required maxLength={80} placeholder={tr("Filled in from the address")} />
        </label>
        <div className="hd-field-col">
          {tr("Group")}
          <GroupPicker value={v.cat} groups={groups} onChange={(cat) => set({ cat }, 0)} />
        </div>
        <Toggle checked={v.pinned} onChange={(pinned) => set({ pinned }, 0)}>
          <Icon name="pin" size={14} /> {tr("In Favorites, at the top")}
        </Toggle>
      </form>
      {err && <p className="error small">{err}</p>}
    </Drawer>
  );
}
