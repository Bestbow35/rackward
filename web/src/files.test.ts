import { afterEach, describe, expect, it, vi } from "vitest";
import { planDepth, takeFiles } from "./files";

describe("takeFiles", () => {
  it("returns the files and clears the input", () => {
    const f = new File(["a: 1"], "home.yaml");
    const input = { files: [f], value: "C:\\fakepath\\home.yaml" };
    expect(takeFiles(input)).toEqual([f]);
    expect(input.value).toBe("");
  });
  it("keeps the files after the input is cleared", () => {
    const list: File[] = [new File(["x"], "a.yaml"), new File(["y"], "b.yaml")];
    const input = {
      get files() {
        return this.value ? list : null; // a real input empties its list with its value
      },
      value: "b.yaml",
    };
    const got = takeFiles(input);
    expect(got.map((f) => f.name)).toEqual(["a.yaml", "b.yaml"]);
    expect(input.files).toBeNull();
  });
  it("handles no files", () => {
    const input = { files: null, value: "" };
    expect(takeFiles(input)).toEqual([]);
  });
});

describe("planDepth", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("keeps the picture's proportions at the floor's width", async () => {
    const close = vi.fn();
    vi.stubGlobal("createImageBitmap", async () => ({ width: 1600, height: 900, close }));
    expect(await planDepth(new Blob(), 15)).toBe(8.44);
    expect(close).toHaveBeenCalled();
  });
  it("fails for a file the browser can't read as a picture", async () => {
    vi.stubGlobal("createImageBitmap", () => Promise.reject(new Error("InvalidStateError")));
    await expect(planDepth(new Blob(), 15)).rejects.toThrow();
  });
});
