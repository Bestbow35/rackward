// Every page of the app that can be listed: the sidebar, the Settings page and
// the start-page choice all read this. The server keeps the same two sets
// (internal/api/settings.go): the pages Rackward can open on, and the ones
// that can be pinned.
import { t } from "./i18n";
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
  page("home", t("Home"), "home", "Overview", all, t("Every web app in the lab, one click away.")),
  page("map", t("Map"), "map", "Network", all, t("The live topology: devices, cables, what's up.")),
  page("racks", t("Racks"), "rack", "Network", all, t("Your racks, what's mounted where, and the patching.")),
  page("cluster", t("Cluster"), "services", "Network", all, t("A Kubernetes cluster's apps, and what each of them uses.")),
  page("floors", t("Floor plans"), "floor", "Network", all, t("Wall jacks, access points and Wi-Fi coverage.")),
  page("domains", t("Domains"), "globe", "Network", all, t("Every name, where it goes, and its certificate.")),
  page("ipam", t("IP addresses"), "ip", "Network", all, t("Subnets, free addresses and VLANs.")),
  page("exposure", t("Exposure"), "shield", "Network", all, t("What the internet can reach.")),
  page("models", t("Models"), "models", "Network", all, t("Which hardware model each faceplate is drawn from.")),
  page("services", t("Services"), "services", "Monitoring", all, t("Uptime checks for every service found.")),
  page("health", t("Health"), "health", "Monitoring", all, t("Disks, pools, storage and certificates.")),
  page("backups", t("Backups"), "backup", "Monitoring", all, t("What's protected, what isn't, and what failed.")),
  page("power", t("Power"), "power", "Monitoring", all, t("UPSes, power draw and what a power cut takes down.")),
  page("updates", t("Updates"), "update", "Monitoring", all, t("What's outdated, and every version change.")),
  page("configs", t("Configs"), "config", "Monitoring", admin, t("Config history with side-by-side differences.")),
  page("alerts", t("Alerts"), "alerts", "Monitoring", all, t("What's wrong now, and where messages go.")),
  page("logs", t("Logs"), "logs", "Monitoring", admin, t("Sign-ins, changes and events from everything.")),
  page("media", t("Media"), "media", "Monitoring", all, t("Requests through your media apps.")),
  page("notes", t("Notes"), "book", "Docs", admin, t("Notes and runbooks about devices and services.")),
  page("recovery", t("Recovery plan"), "lifebuoy", "Docs", admin, t("The document for when it all goes wrong.")),
  page("assets", t("Assets"), "box", "Docs", all, t("What you own, warranties and spares.")),
  page("labels", t("Labels"), "tag", "Docs", admin, t("Printable labels for devices, cables and ports."), false),
  page("showcase", t("Showcase"), "share", "Docs", admin, t("Pictures of any tab to share, names and addresses replaced."), false),
  page("start", t("Get started"), "flag", "Setup", admin, t("The setup checklist."), false),
  page("sources", t("Sources"), "sources", "Setup", admin, t("Where Rackward reads your network from."), false),
  page("access", t("Users and access"), "lock", "Setup", admin, t("View-only users, signing in with another app, API tokens, and programs that read Rackward."), false),
  page("account", t("Account"), "user", "Setup", all, t("Your username, password and recovery code."), false),
];

export const groups: PageGroup[] = ["Overview", "Network", "Monitoring", "Docs", "Setup"];
/** The groups as they're shown; PageGroup itself is only a name in the code. */
export const groupLabel: Record<PageGroup, string> = {
  Overview: t("Overview"), Network: t("Network"), Monitoring: t("Monitoring"), Docs: t("Docs"), Setup: t("Setup"),
};

export function pageInfo(p: string): PageInfo | undefined {
  return pages.find((x) => x.page === p);
}

/** What the sidebar shows until someone chooses (decision 0049). */
export const defaultNav: NavPage[] = [
  "home", "map", "racks", "services", "backups", "power", "updates", "alerts", "logs", "media", "sources",
];

/** Always at the bottom of the sidebar (with a login), so never one of its tabs. */
export const fixedPage: NavPage = "account";
