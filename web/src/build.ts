// Which web build this page is, and loading the server's when it has another
// (decisions 0061). An update restarts the server; the page notices from a
// session answer or from the live stream's hello when it reconnects, and
// reloads, unless something typed here isn't saved: then it asks with a bar.

import { useSyncExternalStore } from "react";

/** This page's build, stamped into index.html by the server (absent under the Vite dev server and in tests). */
export const pageBuild =
  typeof document === "undefined" ? "" : (document.querySelector<HTMLMetaElement>('meta[name="rackward-ui"]')?.content ?? "");

const RELOADED = "rackward-reloaded-for";

/** Reload onto build, once per build, so a page that keeps coming back old (a caching proxy) never loops. */
function reloadOnce(build: string): boolean {
  try {
    if (sessionStorage.getItem(RELOADED) === build) return false;
    sessionStorage.setItem(RELOADED, build);
  } catch {
    return false; // no storage: can't guard against a loop, so don't reload
  }
  location.reload();
  return true;
}

// --- unsaved typing ---
// What a person typed into a form, or any text area or editable text, and hasn't
// sent yet. Filter boxes outside a form don't count: losing one costs nothing.
const typedIn = new Set<HTMLElement>();

function counts(el: EventTarget | null): el is HTMLElement {
  if (el instanceof HTMLTextAreaElement || (el instanceof HTMLElement && el.isContentEditable)) return true;
  if (el instanceof HTMLSelectElement) return !!el.form;
  if (!(el instanceof HTMLInputElement) || !el.form) return false;
  return !["search", "checkbox", "radio", "range", "color", "file", "button", "submit", "reset", "hidden"].includes(el.type);
}

if (typeof document !== "undefined") {
  document.addEventListener("input", (e) => counts(e.target) && typedIn.add(e.target), true);
  document.addEventListener(
    "submit",
    (e) => {
      for (const el of typedIn) if (e.target instanceof Node && e.target.contains(el)) typedIn.delete(el);
    },
    true,
  );
}

/** Something typed on this page that a reload would lose. */
export function unsaved(): boolean {
  for (const el of typedIn) {
    if (!el.isConnected) typedIn.delete(el); // its form closed: saved or given up
  }
  return typedIn.size > 0;
}

// --- a newer build ---
let waiting = ""; // a newer build the person is asked to load
const listeners = new Set<() => void>();
const tell = () => listeners.forEach((f) => f());

/**
 * The server says it serves build. Another one than this page: reload onto it,
 * or, with unsaved typing (and ask = true), ask first. Returns true when the
 * page is reloading. Signed out (ask = false) there's nothing to lose.
 */
export function noticeBuild(build: string | undefined, ask = true): boolean {
  if (!pageBuild || !build || build === pageBuild) return false;
  if (ask && unsaved()) {
    if (waiting !== build) (waiting = build), tell();
    return false;
  }
  return reloadOnce(build);
}

/** The newer build waiting to be loaded, "" for none. */
export function useNewBuild(): string {
  return useSyncExternalStore(
    (f) => (listeners.add(f), () => listeners.delete(f)),
    () => waiting,
  );
}

/** Load the newer build now (the bar's button): the person chose to. */
export function loadNewBuild() {
  try {
    sessionStorage.removeItem(RELOADED);
  } catch {
    /* nothing to clear */
  }
  location.reload();
}
