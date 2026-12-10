// Home's drag and drop (decision 0073): cards, groups, bookmarks and the info
// strip's items move with the mouse, with a finger (press and hold, or the
// grip at once) and with the arrow keys. While something is dragged the page
// shows where it will land; nothing is saved until it's dropped.
//
// Markup: a list is an element with data-dnd="list", data-dnd-kind and
// data-dnd-list (its id); an item is data-dnd="item" with the same kind, its
// list's id, data-dnd-id, data-dnd-index (its place as drawn) and
// data-dnd-axis ("x" for a grid or a row, "y" for a column).
import { useCallback, useEffect, useRef, useState } from "react";

export type DragKind = "tile" | "group" | "bookmark" | "info";

/** Where a dragged item lands: a list and its place among the list's other items. */
export interface DropAt {
  list: string;
  index: number;
}

export interface DragState {
  kind: DragKind;
  id: string;
  from: DropAt;
  over: DropAt;
}

/** A list's ids as drawn while dragging: the dragged one taken out, and put in where it would land. */
export function arrange(list: string, ids: string[], d: Pick<DragState, "id" | "over"> | null): string[] {
  if (!d) return ids;
  const rest = ids.filter((x) => x !== d.id);
  if (d.over.list !== list) return rest;
  const i = Math.max(0, Math.min(d.over.index, rest.length));
  return [...rest.slice(0, i), d.id, ...rest.slice(i)];
}

/** The whole order with one item moved: it goes before its new next neighbour
 * (or after its previous one), so whatever isn't shown (other tabs, a search)
 * keeps its place. */
export function placeAmong(order: string[], id: string, arranged: string[]): string[] {
  const rest = order.filter((x) => x !== id);
  const at = arranged.indexOf(id);
  if (at < 0) return order;
  const next = arranged.slice(at + 1).find((x) => rest.includes(x));
  const prev = [...arranged.slice(0, at)].reverse().find((x) => rest.includes(x));
  const i = next !== undefined ? rest.indexOf(next) : prev !== undefined ? rest.indexOf(prev) + 1 : rest.length;
  return [...rest.slice(0, i), id, ...rest.slice(i)];
}

/** Where a pointer at (x, y) over an item drops: before or after it. */
export function beforeOrAfter(r: { left: number; top: number; width: number; height: number }, x: number, y: number, axis: string): "before" | "after" {
  if (axis === "y") return y > r.top + r.height / 2 ? "after" : "before";
  if (y < r.top) return "before";
  if (y > r.top + r.height) return "after";
  return x > r.left + r.width / 2 ? "after" : "before";
}

/** The element that scrolls an item (the app's content pane, or the page). */
function scroller(el: HTMLElement): HTMLElement {
  for (let p = el.parentElement; p; p = p.parentElement) {
    const o = getComputedStyle(p).overflowY;
    if ((o === "auto" || o === "scroll") && p.scrollHeight > p.clientHeight) return p;
  }
  return (document.scrollingElement as HTMLElement) ?? document.documentElement;
}

const sel = (kind: string) => `[data-dnd="item"][data-dnd-kind="${kind}"]`;

function itemAt(el: HTMLElement) {
  return {
    list: el.dataset.dndList ?? "",
    id: el.dataset.dndId ?? "",
    index: Number(el.dataset.dndIndex ?? 0),
    axis: el.dataset.dndAxis ?? "x",
  };
}

/** The drop place under the pointer; null keeps the last one (over the dragged
 * item itself, between lists, or over a list it can't go in). */
function hitTest(kind: DragKind, id: string, x: number, y: number, accepts: (list: string) => boolean): DropAt | null {
  const under = document.elementFromPoint(x, y) as HTMLElement | null;
  const hit = under?.closest<HTMLElement>(`[data-dnd-kind="${kind}"]`);
  if (!hit) return null;
  const me = document.querySelector<HTMLElement>(`${sel(kind)}[data-dnd-id="${CSS.escape(id)}"]`);
  const mine = me ? itemAt(me) : null;
  const place = (el: HTMLElement): DropAt | null => {
    const it = itemAt(el);
    if (!accepts(it.list)) return null;
    // The index as drawn counts the dragged item when it's drawn in this list before this one.
    let j = it.index;
    if (mine && mine.list === it.list && mine.index < it.index) j--;
    return { list: it.list, index: beforeOrAfter(el.getBoundingClientRect(), x, y, it.axis) === "after" ? j + 1 : j };
  };
  if (hit.dataset.dnd === "item") {
    if (hit.dataset.dndId === id) return null; // over itself: it stays where it's drawn
    return place(hit);
  }
  // Over a list's empty space: the nearest item decides.
  const list = hit.dataset.dndList ?? "";
  if (!accepts(list)) return null;
  const items = [...hit.querySelectorAll<HTMLElement>(sel(kind))].filter((el) => el.dataset.dndList === list && el.dataset.dndId !== id);
  if (!items.length) return { list, index: 0 };
  let best = items[0]!;
  let bestD = Infinity;
  for (const el of items) {
    const r = el.getBoundingClientRect();
    const dx = Math.max(r.left - x, 0, x - r.right);
    const dy = Math.max(r.top - y, 0, y - r.bottom);
    const d = dx * dx + dy * dy;
    if (d < bestD) (bestD = d), (best = el);
  }
  return place(best);
}

