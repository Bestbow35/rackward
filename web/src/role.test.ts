import { afterEach, describe, expect, it, vi } from "vitest";
import { api, setViewOnly, type Session, type User } from "./api";
import { cleanAddress, freeName, MONITORING, programs, tokenOwners, uptimeKumaFields } from "./connect";
import { pages } from "./pages";
import { canEdit, viewerMayOpen } from "./role";

const session = (role?: Session["role"]) => ({ mode: "password", authenticated: true, role }) as Session;
const user = (id: number, name: string, enabled = true) => ({ id, name, role: "viewer", enabled }) as User;

describe("view-only users", () => {
  it("only a viewer can't edit", () => {
    expect(canEdit(session("viewer"))).toBe(false);
    expect(canEdit(session("admin"))).toBe(true);
    expect(canEdit(session())).toBe(true); // no login
  });

  it("every page says whether it is for them, and the closed ones are these", () => {
    expect(pages.every((p) => typeof p.viewer === "boolean")).toBe(true);
    expect(
      pages
        .filter((p) => !p.viewer)
        .map((p) => p.page)
        .sort(),
    ).toEqual(["access", "configs", "labels", "logs", "notes", "recovery", "showcase", "sources", "start"]);
    expect(viewerMayOpen("device")).toBe(true);
    expect(viewerMayOpen("settings")).toBe(true);
    expect(viewerMayOpen("notes")).toBe(false);
  });

  describe("a write", () => {
    afterEach(() => (setViewOnly(false), vi.unstubAllGlobals()));
    it("is refused before it is sent, all but their own password and that Home is open", async () => {
      const sent = vi.fn((_url: string, _init?: RequestInit) => Promise.resolve(new Response(null, { status: 204 })));
      vi.stubGlobal("fetch", sent);
      setViewOnly(true);
      await expect(api.scan()).rejects.toThrow(/view-only access/);
      await expect(api.removeRack(1)).rejects.toThrow(/view-only access/);
      expect(sent).not.toHaveBeenCalled();
      await api.watchHome();
      expect(sent).toHaveBeenCalledTimes(1);
      setViewOnly(false);
      await api.scan().catch(() => undefined);
      expect(sent).toHaveBeenCalledTimes(2);
    });
  });
});

describe("connecting a program", () => {
  it("gives each token a free name", () => {
    expect(freeName("Homepage", [])).toBe("Homepage");
    expect(freeName("Homepage", ["Homepage", "Homepage 2"])).toBe("Homepage 3");
  });

  it("suggests the monitoring user, never one that is switched off", () => {
    const list = [user(1, "tablet"), user(2, MONITORING), user(3, "old", false)];
    expect(tokenOwners(list).map((u) => u?.name)).toEqual([MONITORING, "tablet"]);
    expect(tokenOwners([user(1, "tablet")]).map((u) => u?.name)).toEqual([undefined, "tablet"]); // it is made with the token
  });

  it("takes an address however it is typed", () => {
    expect(cleanAddress(" http://10.0.0.5:8080/#/map ")).toBe("http://10.0.0.5:8080");
    expect(cleanAddress("https://lab.example.com/")).toBe("https://lab.example.com");
    expect(cleanAddress("lab")).toBe("");
    expect(cleanAddress("ftp://lab.example.com")).toBe("");
  });

  it("never asks for more than reading", () => {
    for (const p of programs) expect(p.scopes.every((s) => s === "read" || s === "metrics")).toBe(true);
    const headers = uptimeKumaFields("http://10.0.0.5:8080", "rwt_x", "devices.down").find((f) => f.label === "Headers")!;
    expect(JSON.parse(headers.value)).toEqual({ Authorization: "Bearer rwt_x" });
  });
});
