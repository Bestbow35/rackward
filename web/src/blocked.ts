// What CrowdSec blocks (decision 0211), in words. Pure.
import type { Blocked, BlockCount } from "./api";
import { quote, type FixStep } from "./fix";
import { language, tr, tn } from "./i18n";

const known: Record<string, string> = {
  "ssh-bf": tr("Guessing SSH passwords"),
  "ssh-slow-bf": tr("Guessing SSH passwords, slowly"),
  "ssh-bf_user-enum": tr("Trying SSH user names"),
  "ssh-slow-bf_user-enum": tr("Trying SSH user names, slowly"),
  "http-generic-bf": tr("Guessing a web login"),
  "http-bf-wordpress_bf": tr("Guessing a WordPress login"),
  "http-probing": tr("Looking for pages that don't exist"),
  "http-crawl-non_statics": tr("Crawling pages too fast"),
  "http-sensitive-files": tr("Looking for files with secrets"),
  "http-admin-interface-probing": tr("Looking for admin pages"),
  "http-bad-user-agent": tr("A known attack tool"),
  "http-path-traversal-probing": tr("Trying to read the server's files"),
  "http-sqli-probing": tr("Trying to get into a database"),
  "http-xss-probing": tr("Trying to plant a script"),
  "http-open-proxy": tr("Looking for an open proxy"),
};

/** A scenario in plain words, where we have some; else its own name without its author. */
export function why(scenario: string): string {
  if (!scenario) return tr("Blocked by hand");
  const s = scenario.replace(/^[\w.-]+\//, "");
  const cve = /cve-\d{4}-\d+/i.exec(s);
  return known[s] ?? (cve ? tr("Trying a known security hole ({cve})", { cve: cve[0].toUpperCase() }) : s);
}

/** A blocklist's name. */
export const listName = (x: BlockCount) => (x.scenario === "CAPI" ? tr("CrowdSec's community list") : x.scenario.replace(/^lists:/, ""));

export function what(x: Blocked): string {
  if (x.scope === "country") return tr("Country {code}", { code: x.value });
  if (x.scope === "as") return tr("Provider {number}", { number: (/^\d+$/.test(x.value) ? "AS" : "") + x.value });
  return x.value;
}

export const count = (n: number) => n.toLocaleString(language);

/** The command that lets it in again, and the one that keeps it from happening again. */
export function unblock(x: Pick<Blocked, "value">): string {
  return `cscli decisions delete --${x.value.includes("/") ? "range" : "ip"} ${quote(x.value)}`;
}
export function allow(x: Pick<Blocked, "value">): string {
  return `cscli allowlists create home --description 'My own addresses'\ncscli allowlists add home ${quote(x.value)}`;
}

/** How long from now: "3 h", "19 days". */
export function left(until: string, now = Date.now()): string {
  const min = Math.round((new Date(until).getTime() - now) / 60000);
  if (min <= 0) return tr("ending now");
  if (min < 60) return tr("{n} min", { n: min });
  if (min < 48 * 60) return tr("{n} h", { n: Math.round(min / 60) });
  return tn(Math.round(min / 1440), "{n} day", "{n} days");
}

/** What to do when CrowdSec blocks something of the user's own: on Exposure and under its alert. */
export function ownSteps(x: Pick<Blocked, "value">, on?: string): FixStep[] {
  return [
    { title: tr("Find out why"), text: tr("A wrong password saved in an app is the usual reason. If you can't explain it, look at the device first: it may be doing this by itself.") },
    { title: tr("Take the block away"), text: on ? tr("In the shell of {name}, where CrowdSec runs. In Docker, put docker exec crowdsec in front.", { name: on }) : tr("In the shell of the machine CrowdSec runs on. In Docker, put docker exec crowdsec in front."), code: unblock(x) },
    { title: tr("Keep it from happening again"), text: tr("CrowdSec never blocks what is on an allowlist. If the list exists already, only the second command is needed. Needs CrowdSec 1.6.8 or newer."), code: allow(x) },
  ];
}