interface Pending {
  kind: DragKind;
  id: string;
  el: HTMLElement;
  x: number;
  y: number;
  pointer: number;
  touch: boolean;
  handle: boolean;
  timer: number;
  armed: boolean; // a touch held long enough
}

export interface DragOptions {
  /** Whether an item of this kind may land in this list. */
  accepts?: (kind: DragKind, id: string, list: string) => boolean;
  /** Dropped somewhere new. */
  onDrop: (d: DragState) => void;
}

/** The drag engine for a page. `start` goes on an item's (or its grip's) onPointerDown. */
export function useDrag({ accepts, onDrop }: DragOptions) {
  const [drag, setDrag] = useState<DragState | null>(null);
  const dragRef = useRef<DragState | null>(null);
  const pending = useRef<Pending | null>(null);
  const ghost = useRef<{ el: HTMLElement; dx: number; dy: number } | null>(null);
  const last = useRef({ x: 0, y: 0 });
  const pane = useRef<HTMLElement | null>(null);
  const raf = useRef(0);
  const opts = useRef({ accepts, onDrop });
  opts.current = { accepts, onDrop };

  const set = (d: DragState | null) => {
    dragRef.current = d;
    setDrag(d);
  };

  const cleanup = useCallback(() => {
    const p = pending.current;
    if (p) window.clearTimeout(p.timer);
    pending.current = null;
    ghost.current?.el.remove();
    ghost.current = null;
    cancelAnimationFrame(raf.current);
    raf.current = 0;
    document.body.classList.remove("dnd-active");
    window.removeEventListener("pointermove", move);
    window.removeEventListener("pointerup", up);
    window.removeEventListener("pointercancel", cancel);
    window.removeEventListener("keydown", key, true);
    window.removeEventListener("contextmenu", noMenu, true);
  }, []);

  const track = () => {
    const d = dragRef.current;
    if (!d) return;
    const { x, y } = last.current;
    const accepts = (list: string) => opts.current.accepts?.(d.kind, d.id, list) ?? true;
    const at = hitTest(d.kind, d.id, x, y, accepts);
    if (at && (at.list !== d.over.list || at.index !== d.over.index)) set({ ...d, over: at });
  };

  // Near the top or bottom edge of what scrolls, it scrolls by itself.
  const scroll = () => {
    raf.current = 0;
    const el = pane.current;
    if (!dragRef.current || !el) return;
    const { y } = last.current;
    const page = el === document.scrollingElement || el === document.documentElement;
    const r = page ? { top: 0, bottom: window.innerHeight } : el.getBoundingClientRect();
    const top = Math.max(r.top, 0);
    const bottom = Math.min(r.bottom, window.innerHeight);
    const edge = 70;
    const v = y < top + edge ? -(top + edge - y) / 3 : y > bottom - edge ? (y - (bottom - edge)) / 3 : 0;
    const before = el.scrollTop;
    if (v !== 0) el.scrollTop += Math.max(-30, Math.min(30, v));
    if (el.scrollTop !== before) {
      track();
      raf.current = requestAnimationFrame(scroll);
    }
  };

  const begin = (p: Pending) => {
    const r = p.el.getBoundingClientRect();
    const g = p.el.cloneNode(true) as HTMLElement;
    g.querySelectorAll("iframe, img, video").forEach((n) => n.remove());
    g.removeAttribute("data-dnd");
    g.querySelectorAll("[data-dnd]").forEach((n) => n.removeAttribute("data-dnd"));
    g.classList.add("dnd-ghost");
    Object.assign(g.style, { left: `${r.left}px`, top: `${r.top}px`, width: `${r.width}px`, height: `${r.height}px` });
    document.body.appendChild(g);
    ghost.current = { el: g, dx: p.x - r.left, dy: p.y - r.top };
    document.body.classList.add("dnd-active");
    pane.current = scroller(p.el);
    navigator.vibrate?.(8);
    const from = itemAt(p.el);
    set({ kind: p.kind, id: p.id, from: { list: from.list, index: from.index }, over: { list: from.list, index: from.index } });
  };

  function move(e: PointerEvent) {
    const p = pending.current;
    last.current = { x: e.clientX, y: e.clientY };
    if (!dragRef.current) {
      if (!p || e.pointerId !== p.pointer) return;
      const dist = Math.hypot(e.clientX - p.x, e.clientY - p.y);
      if (p.touch && !p.handle) {
        if (p.armed) begin(p);
        else if (dist > 8) cleanup(); // a scroll, not a drag
        return;
      }
      if (dist > (p.touch ? 3 : 5)) begin(p);
      return;
    }
    e.preventDefault();
    const g = ghost.current;
    if (g) Object.assign(g.el.style, { left: `${e.clientX - g.dx}px`, top: `${e.clientY - g.dy}px` });
    track();
    if (!raf.current) raf.current = requestAnimationFrame(scroll);
  }

  function up(e: PointerEvent) {
    const p = pending.current;
    if (p && e.pointerId !== p.pointer) return;
    const d = dragRef.current;
    cleanup();
    if (d) {
      swallowClick();
      set(null);
      if (d.over.list !== d.from.list || d.over.index !== d.from.index) opts.current.onDrop(d);
    }
  }

  function cancel() {
    cleanup();
    set(null);
  }

  function key(e: KeyboardEvent) {
    if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      cancel();
    }
  }

  function noMenu(e: Event) {
    if (pending.current || dragRef.current) e.preventDefault();
  }

  // A finger on the page: while something is dragged it doesn't scroll. The
  // listener is there all the time (not passive), or the browser may have
  // started scrolling before the drag begins.
  useEffect(() => {
    const t = (e: TouchEvent) => {
      if (dragRef.current || pending.current?.armed) e.preventDefault();
    };
    document.addEventListener("touchmove", t, { passive: false });
    return () => {
      document.removeEventListener("touchmove", t);
      cleanup();
    };
  }, [cleanup]);

  const start = useCallback(
    (e: React.PointerEvent, kind: DragKind, id: string, handle = false) => {
      if (e.button !== 0 || dragRef.current) return;
      const t = e.target as HTMLElement;
      // Buttons, fields and links inside a card do their own thing (the grip is a button that drags).
      if (!handle && t.closest("button, input, select, textarea, a, label, [data-no-drag]")) return;
      const el = (e.currentTarget as HTMLElement).closest<HTMLElement>('[data-dnd="item"]');
      if (!el) return;
      cleanup();
      const touch = e.pointerType !== "mouse";
      const p: Pending = { kind, id, el, x: e.clientX, y: e.clientY, pointer: e.pointerId, touch, handle, timer: 0, armed: false };
      if (touch && !handle) {
        p.timer = window.setTimeout(() => {
          p.armed = true;
          el.classList.add("dnd-armed");
          navigator.vibrate?.(8);
          window.setTimeout(() => el.classList.remove("dnd-armed"), 400);
        }, 320);
      }
      if (!touch) e.preventDefault(); // no text selection
      pending.current = p;
      last.current = { x: e.clientX, y: e.clientY };
      window.addEventListener("pointermove", move, { passive: false });
      window.addEventListener("pointerup", up);
      window.addEventListener("pointercancel", cancel);
      window.addEventListener("keydown", key, true);
      window.addEventListener("contextmenu", noMenu, true);
    },
    [cleanup],
  );

  return { drag, start };
}

/** The click that follows a drag (or a resize) isn't a click. */
export function swallowClick() {
  const stop = (ev: Event) => (ev.stopPropagation(), ev.preventDefault());
  window.addEventListener("click", stop, { capture: true, once: true });
  window.setTimeout(() => window.removeEventListener("click", stop, { capture: true }), 0);
}

/** The data-* attributes of a draggable item. */
export function dndItem(kind: DragKind, list: string, id: string, index: number, axis: "x" | "y" = "x") {
  return { "data-dnd": "item", "data-dnd-kind": kind, "data-dnd-list": list, "data-dnd-id": id, "data-dnd-index": index, "data-dnd-axis": axis };
}

/** The data-* attributes of a list items can be dropped in. */
export function dndList(kind: DragKind, list: string) {
  return { "data-dnd": "list", "data-dnd-kind": kind, "data-dnd-list": list };
}

/** Arrow keys on a grip: -1 earlier, +1 later, 0 not an arrow. */
export function arrowStep(e: React.KeyboardEvent): -1 | 0 | 1 {
  switch (e.key) {
    case "ArrowLeft":
    case "ArrowUp":
      return -1;
    case "ArrowRight":
    case "ArrowDown":
      return 1;
  }
  return 0;
}
