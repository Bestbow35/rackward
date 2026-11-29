// The app frame: a sidebar with every page, the live-update state, the theme
// switch and log out. Pages report their SSE state with useShellLive so the
// shell doesn't open a stream of its own.
import { createContext, useContext, useEffect, useState, type ReactNode } from "react";
import { api, type Session } from "./api";
import { Icon, Logo, type IconName } from "./Icons";
import { href, type Route } from "./route";
import { progressOf, useSetupState } from "./setup";
import { useAbout, versionLabel } from "./AboutPage";

type Live = "" | "live" | "connecting" | "reconnecting";
const LiveContext = createContext<(s: Live) => void>(() => undefined);

/** Report this page's stream state to the sidebar. */
export function useShellLive(stream: string | undefined) {
  const set = useContext(LiveContext);
  useEffect(() => {
    set((stream ?? "") as Live);
  }, [stream, set]);
  useEffect(() => () => set(""), [set]);
}

/** Kept so pages can say which stream they hold; it draws nothing itself. */
export function PageBar({ stream }: { stream?: string; current?: string }) {
  useShellLive(stream);
  return null;
}

type Theme = "auto" | "light" | "dark";

function store(key: string, v: string) {
  try {
    localStorage.setItem(key, v);
  } catch {
    /* storage blocked: the setting lasts for this page only */
  }
}
function load(key: string): string | null {
  try {
    return localStorage.getItem(key);
  } catch {
    return null;
  }
}

function applyTheme(t: Theme) {
  const el = document.documentElement;
  if (t === "auto") delete el.dataset.theme;
  else el.dataset.theme = t;
}
// Before first paint, so a saved theme doesn't flash.
applyTheme((load("rackward.theme") as Theme) || "auto");

interface NavItem {
  page: Route["page"];
  label: string;
  icon: IconName;
}
const sections: { title: string; items: NavItem[] }[] = [
  {
    title: "",
    items: [{ page: "home", label: "Home", icon: "home" }],
  },
  {
    title: "Network",
    items: [
      { page: "map", label: "Map", icon: "map" },
      { page: "racks", label: "Racks", icon: "rack" },
      { page: "floors", label: "Floor plans", icon: "floor" },
      { page: "domains", label: "Domains", icon: "globe" },
      { page: "ipam", label: "IP addresses", icon: "ip" },
      { page: "exposure", label: "Exposure", icon: "shield" },
      { page: "models", label: "Models", icon: "models" },
    ],
  },
  {
    title: "Monitoring",
    items: [
      { page: "services", label: "Services", icon: "services" },
      { page: "health", label: "Health", icon: "health" },
      { page: "backups", label: "Backups", icon: "backup" },
      { page: "power", label: "Power", icon: "power" },
      { page: "updates", label: "Updates", icon: "update" },
      { page: "configs", label: "Configs", icon: "config" },
      { page: "alerts", label: "Alerts", icon: "alerts" },
      { page: "logs", label: "Logs", icon: "logs" },
      { page: "media", label: "Media", icon: "media" },
    ],
  },
  {
    title: "Docs",
    items: [
      { page: "notes", label: "Notes", icon: "book" },
      { page: "recovery", label: "Recovery plan", icon: "lifebuoy" },
      { page: "assets", label: "Assets", icon: "box" },
      { page: "labels", label: "Labels", icon: "tag" },
      { page: "showcase", label: "Showcase", icon: "share" },
    ],
  },
  {
    title: "Setup",
    items: [
      { page: "start", label: "Get started", icon: "flag" },
      { page: "sources", label: "Sources", icon: "sources" },
      { page: "account", label: "Account", icon: "user" },
    ],
  },
];

const liveText: Record<Live, string> = { "": "", live: "Live", connecting: "Connecting…", reconnecting: "Reconnecting…" };

