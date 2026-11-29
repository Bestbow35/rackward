// Pan and zoom for a canvas inside a fixed "stage" (decision 0019, cabling
// mode). The canvas keeps its natural layout and is moved and scaled with a
// CSS transform, so nothing inside it is re-laid out or resized by zooming.
// The wheel zooms around the cursor (Shift + wheel, or a sideways trackpad
// swipe, pans); two fingers pinch to zoom; dragging anywhere pans. A press that moves less than a few
// pixels stays a click, so ports and cables under the pointer still get their
// clicks.
//
// The transform is written straight to the canvas element, not through React
// state: panning and zooming never re-render the page (which holds every rack
// face and cable). Components that show the zoom level read it with useZoom.
// The stage and canvas are given as callback refs, so the listeners attach
// whenever the stage element appears (e.g. after the racks load), not only
// when the hook is first enabled.
import { useCallback, useEffect, useRef, useState, useSyncExternalStore } from "react";

export interface View {
  x: number; // canvas offset in the stage, px
  y: number;
  s: number; // scale
}

const DRAG_PX = 5;

export interface PanZoom {
  /** Callback ref for the stage (the fixed, clipping viewport). */
  stage: (el: HTMLElement | null) => void;
  /** Callback ref for the canvas (the transformed content). */
  canvas: (el: HTMLElement | null) => void;
  stageRef: { readonly current: HTMLElement | null };
  canvasRef: { readonly current: HTMLElement | null };
  /** The current view; read it, don't render from it (use useZoom). */
  view: { readonly current: View };
  setView: (v: View) => void;
  zoomAt: (s: number, cx: number, cy: number) => void;
  zoomBy: (f: number) => void;
  subscribe: (f: () => void) => () => void;
}

