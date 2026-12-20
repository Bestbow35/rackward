// The Media page's list of requests (decision 0087): grouped by what each is waiting for, the ones that need a hand
// first, each group with what to do about it and where. Pure; MediaRequests.tsx draws it, mediaList.test.ts checks it.
import type { MediaAppDTO, MediaRequestDTO } from "./api";
import { at, inFlight, isStuck, type NodeId, type Tone } from "./mediaFlow";
import { isPlayer, nameIn, serverName } from "./mediaNames";

export type Show = "open" | "stuck" | "done" | "all";

export const shown: Record<Show, (r: MediaRequestDTO) => boolean> = {
  open: inFlight,
  stuck: (r) => inFlight(r) && isStuck(r),
  done: (r) => !inFlight(r),
  all: () => true,
};

/** A page of an app where a group is dealt with; path is inside the app ("" = its front page). */
export interface GroupLink {
  app: string;
  path: string;
  label: string;
}

export interface Group {
  id: string;
  title: string;
  hint: string;
  tone: Tone;
  items: MediaRequestDTO[];
  links: GroupLink[];
}

// {server} in a title or hint is the media server's name.
interface Kind {
  title: string;
  hint?: string;
  tone: Tone;
  /** Whose page deals with it: the Sonarr / Radarr apps of the items, the app they're at, or an app of this kind. */
  links?: ("manager" | "stage" | "seerr" | "player")[];
  path?: string;
  what?: string; // the page's name in the link: "Open Radarr's queue"
}

const QUEUE = { path: "/activity/queue", what: "queue" };

// In the order listed: what needs a hand first, and of that the items furthest along (least left to do).
const STUCK: Record<string, Kind> = {
  adding: {
    title: "In the library folder, but not in {server}",
    hint: "Scan the library in {server}, and check that it includes the folder the file is in.",
    tone: "bad",
    links: ["player"],
  },
  processing: { title: "Held up in FileFlows", hint: "See the file in FileFlows: it failed, or it's taking unusually long.", tone: "bad", links: ["stage"] },
  importing: {
    title: "Downloaded, but not moved to the library",
    hint: "Each says why. Import it by hand from the app's queue, or remove it there.",
    tone: "bad",
    links: ["manager"],
    ...QUEUE,
  },
  downloading: {
    title: "Download not finishing",
    hint: "Each says why, if its app knows; often nobody is sharing it. Remove it in the app's queue and choose to search again for another release.",
    tone: "bad",
    links: ["manager"],
    ...QUEUE,
  },
  sending: {
    title: "Never reached Sonarr or Radarr",
    hint: "Approved, but not added there. Check the Sonarr and Radarr settings in Seerr, then retry the request.",
    tone: "bad",
    links: ["seerr"],
    path: "/requests",
    what: "requests",
  },
  searching: {
    title: "Nothing found to download",
    hint: "No indexer has offered a release that fits the quality profile: of the movie, or of a show's missing episodes. Search by hand in the app, or choose a looser profile.",
    tone: "bad",
    links: ["manager"],
    path: "/wanted/missing",
    what: "missing list",
  },
};

// Not stuck yet, but the app says why it can't get on with them (r.held).
const HELD: Record<string, Kind> = {
  importing: {
    title: "Downloaded, but not moved yet",
    hint: "The app says why. It tries again by itself; if that doesn't help, import it by hand from its queue or remove it there.",
    tone: "warn",
    links: ["manager"],
    ...QUEUE,
  },
  downloading: { title: "Download held up", hint: "Each says why. It may pick up again; if not, remove it in the app's queue and search for another release.", tone: "warn", links: ["manager"], ...QUEUE },
};

const MOVING: Record<string, Kind> = {
  adding: { title: "Being added to {server}", tone: "info" },
  processing: { title: "In FileFlows", tone: "info" },
  importing: { title: "Being moved to the library", tone: "info", links: ["manager"], ...QUEUE },
  downloading: { title: "Downloading", tone: "info" },
  searching: { title: "Being searched for", tone: "info" },
  sending: { title: "On its way to Sonarr or Radarr", tone: "info" },
  unreleased: { title: "Not released yet", hint: "Sonarr and Radarr search for these by themselves once they're out.", tone: "quiet" },
  available: { title: "Ready to watch", tone: "ok" },
  declined: { title: "Declined", tone: "quiet" },
};

