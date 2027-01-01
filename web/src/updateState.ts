// Updating Rackward from the app (decision 0164): what the top of every page says about it.
import { t } from "./i18n";
import type { AboutReport } from "./api";

/** An update asked for on this page. The server restarts on the way, so the page remembers it. */
export interface Asked {
  to: string;
  at: number; // ms
}

/** The helper is given up on after 17 minutes; after this the page stops waiting too. */
export const GIVE_UP_MS = 20 * 60 * 1000;

const bare = (v?: string) => (v ?? "").replace(/^v/, "");

/** The update that is running: as the server says, or as asked for here while it can't answer. "" = none. */
export function updatingTo(a: Pick<AboutReport, "version" | "one_click">, asked: Asked | null, now: number): string {
  const o = a.one_click;
  if (o?.state === "running" && o.to) return o.to;
  if (!asked || now - asked.at > GIVE_UP_MS || bare(a.version) === bare(asked.to)) return "";
  if (o?.state === "failed" && bare(o.to) === bare(asked.to)) return "";
  return asked.to;
}

/** The update that didn't work, until this version or a newer one runs or a newer release is out. */
export function failedUpdate(a: Pick<AboutReport, "version" | "one_click" | "latest">): { to: string; reason: string } | null {
  const o = a.one_click;
  if (o?.state !== "failed" || !o.to) return null;
  if (a.latest?.version && bare(a.latest.version) !== bare(o.to)) return null;
  // The installer's own words for this one name files and builds; they're in the log.
  const reason = (o.reason ?? "").replace(/^the upgrade failed and was rolled back\b.*$/s, t("it didn't start, so the version before was put back"));
  return { to: o.to, reason: reason.replace(/\.$/, "") };
}
