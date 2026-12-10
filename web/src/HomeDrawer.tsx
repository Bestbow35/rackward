// Home's editing drawer and autosave (decision 0073): whatever is edited shows
// on the page at once and is saved a moment later, with a quiet "Saved".
import { useCallback, useEffect, useRef, useState, type CSSProperties, type ReactNode } from "react";
import { HttpError } from "./api";
import { Icon } from "./Icons";

export type SaveState = "idle" | "saving" | "saved" | "error";

export const errText = (x: unknown, dflt: string) => (x instanceof HttpError ? x.message : dflt);

/**
 * Saves a moment after the last change. `queue` marks a change (and when to
 * save it), `flush` saves now. Saves never overlap: one that comes while
 * another runs waits for it, then sends the latest. Anything unsaved is saved
 * when the editor closes.
 */
export function useAutosave(save: () => Promise<void>, delay = 500) {
  const [state, setState] = useState<SaveState>("idle");
  const [error, setError] = useState("");
  const saveRef = useRef(save);
  saveRef.current = save;
  const timer = useRef(0);
  const dirty = useRef(false);
  const running = useRef<Promise<void> | null>(null);

  const run = useCallback(async (): Promise<void> => {
    window.clearTimeout(timer.current);
    timer.current = 0;
    if (running.current) await running.current.catch(() => undefined);
    if (!dirty.current) return;
    dirty.current = false;
    setState("saving");
    const p = saveRef.current();
    running.current = p;
    try {
      await p;
      setError("");
      setState(dirty.current ? "saving" : "saved");
    } catch (x) {
      setState("error");
      setError(errText(x, "Could not save."));
    } finally {
      if (running.current === p) running.current = null;
    }
  }, []);

  const queue = useCallback(
    (d = delay) => {
      dirty.current = true;
      window.clearTimeout(timer.current);
      timer.current = window.setTimeout(() => void run(), d);
    },
    [delay, run],
  );

  useEffect(
    () => () => {
      if (dirty.current) void run();
    },
    [run],
  );
  return { state, error, queue, flush: run, dirty: () => dirty.current };
}

export function SaveStatus({ state, error }: { state: SaveState; error?: string }) {
  if (state === "idle") return null;
  return (
    <span className={`save-status save-${state}`} role="status" aria-live="polite" title={error || undefined}>
      {state === "saving" && "Saving…"}
      {state === "saved" && (
        <>
          <Icon name="check" size={13} /> Saved
        </>
      )}
      {state === "error" && (error || "Could not save")}
    </span>
  );
}

/** The drawer on the right (a sheet from the bottom on a phone). The page stays usable behind it. */
export function Drawer({ title, sub, status, onClose, children, footer, wide }: {
  title: ReactNode;
  sub?: ReactNode;
  status?: ReactNode;
  onClose: () => void;
  children: ReactNode;
  footer?: ReactNode;
  wide?: boolean;
}) {
  const ref = useRef<HTMLElement>(null);
  const close = useRef(onClose);
  close.current = onClose;
  useEffect(() => {
    const k = (e: KeyboardEvent) => {
      if (e.key !== "Escape" || e.defaultPrevented) return;
      const t = e.target as HTMLElement | null;
      // Escape in an open list or a field with its own Escape stays there.
      if (t?.closest(".dropdown-list")) return;
      close.current();
    };
    window.addEventListener("keydown", k);
    return () => window.removeEventListener("keydown", k);
  }, []);
  useEffect(() => {
    ref.current?.querySelector<HTMLElement>("input:not([type=checkbox]):not([type=file]), textarea, select")?.focus({ preventScroll: true });
  }, []);
  return (
    <aside ref={ref} className={`home-drawer ${wide ? "home-drawer-wide" : ""}`} aria-label={typeof title === "string" ? title : "Editor"}>
      <header className="home-drawer-head">
        <div className="home-drawer-title">
          <h2>{title}</h2>
          {sub && <div className="muted small">{sub}</div>}
        </div>
        {status}
        <button type="button" className="icon-btn ghost" onClick={onClose} aria-label="Close" title="Close (Esc)">
          <Icon name="close" size={18} />
        </button>
      </header>
      <div className="home-drawer-body">{children}</div>
      {footer && <footer className="home-drawer-foot">{footer}</footer>}
    </aside>
  );
}

/** A labelled on/off switch. */
export function Toggle({ checked, onChange, children, title }: {
  checked: boolean;
  onChange: (v: boolean) => void;
  children: ReactNode;
  title?: string;
}) {
  return (
    <label className="hd-toggle" title={title}>
      <input type="checkbox" role="switch" checked={checked} onChange={(e) => onChange(e.target.checked)} />
      <span className="hd-switch" aria-hidden="true" />
      <span>{children}</span>
    </label>
  );
}

/** A row of choices, one pressed. */
export function Choice<T extends string | number>({ value, options, onChange, label }: {
  value: T;
  options: { value: T; label: ReactNode; title?: string }[];
  onChange: (v: T) => void;
  label: string;
}) {
  return (
    <span className="seg hd-choice" role="group" aria-label={label}>
      {options.map((o) => (
        <button key={String(o.value)} type="button" aria-pressed={o.value === value} onClick={() => onChange(o.value)} title={o.title}>
          {o.label}
        </button>
      ))}
    </span>
  );
}

/** Colours offered for cards (decision 0074); any other comes from the picker. */
export const cardColors: { value: string; name: string }[] = [
  { value: "#ef4444", name: "Red" },
  { value: "#f97316", name: "Orange" },
  { value: "#eab308", name: "Yellow" },
  { value: "#22c55e", name: "Green" },
  { value: "#14b8a6", name: "Teal" },
  { value: "#0ea5e9", name: "Sky" },
  { value: "#3b82f6", name: "Blue" },
  { value: "#6366f1", name: "Indigo" },
  { value: "#a855f7", name: "Purple" },
  { value: "#ec4899", name: "Pink" },
  { value: "#64748b", name: "Slate" },
  { value: "#000000", name: "Black" },
  { value: "#ffffff", name: "White" },
];

/** Round swatches: none (the default), the preset colours and a picker for any
 *  other. The picker reports as it moves (the page shows it at once). */
export function ColorSwatches({ value, onChange, label, noneLabel }: {
  value: string;
  onChange: (v: string) => void;
  label: string;
  noneLabel: string;
}) {
  const custom = value !== "" && !cardColors.some((c) => c.value === value);
  return (
    <span className="hd-swatches" role="group" aria-label={label}>
      <button type="button" className="hd-swatch hd-swatch-none" aria-pressed={value === ""} title={noneLabel} aria-label={noneLabel}
        onClick={() => onChange("")} />
      {cardColors.map((c) => (
        <button key={c.value} type="button" className="hd-swatch" style={{ "--sw": c.value } as CSSProperties} aria-pressed={value === c.value}
          title={c.name} aria-label={c.name} onClick={() => onChange(c.value)} />
      ))}
      <label className={`hd-swatch hd-swatch-custom ${custom ? "is-on" : ""}`} title="Any colour"
        style={custom ? ({ background: value } as CSSProperties) : undefined}>
        <input type="color" value={value || "#3b82f6"} onChange={(e) => onChange(e.target.value.toLowerCase())} aria-label="Pick any colour" />
      </label>
    </span>
  );
}
