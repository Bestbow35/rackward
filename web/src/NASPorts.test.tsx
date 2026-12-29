import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { api, type DeviceDTO } from "./api";
import { NASPortsButton, observedAddresses, portError } from "./NASPorts";
import { RoleProvider } from "./role";

const mac = "02:00:00:00:00:ab";
const second = "02:00:00:00:00:ac";
const nas = { id: "nas-01", kind: "nas", name: "Storage", source: "synology", serial: "TEST-01" } as const;

describe("NAS port matches", () => {
  it("only offers matching on a DSM NAS with a serial to an admin", () => {
    const draw = (role: "viewer" | "admin", device: Pick<DeviceDTO, "id" | "kind" | "source" | "serial" | "name"> = nas) =>
      renderToStaticMarkup(
        <RoleProvider session={{ mode: "password", authenticated: true, role }}>
          <NASPortsButton device={device} onChanged={() => {}} />
        </RoleProvider>,
      );
    expect(draw("admin")).toContain("Match LAN ports");
    expect(draw("viewer")).toBe("");
    expect(draw("admin", { ...nas, source: "manual" })).toBe("");
    expect(draw("admin", { ...nas, kind: "client" })).toBe("");
    expect(draw("admin", { ...nas, serial: "" })).toBe("");
  });

  it("offers current observed client MACs once, excluding guests and the NAS itself", () => {
    const client = { id: "client-01", name: "Client", observed: true, present: true, macs: [mac, second] } as DeviceDTO;
    const excluded = { ...client, macs: ["02:00:00:00:00:ad"] };
    const choices = observedAddresses([
      client, client, { ...excluded, id: nas.id }, { ...excluded, present: false }, { ...excluded, observed: false }, { ...excluded, guest_kind: "vm" },
    ], nas.id);
    expect([...choices.keys()]).toEqual([mac, second]);
  });

  it("accepts unknown LAN numbers, rejects duplicate assignments and invalid addresses", () => {
    expect(portError([{ mac, port: 0 }, { mac: second, port: 0 }])).toBe("");
    expect(portError([{ mac: "0200000000AB", port: 0 }, { mac: "0200.0000.00ac", port: 2 }])).toBe("");
    expect(portError([{ mac, port: 1 }, { mac: second, port: 1 }])).toBeTruthy();
    expect(portError([{ mac, port: 0 }, { mac: mac.toUpperCase().replaceAll(":", "-"), port: 2 }])).toBeTruthy();
    for (const bad of ["", "aa:bb", "01:80:c2:00:00:0e", "00:00:00:00:00:00"]) expect(portError([{ mac: bad, port: 1 }])).toBeTruthy();
  });

  it("saves the serial and matches, and removes all with an empty list", async () => {
    const sent = vi.fn(async () => new Response(null, { status: 204 }));
    vi.stubGlobal("fetch", sent);
    try {
      for (const ports of [[{ mac, port: 2 }], []]) {
        await api.setNASPorts(nas.id, nas.serial, ports);
        expect(sent).toHaveBeenLastCalledWith("/api/devices/nas-01/nas-ports", expect.objectContaining({
          method: "PUT", body: JSON.stringify({ serial: nas.serial, ports }),
        }));
      }
    } finally {
      vi.unstubAllGlobals();
    }
  });
});
