// Fixed reasons from internal/health and internal/backup. Keep the original data for
// thresholds, filters, troubleshooting and any wording the UI doesn't recognise.
import { language, t, tn } from "./i18n";

const relative = new Intl.RelativeTimeFormat(language);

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
  return text;
}

/** Health summaries join several reasons. Home capitalises the first one. */
export function healthText(summary: string): string {
  if (!summary || language === "en") return summary;
  return summary.split("; ").map((part) => {
    const lower = part.charAt(0).toLowerCase() + part.slice(1);
    const translated = reason(lower);
    if (translated === lower) return part;
    return lower === part ? translated : translated.charAt(0).toLocaleUpperCase(language) + translated.slice(1);
  }).join("; ");
}
