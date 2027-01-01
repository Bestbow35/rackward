// In the incident list only, recognize the stock titles in internal/alert/graph.go
// and engine.go. Never change the incident, its log entries or the message sent.
import { healthText } from "./healthText";
import { sourceDiagnostic } from "./sourceDiagnostic";
import type { IncidentDTO } from "./api";
import { language, t, tn } from "./i18n";

type Incident = Pick<IncidentDTO, "key" | "title" | "notice" | "warning" | "cause">;

function finding(title: string): string {
  const match = /^(.+?) (probably down|not answering|offline|unreachable|gone|on battery|output off|battery low|degraded|stuck|down|stopped)$/.exec(title);
  if (!match) return title;
  const name = match[1]!;
  switch (match[2]) {
    case "offline": return t("{name} offline", { name });
    case "unreachable": return t("{name} unreachable", { name });
    case "gone": return t("{name} gone", { name });
    case "not answering": return t("{name} not answering", { name });
    case "on battery": return t("{name} on battery", { name });
    case "output off": return t("{name} output off", { name });
    case "battery low": return t("{name} battery low", { name });
    case "degraded": return t("{name} degraded", { name });
    case "stuck": return t("{name} stuck", { name });
    case "stopped": return t("{name} stopped", { name });
    case "probably down": return t("{name} probably down", { name });
    case "down": return t("{name} down", { name });
    default: return title;
  }
}

const group = /^(.+): (\d+) (guests down|services down|requests stuck|health problems|problems)$/;

export function incidentTitle(i: Incident): string {
  if (language === "en") return i.title;
  if (i.notice || i.warning) return noticeText(i.key, i.title);
  const match = group.exec(i.title);
  if (!match) return finding(i.title);
  const name = match[1]!;
  const n = Number(match[2]);
  switch (match[3]) {
    case "guests down": return tn(n, "{name}: {n} guest down", "{name}: {n} guests down", { name });
    case "services down": return tn(n, "{name}: {n} service down", "{name}: {n} services down", { name });
    case "requests stuck": return tn(n, "{name}: {n} request stuck", "{name}: {n} requests stuck", { name });
    case "health problems": return tn(n, "{name}: {n} health problem", "{name}: {n} health problems", { name });
    default: return tn(n, "{name}: {n} problem", "{name}: {n} problems", { name });
  }
}

export function incidentCause(i: Incident): string | undefined {
  if (language === "en" || !i.cause || i.notice || i.warning) return i.cause;
  const match = group.exec(i.title);
  if (match) {
    // Don't split a name containing a comma, or a shortened list.
    const titles = i.cause.split(", ");
    if (titles.length === Number(match[2])) return titles.map(finding).join(", ");
  }
  if (i.key.startsWith("device:")) {
    if (i.cause.startsWith("reported stopped by ")) return t("reported stopped by {source}", { source: i.cause.slice("reported stopped by ".length) });
    if (i.cause.startsWith("reported offline by ")) return t("reported offline by {source}", { source: i.cause.slice("reported offline by ".length) });
  }
  if (i.cause === "the port is reported down") return t("the port is reported down");
  if (i.cause === "no source has seen it for a while") return t("no source has seen it for a while");
  return i.key.startsWith("health:") ? healthText(i.cause) : sourceDiagnostic(i.cause);
}

// LoginFailuresEvent, internal/logs/logins.go. The accounts, address and names
// remain the ones the server recorded. Other notices stay in their own words.
function loginTitle(title: string): string {
  const m = /^(\d+) failed logins from (\S+)(?: on (.+?))? in (\d+) minutes(?:, as (.+))?$/.exec(title);
  if (!m) return title;
  const n = Number(m[1]);
  const address = m[2]!;
  const devices = m[3]?.match(/^(\d+) devices \((.+)\)$/);
  const target = devices ? tn(Number(devices[1]), "{n} device ({names})", "{n} devices ({names})", { names: devices[2]! }) : m[3];
  const where = target ? t("{address} on {target}", { address, target }) : address;
  const period = tn(Number(m[4]), "{n} minute", "{n} minutes");
  const text = tn(n, "{n} failed login from {where} in {period}", "{n} failed logins from {where} in {period}", { where, period });
  return m[5] ? t("{text}, as {accounts}", { text, accounts: m[5] }) : text;
}

