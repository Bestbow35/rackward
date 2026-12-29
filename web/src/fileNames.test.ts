import { expect, it } from "vitest";

// macOS and Windows ignore case in file names: there "./MediaFlow" (.tsx) finds mediaFlow.ts and the build fails.
// CI runs on Linux, where it works, so this checks the names themselves.
it("no two modules differ only in capitals", () => {
  const seen = new Map<string, string>();
  const clashes: string[] = [];
  for (const path of Object.keys(import.meta.glob("./**/*.{ts,tsx}"))) {
    const key = path.replace(/\.tsx?$/, "").toLowerCase();
    const other = seen.get(key);
    if (other) clashes.push(`${other} and ${path}`);
    seen.set(key, path);
  }
  expect(seen.size).toBeGreaterThan(0);
  expect(clashes).toEqual([]);
});
