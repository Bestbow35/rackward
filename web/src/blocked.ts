// What CrowdSec blocks (decision 0211), in words. Pure.
import type { Blocked, BlockCount } from "./api";
import { quote } from "./fix";

const known: Record<string, string> = {
  "ssh-bf": "Guessing SSH passwords",
  "ssh-slow-bf": "Guessing SSH passwords, slowly",
  "ssh-bf_user-enum": "Trying SSH user names",
  "ssh-slow-bf_user-enum": "Trying SSH user names, slowly",
  "http-generic-bf": "Guessing a web login",
  "http-bf-wordpress_bf": "Guessing a WordPress login",
  "http-probing": "Looking for pages that don't exist",
  "http-crawl-non_statics": "Crawling pages too fast",
  "http-sensitive-files": "Looking for files with secrets",
  "http-admin-interface-probing": "Looking for admin pages",
  "http-bad-user-agent": "A known attack tool",
  "http-path-traversal-probing": "Trying to read the server's files",
  "http-sqli-probing": "Trying to get into a database",
  "http-xss-probing": "Trying to plant a script",
  "http-open-proxy": "Looking for an open proxy",
};

/** A scenario in plain words, where we have some; else its own name without its author. */
export function why(scenario: string): string {
  if (!scenario) return "Blocked by hand";
  const s = scenario.replace(/^[\w.-]+\//, "");
  const cve = /cve-\d{4}-\d+/i.exec(s);
  return known[s] ?? (cve ? `Trying a known security hole (${cve[0].toUpperCase()})` : s);
}

/** A blocklist's name. */
export const listName = (x: BlockCount) => (x.scenario === "CAPI" ? "CrowdSec's community list" : x.scenario.replace(/^lists:/, ""));

const scopes: Record<string, string> = { country: "Country ", as: "Provider " };
export const what = (x: Blocked) => (scopes[x.scope] ?? "") + (x.scope === "as" && /^\d+$/.test(x.value) ? "AS" : "") + x.value;

/** The command that lets it in again, and the one that keeps it from happening again. */
export function unblock(x: Blocked): string {
  return `cscli decisions delete --${x.scope === "range" ? "range" : "ip"} ${quote(x.value)}`;
}
export function allow(x: Blocked): string {
  return `cscli allowlists create home --description 'My own addresses'\ncscli allowlists add home ${quote(x.value)}`;
}

/** How long from now: "3 h", "19 days". */
export function left(until: string, now = Date.now()): string {
  const min = Math.round((new Date(until).getTime() - now) / 60000);
  if (min <= 0) return "ending now";
  if (min < 60) return `${min} min`;
  if (min < 48 * 60) return `${Math.round(min / 60)} h`;
  return `${Math.round(min / 1440)} days`;
}
