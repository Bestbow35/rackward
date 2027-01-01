// Fixed reasons from internal/health and internal/backup. Keep the original data for
// thresholds, filters, troubleshooting and any wording the UI doesn't recognise.
import { sourceDiagnostic } from "./sourceDiagnostic";
import { language, t, tn } from "./i18n";

const relative = new Intl.RelativeTimeFormat(language);

const reported = new Map([
  ["health check starting", t("health check starting")],
  ["the app crashed", t("the app crashed")],
  ["one of its containers crashed", t("one of its containers crashed")],
  ["no node has room for it", t("no node has room for it")],
  ["down", t("down")],
  ["WAN down", t("WAN down")],
  ["gateway down", t("gateway down")],
  ["packet loss", t("packet loss")],
  ["high latency", t("high latency")],
  ["no address from the provider", t("no address from the provider")],
  ["no route to the internet", t("no route to the internet")],
  ["internet connection down", t("internet connection down")],
  ["internet connection disconnected", t("internet connection disconnected")],
  ["blocking is off", t("blocking is off")],
  ["blocking failed to start", t("blocking failed to start")],
  ["on battery", t("on battery")],
  ["output off", t("output off")],
  ["in bypass: no battery protection", t("in bypass: no battery protection")],
  ["overloaded", t("overloaded")],
  ["needs replacing", t("needs replacing")],
  ["self-test failed", t("self-test failed")],
  ["low", t("low")],
  ["no input power", t("no input power")],
  ["queue is stopped", t("queue is stopped")],
  ["offline", t("offline")],
  ["toner low", t("toner low")],
  ["toner empty", t("toner empty")],
  ["media empty", t("media empty")],
  ["media jam", t("media jam")],
  ["cover open", t("cover open")],
  ["door open", t("door open")],
  ["no backup has run yet", t("no backup has run yet")],
  ["last backup failed", t("last backup failed")],
  ["last parity check failed", t("last parity check failed")],
  ["expiry from Nginx Proxy Manager (the handshake failed)", t("expiry from Nginx Proxy Manager (the handshake failed)")],
  ["can't tell how full: the QEMU guest agent is off", t("can't tell how full: the QEMU guest agent is off")],
  ["can't tell how full: the QEMU guest agent isn't answering", t("can't tell how full: the QEMU guest agent isn't answering")],
  ["not active (unreachable or unmounted)", t("not active (unreachable or unmounted)")],
  ["mounted read-only: usually after a disk error", t("mounted read-only: usually after a disk error")],
  ["not running", t("not running")],
  ["rebuilding", t("rebuilding")],
  ["resilvering", t("resilvering")],
  ["SMART FAILED", t("SMART FAILED")],
  ["bad sectors over DSM's limit", t("bad sectors over DSM's limit")],
  ["endurance below DSM's limit", t("endurance below DSM's limit")],
  ["TrueNAS reports the pool unhealthy", t("TrueNAS reports the pool unhealthy")],
  ["at risk, says UniFi Drive", t("at risk, says UniFi Drive")],
  ["the drive reports a critical warning", t("the drive reports a critical warning")],
  ["new disk in a disabled slot: rebuild it", t("new disk in a disabled slot: rebuild it")],
  ["contents invalid (being rebuilt, or parity is invalid)", t("contents invalid (being rebuilt, or parity is invalid)")],
  ["wrong disk in this slot", t("wrong disk in this slot")],
  ["disabled: its contents are emulated from parity", t("disabled: its contents are emulated from parity")],
  ["missing and disabled: its contents are emulated from parity", t("missing and disabled: its contents are emulated from parity")],
  ["missing", t("missing")],
  ["array stopped", t("array stopped")],
  ["array state unknown", t("array state unknown")],
  ["array not started: new array", t("array not started: new array")],
  ["array not started: a disk is waiting to be rebuilt", t("array not started: a disk is waiting to be rebuilt")],
  ["array not started: a disk will be disabled", t("array not started: a disk will be disabled")],
  ["array not started: swapping a disabled disk", t("array not started: swapping a disabled disk")],
  ["array not started: invalid expansion", t("array not started: invalid expansion")],
  ["array not started: the parity disk isn't the biggest", t("array not started: the parity disk isn't the biggest")],
  ["array not started: too many missing disks", t("array not started: too many missing disks")],
  ["array not started: the new disk is too small", t("array not started: the new disk is too small")],
  ["array not started: no data disks", t("array not started: no data disks")],
]);

const driveAlerts = new Map([
  ["spare space used up", t("spare space used up")],
  ["too hot or too cold", t("too hot or too cold")],
  ["no longer reliable", t("no longer reliable")],
  ["read-only now", t("read-only now")],
  ["its backup power failed", t("its backup power failed")],
]);

