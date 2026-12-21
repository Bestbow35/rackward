import { describe, expect, it } from "vitest";
import { takeFiles } from "./files";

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
