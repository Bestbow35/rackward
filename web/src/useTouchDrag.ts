// Dragging with a finger (decision 0111): browsers differ on HTML drag and drop
// for touch, so the racks do their own. Hold for a moment to pick something up;
// a quicker move scrolls the page as usual. Near an edge the page scrolls along.
import { useCallback, useEffect, useRef, type TouchEvent } from "react";

const HOLD = 350; // ms
const SLOP = 10; // px a finger may wander while holding
const EDGE = 90; // px from the top or bottom where the page scrolls

export interface TouchDrag<D> {
  /** Picked up. */
  onLift: (d: D) => void;
  onMove: (d: D, x: number, y: number) => void;
  onDrop: (d: D, x: number, y: number) => void;
  /** Always last, dropped or not. */
  onEnd: () => void;
}

function scrollerOf(el: Element | null): Element {
  for (let e = el?.parentElement; e; e = e.parentElement) {
    const o = getComputedStyle(e).overflowY;
    if ((o === "auto" || o === "scroll") && e.scrollHeight > e.clientHeight + 4) return e;
  }
  return document.scrollingElement ?? document.documentElement;
}

export function useTouchDrag<D>(on: TouchDrag<D>): (e: TouchEvent, d: D, label: string) => void {
  const cb = useRef(on);
  cb.current = on;
  const stop = useRef<(() => void) | null>(null);
  useEffect(() => () => stop.current?.(), []);
  return useCallback((e: TouchEvent, d: D, label: string) => {
    if (e.touches.length !== 1) return stop.current?.();
    stop.current?.();
    e.stopPropagation(); // something on a shelf, not the shelf
    const from = { x: e.touches[0]!.clientX, y: e.touches[0]!.clientY };
    let at = from;
    let lifted = false;
    let chip: HTMLElement | null = null;
    const scroller = scrollerOf(e.currentTarget);
    const show = () => {
      if (chip) chip.style.transform = `translate(${at.x}px, ${at.y - 46}px) translateX(-50%)`;
      cb.current.onMove(d, at.x, at.y);
    };
    const hold = window.setTimeout(() => {
      lifted = true;
      chip = document.createElement("div");
      chip.className = "rk-chip";
      chip.textContent = label;
      document.body.append(chip);
      navigator.vibrate?.(12);
      cb.current.onLift(d);
      show();
    }, HOLD);
    const scroll = window.setInterval(() => {
      if (!lifted) return;
      const by = at.y < EDGE ? at.y - EDGE : at.y > window.innerHeight - EDGE ? at.y - window.innerHeight + EDGE : 0;
      if (by) (scroller.scrollBy(0, by / 3), show());
    }, 16);
    const move = (ev: globalThis.TouchEvent) => {
      const t = ev.touches[0];
      if (!t || ev.touches.length > 1) return stop.current?.();
      at = { x: t.clientX, y: t.clientY };
      if (lifted) (ev.preventDefault(), show());
      else if (Math.hypot(at.x - from.x, at.y - from.y) > SLOP) stop.current?.();
    };
    const end = (ev: globalThis.TouchEvent) => {
      if (lifted) (ev.preventDefault(), cb.current.onDrop(d, at.x, at.y)); // no click after a drag
      stop.current?.();
    };
    const cancel = () => stop.current?.();
    const menu = (ev: Event) => ev.preventDefault(); // the long-press menu
    stop.current = () => {
      stop.current = null;
      window.clearTimeout(hold);
      window.clearInterval(scroll);
      document.removeEventListener("touchmove", move);
      document.removeEventListener("touchend", end);
      document.removeEventListener("touchcancel", cancel);
      document.removeEventListener("contextmenu", menu);
      chip?.remove();
      if (lifted) cb.current.onEnd();
    };
    document.addEventListener("touchmove", move, { passive: false });
    document.addEventListener("touchend", end, { passive: false });
    document.addEventListener("touchcancel", cancel);
    document.addEventListener("contextmenu", menu);
  }, []);
}
