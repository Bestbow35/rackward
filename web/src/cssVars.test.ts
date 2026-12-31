// @ts-expect-error no Node types here; Vitest empties a CSS import, also with ?raw
import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";

const files = import.meta.glob<string>(["./**/*.{ts,tsx}", "!./**/*.test.*"], { query: "?raw", import: "default", eager: true });

describe("CSS variables", () => {
  it("are all defined: an unknown one without a fallback draws nothing", () => {
    const css: string = readFileSync("src/styles.css", "utf8");
    const code = Object.values(files).join("\n");
    // Set by a rule, or by name from the code: ["--x" as string]: v, or setProperty("--x", v).
    const defined = new Set([...css.matchAll(/(--[\w-]+)\s*:/g), ...code.matchAll(/["'`](--[\w-]+)/g)].map((m) => m[1]));
    const used = [...css.matchAll(/var\(\s*(--[\w-]+)\s*\)/g)].map((m) => m[1]!);
    expect(used.length).toBeGreaterThan(100);
    expect([...new Set(used.filter((v) => !defined.has(v)))]).toEqual([]);
  });
});
