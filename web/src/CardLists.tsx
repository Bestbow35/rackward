// The lists under a map card's summary: a NAS's pools and drives, what is running on a device. Each folds away, the
// running ones are listed in full when asked, and the card is made any size by its corner (decision 0123).

import { healthText } from "./healthText";
import { createContext, useContext, useRef, useState, type KeyboardEvent, type MouseEvent, type PointerEvent } from "react";
import type { MapCard } from "./api";
import { CARD_MAX_W, CARD_MIN_H, has, listColumns, listed, listedGuests, MAX_SERVICES, type CardDetails, type PoolBlock } from "./cardDetails";
import { t } from "./i18n";
import { Icon } from "./Icons";
import { NODE_W } from "./layout";
import { healthWord, noDataText, statusOf, statusText } from "./status";
import { href } from "./route";

export interface CardEditor {
  hold: (id: string, on: boolean) => void; // while a card is being resized: nothing is read or laid out anew
  change: (id: string, card: MapCard, label: string, key?: string) => void; // changes with the same key are undone in one go
}
export const CardEdit = createContext<CardEditor | null>(null);

type Word = NonNullable<MapCard["look"]>[number];

/** The card with a word of its look put in or taken out. */
function withWord(card: MapCard | undefined, word: Word, on: boolean): MapCard {
  const rest = (card?.look ?? []).filter((w) => w !== word);
  return { ...card, look: on ? [...rest, word] : rest };
}

function Pool({ pool, drives }: { pool: PoolBlock; drives: boolean }) {
  const bad = pool.status === "degraded" ? "degraded" : pool.status === "warning" || (pool.used ?? 0) >= 80 ? "warning" : "";
  return (
    <div className={`nd-pool ${bad}`}>
      <div className="nd-pool-head">
        <strong title={pool.name}>{pool.name}</strong>
        <small>{pool.about}</small>
        {pool.status && pool.status !== "ok" && pool.status !== "unknown" && <span className="nd-state">{healthWord(pool.status)}</span>}
        {pool.used !== undefined && <span className="nd-used">{Math.round(pool.used)}%</span>}
      </div>
      {pool.used !== undefined && (
        <div className="nd-bar">
          <i style={{ width: `${Math.min(100, Math.max(0, pool.used))}%` }} />
        </div>
      )}
      {pool.space && (
        <div className="nd-space">
          <span>{pool.space.used}</span>
          <span>{pool.space.free}</span>
        </div>
      )}
      {pool.fullIn && (
        <div className="nd-space">
          <span>{healthText(pool.fullIn)}</span>
        </div>
      )}
      {drives && pool.drives.length > 0 && (
        <>
          <div className="nd-drives">
            {pool.drives.map((d) => (
              <span key={d.name} className={`nd-drive ${d.status}`} title={d.title} aria-label={d.name}>
                <svg viewBox="0 0 16 20" aria-hidden="true">
                  <rect x="1.5" y="1.5" width="13" height="17" rx="2" />
                  <circle cx="8" cy="8" r="3.6" />
                  <path d="M8 8h.01M5 15.5h6" />
                </svg>
              </span>
            ))}
          </div>
          <small className="nd-note">{pool.drivesAbout}</small>
        </>
      )}
    </div>
  );
}

/** A button on a card: it neither drags the card nor opens its panel. */
function CardButton({ className, onClick, children, ...more }: { className: string; onClick: () => void; children: React.ReactNode; "aria-expanded"?: boolean; title?: string }) {
  const click = (e: MouseEvent) => (e.stopPropagation(), onClick());
  return (
    <button type="button" className={`${className} nodrag nokey`} onClick={click} onDoubleClick={(e) => e.stopPropagation()} {...more}>
      {children}
    </button>
  );
}

