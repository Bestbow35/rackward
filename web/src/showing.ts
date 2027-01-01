// The showcase's frame (decision 0132): the real pages in an iframe at
// /showcase-view, made safe to show. This module is imported before anything
// else and closes every way out of the page: whatever it asks of /api comes from
// /api/showcase/data, where the server replaces names and addresses; nothing
// is ever written, neither to the server nor to this browser's settings.

/** How the page in the frame is drawn; the frame's query string. */
export interface Showing {
  /** Real names: only for the owner's own picture, never for a link. */
  real: boolean;
  /** What the server scrubs by, as its Rackward-Showcase header. */
  header: string;
  dark: boolean;
  sidebar: boolean;
}

/** What the page around the frame may ask of it. */
export interface ShowingHook {
  /** Requests that haven't been answered. */
  busy: () => number;
}
declare global {
  interface Window {
    rackwardShowing?: ShowingHook;
  }
}

/** What the frame tells the page around it: a link to another page was clicked. */
export interface ShowGo {
  rackwardShowcase: "go";
  page: string;
}

export const SHOW_PATH = "/showcase-view";

export function readShowing(path: string, search: string): Showing | null {
  if (path !== SHOW_PATH) return null;
  const q = new URLSearchParams(search);
  const header = new URLSearchParams();
  for (const k of ["names", "models", "addresses", "titles"]) if (q.has(k)) header.set(k, q.get(k)!);
  return { real: q.get("real") === "1", header: header.toString(), dark: q.get("theme") === "dark", sidebar: q.get("sidebar") !== "0" };
}

/** Where a request goes from inside the frame; null = nowhere. */
export function showPath(s: Showing, method: string, path: string): string | null {
  if (method !== "GET" && method !== "HEAD") return null;
  if (path === "/api/about" || path.startsWith("/api/stream") || path.startsWith("/api/showcase")) return null;
  // Home's line about other pages isn't part of the showcase.
  if (!s.real && path === "/api/summary") return null;
  // Real names: the same pages, still without what a picture has no use for.
  if (s.real && !/^\/api\/(session|sources|suggestions|notes)\b/.test(path)) return path;
  return "/api/showcase/data/" + path.slice("/api/".length);
}

export const showing: Showing | null = typeof window === "undefined" ? null : readShowing(window.location.pathname, window.location.search);

if (showing) close(showing);

function close(s: Showing) {
  let busy = 0;
  window.rackwardShowing = { busy: () => busy };

  const real = window.fetch.bind(window);
  window.fetch = async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(input instanceof Request ? input.url : String(input), window.location.href);
    if (url.origin !== window.location.origin || !url.pathname.startsWith("/api/")) return real(input, init);
    const method = (init?.method ?? (input instanceof Request ? input.method : "GET")).toUpperCase();
    const to = showPath(s, method, url.pathname);
    if (to === null) {
      // What a page saves by itself (the map, where it put a new device) is dropped without a word.
      if (method !== "GET" && !navigator.userActivation?.isActive) return new Response(null, { status: 204 });
      const { t } = await import("./i18n");
      return Response.json({ error: t("This is a picture of the page: nothing here can be changed.") }, { status: 403 });
    }
    busy++;
    try {
      const headers = new Headers(init?.headers);
      if (!s.real) headers.set("Rackward-Showcase", s.header);
      const res = await real(to + url.search, { ...init, headers });
      // Read here, so "not busy" means the page has its data.
      const body = await res.arrayBuffer();
      return new Response(res.status === 204 ? null : body, { status: res.status, headers: res.headers });
    } finally {
      busy--;
    }
  };

  // The live stream: a picture stands still, so it only says hello.
  class Still extends EventTarget {
    readyState = 1;
    onerror = null;
    constructor() {
      super();
      window.setTimeout(() => this.dispatchEvent(new MessageEvent("hello", { data: "{}" })), 0);
    }
    close() {
      this.readyState = 2;
    }
  }
  window.EventSource = Still as unknown as typeof EventSource;
  window.open = () => null;

  // View settings are read as they are; changes last as long as the frame.
  const kept = new Map<string, string | null>([
    ["rackward.theme", s.dark ? "dark" : "light"],
    ["rackward.size", "100"],
  ]);
  const get = Storage.prototype.getItem;
  Storage.prototype.getItem = function (k: string) {
    return kept.has(k) ? kept.get(k)! : get.call(this, k);
  };
  Storage.prototype.setItem = function (k: string, v: string) {
    kept.set(k, String(v));
  };
  Storage.prototype.removeItem = function (k: string) {
    kept.set(k, null);
  };

  const root = document.documentElement;
  root.dataset.showing = s.sidebar ? "app" : "page";
  const still = document.createElement("style");
  // Every animation at its end, and no scrollbars in a picture.
  still.textContent = `*,*::before,*::after{animation-duration:0s!important;animation-delay:0s!important;animation-iteration-count:1!important;
transition:none!important;caret-color:transparent!important;scrollbar-width:none!important}*::-webkit-scrollbar{display:none!important}`;
  document.head.append(still);

  // Links: another page of the showcase is shown by the page around the frame; the rest go nowhere.
  document.addEventListener(
    "click",
    (e) => {
      const a = (e.target as Element | null)?.closest?.("a[href]");
      if (!a) return;
      const to = a.getAttribute("href")!;
      const page = /^#\/([a-z]*)/.exec(to)?.[1];
      const here = /^#\/([a-z]*)/.exec(window.location.hash)?.[1];
      if (page && page === here && !/dev_/.test(to)) return; // a tab within the page
      e.preventDefault();
      if (page) window.parent.postMessage({ rackwardShowcase: "go", page } satisfies ShowGo, window.location.origin);
    },
    true,
  );
  document.addEventListener("submit", (e) => e.preventDefault(), true);
}