const methods = new Map([
  ["port forward", t("port forward")], ["UPnP mapping", t("UPnP mapping")], ["tunnel", t("tunnel")],
  ["VPN server", t("VPN server")], ["route", t("route")], ["proxied name", t("proxied name")],
]);

const tasks = new Map([
  ["backup job", t("backup job")], ["replication", t("replication")], ["cloud sync", t("cloud sync")],
  ["verify job", t("verify job")], ["sync job", t("sync job")], ["prune job", t("prune job")],
  ["garbage collection", t("garbage collection")], ["snapshot task", t("snapshot task")],
]);

// Notices carry a saved sentence. Recognize only the standard formats for
// the subject. In particular, keep any error text the backup tool supplied.
export function noticeText(key: string, text: string): string {
  if (language === "en") return text;
  if (key.startsWith("login:")) return loginTitle(text);
  if (key.startsWith("ip:")) {
    const conflict = /^IP conflict: (\S+) is used by (.+) and (.+)$/.exec(text);
    if (conflict) return t("IP conflict: {ip} is used by {first} and {last}", { ip: conflict[1]!, first: conflict[2]!, last: conflict[3]! });
    const virtual = /^IP conflict cleared: (\S+) is no longer shared \(it is a virtual IP\)$/.exec(text);
    if (virtual) return t("IP conflict cleared: {ip} is a virtual IP", { ip: virtual[1]! });
    const clear = /^IP conflict cleared: (\S+) is no longer shared( \(a device was removed\))?$/.exec(text);
    if (clear) return clear[2]
      ? t("IP conflict cleared: {ip} is no longer shared (a device was removed)", { ip: clear[1]! })
      : t("IP conflict cleared: {ip} is no longer shared", { ip: clear[1]! });
  }
  if (key.startsWith("backup-job:")) {
    const job = /^Backup failed: (backup job|replication|cloud sync|verify job|sync job|prune job|garbage collection|snapshot task) (.+?) on (.+)$/.exec(text);
    if (job) {
      // Proxmox reports a count here when several guests share a job (internal/collector/proxmox/backup.go).
      const details = job[3]!.replace(/ · (\d+) of (\d+) guests failed$/, (_, failed, total) =>
        " · " + tn(Number(failed), "{n} of {total} guests failed", "{n} of {total} guests failed", { total }),
      );
      return t("Backup failed: {task} {name} on {details}", { task: tasks.get(job[1]!) ?? job[1]!, name: job[2]!, details });
    }
    const copy = /^Backup failed: (.+) on (.+)$/.exec(text);
    if (copy) return t("Backup failed: {name} on {details}", { name: copy[1]!, details: copy[2]! });
  }
  if (key.startsWith("backup:") && text.startsWith("No recent backup: ")) return t("No recent backup: {details}", { details: text.slice("No recent backup: ".length) });
  if (key.startsWith("exposure:")) {
    const access = /^(Reachable from the internet|Open to your private network|No longer reachable from the internet|No longer open to your private network): (.+)$/.exec(text);
    if (!access) return text;
    const route = /^(.+) \((port forward|UPnP mapping|tunnel|VPN server|route|proxied name) on (.+)\)$/.exec(access[2]!);
    let details = access[2]!;
    if (route) {
      details = t("{name} ({method} on {source})", { name: route[1]!, method: methods.get(route[2]!) ?? route[2]!, source: route[3]! });
    }
    switch (access[1]) {
      case "Reachable from the internet": return t("Reachable from the internet: {details}", { details });
      case "Open to your private network": return t("Open to your private network: {details}", { details });
      case "No longer reachable from the internet": return t("No longer reachable from the internet: {details}", { details });
      case "No longer open to your private network": return t("No longer open to your private network: {details}", { details });
    }
  }
  return text;
}