export function Shell({ route, session, defaultPage, onLoggedOut, children }: {
  route: Route;
  session: Session;
  defaultPage: "map" | "home";
  onLoggedOut: () => void;
  children: ReactNode;
}) {
  const [live, setLive] = useState<Live>("");
  const [theme, setTheme] = useState<Theme>(() => (load("rackward.theme") as Theme) || "auto");
  const [slim, setSlim] = useState(() => load("rackward.nav") === "slim");
  const [open, setOpen] = useState(false); // the drawer, on narrow screens
  const setup = useSetupState();
  const progress = setup.state && !setup.state.demo ? progressOf(setup.state) : null;
  const unfinished = progress !== null && progress.done < progress.total;
  const reloadSetup = setup.reload;

  useEffect(() => setOpen(false), [route]);
  useEffect(reloadSetup, [route.page, reloadSetup]);
  useEffect(() => {
    if (!unfinished) return;
    const t = window.setInterval(reloadSetup, 30000);
    return () => window.clearInterval(t);
  }, [unfinished, reloadSetup]);
  useEffect(() => {
    if (!open) return;
    const k = (e: KeyboardEvent) => e.key === "Escape" && setOpen(false);
    window.addEventListener("keydown", k);
    return () => window.removeEventListener("keydown", k);
  }, [open]);

  const pickTheme = (t: Theme) => {
    setTheme(t);
    applyTheme(t);
    store("rackward.theme", t);
  };
  const toggleSlim = () => {
    setSlim(!slim);
    store("rackward.nav", slim ? "wide" : "slim");
  };
  // The device page belongs to the map; it has no entry of its own. #/ is
  // whichever page the user opens on.
  const current = route.page === "device" ? "map" : route.page === "root" ? defaultPage : route.page;
  const about = useAbout();

  return (
    <LiveContext.Provider value={setLive}>
      <div className={`shell ${slim ? "slim" : ""} ${open ? "drawer-open" : ""}`}>
        <header className="topbar">
          <button className="icon-btn ghost" onClick={() => setOpen(true)} aria-label="Open the menu">
            <Icon name="menu" />
          </button>
          <a className="brand" href={href({ page: "root" })}>
            <Logo size={22} /> Rackward
          </a>
          {live && <span className={`live live-${live}`} title="Live updates from the server"><span className="live-dot" /></span>}
        </header>
        <div className="scrim" onClick={() => setOpen(false)} aria-hidden="true" />

        <nav className="sidebar" aria-label="Main">
          <div className="side-head">
            <a className="brand" href={href({ page: "root" })} title="Rackward">
              <Logo />
              <span className="brand-name">Rackward</span>
            </a>
            {session.demo && (
              <span className="badge badge-demo side-label" title="The built-in fake lab (rackward serve --demo). Nothing on your network is read.">
                demo
              </span>
            )}
            <button className="icon-btn ghost drawer-close" onClick={() => setOpen(false)} aria-label="Close the menu">
              <Icon name="close" />
            </button>
          </div>

          <div className="side-nav">
            {sections.map((s) => (
              <div className="side-section" key={s.title || "top"}>
                {s.title && <div className="side-title side-label">{s.title}</div>}
                {(s.title === "" && unfinished ? [{ page: "start", label: "Get started", icon: "flag" } as NavItem, ...s.items] : s.items)
                  .filter((it) => !(s.title === "Setup" && it.page === "start" && unfinished))
                  .filter((it) => it.page !== "account" || session.mode === "password")
                  .map((it) => (
                    <a
                      key={it.page}
                      className="side-link"
                      href={href({ page: it.page } as Route)}
                      aria-current={current === it.page ? "page" : undefined}
                      title={slim ? it.label : undefined}
                    >
                      <Icon name={it.icon} />
                      <span className="side-label">{it.label}</span>
                      {it.page === "start" && unfinished && (
                        <span className="side-progress side-label" title={`${progress!.done} of ${progress!.total} setup steps done`}>
                          {progress!.done}/{progress!.total}
                        </span>
                      )}
                    </a>
                  ))}
              </div>
            ))}
          </div>

          <div className="side-foot">
            {about && (
              <a
                className={`side-link side-version ${about.latest?.newer ? "has-update" : ""}`}
                href={href({ page: "about" })}
                aria-current={current === "about" ? "page" : undefined}
                title={about.latest?.newer ? `Rackward ${versionLabel(about.latest.version ?? "")} is available` : "About Rackward"}
              >
                <Icon name="info" />
                <span className="side-label">
                  Rackward {versionLabel(about.version)}
                  {about.latest?.newer && <span className="side-badge">update</span>}
                </span>
              </a>
            )}
            {live && (
              <div className={`live live-${live}`} title="Live updates from the server">
                <span className="live-dot" />
                <span className="side-label">{liveText[live]}</span>
              </div>
            )}
            <div className="seg theme-seg side-label" role="group" aria-label="Theme">
              {(["auto", "light", "dark"] as Theme[]).map((t) => (
                <button key={t} aria-pressed={theme === t} onClick={() => pickTheme(t)} title={t === "auto" ? "Follow the system" : `${t[0]!.toUpperCase()}${t.slice(1)}`}>
                  <Icon name={t === "auto" ? "auto" : t === "light" ? "sun" : "moon"} size={15} />
                </button>
              ))}
            </div>
            <div className="side-actions">
              {session.mode === "password" && (
                <button className="side-link" onClick={() => api.logout().finally(onLoggedOut)} title="Log out">
                  <Icon name="logout" />
                  <span className="side-label">Log out</span>
                </button>
              )}
              <button className="side-link collapse-btn" onClick={toggleSlim} title={slim ? "Expand the sidebar" : "Collapse the sidebar"} aria-label={slim ? "Expand the sidebar" : "Collapse the sidebar"}>
                <Icon name={slim ? "expand" : "collapse"} />
                <span className="side-label">Collapse</span>
              </button>
            </div>
          </div>
        </nav>

        <div className="content">{children}</div>
      </div>
    </LiveContext.Provider>
  );
}

/** A page's title row: heading, a short summary and its actions. */
export function PageHeader({ title, sub, children }: { title: ReactNode; sub?: ReactNode; children?: ReactNode }) {
  return (
    <header className="dev-head">
      <div className="dev-head-text">
        <h1>{title}</h1>
        {sub && <div className="muted dev-head-sub">{sub}</div>}
      </div>
      {children && <div className="dev-head-actions">{children}</div>}
    </header>
  );
}