export function usePanZoom(opts: { min: number; max: number; enabled: boolean }): PanZoom {
  const { min, max, enabled } = opts;
  const cur = useRef<View>({ x: 0, y: 0, s: 1 });
  const stageRef = useRef<HTMLElement | null>(null);
  const canvasRef = useRef<HTMLElement | null>(null);
  const [stageEl, setStageEl] = useState<HTMLElement | null>(null);
  const subs = useRef(new Set<() => void>());

  const apply = () => {
    const c = canvasRef.current;
    const v = cur.current;
    if (c) c.style.transform = `translate(${v.x}px, ${v.y}px) scale(${v.s})`;
  };
  const setView = useCallback((v: View) => {
    cur.current = v;
    apply();
    for (const f of subs.current) f();
  }, []);
  const subscribe = useCallback((f: () => void) => {
    subs.current.add(f);
    return () => void subs.current.delete(f);
  }, []);
  const stage = useCallback((el: HTMLElement | null) => {
    stageRef.current = el;
    setStageEl(el);
  }, []);
  const canvas = useCallback((el: HTMLElement | null) => {
    canvasRef.current = el;
    apply();
  }, []);

  /** Zoom to scale s keeping the stage point (cx, cy) still. */
  const zoomAt = useCallback(
    (s: number, cx: number, cy: number) => {
      const v = cur.current;
      const ns = Math.min(max, Math.max(min, s));
      if (Math.abs(ns - v.s) < 1e-4) return;
      const k = ns / v.s;
      setView({ s: ns, x: cx - (cx - v.x) * k, y: cy - (cy - v.y) * k });
    },
    [min, max, setView],
  );

  /** Zoom by a factor around the stage's middle (the +/- buttons). */
  const zoomBy = useCallback(
    (f: number) => {
      const el = stageRef.current;
      if (!el) return;
      zoomAt(cur.current.s * f, el.clientWidth / 2, el.clientHeight / 2);
    },
    [zoomAt],
  );

  useEffect(() => {
    const el = stageEl;
    if (!el || !enabled) return;
    const onWheel = (e: WheelEvent) => {
      if ((e.target as Element).closest?.("[data-nopan]")) return; // let side panels scroll
      e.preventDefault();
      const v = cur.current;
      const unit = e.deltaMode === 1 ? 16 : e.deltaMode === 2 ? 400 : 1;
      if (e.shiftKey) {
        setView({ ...v, x: v.x - (e.deltaX || e.deltaY) * unit });
        return;
      }
      // A sideways trackpad swipe pans rather than zooming.
      if (!e.ctrlKey && Math.abs(e.deltaX) > Math.abs(e.deltaY)) {
        setView({ ...v, x: v.x - e.deltaX * unit });
        return;
      }
      const r = el.getBoundingClientRect();
      // A trackpad pinch arrives as Ctrl + small deltas: zoom faster per unit.
      const f = Math.exp(-e.deltaY * unit * (e.ctrlKey ? 0.01 : 0.0016));
      zoomAt(v.s * f, e.clientX - r.left, e.clientY - r.top);
    };

    let start: { x: number; y: number; vx: number; vy: number; id: number } | null = null;
    let moved = false;
    let frame = 0;
    let next: View | null = null;
    const flush = () => {
      frame = 0;
      if (next) setView(next);
      next = null;
    };
    const finish = () => {
      start = null;
      el.classList.remove("panning");
      if (frame) (window.cancelAnimationFrame(frame), flush());
    };
    const down = (e: PointerEvent) => {
      if (e.button !== 0 && e.button !== 1) return;
      if ((e.target as Element).closest("[data-nopan]")) return;
      start = { x: e.clientX, y: e.clientY, vx: cur.current.x, vy: cur.current.y, id: e.pointerId };
      moved = false;
      if (e.button === 1) e.preventDefault(); // no autoscroll on a middle press
    };
    const move = (e: PointerEvent) => {
      if (!start || e.pointerId !== start.id) return;
      // The release happened where we couldn't see it (outside the window, a dialog): stop.
      if (e.buttons === 0) return finish();
      const dx = e.clientX - start.x;
      const dy = e.clientY - start.y;
      if (!moved) {
        if (Math.hypot(dx, dy) < DRAG_PX) return;
        moved = true;
        try {
          el.setPointerCapture(e.pointerId);
        } catch {
          /* the pointer is already gone */
        }
        el.classList.add("panning");
      }
      // At most one transform per frame, however fast the mouse reports.
      next = { ...cur.current, x: start.vx + dx, y: start.vy + dy };
      if (!frame) frame = window.requestAnimationFrame(flush);
    };
    const up = (e: PointerEvent) => {
      if (!start || e.pointerId !== start.id) return;
      const wasPan = moved;
      finish();
      if (!wasPan || e.type !== "pointerup") return;
      // The press was a pan, not a click: swallow the click that follows.
      const swallow = (c: MouseEvent) => {
        c.stopPropagation();
        c.preventDefault();
      };
      window.addEventListener("click", swallow, { capture: true, once: true });
      window.setTimeout(() => window.removeEventListener("click", swallow, { capture: true }), 0);
    };
    const lost = (e: PointerEvent) => {
      if (start && e.pointerId === start.id) finish();
    };
    // Two fingers: zoom around their middle and pan with it. Followed in the
    // capture phase, so a finger that lands on something draggable still counts.
    const touches = new Map<number, { x: number; y: number }>();
    let pinch: { d: number; x: number; y: number } | null = null;
    const spread = () => {
      const [a, b] = [...touches.values()];
      const r = el.getBoundingClientRect();
      return { d: Math.hypot(a!.x - b!.x, a!.y - b!.y), x: (a!.x + b!.x) / 2 - r.left, y: (a!.y + b!.y) / 2 - r.top };
    };
    const touchDown = (e: PointerEvent) => {
      if (e.pointerType !== "touch" || (e.target as Element).closest?.(".rk-dock")) return;
      if (e.isPrimary) touches.clear(); // a first finger: anything still listed was lifted unseen
      touches.set(e.pointerId, { x: e.clientX, y: e.clientY });
      if (touches.size !== 2) return;
      finish();
      moved = true; // lifting the fingers is not a click
      pinch = spread();
    };
    const touchMove = (e: PointerEvent) => {
      if (!touches.has(e.pointerId)) return;
      touches.set(e.pointerId, { x: e.clientX, y: e.clientY });
      if (!pinch || touches.size < 2) return;
      const now = spread();
      const v = cur.current;
      const s = Math.min(max, Math.max(min, v.s * (now.d / Math.max(1, pinch.d))));
      const k = s / v.s;
      setView({ s, x: now.x - (pinch.x - v.x) * k, y: now.y - (pinch.y - v.y) * k });
      pinch = now;
    };
    const touchUp = (e: PointerEvent) => {
      if (touches.delete(e.pointerId) && touches.size < 2) pinch = null;
    };

    el.addEventListener("pointerdown", touchDown, true);
    window.addEventListener("pointermove", touchMove, true);
    window.addEventListener("pointerup", touchUp, true);
    window.addEventListener("pointercancel", touchUp, true);
    el.addEventListener("wheel", onWheel, { passive: false });
    el.addEventListener("pointerdown", down);
    el.addEventListener("pointermove", move);
    el.addEventListener("pointerup", up);
    el.addEventListener("pointercancel", up);
    el.addEventListener("lostpointercapture", lost);
    window.addEventListener("blur", finish);
    return () => {
      el.removeEventListener("pointerdown", touchDown, true);
      window.removeEventListener("pointermove", touchMove, true);
      window.removeEventListener("pointerup", touchUp, true);
      window.removeEventListener("pointercancel", touchUp, true);
      el.removeEventListener("wheel", onWheel);
      el.removeEventListener("pointerdown", down);
      el.removeEventListener("pointermove", move);
      el.removeEventListener("pointerup", up);
      el.removeEventListener("pointercancel", up);
      el.removeEventListener("lostpointercapture", lost);
      window.removeEventListener("blur", finish);
      if (frame) window.cancelAnimationFrame(frame);
      el.classList.remove("panning");
    };
  }, [stageEl, enabled, min, max, zoomAt, setView]);

  return { stage, canvas, stageRef, canvasRef, view: cur, setView, zoomAt, zoomBy, subscribe };
}

/** The zoom level, for a component that shows it; re-renders only when the scale changes. */
export function useZoom(pz: PanZoom): number {
  return useSyncExternalStore(pz.subscribe, () => pz.view.current.s);
}
