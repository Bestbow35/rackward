import { describe, expect, it } from "vitest";
import { readShowing, SHOW_PATH, showPath } from "./showing";

const look = (q: string) => readShowing(SHOW_PATH, q)!;

describe("the showcase's frame", () => {
  it("is only what is opened at its own address", () => {
    expect(readShowing("/", "?names=kinds")).toBeNull();
    expect(look("")).toEqual({ real: false, header: "", dark: false, sidebar: true });
    expect(look("?names=kinds&addresses=1&theme=dark&sidebar=0&x=1")).toEqual({ real: false, header: "names=kinds&addresses=1", dark: true, sidebar: false });
  });
  it("reads everything through the server's scrubber", () => {
    const s = look("");
    expect(showPath(s, "GET", "/api/topology")).toBe("/api/showcase/data/topology");
    expect(showPath(s, "GET", "/api/devices/dev_1/ports")).toBe("/api/showcase/data/devices/dev_1/ports");
    expect(showPath(s, "GET", "/api/summary")).toBeNull(); // the server wouldn't answer it
  });
  it("writes nothing, with real names neither", () => {
    for (const s of [look(""), look("?real=1")]) {
      for (const m of ["POST", "PUT", "PATCH", "DELETE"]) expect(showPath(s, m, "/api/layout")).toBeNull();
      expect(showPath(s, "GET", "/api/stream")).toBeNull();
      expect(showPath(s, "GET", "/api/showcase")).toBeNull();
    }
  });
  it("reads the page itself only for the owner's own picture", () => {
    const s = look("?real=1");
    expect(showPath(s, "GET", "/api/topology")).toBe("/api/topology");
    expect(showPath(s, "GET", "/api/sources")).toBe("/api/showcase/data/sources");
  });
});
