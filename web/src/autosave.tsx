// Saving without a Save button (decisions 0073, 0075). An editor of something
// that exists saves a moment after each change, when it closes, and when the
// page is hidden; a form that makes something new keeps what was typed as a
// draft in this browser until it is added or discarded. Secrets never go into
// a draft.
import { useCallback, useEffect, useRef, useState } from "react";
import { HttpError } from "./api";
import { tr } from "./i18n";
import { Icon } from "./Icons";

export type SaveState = "idle" | "saving" | "saved" | "error";

export const errText = (x: unknown, dflt: string) => (x instanceof HttpError ? x.message : dflt);

/**
 * Saves a moment after the last change. `queue` marks a change (and when to
 * save it), `flush` saves now. Saves never overlap: one that comes while
 * another runs waits for it, then sends the latest. Anything unsaved is saved
 * when the editor closes, unless `drop` forgot it. A negative delay saves only then (or on flush), for
 * things where every save is kept, like a note's versions.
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
      setError(errText(x, tr("Could not save.")));
    } finally {
      if (running.current === p) running.current = null;
    }
  }, []);

  const queue = useCallback(
    (d = delay) => {
      dirty.current = true;
      window.clearTimeout(timer.current);
      timer.current = d < 0 ? 0 : window.setTimeout(() => void run(), d);
    },
    [delay, run],
  );

  // Anything unsaved is saved when the editor closes, and when the tab is hidden or the page unloads.
  useEffect(() => {
    const away = () => {
      if (dirty.current && document.visibilityState === "hidden") void run();
    };
    const leave = () => {
      if (dirty.current) void run();
    };
    document.addEventListener("visibilitychange", away);
    window.addEventListener("pagehide", leave);
    return () => {
      document.removeEventListener("visibilitychange", away);
      window.removeEventListener("pagehide", leave);
      if (dirty.current) void run();
    };
  }, [run]);
  /** Forgets what isn't saved yet, for Discard. Done once a save that was already under way is over, so what that one made can be removed. */
  const drop = useCallback(async (): Promise<void> => {
    window.clearTimeout(timer.current);
    timer.current = 0;
    dirty.current = false;
    await running.current?.catch(() => undefined);
  }, []);
  return { state, error, queue, flush: run, drop, dirty: () => dirty.current };
}

export function SaveStatus({ state, error }: { state: SaveState; error?: string }) {
  if (state === "idle") return null;
  return (
    <span className={`save-status save-${state}`} role="status" aria-live="polite" title={error || undefined}>
      {state === "saving" && tr("Saving…")}
      {state === "saved" && (
        <>
          <Icon name="check" size={13} /> {tr("Saved")}
        </>
      )}
      {state === "error" && (error || tr("Could not save"))}
    </span>
  );
}

/**
 * Saves `value` by itself: a moment after it last changed, when the editor
 * closes and when the page is hidden. The value it starts with counts as
 * saved; `valid` holds a save back (the form says why) until it passes.
 */
export function useSavedValue<T>(value: T, save: (v: T) => Promise<void>, opts: { delay?: number; valid?: (v: T) => boolean; enabled?: boolean } = {}) {
  const { delay = 700, valid, enabled = true } = opts;
  const json = JSON.stringify(value);
  const valueRef = useRef(value);
  valueRef.current = value;
  const saveFn = useRef(save);
  saveFn.current = save;
  const saved = useRef(json);
  const validRef = useRef(valid);
  validRef.current = valid;
  const a = useAutosave(async () => {
    const v = valueRef.current;
    const j = JSON.stringify(v);
    if (j === saved.current || (validRef.current && !validRef.current(v))) return;
    await saveFn.current(v);
    saved.current = j;
  }, delay);
  const ok = !valid || valid(value);
  const queue = a.queue;
  useEffect(() => {
    if (enabled && ok && json !== saved.current) queue();
  }, [json, ok, enabled, queue]);
  /** What the server now holds (after a reload): counted as saved. */
  const reset = useCallback((v: T) => {
    saved.current = JSON.stringify(v);
  }, []);
  return { state: a.state, error: a.error, flush: a.flush, drop: a.drop, queue, reset, changed: json !== saved.current, invalid: !ok };
}

const DRAFT = "rackward.draft.";
const DRAFT_DAYS = 14;