const states = new Map([
  ["degraded", t("degraded")],
  ["failed", t("failed")],
  ["critical", t("critical")],
  ["warning", t("warning")],
  ["faulted", t("faulted")],
  ["unavail", t("unavail")],
  ["unavailable", t("unavailable")],
  ["offline", t("offline")],
  ["unhealthy", t("unhealthy")],
  ["unknown", t("unknown")],
  ["disconnected", t("disconnected")],
  ["not connected", t("not connected")],
  ["error", t("error")],
  ["stopped", t("stopped")],
]);

function collectorReason(text: string): string {
  const fixed = reported.get(text);
  if (fixed) return fixed;
  if (text.startsWith("the drive warns: ")) {
    const alerts = text.slice("the drive warns: ".length).split(", ");
    if (alerts.every((a) => driveAlerts.has(a))) return t("the drive warns: {alerts}", { alerts: alerts.map((a) => driveAlerts.get(a)).join(", ") });
  }

  const loss = /^packet loss (\d+) %$/.exec(text);
  if (loss) return t("packet loss {value} %", { value: loss[1]! });
  const progress = /^resilvering \((\d+)%\)$/.exec(text);
  if (progress) return t("resilvering ({value}%)", { value: progress[1]! });
  const latency = /^high latency \((\d+) ms\)$/.exec(text);
  if (latency) return t("high latency ({value} ms)", { value: latency[1]! });
  const charge = /^low \((\d+)%(?:, (\d+ (?:h \d{2} min|min|s)) left)?\)$/.exec(text);
  if (charge) return charge[2] ? t("low ({charge}%, {time} left)", { charge: charge[1]!, time: charge[2] }) : t("low ({charge}%)", { charge: charge[1]! });
  const runtime = /^on battery, (\d+ (?:h \d{2} min|min|s)) left$/.exec(text);
  if (runtime) return t("on battery, {time} left", { time: runtime[1]! });
  const temp = /^(-?\d+) °C, (critical|warning) at (-?\d+) °C$/.exec(text);
  if (temp) {
    const args = { temp: temp[1]!, limit: temp[3]! };
    return temp[2] === "critical" ? t("{temp} °C, critical at {limit} °C", args) : t("{temp} °C, warning at {limit} °C", args);
  }
  const hot = /^(-?\d+) °C, too hot for it$/.exec(text);
  if (hot) return t("{temp} °C, too hot for it", { temp: hot[1]! });
  const errors = /^(\d+) read \/ (\d+) write \/ (\d+) checksum errors$/.exec(text);
  if (errors) return t("{read} read / {write} write / {checksum} checksum errors", { read: errors[1]!, write: errors[2]!, checksum: errors[3]! });
  const last = /^last (scrub|resilver|parity check) found (\d+) errors$/.exec(text);
  if (last) {
    const n = Number(last[2]);
    if (last[1] === "scrub") return tn(n, "last scrub found {n} error", "last scrub found {n} errors");
    if (last[1] === "resilver") return tn(n, "last resilver found {n} error", "last resilver found {n} errors");
    return tn(n, "last parity check found {n} error", "last parity check found {n} errors");
  }
  const pair = /^(\d+) of (\d+) (ready|disks missing or failed)$/.exec(text);
  if (pair) {
    const args = { n: pair[1]!, total: pair[2]! };
    return pair[3] === "ready" ? t("{n} of {total} ready", args) : t("{n} of {total} disks missing or failed", args);
  }
  const count = /^(\d+) (.+)$/.exec(text);
  if (count) {
    const n = Number(count[1]);
    switch (count[2]) {
      case "failed drive(s)": return tn(n, "{n} failed drive", "{n} failed drives");
      case "read/write errors since the array started": return tn(n, "{n} read/write error since the array started", "{n} read/write errors since the array started");
      case "failed disk still in it":
      case "failed disks still in it": return tn(n, "{n} failed disk still in it", "{n} failed disks still in it");
      case "media error":
      case "media errors": return tn(n, "{n} media error", "{n} media errors");
      case "uncorrectable errors": return tn(n, "{n} uncorrectable error", "{n} uncorrectable errors");
      case "guests in no backup job": return tn(n, "{n} guest in no backup job", "{n} guests in no backup job");
      case "reallocated sectors": return tn(n, "{n} reallocated sector", "{n} reallocated sectors");
      case "pending sectors": return tn(n, "{n} pending sector", "{n} pending sectors");
    }
  }

  const state = /^(pool|storage pool|volume|the iLO says|the controller says|the array says|internet connection) (.+)$/.exec(text);
  if (state) {
    const status = states.get(state[2]!.toLowerCase());
    if (!status) return text;
    switch (state[1]) {
      case "pool": return t("pool {status}", { status });
      case "storage pool": return t("storage pool {status}", { status });
      case "volume": return t("volume {status}", { status });
      case "the iLO says": return t("the iLO says {status}", { status });
      case "the controller says": return t("the controller says {status}", { status });
      case "the array says": return t("the array says {status}", { status });
      case "internet connection": return t("internet connection {status}", { status });
    }
  }
  const pool = /^([A-Z]+) in pool (.+)$/.exec(text);
  if (pool) return t("{status} in pool {name}", { status: states.get(pool[1]!.toLowerCase()) ?? pool[1]!, name: pool[2]! });
  const supply = /^(.+) is low$/.exec(text);
  if (supply) return t("{supply} is low", { supply: supply[1]! });
  const refusal = /^can't tell how full: the QEMU guest agent in this VM doesn't say \((.+)\)$/.exec(text);
  if (refusal) return t("can't tell how full: the QEMU guest agent in this VM doesn't say ({error})", { error: refusal[1]! });
  const missed = /^in a backup job, but its last run \((\d{1,2} [A-Z][a-z]{2})\) made no copy$/.exec(text);
  if (missed) return t("in a backup job, but its last run ({date}) made no copy", { date: missed[1]! });
  if (text.startsWith("last backup failed: ")) return t("last backup failed: {error}", { error: sourceDiagnostic(text.slice("last backup failed: ".length)) });
  if (text.startsWith("no certificate read: ")) return t("no certificate read: {error}", { error: sourceDiagnostic(text.slice("no certificate read: ".length)) });
  if (text.startsWith("the certificate doesn't name ")) return t("the certificate doesn't name {host}", { host: text.slice("the certificate doesn't name ".length) });
  if (text.startsWith("blocking is off until ")) return t("blocking is off until {time}", { time: text.slice("blocking is off until ".length) });
  return text;
}

