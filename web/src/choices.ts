// What to be told about (decision 0122): the pure parts of the Alerts page's
// switches. The list itself comes from the server (internal/alert/topics.go).
import type { AlertChoices, AlertTopic } from "./api";
import { tc, tn, tr } from "./i18n";

export type Choice = { on: boolean; notify: string[]; remind_s: number };
export type Switches = Record<string, Choice>;
export type Quick = "essential" | "recommended" | "all" | "none";

export const QUICK: { id: Quick; label: string; about: string }[] = [
  { id: "essential", label: tc("quick choice", "Serious only"), about: tr("Something is down, or your data or safety is at risk") },
  { id: "recommended", label: tc("quick choice", "Recommended"), about: tr("Serious problems, and early signs of them") },
  { id: "all", label: tc("quick choice", "Everything"), about: tr("All news too. Expect many messages a day") },
  { id: "none", label: tc("quick choice", "Nothing"), about: tr("No messages, except from rules you made yourself") },
];

export const topicsOf = (c: AlertChoices): AlertTopic[] => c.categories.flatMap((x) => x.topics);

/** Rackward's own release notice asks GitHub, so a quick choice never switches it on. */
function wanted(t: AlertTopic, q: Quick): boolean {
  if (t.own) return q === "none" ? false : t.on;
  if (q === "all") return true;
  if (q === "none") return false;
  return t.level === "essential" || (q === "recommended" && t.level === "recommended");
}

/** What a quick choice changes; where messages go and the reminders stay as they are. */
export function quickSet(c: AlertChoices, q: Quick): Switches {
  return onlyChanged(c, (t) => ({ on: wanted(t, q), notify: t.notify, remind_s: t.remind_s }));
}

/** The quick choice that is in effect, if any. */
export function quickOf(c: AlertChoices): Quick | undefined {
  return QUICK.find((q) => topicsOf(c).every((t) => t.own || t.on === wanted(t, q.id)))?.id;
}

export function onlyChanged(c: AlertChoices, f: (t: AlertTopic) => Choice): Switches {
  const out: Switches = {};
  for (const t of topicsOf(c)) {
    const n = f(t);
    if (n.on !== t.on || n.notify.join() !== t.notify.join() || n.remind_s !== t.remind_s) out[t.id] = n;
  }
  return out;
}

export function apply(c: AlertChoices, set: Switches): AlertChoices {
  return { ...c, categories: c.categories.map((g) => ({ ...g, topics: g.topics.map((t) => (set[t.id] ? { ...t, ...set[t.id], new: false } : t)) })) };
}

/** The values the topics in set have now: what Undo puts back. */
export function before(c: AlertChoices, set: Switches): Switches {
  return Object.fromEntries(topicsOf(c).filter((t) => set[t.id]).map((t) => [t.id, { on: t.on, notify: t.notify, remind_s: t.remind_s }]));
}

/** Extra search terms by category, including technical names people may type. */
const ALSO: Record<string, string> = {
  services: tr("website web page port http ssh plex app"),
  guests: tr("vm virtual machine lxc container docker proxmox"),
  devices: tr("host computer phone camera printer switch router wifi wireless access point ap"),
  network: tr("wan lan isp internet cable ethernet dhcp pihole adguard speed"),
  storage: tr("hdd ssd nvme smart zfs raid space full drive nas"),
  backups: tr("snapshot replication pbs restore copy"),
  power: tr("electricity outage ups battery temperature heat fan psu idrac ilo"),
  security: tr("hacker attack ssh password cve vulnerability port forward exposed"),
  media: tr("plex jellyfin emby tofa holyarrs sonarr radarr seerr download torrent movie show"),
  upkeep: tr("version upgrade release firmware config setting change warranty source error"),
};

/** Match “Wi-Fi” with “wifi” and “réseau” with “reseau”. */
const plain = (s: string) => s.toLowerCase().normalize("NFD").replace(/\p{M}/gu, "").replace(/(\w)[-‑](?=\w)/g, "$1");

/** Whether a topic matches what was typed: every word is somewhere in it or its group. */
export function matches(q: string, group: { id: string; label: string; help: string }, t: AlertTopic): boolean {
  const all = plain(`${t.label} ${t.help ?? ""} ${group.label} ${ALSO[group.id] ?? ""}`);
  return plain(q).split(/\s+/).filter(Boolean).every((w) => all.includes(w));
}

/** The topics to show for a search: matches in a topic's own words win over those in its group's. An early warning
 *  comes along with what it warns about. */
export function search(c: AlertChoices, q: string): AlertChoices["categories"] {
  const words = plain(q).split(/\s+/).filter(Boolean);
  if (words.length === 0) return c.categories;
  const direct = (t: AlertTopic) => words.every((w) => plain(`${t.label} ${t.help ?? ""}`).includes(w));
  const anyDirect = topicsOf(c).some(direct);
  return c.categories
    .map((g) => {
      const hit = new Set(g.topics.filter((t) => (anyDirect ? direct(t) : matches(q, g, t))).map((t) => t.id));
      return { ...g, topics: g.topics.filter((t) => hit.has(t.id) || (t.early_of && hit.has(t.early_of)) || g.topics.some((e) => e.early_of === t.id && hit.has(e.id))) };
    })
    .filter((g) => g.topics.length > 0);
}

export function often(t: AlertTopic, days: number): string {
  if (t.past === 0) return "";
  return tn(t.past, "Happened once in the last {days} days", "Happened {n} times in the last {days} days", { days });
}
