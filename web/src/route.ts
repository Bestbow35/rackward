// Tiny hash router: #/ (the start page), #/start, #/account, #/access, #/settings, #/sources[/<kind>], #/map[?device=], #/home, #/device/<id>, #/racks[?item= | ?device= | ?rack= | ?room= | ?mount=<device>], #/floors[/<floor>[/<item>]], #/models, #/services[/<id>], #/alerts[/<id> | /choose[/<topic>]], #/health[/space], #/ipam[/all | /vlans], #/exposure, #/backups, #/power, #/updates, #/about, #/configs[?key=&to=&from=], #/notes[/<id> | /new[/<subject>][?title=] | ?due=1], #/recovery, #/assets[/<id> | /new[/<device>]], #/labels[?device=&kind=], #/showcase[?what=],
// #/logs[?filters]. No dependency needed.
import { useCallback, useEffect, useRef, useState } from "react";

export type Route =
  | { page: "root" } // #/: the page the user chose to open on (M10, decision 0044)
  | { page: "map"; device?: string } // a device to show on it
  | { page: "home"; layout?: string } // decision 0109: a layout opened by URL
  | { page: "domains" }
  | { page: "device"; id: string; port?: string }
  | { page: "models" }
  | { page: "cluster" }
  | { page: "racks"; item?: number; device?: string; rack?: number; room?: number; mount?: string } // one thing or room selected, a rack to show, or a device to mount
  | { page: "floors"; id?: number; item?: number } // M23: a floor, an item on it
  | { page: "services"; id?: number }
  | { page: "alerts"; id?: number; tab?: "choose"; topic?: string } // choose: what to be told about, topic = one to point at (decision 0122)
  | { page: "media"; id?: string; add?: string; url?: string; setup?: boolean } // setup: "Set up apps" is open; add + url: open setup with that app's form filled (decision 0079)
  | { page: "sources"; add?: string; url?: string } // add: a source kind to open the form for; url: its address (decision 0079)
  | { page: "start" } // Get started: the setup checklist (decision 0027)
  | { page: "account" }
  | { page: "access" } // view-only users, API tokens, connect a program (decision 0145)
  | { page: "settings" } // every page, what's pinned, the start page, appearance, exports
  | { page: "health"; tab?: "space" } // tab: how full everything is (decision 0097)
  | { page: "ipam"; tab?: "all" | "vlans" } // M16
  | { page: "exposure" } // M17
  | { page: "backups" } // M18
  | { page: "power" } // M21
  | { page: "updates" } // M19
  | { page: "about" } // M19
  | { page: "configs"; key?: string; to?: string; from?: string } // M20
  | { page: "notes"; id?: number; subject?: string; q?: string; title?: string; due?: boolean } // M22: id = a note, subject = a new note about it ("" = the lab); M29: title = the new note's title, due = only those due for review
  | { page: "recovery" } // M22
  | { page: "assets"; id?: number; device?: string } // M24: id = an asset to edit; device = a new record for it ("" = not a device)
  | { page: "labels"; device?: string; kind?: "devices" | "cables" | "ports" } // M24: device = labels for it
  | { page: "showcase"; what?: string } // M25: what = map | card | rack:<id> to start on
  | { page: "logs"; q?: string }; // q: the filters as a query string