export function CardLists({ id, details, card }: { id: string; details: CardDetails; card?: MapCard }) {
  const edit = useContext(CardEdit);
  const [scrolls, setScrolls] = useState(false); // more in it than its height shows: the wheel is the list's, not the map's
  const { services, stopped, pools, host } = details;
  const guests = host?.guests.slice(0, listedGuests(details, card)) ?? [];
  const w = card?.w ?? NODE_W;
  const cols = listColumns(w);
  const shown = services.slice(0, listed(details, card));
  const set = (word: Word, on: boolean, label: string) => edit?.change(id, withWord(card, word, on), label);
  const fold = (word: Word, name: string, count: string, side?: React.ReactNode) => {
    const shut = has(card, word);
    return (
      <div className="nd-title">
        <CardButton className="nd-fold" onClick={() => set(word, !shut, shut ? t("Opened a list of {name}") : t("Folded a list of {name}"))} aria-expanded={!shut} title={shut ? t("Show the list") : t("Fold away")}>
          <Icon name={shut ? "chevronRight" : "chevronDown"} size={12} />
          {name} <span>{count}</span>
        </CardButton>
        {!shut && side}
      </div>
    );
  };
  const drives = !has(card, "no-drives");
  return (
    <div className={`node-lists ${scrolls ? "nowheel nopan" : ""}`} onPointerEnter={(e) => setScrolls(e.currentTarget.scrollHeight > e.currentTarget.clientHeight + 1)}>
      {pools.length > 0 && (
        <div className="node-detail">
          {fold(
            "no-pools",
            pools.some((p) => p.used !== undefined) ? t("Pools") : t("Drives"),
            `${pools.length}`,
            pools.some((p) => p.drives.length > 0) && pools.some((p) => p.used !== undefined) && (
              <CardButton className="nd-side" onClick={() => set("no-drives", drives, drives ? t("Hid the drives of {name}") : t("Showed the drives of {name}"))}>
                {drives ? t("Hide drives") : t("Show drives")}
              </CardButton>
            ),
          )}
          {!has(card, "no-pools") && (
            <div className="nd-pools" style={{ gridTemplateColumns: `repeat(${Math.min(cols.pools, pools.length)}, minmax(0, 1fr))` }}>
              {pools.map((p) => (
                <Pool key={p.name} pool={p} drives={drives || p.used === undefined} />
              ))}
            </div>
          )}
        </div>
      )}
      {host && (
        <div className="node-detail server-guests">
          {fold("no-running", host.os || t("Guests"), String(host.guests.length))}
          {!has(card, "no-running") && (
            <>
              {guests.map((g) => {
                const state = statusOf(g);
                const type = g.guest_kind === "lxc" ? "LXC" : "VM";
                const label = [type, g.guest_id, g.name, g.mgmt_ip, noDataText(g) || statusText[state]].filter(Boolean).join(" · ");
                return (
                  <a key={g.id} href={href({ page: "device", id: g.id })} className="server-guest nodrag nokey"
                    title={label} aria-label={label} onClick={(e) => e.stopPropagation()} onDoubleClick={(e) => e.stopPropagation()}>
                    <i className={`node-dot dot-${state}`} />
                    <b>{type}</b>
                    {g.guest_id && <small>{g.guest_id}</small>}
                    <span>{g.name || g.hostname}</span>
                    {g.mgmt_ip && <small>{g.mgmt_ip}</small>}
                  </a>
                );
              })}
              {host.guests.length > MAX_SERVICES && (
                <CardButton className="nd-more" onClick={() => guests.length < host.guests.length
                  ? set("all", true, t("Listed everything on {name}"))
                  : edit?.change(id, { ...withWord(card, "all", false), h: undefined }, t("Shortened the list of {name}"))}>
                  {guests.length < host.guests.length ? t("Show all {n}", { n: host.guests.length }) : t("Show fewer")}
                </CardButton>
              )}
            </>
          )}
        </div>
      )}
      {!host && (services.length > 0 || stopped.length > 0) && (
        <div className="node-detail">
          {fold("no-running", t("Running"), `${services.length}`)}
          {!has(card, "no-running") && (
            <>
              <ul className="nd-services" style={{ gridTemplateColumns: `repeat(${cols.services}, minmax(0, 1fr))` }}>
                {shown.map((s) => (
                  <li key={s.key} title={s.title}>
                    <i className={`node-dot dot-${s.status}`} aria-label={statusText[s.status]} />
                    <span className="nd-name">{s.name}</span>
                  </li>
                ))}
              </ul>
              {services.length > MAX_SERVICES &&
                (shown.length < services.length ? (
                  <CardButton className="nd-more" onClick={() => set("all", true, t("Listed everything on {name}"))}>
                    {t("Show all {n}", { n: services.length })}
                  </CardButton>
                ) : (
                  <CardButton className="nd-more" onClick={() => edit?.change(id, { ...withWord(card, "all", false), h: undefined }, t("Shortened the list of {name}"))}>
                    {t("Show fewer")}
                  </CardButton>
                ))}
              {stopped.length > 0 && (
                <small className="nd-note" title={stopped.join("\n")}>
                  {t("{n} not running", { n: stopped.length })}
                </small>
              )}
            </>
          )}
        </div>
      )}
    </div>
  );
}

