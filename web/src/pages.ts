// Every page of the app that can be listed: the sidebar, the Settings page and
// the start-page choice all read this. The server keeps the same two sets
// (internal/api/settings.go): the pages Rackward can open on, and the ones
// that can be pinned.
import type { IconName } from "./Icons";

export type NavPage =
  | "home" | "map" | "racks" | "cluster" | "floors" | "domains" | "ipam" | "exposure" | "models"
  | "services" | "health" | "backups" | "power" | "updates" | "configs" | "alerts" | "logs" | "media"
  | "notes" | "recovery" | "assets" | "labels" | "showcase"
  | "start" | "sources" | "account";

export type PageGroup = "Overview" | "Network" | "Monitoring" | "Docs" | "Setup";

export interface PageInfo {
  page: NavPage;
  label: string;
  icon: IconName;
  group: PageGroup;
  about: string;
  /** Rackward can open on it. */
  start: boolean;
}

const page = (p: NavPage, label: string, icon: IconName, group: PageGroup, about: string, start = true): PageInfo => ({
  page: p, label, icon, group, about, start,
});

export const pages: PageInfo[] = [
  page("home", "Home", "home", "Overview", "Every web app in the lab, one click away."),
  page("map", "Map", "map", "Network", "The live topology: devices, cables, what's up."),
  page("racks", "Racks", "rack", "Network", "Your racks, what's mounted where, and the patching."),
  page("cluster", "Cluster Graph", "services", "Network", "Logical Kubernetes & Knative service dependencies."),
  page("floors", "Floor plans", "floor", "Network", "Wall jacks, access points and Wi-Fi coverage."),
  page("domains", "Domains", "globe", "Network", "Every name, where it goes, and its certificate."),
  page("ipam", "IP addresses", "ip", "Network", "Subnets, free addresses and VLANs."),
  page("exposure", "Exposure", "shield", "Network", "What the internet can reach."),
  page("models", "Models", "models", "Network", "Which hardware model each faceplate is drawn from."),
  page("services", "Services", "services", "Monitoring", "Uptime checks for every service found."),
  page("health", "Health", "health", "Monitoring", "Disks, pools, storage and certificates."),
  page("backups", "Backups", "backup", "Monitoring", "What's protected, what isn't, and what failed."),
  page("power", "Power", "power", "Monitoring", "UPSes, power draw and what a power cut takes down."),
  page("updates", "Updates", "update", "Monitoring", "What's outdated, and every version change."),
  page("configs", "Configs", "config", "Monitoring", "Config history with side-by-side differences."),
  page("alerts", "Alerts", "alerts", "Monitoring", "What's wrong now, and where messages go."),
  page("logs", "Logs", "logs", "Monitoring", "Sign-ins, changes and events from everything."),
  page("media", "Media", "media", "Monitoring", "Requests through your media apps."),
  page("notes", "Notes", "book", "Docs", "Notes and runbooks about devices and services."),
  page("recovery", "Recovery plan", "lifebuoy", "Docs", "The document for when it all goes wrong."),
  page("assets", "Assets", "box", "Docs", "What you own, warranties and spares."),
  page("labels", "Labels", "tag", "Docs", "Printable labels for devices, cables and ports.", false),
  page("showcase", "Showcase", "share", "Docs", "Pictures of any tab to share, names and addresses replaced.", false),
  page("start", "Get started", "flag", "Setup", "The setup checklist.", false),
  page("sources", "Sources", "sources", "Setup", "Where Rackward reads your network from.", false),
  page("account", "Account", "user", "Setup", "Your username, password and recovery code.", false),
];

export const groups: PageGroup[] = ["Overview", "Network", "Monitoring", "Docs", "Setup"];

export function pageInfo(p: string): PageInfo | undefined {
  return pages.find((x) => x.page === p);
}

/** What the sidebar shows until someone chooses (decision 0049). */
export const defaultNav: NavPage[] = [
  "home", "map", "racks", "services", "backups", "power", "updates", "alerts", "logs", "media", "sources",
];

/** Always at the bottom of the sidebar (with a login), so never one of its tabs. */
export const fixedPage: NavPage = "account";