export function parseRoute(hash: string): Route {
  const [path = "", query] = hash.replace(/^#\/?/, "").split("?", 2);
  if (path === "logs") return { page: "logs", q: query || undefined };
  if (path.startsWith("notes")) {
    const params = new URLSearchParams(query ?? "");
    const q = params.get("q") || undefined;
    const rest = path.split("/").slice(1);
    if (rest[0] === "new") {
      let subject = "";
      try {
        subject = decodeURIComponent(rest.slice(1).join("/"));
      } catch {
        /* keep "" */
      }
      return { page: "notes", subject, title: params.get("title") || undefined };
    }
    const id = Number(rest[0]);
    return { page: "notes", id: Number.isInteger(id) && id > 0 ? id : undefined, q, due: params.get("due") === "1" || undefined };
  }
  if (path === "showcase") return { page: "showcase", what: new URLSearchParams(query ?? "").get("what") || undefined };
  if (path.startsWith("labels")) {
    const q = new URLSearchParams(query ?? "");
    const kind = q.get("kind");
    return {
      page: "labels",
      device: q.get("device") || undefined,
      kind: kind === "devices" || kind === "cables" || kind === "ports" ? kind : undefined,
    };
  }
  if (path === "configs") {
    const q = new URLSearchParams(query ?? "");
    return { page: "configs", key: q.get("key") || undefined, to: q.get("to") || undefined, from: q.has("from") ? (q.get("from") ?? "") : undefined };
  }
  const parts = path.split("/").map((p) => {
    try {
      return decodeURIComponent(p);
    } catch {
      return p;
    }
  });
  if (parts[0] === "device" && parts[1]) return { page: "device", id: parts[1], port: parts[2] || undefined };
  if (parts[0] === "map") return { page: "map", device: new URLSearchParams(query ?? "").get("device") || undefined };
  if (parts[0] === "home") return { page: "home", layout: new URLSearchParams(query ?? "").get("layout") || undefined };
  if (parts[0] === "domains") return { page: "domains" };
  if (parts[0] === "cluster") return { page: "cluster" };
  if (parts[0] === "models") return { page: "models" };
  if (parts[0] === "racks") {
    const q = new URLSearchParams(query ?? "");
    return { page: "racks", item: Number(q.get("item")) || undefined, device: q.get("device") || undefined, rack: Number(q.get("rack")) || undefined, room: Number(q.get("room")) || undefined, mount: q.get("mount") || undefined };
  }
  if (parts[0] === "floors") {
    const id = Number(parts[1]) || undefined;
    return { page: "floors", id, item: id ? Number(parts[2]) || undefined : undefined };
  }
  if (parts[0] === "sources") {
    const url = new URLSearchParams(query ?? "").get("url") || undefined;
    return { page: "sources", add: parts[1] || undefined, url: parts[1] ? url : undefined };
  }
  if (parts[0] === "start") return { page: "start" };
  if (parts[0] === "account") return { page: "account" };
  if (parts[0] === "access") return { page: "access" };
  if (parts[0] === "settings") return { page: "settings" };
  if (parts[0] === "health") return { page: "health", tab: parts[1] === "space" ? "space" : undefined };
  if (parts[0] === "exposure") return { page: "exposure" };
  if (parts[0] === "backups") return { page: "backups" };
  if (parts[0] === "power") return { page: "power" };
  if (parts[0] === "recovery") return { page: "recovery" };
  if (parts[0] === "assets") {
    if (parts[1] === "new") return { page: "assets", device: parts[2] ?? "" };
    const id = Number(parts[1]);
    return { page: "assets", id: Number.isInteger(id) && id > 0 ? id : undefined };
  }
  if (parts[0] === "updates") return { page: "updates" };
  if (parts[0] === "about") return { page: "about" };
  if (parts[0] === "ipam") return { page: "ipam", tab: parts[1] === "vlans" || parts[1] === "all" ? parts[1] : undefined };
  if (parts[0] === "media") {
    const q = new URLSearchParams(query ?? "");
    const add = q.get("add") || undefined;
    return { page: "media", id: parts.slice(1).join("/") || undefined, add, url: add ? q.get("url") || undefined : undefined, setup: q.get("setup") === "1" || undefined };
  }
  if (parts[0] === "alerts" && parts[1] === "choose") return { page: "alerts", tab: "choose", topic: parts[2] };
  if (parts[0] === "services" || parts[0] === "alerts") {
    const id = Number(parts[1]);
    return { page: parts[0], id: Number.isInteger(id) && id > 0 ? id : undefined };
  }
  return { page: "root" };
}

export function href(r: Route): string {
  switch (r.page) {
    case "device":
      return `#/device/${encodeURIComponent(r.id)}${r.port ? "/" + encodeURIComponent(r.port) : ""}`;
    case "map":
      return r.device ? `#/map?device=${encodeURIComponent(r.device)}` : "#/map";
    case "home":
      return r.layout ? `#/home?layout=${encodeURIComponent(r.layout)}` : "#/home";
    case "domains":
      return "#/domains";
    case "cluster":
      return "#/cluster";
    case "models":
      return "#/models";
    case "racks":
      if (r.item) return `#/racks?item=${r.item}`;
      if (r.device) return `#/racks?device=${encodeURIComponent(r.device)}`;
      if (r.rack) return `#/racks?rack=${r.rack}`;
      if (r.room) return `#/racks?room=${r.room}`;
      return r.mount ? `#/racks?mount=${encodeURIComponent(r.mount)}` : "#/racks";
    case "floors":
      return r.id ? `#/floors/${r.id}${r.item ? "/" + r.item : ""}` : "#/floors";
    case "sources":
      return r.add ? `#/sources/${encodeURIComponent(r.add)}${r.url ? `?url=${encodeURIComponent(r.url)}` : ""}` : "#/sources";
    case "start":
      return "#/start";
    case "account":
      return "#/account";
    case "access":
      return "#/access";
    case "settings":
      return "#/settings";
    case "health":
      return r.tab ? `#/health/${r.tab}` : "#/health";
    case "exposure":
      return "#/exposure";
    case "backups":
      return "#/backups";
    case "power":
      return "#/power";
    case "recovery":
      return "#/recovery";
    case "assets":
      if (r.device !== undefined) return `#/assets/new${r.device ? "/" + encodeURIComponent(r.device) : ""}`;
      return r.id ? `#/assets/${r.id}` : "#/assets";
    case "labels": {
      const q = new URLSearchParams();
      if (r.device) q.set("device", r.device);
      if (r.kind) q.set("kind", r.kind);
      const qs = q.toString();
      return qs ? `#/labels?${qs}` : "#/labels";
    }
    case "showcase":
      return r.what ? `#/showcase?what=${encodeURIComponent(r.what)}` : "#/showcase";
    case "notes":
      if (r.subject !== undefined)
        return `#/notes/new${r.subject ? "/" + encodeURIComponent(r.subject) : ""}${r.title ? "?title=" + encodeURIComponent(r.title) : ""}`;
      if (r.id) return `#/notes/${r.id}`;
      if (r.due) return "#/notes?due=1";
      return r.q ? `#/notes?q=${encodeURIComponent(r.q)}` : "#/notes";
    case "updates":
      return "#/updates";
    case "about":
      return "#/about";
    case "configs": {
      const q = new URLSearchParams();
      if (r.key) q.set("key", r.key);
      if (r.to) q.set("to", r.to);
      if (r.from !== undefined) q.set("from", r.from);
      const qs = q.toString();
      return qs ? `#/configs?${qs}` : "#/configs";
    }
    case "ipam":
      return r.tab ? `#/ipam/${r.tab}` : "#/ipam";
    case "logs":
      return r.q ? `#/logs?${r.q}` : "#/logs";
    case "services":
      return r.id ? `#/services/${r.id}` : "#/services";
    case "alerts":
      if (r.tab) return r.topic ? `#/alerts/choose/${encodeURIComponent(r.topic)}` : "#/alerts/choose";
      return r.id ? `#/alerts/${r.id}` : "#/alerts";
    case "media":
      if (r.add) return `#/media?${new URLSearchParams({ add: r.add, ...(r.url ? { url: r.url } : {}) })}`;
      return (r.id ? `#/media/${r.id.split("/").map(encodeURIComponent).join("/")}` : "#/media") + (r.setup ? "?setup=1" : "");
    default:
      return "#/";
  }
}

// --- the browser's back button (decision 0093) ---
// Opening something (a page, a tab, a row, a panel) adds a step to the history, so "back" returns to what was open
// before. Filters and typing only replace the step. Closing goes back when the step before is what closing shows,
// instead of adding a third one.

/** What a history entry remembers. */
interface Step {
  from?: string | null; // the address it was opened from
  view?: Record<string, unknown>; // views without an address of their own (useViewState)
  opened?: string; // the view this step opened, from nothing
}
const step = (): Step => (window.history.state as Step | null) ?? {};
const pageOf = (hash: string) => hash.replace(/^#\/?/, "").split(/[/?]/, 1)[0];
const changed = () => window.dispatchEvent(new HashChangeEvent("hashchange"));

// history.back() takes effect later: what is asked for meanwhile waits for it.
let waiting: (() => void)[] | null = null;
const settled = (f: () => void) => (waiting ? void waiting.push(f) : f());
function goBack() {
  waiting = [];
  const done = () => {
    window.removeEventListener("popstate", done);
    const todo = waiting ?? [];
    waiting = null;
    todo.forEach((f) => f());
  };
  window.addEventListener("popstate", done);
  window.history.back();
}

/** Goes to r as a new step; with replace, in place of this one (a filter, or an address that corrects itself). */
export function navigate(r: Route, replace = false) {
  settled(() => {
    const h = href(r);
    const now = window.location.hash;
    if (replace) window.history.replaceState(step(), "", h);
    else if (h === now) return;
    else window.history.pushState({ from: now, view: pageOf(h) === pageOf(now) ? step().view : undefined } satisfies Step, "", h);
    changed();
  });
}

/** Closes what this step opened and shows r: back if r is where it was opened from, else in its place. */
export function closeTo(r: Route) {
  settled(() => (step().from === href(r) ? goBack() : navigate(r, true)));
}

/** State for a view that has no address (a tab, a side panel) but that "back" should return to. set adds a step;
 * close goes back to the first value. name is unique on its page. */
export function useViewState<T>(name: string, first: T | (() => T)): [T, (v: T) => void, () => void] {
  const [start] = useState(first);
  const read = useCallback((): T => {
    const v = step().view;
    return v && name in v ? (v[name] as T) : start;
  }, [name, start]);
  const [value, setValue] = useState(read);
  const now = useRef(value);
  const put = useCallback((v: T) => ((now.current = v), setValue(v)), []);
  useEffect(() => {
    const on = () => put(read());
    window.addEventListener("popstate", on);
    return () => window.removeEventListener("popstate", on);
  }, [read, put]);
  const set = useCallback(
    (v: T) => {
      const was = now.current;
      if (v === was) return;
      put(v);
      settled(() => {
        const s = step();
        window.history.replaceState({ ...s, view: { ...s.view, [name]: was } } satisfies Step, "");
        window.history.pushState({ view: { ...s.view, [name]: v }, opened: was === start ? name : undefined } satisfies Step, "");
      });
    },
    [name, start, put],
  );
  const close = useCallback(() => {
    if (now.current === start) return;
    put(start);
    settled(() => {
      const s = step();
      if (s.opened === name) goBack();
      else window.history.replaceState({ ...s, view: { ...s.view, [name]: start } } satisfies Step, "");
    });
  }, [name, start, put]);
  return [value, set, close];
}

export function useRoute(): Route {
  const [route, setRoute] = useState(() => parseRoute(window.location.hash));
  useEffect(() => {
    const on = (e: HashChangeEvent) => {
      // A link's step doesn't say where it came from yet.
      if (!window.history.state && e.oldURL) window.history.replaceState({ from: new URL(e.oldURL).hash } satisfies Step, "");
      setRoute(parseRoute(window.location.hash));
    };
    window.addEventListener("hashchange", on);
    return () => window.removeEventListener("hashchange", on);
  }, []);
  return route;
}
