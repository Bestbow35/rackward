// Diagnostics from internal/collector. Match the fixed wording, never translate
// a host name, API identifier or unrecognised error supplied by the device.
import { t, tc, tn } from "./i18n";

type Detail = (text: string) => string;

// DSM numbers are not HTTP statuses. Keep the actual reason even if a future
// version returns a different message with the same number.
function dsmReason(text: string): string {
  switch (text) {
    case "wrong username or password": return t("wrong username or password");
    case "the account is disabled": return t("the account is disabled");
    case "the account isn't allowed to sign in": return t("the account isn't allowed to sign in");
    case "the account uses 2-step verification: turn it off for this user (setup guide §6b)":
      return t("the account uses 2-step verification: turn it off for this user (setup guide §6b)");
    case "2-step verification failed: turn it off for this user (setup guide §6b)":
      return t("2-step verification failed: turn it off for this user (setup guide §6b)");
    case "2-step verification is enforced for this user: exempt it (setup guide §6b)":
      return t("2-step verification is enforced for this user: exempt it (setup guide §6b)");
    case "the NAS blocked this address (Control Panel › Security › Protection)":
      return t("the NAS blocked this address (Control Panel › Security › Protection)");
    case "the password has expired": return t("the password has expired");
    case "the password must be changed": return t("the password must be changed");
    case "the account is locked": return t("the account is locked");
    case "refused": return t("refused");
    case "API not on this NAS": return t("API not on this NAS");
    case "method or version not supported": return t("method or version not supported");
    case "this user isn't allowed to read it": return t("this user isn't allowed to read it");
    case "session expired": return t("session expired");
    case "the NAS refuses this address": return t("the NAS refuses this address");
    case "see Synology's API error codes": return t("see Synology's API error codes");
    default: return text;
  }
}

function diagnostic(text: string, detail: Detail): string | undefined {
  const fixed = tc("collector", text);
  if (fixed !== text) return fixed;
  if (text === "no servers: give Rackward's user the Read level on them in Komodo")
    return t("no servers: give Rackward's user the Read level on them in Komodo");

  const tag = /^no check in this project has the tag "(.+)"$/.exec(text);
  if (tag) return t("no check in this project has the tag “{tag}”", { tag: tag[1]! });

  const login = /^synology login: (.+) \(DSM error (\d+)\)$/.exec(text);
  if (login) return t("synology login: {reason} (DSM error {code})", { reason: dsmReason(login[1]!), code: login[2]! });

  const badReply = /^synology login: not a DSM answer: (.+)$/.exec(text);
  if (badReply) return t("synology login: not a DSM answer: {error}", { error: detail(badReply[1]!) });

  const api = /^((?:synology: |synology login: |(?:network|system-network|packages|containers|vms|storage|shares|backup-tasks): )?SYNO\.[\w.]+): (.+)$/.exec(text);
  if (api) {
    const name = api[1]!;
    const error = api[2]!;
    const dsm = /^DSM error (\d+) \(([^()]+)\)(: disks, pools and volumes need the user in the administrators group \(setup guide §6b\))?$/.exec(error);
    if (dsm) {
      const message = t("{api}: DSM error {code} ({reason})", { api: name, code: dsm[1]!, reason: dsmReason(dsm[2]!) });
      return dsm[3] ? t("{message}: disks, pools and volumes need the user in the administrators group (setup guide §6b)", { message }) : message;
    }
    if (error === "not a DSM answer") return t("{api}: not a DSM answer", { api: name });
    return name + ": " + detail(error);
  }
  const synology = /^synology login: (.+)$/.exec(text);
  if (synology) return t("synology login: {error}", { error: detail(synology[1]!) });

  const drive = /^unifi drive login refused \(HTTP (\d{3})\): check the username and password\. The account must be a local one on the NAS itself \(not on your gateway\), with MFA off$/.exec(text);
  if (drive) return t("unifi drive login refused (HTTP {code}): check the username and password. The account must be a local one on the NAS itself (not on your gateway), with MFA off", { code: drive[1]! });

  const denied = /^not allowed \(((?:INFO|CONTAINERS|IMAGES|NETWORKS)=1)\)$/.exec(text);
  if (denied) return t("not allowed ({hint})", { hint: denied[1]! });

  const containers = /^(.+): Docker has (\d+) containers, but this login may see none of them$/.exec(text);
  if (containers) return tn(Number(containers[2]), "{name}: Docker has {n} container, but this login may see none of them",
    "{name}: Docker has {n} containers, but this login may see none of them", { name: containers[1]! });

  const portainer = /^portainer: environments: (.+) \(check the access token\)$/.exec(text);
  if (portainer) return t("portainer: environments: {error} (check the access token)", { error: detail(portainer[1]!) });
  const environment = /^environment (.+): down in Portainer$/.exec(text);
  if (environment) return t("environment {name}: down in Portainer", { name: environment[1]! });

  const servers = /^komodo: servers: (.+) \(check the API key and secret\)$/.exec(text);
  if (servers) return t("komodo: servers: {error} (check the API key and secret)", { error: detail(servers[1]!) });
  const komodo = /^server (.+): (Komodo can't reach it|its Docker doesn't answer Komodo)$/.exec(text);
  if (komodo) return komodo[2] === "Komodo can't reach it"
    ? t("server {name}: Komodo can't reach it", { name: komodo[1]! })
    : t("server {name}: its Docker doesn't answer Komodo", { name: komodo[1]! });

  const network = /^node (\S+): network not read$/.exec(text);
  if (network) return t("node {node}: network not read", { node: network[1]! });
  const guest = /^proxmox isn't reporting: (qemu|lxc)\/(\d+) on (\S+) has no name or state yet \(its services may be restarting\)$/.exec(text);
  if (guest) return t("proxmox isn't reporting: {guest} on {node} has no name or state yet (its services may be restarting)", { guest: guest[1] + "/" + guest[2], node: guest[3]! });
}

