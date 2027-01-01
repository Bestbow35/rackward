import { renderToStaticMarkup } from "react-dom/server";
import { afterEach, expect, it, vi } from "vitest";

afterEach(() => vi.resetModules());

it("translates known exposure reasons without changing names, ports or unknown diagnostics", async () => {
  const { setCatalogForTest } = await import("./i18n");
  setCatalogForTest({
    "encrypted (HTTPS)": "verschlüsselt (HTTPS)",
    "port {port}: {service} should be reached through a VPN, not opened to the internet": "{service} auf Port {port}: VPN verwenden",
    "the Docker API": "Docker-API",
    "{name} has its own login": "Eigene Anmeldung: {name}",
  });
  const { exposureReason } = await import("./ExposurePage");
  expect(exposureReason("encrypted (HTTPS)")).toBe("verschlüsselt (HTTPS)");
  expect(exposureReason("port 2376: the Docker API should be reached through a VPN, not opened to the internet")).toBe("Docker-API auf Port 2376: VPN verwenden");
  expect(exposureReason("App {name} has its own login")).toBe("Eigene Anmeldung: App {name}");
  expect(exposureReason("App has its own login (custom)")).toBe("App has its own login (custom)");
});

it("translates wall jack traces while preserving the original labels and port numbers", async () => {
  const { setCatalogForTest } = await import("./i18n");
  setCatalogForTest({
    "Patch cord": "Cordon",
    blue: "bleu",
    "patch panel::back": "arrière",
    "nothing is plugged into {item}'s {side} port {port}": "Port {port} libre sur {item} ({side})",
  });
  const { TraceView } = await import("./FloorsPage");
  const html = renderToStaticMarkup(<TraceView trace={{
    jack_id: 1, jack: "A", port: 1, floor: "1",
    hops: [{ kind: "cord", color: "blue", text: "Patch cord (blue) Patch cord (blue)" }],
    problem: "nothing is plugged into Panel A's back port 3",
  }} />);
  expect(html).toContain("Cordon (bleu) Patch cord (blue)");
  expect(html).toContain("Port 3 libre sur Panel A (arrière)");
});