function reason(text: string): string {
  switch (text) {
    case "health check failing": return t("health check failing");
    case "a restart is needed to finish its updates": return t("a restart is needed to finish its updates");
    case "no successful backup on record": return t("no successful backup on record");
    case "newest copy failed verification": return t("newest copy failed verification");
    case "in a backup job, not backed up yet": return t("in a backup job, not backed up yet");
    case "in a backup job, but no copy on record": return t("in a backup job, but no copy on record");
    case "only snapshots on the same pool: they don't survive losing the pool":
      return t("only snapshots on the same pool: they don't survive losing the pool");
    case "in no backup job": return t("in no backup job");
    case "in no backup job: only copies made by hand": return t("in no backup job: only copies made by hand");
    case "full within a day": return t("full within a day");
  }

  const pct = /^(\d+(?:\.\d+)?)% (full|endurance left)$/.exec(text);
  if (pct) {
    const value = Number(pct[1]).toLocaleString(language);
    return pct[2] === "full" ? t("{value}% full", { value }) : t("{value}% endurance left", { value });
  }

  const full = /^full in about (\d+) (day|week|month)s?$/.exec(text);
  if (full) {
    const n = Number(full[1]);
    if (full[2] === "day") return tn(n, "full in about {n} day", "full in about {n} days");
    if (full[2] === "week") return tn(n, "full in about {n} week", "full in about {n} weeks");
    return tn(n, "full in about {n} month", "full in about {n} months");
  }
  const growth = /^(\d+(?:\.\d+)?) % more a day over the last (\d+) days$/.exec(text);
  if (growth) return tn(Number(growth[2]), "{rate} % more a day over the last {n} day", "{rate} % more a day over the last {n} days", {
    rate: Number(growth[1]).toLocaleString(language),
  });

  // Age is already rounded by the server, in whole days, hours or minutes.
  const age = /^(last scrub|last good backup|certificate expired|key expired|certificate expires in|key expires in) (\d+) (days|h|min)( ago)?$/.exec(text);
  if (age && age[1]!.endsWith(" in") !== Boolean(age[4])) {
    const unit = age[3] === "days" ? "day" : age[3] === "h" ? "hour" : "minute";
    const when = relative.format(Number(age[2]) * (age[4] ? -1 : 1), unit);
    switch (age[1]) {
      case "last scrub": return t("last scrub {when}", { when });
      case "last good backup": return t("last good backup {when}", { when });
      case "certificate expired": return t("certificate expired {when}", { when });
      case "key expired": return t("key expired {when}", { when });
      case "certificate expires in": return t("certificate expires {when}", { when });
      case "key expires in": return t("key expires {when}", { when });
    }
  }
  return collectorReason(text);
}

/** Health summaries join several reasons. Home capitalises the first one. */
export function healthText(summary: string): string {
  if (!summary || language === "en") return summary;
  return summary.split("; ").map((part) => {
    const lower = part.charAt(0).toLowerCase() + part.slice(1);
    if (lower !== part) {
      const exact = collectorReason(part);
      if (exact !== part) return exact;
    }
    const translated = reason(lower);
    if (translated === lower) return part;
    return lower === part ? translated : translated.charAt(0).toLocaleUpperCase(language) + translated.slice(1);
  }).join("; ");
}
