import { describe, expect, it } from "vitest";
import type { UpdateItem } from "./api";
import { updateSteps } from "./updateFix";

const row = (x: Partial<UpdateItem>): UpdateItem => ({ key: "k", kind: "app", name: "Sonarr", product: "sonarr", version: "4.0.19", latest: "4.0.20", status: "outdated", device_name: "sonarr", host_name: "pve-01", ...x });
const all = (x: Partial<UpdateItem>) => updateSteps(row(x)).map((s) => [s.title, s.text, s.code, s.warn].join("\n")).join("\n");
const ct = { host_os: "Proxmox VE", guest_kind: "lxc", guest_id: "105" } as const;

describe("updateSteps", () => {
  it("has the container's own number, a way back, and the helper script's command", () => {
    const s = all(ct);
    expect(s).toContain("pct snapshot 105 before-update");
    expect(s).toContain("pct enter 105\nupdate");
    expect(s).toContain("System → Updates");
    expect(s).toContain("pct delsnapshot 105 before-update");
  });
  it("uses qm for a VM, and no command without a plain number", () => {
    expect(all({ ...ct, guest_kind: "vm" })).toContain("qm snapshot 105");
    expect(all({ ...ct, guest_id: "1; rm" })).not.toMatch(/pct|rm/);
  });
  it("speaks of the place it runs in", () => {
    expect(all({ host_os: "TrueNAS", guest_kind: "app" })).toContain("In TrueNAS: Apps");
    expect(all({ host_os: "Unraid", guest_kind: "container" })).toContain("In Unraid: Docker");
    expect(all({ host_os: "Kubernetes", guest_kind: "container" })).not.toContain("docker compose");
    expect(all({ guest_kind: "container" })).toContain("docker compose pull");
  });
  const web = { kind: "container", name: "nginx", version: "nginx:1.29-alpine", latest: "1.31-alpine", image: "nginx:1.29-alpine", device_name: "demo-web-1", guest_kind: "container", guest_id: "demo-web-1", host_name: "docker-01" } as const;
  const compose = { by: "compose", dir: "/opt/demo", project: "demo", service: "web" } as const;
  it("goes to the compose folder and its service", () => {
    const s = all({ ...web, install: compose });
    expect(s).toContain("cd /opt/demo\ndocker compose pull web\ndocker compose up -d web");
    expect(s).toContain("replace nginx:1.29-alpine by:\nnginx:1.31-alpine");
    expect(all({ ...web, install: { ...compose, project: "other", files: ["/opt/demo/my file.yml"] } })).toContain("docker compose -f '/opt/demo/my file.yml' -p other pull web");
  });
  it("needs no change of the file for a newer image under the same tag", () => {
    const s = all({ ...web, latest: "1.29-alpine (newer image)", install: compose });
    expect(s).not.toContain("replace");
    expect(s).toContain("docker compose pull web");
  });
  it("sends a manager's stack to that manager", () => {
    const s = all({ ...web, install: { ...compose, dir: "/data/compose/3" } });
    expect(s).toContain("Portainer");
    expect(s).not.toContain("docker compose");
  });
  it("doesn't invent a compose file", () => {
    const s = all({ ...web, install: { by: "run" } });
    expect(s).toContain("docker pull nginx:1.31-alpine");
    expect(s).toContain("docker rename demo-web-1 demo-web-1-old");
    expect(s).not.toContain("docker compose");
  });
  it("names an app's image when it is set to one version", () => {
    expect(all({ ...web, kind: "app", product: "x", version: "1.29.0", latest: "1.31.0", install: compose })).toContain("Its image is set to nginx:1.29-alpine");
    expect(all({ ...web, kind: "app", product: "x", version: "1.29.0", latest: "1.31.0", image: "nginx:latest", install: compose })).not.toContain("set to");
  });
  const k3 = { ...web, host_os: "Kubernetes", device_name: "apps/web" } as const;
  const kube = { by: "kubectl", namespace: "apps", workload: "deployment/web", container: "nginx", k3s: true } as const;
  it("changes a workload in a cluster, by how it got there", () => {
    expect(all({ ...k3, install: kube })).toContain("kubectl set image -n apps deployment/web nginx=nginx:1.31-alpine");
    expect(all({ ...k3, latest: "latest (newer image)", image: "nginx:latest", install: kube })).toContain("kubectl rollout restart -n apps deployment/web");
    expect(all({ ...k3, install: { ...kube, by: "helm", release: "blog" } })).toContain("helm upgrade blog REPO/CHART -n apps -f values.yaml");
    for (const by of ["gitops", "k3s"] as const) expect(all({ ...k3, install: { ...kube, by } })).not.toMatch(/kubectl set|helm/);
    expect(all({ ...k3, install: { ...kube, by: "k3s" } })).toContain("https://get.k3s.io");
  });
  it("leaves the guessing out when a helper script made the container", () => {
    const s = all({ ...ct, install: { by: "script" } });
    expect(s).toContain("pct enter 105\nupdate");
    expect(s).not.toMatch(/Docker|another way/);
  });
  it("warns about a big step", () => {
    expect(all({ latest: "5.0.1" })).toContain("From 4 to 5 is a big step");
    expect(all({})).not.toContain("big step");
  });
  it("doesn't flash a container", () => {
    const w = { kind: "os", name: "OpenWrt", product: "openwrt", version: "24.10.2", latest: "25.12.7" } as const;
    expect(all({ ...w, ...ct })).toContain("Make a new container");
    expect(all(w)).toContain("Attended Sysupgrade");
  });
  it("knows the EdgeRouter", () => {
    expect(all({ kind: "os", name: "EdgeOS", product: "edgeos", version: "3.0.0", latest: "3.0.1" })).toContain("Upgrade System Image");
  });
  it("knows both QNAP systems", () => {
    for (const name of ["QTS", "QuTS hero", "QNAP QTS"]) expect(all({ kind: "os", name, product: undefined, version: "h5.2.10", latest: "h5.2.11" }), name).toContain("Live Update");
  });
  it("has something for every system, and nothing when all is well", () => {
    for (const product of ["routeros", "swos", "openwrt", "edgeos", "opnsense", "pfsense", "fritzos", "linksys", "proxmox-ve", "truenas", "dsm", "unraid", "unifi-os", undefined]) expect(updateSteps(row({ kind: "os", product })).length, product).toBeGreaterThan(0);
    expect(all({ kind: "os", name: "UniFi", product: undefined, device_name: "ap-01" })).toContain("UniFi Devices → ap-01");
    for (const name of ["UniFi firmware", "RouterBOOT", "other"]) expect(updateSteps(row({ kind: "firmware", name, product: undefined })).length, name).toBeGreaterThan(0);
    const protect = all({ name: "UniFi Protect", product: undefined, version: "", latest: "7.4.120", from: "device", device_name: "gw-01", host_name: undefined });
    expect(protect).toContain("In UniFi on gw-01");
    expect(protect).not.toContain("docker");
    expect(updateSteps(row({ status: "current" }))).toEqual([]);
    expect(updateSteps(row({ status: "unknown", latest: undefined, cves: [{ id: "CVE-1" }] })).length).toBeGreaterThan(0);
  });
});
