// The Media page's list of requests (decision 0087): grouped by what each is waiting for, the ones that need a hand
// first, each group with what to do about it and where. Pure; MediaRequests.tsx draws it, mediaList.test.ts checks it.
import { tr } from "./i18n";
import type { MediaAppDTO, MediaRequestDTO } from "./api";
import { at, inFlight, isStuck, type NodeId, type Tone } from "./mediaFlow";
import { isPlayer, isWhole, nameIn, serverName } from "./mediaNames";

export type Show = "open" | "stuck" | "done" | "all";

export const shown: Record<Show, (r: MediaRequestDTO) => boolean> = {
  open: inFlight,
  stuck: (r) => inFlight(r) && isStuck(r),
  done: (r) => r.stage === "available", // a declined one is only under All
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

// {server} in a title or hint is the media server's name, {asker} that of the app the requests were made in.
interface Kind {
  title: string;
  hint?: string;
  tone: Tone;
  /** Whose page deals with it: the Sonarr / Radarr apps of the items, the app they're at, the one they were made in, or the media servers. */
  links?: ("manager" | "stage" | "asker" | "player")[];
  path?: string; // for "asker", Seerr's: another one opens at its address
  what?: string; // the page's name in the link: "Open Radarr's queue"
  /** What it says instead when all of them are at an app that is asked and does the rest too (HolyArrs, decision 0153). */
  whole?: { title: string; hint?: string };
}

const QUEUE = { path: "/activity/queue", what: tr("queue") };

// In the order listed: what needs a hand first, and of that the items furthest along (least left to do).
const STUCK: Record<string, Kind> = {
  adding: {
    title: tr("In the library folder, but not in {server}"),
    hint: tr("Scan the library in {server}, and check that it includes the folder the file is in."),
    tone: "bad",
    links: ["player"],
  },
  processing: { title: tr("Held up in FileFlows"), hint: tr("See the file in FileFlows: it failed, or it's taking unusually long."), tone: "bad", links: ["stage"] },
  importing: {
    title: tr("Downloaded, but not moved to the library"),
    hint: tr("Each says why. Import it by hand from the app's queue, or remove it there."),
    tone: "bad",
    links: ["manager"],
    ...QUEUE,
    whole: { title: tr("Downloaded, but not moved to the library"), hint: tr("Each says why. Decide in {whole} what to do with it.") },
  },
  downloading: {
    title: tr("Download not finishing"),
    hint: tr("Each says why, if its app knows; often nobody is sharing it. Remove it in the app's queue and choose to search again for another release."),
    tone: "bad",
    links: ["manager"],
    ...QUEUE,
  },
  sending: {
    title: tr("Never reached Sonarr or Radarr"),
    hint: tr("Approved, but not added there. Check the Sonarr and Radarr settings in {asker}, then retry the request."),
    tone: "bad",
    links: ["asker"],
    path: "/requests",
    what: tr("requests"),
    whole: { title: tr("Approved, but not coming"), hint: tr("Each says why. Open it in {whole} to sort it out.") },
  },
  searching: {
    title: tr("Nothing found to download"),
    hint: tr("No indexer has offered a release that fits the quality profile: of the movie, or of a show's missing episodes. Search by hand in the app, or choose a looser profile."),
    whole: { title: tr("Nothing found to download"), hint: tr("Each says why. Search by hand in {whole}, or allow it to take other copies.") },
    tone: "bad",
    links: ["manager"],
    path: "/wanted/missing",
    what: tr("missing list"),
  },
};

// Not stuck yet, but the app says why it can't get on with them (r.held).
const HELD: Record<string, Kind> = {
  importing: {
    title: tr("Downloaded, but not moved yet"),
    hint: tr("The app says why. It tries again by itself; if that doesn't help, import it by hand from its queue or remove it there."),
    tone: "warn",
    links: ["manager"],
    ...QUEUE,
  },
  downloading: { title: tr("Download held up"), hint: tr("Each says why. It may pick up again; if not, remove it in the app's queue and search for another release."), tone: "warn", links: ["manager"], ...QUEUE },
};

const MOVING: Record<string, Kind> = {
  adding: { title: tr("Being added to {server}"), tone: "info" },
  processing: { title: tr("In FileFlows"), tone: "info" },
  importing: { title: tr("Being moved to the library"), tone: "info", links: ["manager"], ...QUEUE },
  downloading: { title: tr("Downloading"), tone: "info" },
  searching: { title: tr("Being searched for"), tone: "info" },
  sending: { title: tr("On its way to Sonarr or Radarr"), tone: "info", whole: { title: tr("Being added to the library") } },
  airing: { title: tr("Up to date, more episodes to come"), hint: tr("Everything that has aired is in {server}. The rest follows by itself."), tone: "quiet" },
  unreleased: { title: tr("Not released yet"), hint: tr("Sonarr and Radarr search for these by themselves once they're out."), tone: "quiet", whole: { title: tr("Not released yet"), hint: tr("{whole} searches for these by itself once they're out.") } },
  available: { title: tr("Ready to watch"), tone: "ok" },
  declined: { title: tr("Declined"), tone: "quiet" },
};

// Nothing passes these on by itself (r.waits, decision 0127).
const WAITS: Kind = {
  title: tr("Approved, waiting to be added"),
  hint: tr("Each says why. They carry on by themselves once Radarr, Sonarr or the library has them."),
  tone: "warn",
  links: ["asker"],
  whole: { title: tr("Approved, but not looked for"), hint: tr("Turn on Keep up to date for them in {whole}, and it searches by itself.") },
};

const PENDING: Kind = {
  title: tr("Waiting for your approval"),
  hint: tr("Nothing happens until you approve or decline it in {asker}."),
  tone: "warn",
  links: ["asker"],
  path: "/requests",
  what: tr("requests"),
};

const time = (iso?: string) => (iso ? new Date(iso).getTime() : 0) || 0;
const byTitle = (a: MediaRequestDTO, b: MediaRequestDTO) => a.title.localeCompare(b.title, undefined, { numeric: true });

/** Groups the requests. Empty groups are left out. */
export function groupRequests(reqs: MediaRequestDTO[], apps: Pick<MediaAppDTO, "name" | "kind" | "url">[]): Group[] {
  const out: Group[] = [];
  const named = (s: string) => s.replaceAll("{server}", serverName(apps));
  const add = (id: string, k: Kind, items: MediaRequestDTO[], sort: (a: MediaRequestDTO, b: MediaRequestDTO) => number) => {
    if (items.length === 0) return;
    const asked = [...new Set(items.filter((r) => !r.monitored).map((r) => r.app))];
    const at = [...new Set(items.map((r) => r.app))];
    const whole = k.whole && at.every((n) => apps.some((a) => a.name === n && isWhole(a.kind))) ? k.whole : undefined;
    const say = whole ?? k;
    const said = (s: string) => named(s).replaceAll("{asker}", asked.map((a) => nameIn(apps, a)).join(tr(" and "))).replaceAll("{whole}", at.map((a) => nameIn(apps, a)).join(tr(" and ")));
    const names = new Set<string>();
    for (const l of k.links ?? []) {
      if (l === "manager") for (const r of items) r.manager && names.add(r.manager);
      else if (l === "stage") for (const r of items) r.stage_app && names.add(r.stage_app);
      else if (l === "asker") for (const a of asked) names.add(a);
      else for (const a of apps) if (isPlayer(a.kind)) names.add(a.name);
    }
    const links = apps
      .filter((a) => names.has(a.name))
      // The pages are those of Seerr, Radarr and Sonarr: another app opens at its front.
      .map((a) => ({ app: a.name, path: isWhole(a.kind) || (k.links?.includes("asker") && a.kind !== "seerr") ? "" : (k.path ?? ""), label: `${nameIn(apps, a.name)}${k.what && !(isWhole(a.kind) && !k.links?.includes("asker")) ? ` ${k.what}` : ""}` }));
    out.push({ id, title: said(say.title), hint: said(say.hint ?? ""), tone: k.tone, items: [...items].sort(sort), links });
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
    add(`blocked:${name}`, { title: tr("Waiting for {app}, which is down", { app }), hint: tr("They carry on by themselves once it answers again."), tone: "bad" }, items, longest);
  }
  for (const [stage, k] of Object.entries(STUCK)) add(`stuck:${stage}`, k, reqs.filter((r) => r.stage === stage && r.stuck && !r.blocked), longest);
  const other = reqs.filter((r) => r.stuck && !r.blocked && inFlight(r) && !(r.stage in STUCK));
  add("stuck:other", { title: tr("Stuck"), tone: "bad" }, other, longest);
  const held = (r: MediaRequestDTO) => !!r.held && !isStuck(r) && r.stage in HELD;
  for (const [stage, k] of Object.entries(HELD)) add(`held:${stage}`, k, reqs.filter((r) => r.stage === stage && held(r)), longest);
  const waits = (r: MediaRequestDTO) => !!r.waits && !isStuck(r) && inFlight(r);
  add("waits", WAITS, reqs.filter(waits), newest);
  // Still airing, with every aired episode in: the server calls it unreleased, for the rest of it is.
  const where = (r: MediaRequestDTO) => (r.stage === "unreleased" && r.detail?.startsWith("up to date") ? "airing" : r.stage);
  for (const [stage, k] of Object.entries(MOVING)) {
    add(stage, k, reqs.filter((r) => where(r) === stage && !held(r) && !waits(r) && (!isStuck(r) || !inFlight(r))), stage === "available" ? latest : newest);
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
