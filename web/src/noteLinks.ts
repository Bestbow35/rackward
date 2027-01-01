// Turning a note's [[links]] into what the page shows (M29, decision 0057): a
// link to what exists, a note that isn't written yet (click to write it), or
// something that's gone. The picker for typing a link lives in NoteLinkPicker.tsx.
import { tr } from "./i18n";
import type { LinkTargets } from "./api";
import { lowerTitle, type LinkResolver, type WikiLink } from "./markdown";
import { href } from "./route";

/** Where to send a link before the targets have loaded: the kinds with an address. */
function plain(l: WikiLink): ReturnType<LinkResolver> {
  const text = l.label || l.target;
  switch (l.kind) {
    case "note":
      return { text, href: href({ page: "notes", id: Number(l.target) }), state: "ok" };
    case "device":
      return { text, href: href({ page: "device", id: l.target }), state: "ok" };
    case "service":
      return { text, href: href({ page: "services", id: Number(l.target) }), state: "ok" };
  }
  return { text, state: "ok" };
}

export function makeResolver(t: LinkTargets | null): LinkResolver {
  if (!t) return plain;
  const notes = new Map(t.notes.map((n) => [n.id, n]));
  const byTitle = new Map<string, number>(); // the oldest note of a title: a title link goes to the first
  for (const n of t.notes) {
    const k = lowerTitle(n.title);
    const have = byTitle.get(k);
    if (have === undefined || n.id < have) byTitle.set(k, n.id);
  }
  const devices = new Map(t.devices.map((d) => [d.id, d]));
  const services = new Map(t.services.map((s) => [s.id, s]));
  return (l) => {
    switch (l.kind) {
      case "note": {
        const n = notes.get(Number(l.target));
        if (!n) return { text: l.label || tr("note {id}", { id: l.target }), state: "missing", hint: tr("This note was deleted.") };
        return { text: l.label || n.title, href: href({ page: "notes", id: n.id }), state: "ok", hint: n.title };
      }
      case "title": {
        const id = byTitle.get(lowerTitle(l.target));
        if (id === undefined)
          return {
            text: l.label || l.target,
            href: href({ page: "notes", subject: "", title: l.target }),
            state: "missing",
            hint: tr("No note called “{title}” yet: click to write it.", { title: l.target }),
          };
        return { text: l.label || l.target, href: href({ page: "notes", id }), state: "ok", hint: notes.get(id)?.title };
      }
      case "device": {
        const d = devices.get(l.target);
        if (!d || !d.present)
          return { text: l.label || d?.name || tr("a device"), state: "gone", hint: tr("This device is no longer in the inventory.") };
        return { text: l.label || d.name, href: href({ page: "device", id: d.id }), state: "ok", hint: d.name };
      }
      case "service": {
        const s = services.get(Number(l.target));
        if (!s) return { text: l.label || tr("a service"), state: "gone", hint: tr("This service is no longer found.") };
        const name = s.device_name ? `${s.device_name} · ${s.name}` : s.name;
        return { text: l.label || name, href: href({ page: "services", id: s.id }), state: "ok", hint: name };
      }
    }
  };
}

/** A name that can sit in [[…|label]]: no brackets or bars to end it early. */
const linkSafe = (s: string) => s.replace(/\[/g, "(").replace(/\]/g, ")").replace(/\|/g, "-");

/** What the picker offers, best matches first, at most `limit`. */
export interface PickItem {
  key: string;
  group: "Notes" | "Devices" | "Services";
  label: string;
  detail: string;
  /** The text that goes between [[ and ]]. */
  link: string;
}

export function pickItems(t: LinkTargets | null, query: string, limit = 8): PickItem[] {
  if (!t) return [];
  const q = query.trim().toLowerCase();
  const match = (s: string) => (q === "" ? 1 : s.toLowerCase().startsWith(q) ? 2 : s.toLowerCase().includes(q) ? 1 : 0);
  const items: { score: number; item: PickItem }[] = [];
  for (const n of t.notes) {
    const score = match(n.title);
    if (score) items.push({ score, item: { key: `n${n.id}`, group: "Notes", label: n.title, detail: `${n.kind === "runbook" ? tr("Runbook") : tr("Note")}${n.about ? ` · ${n.about}` : ""}`, link: `note:${n.id}|${linkSafe(n.title)}` } });
  }
  for (const d of t.devices) {
    if (!d.present) continue;
    const score = match(d.name);
    if (score) items.push({ score, item: { key: `d${d.id}`, group: "Devices", label: d.name, detail: d.guest ? tr("guest") : d.kind, link: `device:${d.id}|${linkSafe(d.name)}` } });
  }
  for (const s of t.services) {
    const name = s.device_name ? `${s.device_name} · ${s.name}` : s.name;
    const score = match(name);
    if (score) items.push({ score, item: { key: `s${s.id}`, group: "Services", label: name, detail: tr("service"), link: `service:${s.id}|${linkSafe(name)}` } });
  }
  const order = { Notes: 0, Devices: 1, Services: 2 };
  items.sort((a, b) => b.score - a.score || order[a.item.group] - order[b.item.group] || a.item.label.localeCompare(b.item.label));
  return items.slice(0, limit).map((x) => x.item);
}

/** The picker's "[[" query at the caret, if the caret is inside an unfinished link. */
export function openLink(text: string, caret: number): { start: number; query: string } | null {
  const before = text.slice(0, caret);
  const m = /\[\[([^[\]\n|]*)$/.exec(before);
  if (!m || before[m.index - 1] === "\\") return null;
  return { start: m.index, query: m[1] ?? "" };
}