type Store = Pick<Storage, "getItem" | "setItem" | "removeItem" | "key" | "length">;
const local = (): Store | undefined => {
  try {
    return window.localStorage;
  } catch {
    return undefined; // blocked: drafts last as long as the form
  }
};

/** A draft kept in `store`, or undefined (none, unreadable or older than two weeks: then it's removed). */
export function readDraft<T>(key: string, store: Store | undefined = local(), now = Date.now()): T | undefined {
  if (!store) return undefined;
  try {
    const raw = store.getItem(DRAFT + key);
    if (!raw) return undefined;
    const d = JSON.parse(raw) as { at?: number; v?: T };
    if (typeof d.at !== "number" || d.v === undefined || now - d.at > DRAFT_DAYS * 864e5) {
      store.removeItem(DRAFT + key);
      return undefined;
    }
    return d.v;
  } catch {
    try {
      store.removeItem(DRAFT + key);
    } catch {
      /* blocked */
    }
    return undefined;
  }
}
export function writeDraft(key: string, v: unknown, store: Store | undefined = local(), now = Date.now()) {
  try {
    store?.setItem(DRAFT + key, JSON.stringify({ at: now, v }));
  } catch {
    /* storage full or blocked: the draft lasts as long as the form */
  }
}
export function dropDraft(key: string, store: Store | undefined = local()) {
  try {
    store?.removeItem(DRAFT + key);
  } catch {
    /* blocked */
  }
}

/** Removes drafts older than two weeks (and unreadable ones). */
export function sweepDrafts(store: Store | undefined = local(), now = Date.now()) {
  if (!store) return;
  try {
    const keys: string[] = [];
    for (let i = 0; i < store.length; i++) {
      const k = store.key(i);
      if (k?.startsWith(DRAFT)) keys.push(k.slice(DRAFT.length));
    }
    for (const k of keys) readDraft(k, store, now);
  } catch {
    /* blocked */
  }
}
let swept = false;
function sweep() {
  if (swept) return;
  swept = true;
  sweepDrafts();
}

/**
 * Keeps what a form holds as a draft in this browser, so closing it, clicking
 * away or reloading loses nothing: the next time the form opens with the same
 * key, `restore` puts the draft back. Pass the value without its secrets.
 * `clear` forgets the draft (after it was added, or to discard it). A null key
 * keeps no draft.
 */
export function useDraft<T>(key: string | null, value: T, restore: (v: T) => void) {
  const json = JSON.stringify(value);
  const base = useRef(json); // what the form started with: no draft needed
  const latest = useRef(json);
  latest.current = json;
  const cleared = useRef(false);
  const [restored, setRestored] = useState(false);
  const restoreFn = useRef(restore);
  restoreFn.current = restore;

  useEffect(() => {
    sweep();
    if (!key) return;
    const d = readDraft<T>(key);
    if (d !== undefined && JSON.stringify(d) !== base.current) {
      restoreFn.current(d);
      setRestored(true);
    }
  }, [key]);
  useEffect(() => {
    if (!key) return;
    if (json !== latest.current) return;
    const t = window.setTimeout(() => {
      if (cleared.current && json === base.current) return;
      cleared.current = false;
      if (json === base.current) dropDraft(key);
      else writeDraft(key, JSON.parse(json));
    }, 250);
    return () => window.clearTimeout(t);
  }, [key, json]);
  // Closed within the pause: keep the last keystrokes too.
  useEffect(
    () => () => {
      if (!key || cleared.current) return;
      if (latest.current === base.current) dropDraft(key);
      else writeDraft(key, JSON.parse(latest.current));
    },
    [key],
  );
  const clear = useCallback(() => {
    if (key) dropDraft(key);
    cleared.current = true;
    base.current = latest.current;
    setRestored(false);
  }, [key]);
  return { restored, clear };
}

/** "This is what you typed last time", with a way to start over. */
export function DraftNote({ onDiscard, children }: { onDiscard: () => void; children?: React.ReactNode }) {
  return (
    <p className="draft-note small" role="status">
      <Icon name="refresh" size={13} /> {children ?? tr("Put back what you were typing last time.")}{" "}
      <button type="button" className="link-btn" onClick={onDiscard}>
        {tr("Start over")}
      </button>
    </p>
  );
}
