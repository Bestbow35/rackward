// Every page of the app that can be listed: the sidebar, the Settings page and
// the start-page choice all read this. The server keeps the same two sets
// (internal/api/settings.go): the pages Rackward can open on, and the ones
// that can be pinned.
import type { IconName } from "./Icons";

export type NavPage =
  | "home" | "map" | "racks" | "cluster" | "floors" | "domains" | "ipam" | "exposure" | "models"
  | "services" | "health" | "backups" | "power" | "updates" | "configs" | "alerts" | "logs" | "media"
  | "notes" | "recovery" | "assets" | "labels" | "showcase"
  | "start" | "sources" | "access" | "account";

export type PageGroup = "Overview" | "Network" | "Monitoring" | "Docs" | "Setup";

export interface PageInfo {
  page: NavPage;
  label: string;
  icon: IconName;
  group: PageGroup;
  about: string;
  /** Rackward can open on it. */
  start: boolean;
  /** A view-only user can open it (decision 0145). The server has its own list, of routes: internal/api/viewer.go. */
  viewer: boolean;
}

const page = (p: NavPage, label: string, icon: IconName, group: PageGroup, viewer: boolean, about: string, start = true): PageInfo => ({
  page: p, label, icon, group, about, start, viewer,
});
/** For everyone, or not for view-only users: because people write things there, it holds secrets, or it only changes things. */
const all = true, admin = false;

export const pages: PageInfo[] = [
  page("home", "Home", "home", "Overview", all, "Every web app in the lab, one click away."),
  page("map", "Map", "map", "Network", all, "The live topology: devices, cables, what's up."),
  page("racks", "Racks", "rack", "Network", all, "Your racks, what's mounted where, and the patching."),
  page("cluster", "Cluster", "services", "Network", all, "A Kubernetes cluster's apps, and what each of them uses."),
  page("floors", "Floor plans", "floor", "Network", all, "Wall jacks, access points and Wi-Fi coverage."),
  page("domains", "Domains", "globe", "Network", all, "Every name, where it goes, and its certificate."),
  page("ipam", "IP addresses", "ip", "Network", all, "Subnets, free addresses and VLANs."),
  page("exposure", "Exposure", "shield", "Network", all, "What the internet can reach."),
  page("models", "Models", "models", "Network", all, "Which hardware model each faceplate is drawn from."),
  page("services", "Services", "services", "Monitoring", all, "Uptime checks for every service found."),
  page("health", "Health", "health", "Monitoring", all, "Disks, pools, storage and certificates."),
  page("backups", "Backups", "backup", "Monitoring", all, "What's protected, what isn't, and what failed."),
  page("power", "Power", "power", "Monitoring", all, "UPSes, power draw and what a power cut takes down."),
  page("updates", "Updates", "update", "Monitoring", all, "What's outdated, and every version change."),
  page("configs", "Configs", "config", "Monitoring", admin, "Config history with side-by-side differences."),
  page("alerts", "Alerts", "alerts", "Monitoring", all, "What's wrong now, and where messages go."),
  page("logs", "Logs", "logs", "Monitoring", admin, "Sign-ins, changes and events from everything."),
  page("media", "Media", "media", "Monitoring", all, "Requests through your media apps."),
  page("notes", "Notes", "book", "Docs", admin, "Notes and runbooks about devices and services."),
  page("recovery", "Recovery plan", "lifebuoy", "Docs", admin, "The document for when it all goes wrong."),
  page("assets", "Assets", "box", "Docs", all, "What you own, warranties and spares."),
  page("labels", "Labels", "tag", "Docs", admin, "Printable labels for devices, cables and ports.", false),
  page("showcase", "Showcase", "share", "Docs", admin, "Pictures of any tab to share, names and addresses replaced.", false),
  page("start", "Get started", "flag", "Setup", admin, "The setup checklist.", false),
  page("sources", "Sources", "sources", "Setup", admin, "Where Rackward reads your network from.", false),
  page("access", "Users and access", "lock", "Setup", admin, "View-only users, signing in with another app, API tokens, and programs that read Rackward.", false),
  page("account", "Account", "user", "Setup", all, "Your username, password and recovery code.", false),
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
