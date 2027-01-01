// Check-in links (decision 0157): intervals in words, and the line a script gets.
import { tr, tn } from "./i18n";
import type { CheckIn } from "./api";

export const UNITS = [
  { min: 1, many: tr("minutes") },
  { min: 60, many: tr("hours") },
  { min: 1440, many: tr("days") },
] as const;

/** Minutes as a number and the largest unit that fits: 1440 → 1 day. */
export function split(minutes: number): { n: number; unit: number } {
  const u = [...UNITS].reverse().find((x) => minutes >= x.min && minutes % x.min === 0) ?? UNITS[0];
  return { n: minutes / u.min, unit: u.min };
}

export function span(minutes: number): string {
  const { n, unit } = split(minutes);
  if (unit === 1440) return tn(n, "{n} day", "{n} days");
  if (unit === 60) return tn(n, "{n} hour", "{n} hours");
  return tn(n, "{n} minute", "{n} minutes");
}

export function every(minutes: number): string {
  const { n, unit } = split(minutes);
  if (unit === 1440) return tn(n, "every day", "every {n} days");
  if (unit === 60) return tn(n, "every hour", "every {n} hours");
  return tn(n, "every minute", "every {n} minutes");
}

/** A fair allowance for a new one: a job's length varies, and it may start a bit later. */
export function fairLate(everyMin: number): number {
  if (everyMin >= 7 * 1440) return 1440;
  if (everyMin >= 1440) return 180;
  return Math.max(5, Math.round(everyMin / 2));
}

const curl = "curl -fsS -m 10 --retry 5 --retry-connrefused";

export const HOW = [
  {
    id: "script",
    label: tr("In a script"),
    note: tr("Right after the backup command: $? is how that one ended, 0 when all went well."),
    code: (link: string) => `restic backup /srv        # your own backup command\n${curl} "${link}/$?"`,
  },
  {
    id: "cron",
    label: tr("In cron"),
    note: tr("Behind the command that is there already, on the same line."),
    code: (link: string) => `0 2 * * * /usr/local/bin/backup.sh; ${curl} "${link}/$?" >/dev/null`,
  },
  {
    id: "systemd",
    label: tr("In a systemd service"),
    note: tr("In the [Service] part. systemd runs it after the backup, however that ended. Then: sudo systemctl daemon-reload"),
    code: (link: string) => `ExecStopPost=/bin/sh -c '${curl} "${link}/$EXIT_STATUS"'`,
  },
  {
    id: "windows",
    label: tr("On Windows"),
    note: tr("In a PowerShell script, right after the backup program."),
    code: (link: string) => `Invoke-RestMethod "${link}/$LASTEXITCODE"`,
  },
] as const;

export const stateText: Record<CheckIn["state"], string> = { ok: tr("OK"), waiting: tr("Waiting"), failed: tr("Failed"), late: tr("No call") };
export const stateLevel: Record<CheckIn["state"], "ok" | "warning" | "danger"> = { ok: "ok", waiting: "warning", failed: "danger", late: "danger" };