const PENDING: Kind = {
  title: "Waiting for your approval",
  hint: "Nothing happens until you approve or decline it in Seerr.",
  tone: "warn",
  links: ["seerr"],
  path: "/requests",
  what: "requests",
};

const time = (iso?: string) => (iso ? new Date(iso).getTime() : 0) || 0;
const byTitle = (a: MediaRequestDTO, b: MediaRequestDTO) => a.title.localeCompare(b.title, undefined, { numeric: true });

/** Groups the requests. Empty groups are left out. */
export function groupRequests(reqs: MediaRequestDTO[], apps: Pick<MediaAppDTO, "name" | "kind" | "url">[]): Group[] {
  const out: Group[] = [];
  const named = (s: string) => s.replaceAll("{server}", serverName(apps));
  const add = (id: string, k: Kind, items: MediaRequestDTO[], sort: (a: MediaRequestDTO, b: MediaRequestDTO) => number) => {
    if (items.length === 0) return;
    const names = new Set<string>();
    for (const l of k.links ?? []) {
      if (l === "manager") for (const r of items) r.manager && names.add(r.manager);
      else if (l === "stage") for (const r of items) r.stage_app && names.add(r.stage_app);
      else for (const a of apps) if (l === "player" ? isPlayer(a.kind) : a.kind === l) names.add(a.name);
    }
    const links = apps
      .filter((a) => names.has(a.name))
      .map((a) => ({ app: a.name, path: k.path ?? "", label: `${nameIn(apps, a.name)}${k.what ? ` ${k.what}` : ""}` }));
    out.push({ id, title: named(k.title), hint: named(k.hint ?? ""), tone: k.tone, items: [...items].sort(sort), links });
  };
  const longest = (a: MediaRequestDTO, b: MediaRequestDTO) => time(a.since) - time(b.since) || byTitle(a, b);
  const newest = (a: MediaRequestDTO, b: MediaRequestDTO) => time(b.requested_at) - time(a.requested_at) || byTitle(a, b);
  const latest = (a: MediaRequestDTO, b: MediaRequestDTO) => time(b.available_at) - time(a.available_at) || newest(a, b);

  add("pending", PENDING, reqs.filter((r) => r.stage === "pending" && !isStuck(r)), newest);
  // Held up by an app that's down: one thing to fix, whatever stage each is at.
  const blocked = reqs.filter((r) => r.blocked && inFlight(r));
  for (const name of [...new Set(blocked.map((r) => r.blocked!))].sort()) {
    const app = nameIn(apps, name);
    const items = blocked.filter((r) => r.blocked === name);
    add(`blocked:${name}`, { title: `Waiting for ${app}, which is down`, hint: "They carry on by themselves once it answers again.", tone: "bad" }, items, longest);
  }
  for (const [stage, k] of Object.entries(STUCK)) add(`stuck:${stage}`, k, reqs.filter((r) => r.stage === stage && r.stuck && !r.blocked), longest);
  const other = reqs.filter((r) => r.stuck && !r.blocked && inFlight(r) && !(r.stage in STUCK));
  add("stuck:other", { title: "Stuck", tone: "bad" }, other, longest);
  const held = (r: MediaRequestDTO) => !!r.held && !isStuck(r) && r.stage in HELD;
  for (const [stage, k] of Object.entries(HELD)) add(`held:${stage}`, k, reqs.filter((r) => r.stage === stage && held(r)), longest);
  for (const [stage, k] of Object.entries(MOVING)) {
    add(stage, k, reqs.filter((r) => r.stage === stage && !held(r) && (!isStuck(r) || !inFlight(r))), stage === "available" ? latest : newest);
  }
  return out;
}

/** The requests a view shows: the filter, the card they're at, and a search in the title. */
export function pick(reqs: MediaRequestDTO[], show: Show, node: NodeId | undefined, query: string, on?: ReadonlySet<NodeId>): MediaRequestDTO[] {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean);
  return reqs.filter((r) => {
    if (node ? !inFlight(r) || at(r, on) !== node : !shown[show](r)) return false;
    const t = `${r.title} ${r.year ?? ""}`.toLowerCase();
    return words.every((w) => t.includes(w));
  });
}

/** Rows a group shows before "Show all": one more than the limit is shown rather than hidden behind a button. */
export const ROWS = 6;
export const cut = (n: number) => (n > ROWS + 1 ? ROWS : n);
