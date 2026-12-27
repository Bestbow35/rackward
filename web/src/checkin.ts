// Check-in links (decision 0157): intervals in words, and the line a script gets.
import type { CheckIn } from "./api";

export const UNITS = [
  { min: 1, one: "minute", many: "minutes" },
  { min: 60, one: "hour", many: "hours" },
  { min: 1440, one: "day", many: "days" },
] as const;

/** Minutes as a number and the largest unit that fits: 1440 → 1 day. */
export function split(minutes: number): { n: number; unit: number } {
  const u = [...UNITS].reverse().find((x) => minutes >= x.min && minutes % x.min === 0) ?? UNITS[0];
  return { n: minutes / u.min, unit: u.min };
}

export function span(minutes: number): string {
  const { n, unit } = split(minutes);
  const u = UNITS.find((x) => x.min === unit) ?? UNITS[0];
  return `${n} ${n === 1 ? u.one : u.many}`;
}

export function every(minutes: number): string {
  const s = span(minutes);
  return "every " + (s.startsWith("1 ") ? s.slice(2) : s);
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
    label: "In a script",
    note: "Right after the backup command: $? is how that one ended, 0 when all went well.",
    code: (link: string) => `restic backup /srv        # your own backup command\n${curl} "${link}/$?"`,
  },
  {
    id: "cron",
    label: "In cron",
    note: "Behind the command that is there already, on the same line.",
    code: (link: string) => `0 2 * * * /usr/local/bin/backup.sh; ${curl} "${link}/$?" >/dev/null`,
  },
  {
    id: "systemd",
    label: "In a systemd service",
    note: "In the [Service] part. systemd runs it after the backup, however that ended. Then: sudo systemctl daemon-reload",
    code: (link: string) => `ExecStopPost=/bin/sh -c '${curl} "${link}/$EXIT_STATUS"'`,
  },
  {
    id: "windows",
    label: "On Windows",
    note: "In a PowerShell script, right after the backup program.",
    code: (link: string) => `Invoke-RestMethod "${link}/$LASTEXITCODE"`,
  },
] as const;

export const stateText: Record<CheckIn["state"], string> = { ok: "OK", waiting: "Waiting", failed: "Failed", late: "No call" };
export const stateLevel: Record<CheckIn["state"], "ok" | "warning" | "danger"> = { ok: "ok", waiting: "warning", failed: "danger", late: "danger" };