const clamp = (n: number, lo: number, hi: number) => Math.round(Math.min(hi, Math.max(lo, n)));
const STEP = 20; // an arrow key on the corner

/** A card's corner: drag it to any size. A height that holds everything isn't kept, so the card grows with its lists. */
export function CardGrip({ id, name, card, onLive }: { id: string; name: string; card?: MapCard; onLive: (c: MapCard | null) => void }) {
  const edit = useContext(CardEdit);
  const from = useRef<{ x: number; y: number; w: number; h: number; zoom: number; now: MapCard | null } | null>(null);
  const boxOf = (el: Element) => {
    const node = el.closest<HTMLElement>(".node")!;
    const lists = node.querySelector<HTMLElement>(".node-lists")!;
    return { node, whole: node.offsetHeight - lists.clientHeight + lists.scrollHeight };
  };
  /** Keeps a height only when it hides something; one that doesn't lists everything. */
  const settle = (el: Element, c: MapCard): MapCard => (c.h && c.h >= boxOf(el).whole - 2 ? { ...withWord(c, "all", true), h: undefined } : c);
  const down = (e: PointerEvent<HTMLButtonElement>) => {
    if (e.button !== 0 || !edit) return;
    e.stopPropagation();
    const { node } = boxOf(e.currentTarget);
    from.current = { x: e.clientX, y: e.clientY, w: node.offsetWidth, h: node.offsetHeight, zoom: node.getBoundingClientRect().width / node.offsetWidth, now: null };
    e.currentTarget.setPointerCapture(e.pointerId);
    edit.hold(id, true);
  };
  const move = (e: PointerEvent<HTMLButtonElement>) => {
    const f = from.current;
    if (!f) return;
    const [dx, dy] = [(e.clientX - f.x) / f.zoom, (e.clientY - f.y) / f.zoom];
    if (!f.now && Math.hypot(e.clientX - f.x, e.clientY - f.y) < 3) return;
    const w = clamp(f.w + dx, NODE_W, CARD_MAX_W);
    // Sideways only, its height stays as it was; once it is changed, it is until the end.
    const tall = Math.abs(dy) > 8 || (f.now && f.now.h !== card?.h);
    f.now = { ...card, w: w > NODE_W + 4 ? w : undefined, h: tall ? clamp(f.h + dy, CARD_MIN_H, 4000) : card?.h };
    onLive(f.now);
  };
  const end = (e: PointerEvent<HTMLButtonElement>, keep: boolean) => {
    const f = from.current;
    if (!f) return;
    from.current = null;
    edit?.hold(id, false);
    if (keep && f.now) edit?.change(id, settle(e.currentTarget, f.now), t("Resized {name}"));
    onLive(null);
  };
  const key = (e: KeyboardEvent<HTMLButtonElement>) => {
    const by = { ArrowLeft: [-STEP, 0], ArrowRight: [STEP, 0], ArrowUp: [0, -STEP], ArrowDown: [0, STEP] }[e.key];
    if (!by) return;
    e.preventDefault();
    e.stopPropagation();
    const { node } = boxOf(e.currentTarget);
    const w = clamp(node.offsetWidth + by[0]!, NODE_W, CARD_MAX_W);
    edit?.change(id, settle(e.currentTarget, { ...card, w: w > NODE_W ? w : undefined, h: by[1] ? clamp(node.offsetHeight + by[1], CARD_MIN_H, 4000) : card?.h }), t("Resized {name}"), "size");
  };
  return (
    <button
      type="button"
      className="nd-grip nodrag nopan nokey"
      aria-label={t("Resize {name} (arrow keys)", { name })}
      title={t("Drag to resize. Double-click: the usual size.")}
      onPointerDown={down}
      onPointerMove={move}
      onPointerUp={(e) => end(e, true)}
      onPointerCancel={(e) => end(e, false)}
      onClick={(e) => e.stopPropagation()}
      onDoubleClick={(e) => (e.stopPropagation(), (card?.w || card?.h) && edit?.change(id, { look: card.look }, t("Resized {name}")))}
      onKeyDown={key}
    >
      <svg viewBox="0 0 12 12" aria-hidden="true">
        <path d="M11 3 3 11M11 7.5 7.5 11" />
      </svg>
    </button>
  );
}
