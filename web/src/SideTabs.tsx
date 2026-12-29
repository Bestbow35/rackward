// The sidebar's tabs (decision 0044). They are put in order by dragging them
// (with a finger: by the grip, in "Rearrange tabs"), with Alt + ↑ / ↓, or with
// the arrows shown while rearranging.
import { useRef, useState, type KeyboardEvent as ReactKeyboardEvent, type PointerEvent as ReactPointerEvent } from "react";
import { Icon } from "./Icons";
import { t } from "./i18n";
import { fixedPage, groupLabel, pageInfo, type NavPage, type PageInfo } from "./pages";
import { href, type Route } from "./route";
import { useCanEdit } from "./role";
import { layoutTabs, usualOrder } from "./sidebar";
import { useUI } from "./uiSettings";

interface Drop {
  page: NavPage;
  target: NavPage;
  after: boolean;
}

export function SideTabs({ current, slim, arranging, setup }: {
  /** The tab to light up. */
  current: string;
  slim: boolean;
  arranging: boolean;
  /** Setup steps done, while some are left: Get started then stays on top. */
  setup: { done: number; total: number } | null;
}) {
  const ui = useUI();
  const edits = useCanEdit(); // the tabs are the same for everyone, so only the admin arranges them
  const [drop, setDrop] = useState<Drop | null>(null);
  const box = useRef<HTMLDivElement>(null);
  const dragged = useRef(false);

  const listed = (p: PageInfo) => p.page !== fixedPage && !(setup && p.page === "start");
  const tabs = ui.pinned.map((p) => pageInfo(p)!).filter(listed);
  // The page being looked at shows too when it isn't pinned, so the sidebar always says where you are.
  const open = pageInfo(current);
  const extra = open && listed(open) && (edits || open.viewer) && !ui.pinned.includes(open.page) ? open : undefined;

  const step = (p: NavPage, by: -1 | 1) => {
    const next = tabs[tabs.findIndex((t) => t.page === p) + by];
    if (next) ui.moveTab(p, next.page, by > 0);
  };

  const grab = (e: ReactPointerEvent, page: NavPage) => {
    const on = e.target as Element;
    // A finger on a tab scrolls the list: only the grip drags it.
    if (e.button !== 0 || on.closest(".side-moves") || (e.pointerType === "touch" && !on.closest(".side-grip"))) return;
    const { pointerId, clientX: x, clientY: y } = e;
    let to: Drop | null = null;
    dragged.current = false;
    const move = (m: PointerEvent) => {
      if (m.pointerId !== pointerId) return;
      if (!dragged.current && Math.hypot(m.clientX - x, m.clientY - y) < 6) return; // still a click
      dragged.current = true;
      m.preventDefault();
      const list = box.current!;
      const frame = list.getBoundingClientRect();
      if (m.clientY < frame.top + 32) list.scrollTop -= 10;
      else if (m.clientY > frame.bottom - 32) list.scrollTop += 10;
      const rows = [...list.querySelectorAll<HTMLElement>("[data-tab]")];
      const below = rows.find((r) => {
        const b = r.getBoundingClientRect();
        return m.clientY < b.top + b.height / 2;
      });
      const row = below ?? rows[rows.length - 1];
      if (!row) return;
      to = { page, target: row.dataset.tab as NavPage, after: !below };
      setDrop(to);
    };
    const stop = () => {
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", up);
      window.removeEventListener("pointercancel", cancel);
      window.removeEventListener("keydown", key, true);
      setDrop(null);
    };
    // The click that ends a drag isn't a choice of page.
    const forget = () => window.setTimeout(() => (dragged.current = false), 0);
    const up = (u: PointerEvent) => {
      if (u.pointerId !== pointerId) return;
      stop();
      forget();
      if (dragged.current && to) ui.moveTab(to.page, to.target, to.after);
    };
    const cancel = (c: PointerEvent) => {
      if (c.pointerId !== pointerId) return;
      stop();
      forget();
    };
    const key = (k: KeyboardEvent) => {
      if (k.key !== "Escape" || !dragged.current) return;
      k.stopPropagation();
      stop();
      window.addEventListener("pointerup", forget, { once: true });
    };
    window.addEventListener("pointermove", move, { passive: false });
    window.addEventListener("pointerup", up);
    window.addEventListener("pointercancel", cancel);
    window.addEventListener("keydown", key, true);
  };

  const row = (p: PageInfo, kind: "tab" | "extra" | "setup") => {
    const movable = edits && kind === "tab";
    const at = movable ? tabs.findIndex((t) => t.page === p.page) : -1;
    const mark = drop && drop.target === p.page && drop.page !== p.page ? (drop.after ? "drop-after" : "drop-before") : "";
    return (
      <div
        key={p.page}
        className={`side-row ${kind === "extra" ? "side-temp" : ""} ${movable && arranging ? "arranging" : ""} ${
          drop?.page === p.page ? "dragging" : ""
        } ${mark}`}
        data-tab={movable ? p.page : undefined}
        onPointerDown={movable ? (e) => grab(e, p.page) : undefined}
      >
        {movable && arranging && (
          <span className="side-grip" title={t("Drag to move")} aria-hidden="true">
            <Icon name="grip" size={16} />
          </span>
        )}
        <a
          className="side-link"
          href={href({ page: p.page } as Route)}
          draggable={false}
          aria-current={current === p.page ? "page" : undefined}
          title={slim ? p.label : undefined}
          onClick={(e) => arranging && e.preventDefault()}
          onKeyDown={(e: ReactKeyboardEvent) => {
            if (!movable || !e.altKey || (e.key !== "ArrowUp" && e.key !== "ArrowDown")) return;
            e.preventDefault();
            step(p.page, e.key === "ArrowUp" ? -1 : 1);
          }}
        >
          <Icon name={p.icon} />
          <span className="side-label">{p.label}</span>
          {kind === "setup" && (
            <span className="side-progress side-label" title={t("{done} of {total} setup steps done", { ...setup! })}>
              {setup!.done}/{setup!.total}
            </span>
          )}
        </a>
        {movable && arranging && (
          <span className="side-moves">
            <button onClick={() => step(p.page, -1)} disabled={at === 0} aria-label={t("Move {page} up", { page: p.label })} title={t("Move up")}>
              <Icon name="chevronUp" size={15} />
            </button>
            <button onClick={() => step(p.page, 1)} disabled={at === tabs.length - 1} aria-label={t("Move {page} down", { page: p.label })} title={t("Move down")}>
              <Icon name="chevronDown" size={15} />
            </button>
          </span>
        )}
        {edits && kind === "extra" && (
          <button
            className="side-pin side-label"
            onClick={() => ui.setPinned(p.page, true)}
            title={t("Keep {page} in the sidebar", { page: p.label })}
            aria-label={t("Keep {page} in the sidebar", { page: p.label })}
          >
            <Icon name="pin" size={14} />
          </button>
        )}
      </div>
    );
  };

  const sorted = usualOrder(ui.pinned).join() === ui.pinned.join();
  return (
    // Every row is a direct child, so a moved tab keeps the keyboard's focus.
    <div
      className={`side-nav ${drop ? "reordering" : ""}`}
      ref={box}
      onClickCapture={(e) => dragged.current && (e.preventDefault(), e.stopPropagation())}
    >
      {arranging && (
        <div className="side-hint">
          <p>{t("Drag a tab, or move it with its arrows.")}</p>
          <button onClick={ui.sortTabs} disabled={sorted}>
            {t("Usual order")}
          </button>
          {ui.error && (
            <p className="bad" role="alert">
              {ui.error}
            </p>
          )}
        </div>
      )}
      {setup && row(pageInfo("start")!, "setup")}
      {/* One flat list: a row that moved under another heading is still the same row. */}
      {layoutTabs(tabs, extra).flatMap(({ page, heading }, i) => {
        const here = row(page, page === extra ? "extra" : "tab");
        if (!heading && !(i === 0 && setup)) return [here];
        return [
          <div className="side-break" key={`break-${heading ?? "setup"}`}>
            {heading && <div className="side-title side-label">{groupLabel[heading]}</div>}
          </div>,
          here,
        ];
      })}
    </div>
  );
}