/** Only pass the underlying error to detail, which may call this function again. */
export function collectorText(text: string, detail: Detail): string {
  const match = diagnostic(text, detail);
  if (match !== undefined) return match;

  const nested = (error: string) => diagnostic(error, detail) ?? detail(error);
  const missing = /^(not read|guest config not read|backups not read|dataset sizes not read|apps not read|health not read): (.+)$/.exec(text);
  if (missing) {
    const part = /^((?:qemu|lxc)\/\d+|[\w.-]+\.json): (.+)$/.exec(missing[2]!);
    const error = part ? part[1] + ": " + nested(part[2]!) : nested(missing[2]!);
    switch (missing[1]) {
      case "guest config not read": return t("guest config not read: {error}", { error });
      case "backups not read": return t("backups not read: {error}", { error });
      case "dataset sizes not read": return t("dataset sizes not read: {error}", { error });
      case "apps not read": return t("apps not read: {error}", { error });
      case "health not read": return t("health not read: {error}", { error });
      default: return t("not read: {error}", { error });
    }
  }

  const part = /^(?:docker: )?(host info|containers|images \(digests\)|networks \(macvlan\/ipvlan addresses\)|image ports \(containers on the host's network\)): (.+)$/.exec(text);
  if (part) {
    const error = nested(part[2]!);
    const prefix = text.startsWith("docker: ") ? "docker: " : "";
    switch (part[1]) {
      case "host info": return prefix + t("host info: {error}", { error });
      case "containers": return prefix + t("containers: {error}", { error });
      case "images (digests)": return prefix + t("images (digests): {error}", { error });
      case "networks (macvlan/ipvlan addresses)": return prefix + t("networks (macvlan/ipvlan addresses): {error}", { error });
      default: return prefix + t("image ports (containers on the host's network): {error}", { error });
    }
  }
  const pihole = /^pihole: version: (.+)$/.exec(text);
  if (pihole) return t("pihole: version: {error}", { error: nested(pihole[1]!) });
  const openwrt = /^openwrt: (system|interfaces): (.+)$/.exec(text);
  if (openwrt) return openwrt[1] === "system"
    ? t("openwrt: system: {error}", { error: nested(openwrt[2]!) })
    : t("openwrt: interfaces: {error}", { error: nested(openwrt[2]!) });
  return text;
}
