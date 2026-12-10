import { describe, expect, it } from "vitest";
import { dropDraft, readDraft, sweepDrafts, writeDraft } from "./autosave";

/** A Storage in memory. */
function memory(): Storage {
  const m = new Map<string, string>();
  return {
    get length() {
      return m.size;
    },
    clear: () => m.clear(),
    getItem: (k) => m.get(k) ?? null,
    setItem: (k, v) => void m.set(k, String(v)),
    removeItem: (k) => void m.delete(k),
    key: (i) => [...m.keys()][i] ?? null,
  };
}

const day = 864e5;

describe("drafts", () => {
  it("keeps a draft and gives it back", () => {
    const s = memory();
    writeDraft("link-new", { name: "Router", url: "https://10.0.0.1" }, s, 1000);
    expect(readDraft("link-new", s, 2000)).toEqual({ name: "Router", url: "https://10.0.0.1" });
    expect(readDraft("bookmark-new", s, 2000)).toBeUndefined();
  });

  it("forgets one that's dropped", () => {
    const s = memory();
    writeDraft("k", 1, s);
    dropDraft("k", s);
    expect(readDraft("k", s)).toBeUndefined();
    expect(s.length).toBe(0);
  });

  it("forgets one older than two weeks", () => {
    const s = memory();
    writeDraft("old", "x", s, 0);
    expect(readDraft("old", s, 13 * day)).toBe("x");
    expect(readDraft("old", s, 15 * day)).toBeUndefined();
    expect(s.length).toBe(0);
  });

  it("removes what it can't read", () => {
    const s = memory();
    s.setItem("rackward.draft.bad", "{not json");
    s.setItem("rackward.draft.shape", JSON.stringify({ v: 1 }));
    expect(readDraft("bad", s)).toBeUndefined();
    expect(readDraft("shape", s)).toBeUndefined();
    expect(s.length).toBe(0);
  });

  it("sweeps only its own old drafts", () => {
    const s = memory();
    writeDraft("a", 1, s, 0);
    writeDraft("b", 2, s, 10 * day);
    s.setItem("rackward.theme", "dark");
    sweepDrafts(s, 20 * day);
    expect(readDraft("a", s, 20 * day)).toBeUndefined();
    expect(readDraft("b", s, 20 * day)).toBe(2);
    expect(s.getItem("rackward.theme")).toBe("dark");
  });

  it("does without storage", () => {
    expect(readDraft("k", undefined)).toBeUndefined();
    expect(() => writeDraft("k", 1, undefined)).not.toThrow();
    expect(() => sweepDrafts(undefined)).not.toThrow();
  });

  it("survives a full storage", () => {
    const s = memory();
    s.setItem = () => {
      throw new Error("QuotaExceededError");
    };
    expect(() => writeDraft("k", "x".repeat(10), s)).not.toThrow();
  });
});
