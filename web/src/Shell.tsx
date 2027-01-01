// The app frame: a sidebar with the pinned pages, Settings (every other page is
// one click from there, decision 0044), the live-update state and log out.
// Pages report their SSE state with useShellLive so the shell doesn't open a
// stream of its own.
import { createContext, useContext, useEffect, useState, type CSSProperties, type ReactNode } from "react";
import { api, type Session } from "./api";
import { t, tc } from "./i18n";
import { Icon, Logo } from "./Icons";
import { href, type Route } from "./route";
import { progressOf, useSetupState } from "./setup";
import { useUI } from "./uiSettings";
import { versionLabel } from "./AboutPage";
import { useAbout } from "./aboutData";
import type { NavPage } from "./pages";
import { SideTabs } from "./SideTabs";
import { StartPageButton } from "./StartPageButton";
import { TopBanner } from "./UpdateNotice";
import { matches } from "./usePhone";
import { showing } from "./showing";
import { useCanEdit } from "./role";
import { BackdropProvider, backdropStyle, useBackdrop } from "./backdrop";

type Live = "" | "live" | "connecting" | "reconnecting";
const LiveContext = createContext<(s: Live) => void>(() => undefined);
/** The page being shown, for its header's start-page button. */
const PageContext = createContext<string>("");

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

function load(key: string): string | null {
  try {
    return localStorage.getItem(key);
  } catch {
    return null;
  }
}
function store(key: string, v: string) {
  try {
    localStorage.setItem(key, v);
  } catch {
    /* storage blocked: the setting lasts for this page only */
  }
}

const liveText: Record<Live, string> = { "": "", live: t("Live"), connecting: t("Connecting…"), reconnecting: t("Reconnecting…") };

/** Where the sidebar is a drawer; the same width as in styles.css. */
const DRAWER = "(max-width: 860px)";

export function Shell({ route, page, session, onLoggedOut, children }: {
  route: Route;
  /** The page shown: the route's, or the start page's for #/. */
  page: Route["page"];
  session: Session;
  onLoggedOut: () => void;
  children: ReactNode;
}) {
  const [live, setLive] = useState<Live>("");
  const [slim, setSlim] = useState(() => load("rackward.nav") === "slim");
  const [open, setOpen] = useState(false); // the drawer, on narrow screens
  const [arranging, setArranging] = useState(false); // the tabs show their grips and arrows
  const edits = useCanEdit();
  const { skipped } = useUI();
  const setup = useSetupState(undefined, !!session.demo, edits);
  const progress = setup.state && !setup.state.demo ? progressOf(setup.state, skipped) : null;
  const unfinished = !showing && progress !== null && progress.done < progress.total;
  const reloadSetup = setup.reload;

  useEffect(() => (setOpen(false), setArranging(false)), [route]);
  useEffect(() => {
    if (!open) setArranging((on) => on && !matches(DRAWER)); // closing the phone's menu ends it
  }, [open]);
  useEffect(reloadSetup, [route.page, reloadSetup]);
  useEffect(() => {
    if (!unfinished) return;
    const t = window.setInterval(reloadSetup, 30000);
    return () => window.clearInterval(t);
  }, [unfinished, reloadSetup]);
  useEffect(() => {
    if (!open && !arranging) return;
    const k = (e: KeyboardEvent) => e.key === "Escape" && (setOpen(false), setArranging(false));
    window.addEventListener("keydown", k);
    return () => window.removeEventListener("keydown", k);
  }, [open, arranging]);

  const toggleSlim = () => {
    setSlim(!slim);
    setArranging(false); // there's no room for the arrows in the collapsed sidebar
    store("rackward.nav", slim ? "wide" : "slim");
  };
  // The device page belongs to the map; it has no entry of its own.
  const current = page === "device" ? "map" : page;
  const about = useAbout();
  const [backdrop, setBackdrop] = useBackdrop();
  const bgStyle = backdropStyle(backdrop, page);
  const shellStyle = bgStyle ? ({ "--side-alpha": `${backdrop!.look.side_opacity}%` } as CSSProperties) : undefined;

  return (
    <LiveContext.Provider value={setLive}>
      <BackdropProvider set={setBackdrop}>
        <div className={`shell ${slim ? "slim" : ""} ${open ? "drawer-open" : ""} ${bgStyle ? "has-backdrop" : ""}`} style={shellStyle}>
          {bgStyle && <div className="app-bg" style={bgStyle} aria-hidden="true" />}
          <header className="topbar">
            <button className="icon-btn ghost" onClick={() => setOpen(true)} aria-label={t("Open the menu")}>
              <Icon name="menu" />
            </button>
            <a className="brand" href={href({ page: "root" })}>
              <Logo size={22} /> Rackward
            </a>
            {live && <span className={`live live-${live}`} title={t("Live updates from the server")}><span className="live-dot" /></span>}
          </header>
          <div className="scrim" onClick={() => setOpen(false)} aria-hidden="true" />

          <nav className="sidebar" aria-label={t("Main")}>
            <div className="side-head">
              <a className="brand" href={href({ page: "root" })} title="Rackward">
                <Logo />
                <span className="brand-name">Rackward</span>
              </a>
              {session.demo && (
                <span className="badge badge-demo side-label" title={t("The built-in fake lab (rackward serve --demo). Nothing on your network is read.")}>
                  {t("demo")}
                </span>
              )}
              <button className="icon-btn ghost drawer-close" onClick={() => setOpen(false)} aria-label={t("Close the menu")}>
                <Icon name="close" />
              </button>
            </div>

            <SideTabs
              current={current}
              slim={slim}
              arranging={arranging}
              setup={unfinished ? progress : null}
            />

            <div className="side-foot">
              {/* Not tabs: fixed, in this order, with Log out last (decision 0049). */}
              <div className="side-actions">
                <button className="side-link collapse-btn" onClick={toggleSlim} title={slim ? t("Expand the sidebar") : t("Collapse the sidebar")} aria-label={slim ? t("Expand the sidebar") : t("Collapse the sidebar")}>
                  <Icon name={slim ? "expand" : "collapse"} />
                  <span className="side-label">{t("Collapse")}</span>
                </button>
                {edits && <button
                  className="side-link arrange-btn"
                  aria-pressed={arranging}
                  onClick={() => setArranging(!arranging)}
                  title={arranging ? t("Finish rearranging") : t("Change the order of the tabs (or just drag one)")}
                >
                  <Icon name={arranging ? "check" : "move"} />
                  <span className="side-label">{arranging ? tc("button", "Done") : t("Rearrange tabs")}</span>
                </button>}
                {session.mode === "password" && (
                  <a
                    className="side-link"
                    href={href({ page: "account" })}
                    aria-current={current === "account" ? "page" : undefined}
                    title={slim ? t("Account") : edits ? t("Your username, password and recovery code") : t("Your password")}
                  >
                    <Icon name="user" />
                    <span className="side-label">{t("Account")}</span>
                  </a>
                )}
                <a
                  className="side-link"
                  href={href({ page: "settings" })}
                  aria-current={current === "settings" ? "page" : undefined}
                  title={slim ? t("Settings and all pages") : edits ? t("Every page, the sidebar, the start page, appearance and exports") : t("Every page, and how Rackward looks")}
                >
                  <Icon name="settings" />
                  <span className="side-label">{t("Settings")}</span>
                  <span className="side-label side-more">{t("all pages")}</span>
                </a>
                {session.mode === "password" && (
                  <button className="side-link" onClick={() => api.logout().finally(onLoggedOut)} title={t("Log out")}>
                    <Icon name="logout" />
                    <span className="side-label">{t("Log out")}</span>
                  </button>
                )}
              </div>
              <div className="side-status">
                {live && (
                  <span className={`live live-${live}`} title={t("Live updates from the server: {state}", { state: liveText[live].toLowerCase() })}>
                    <span className="live-dot" />
                    <span className="side-label">{liveText[live]}</span>
                  </span>
                )}
                {about && (
                  <a
                    className={`side-version ${about.latest?.newer ? "has-update" : ""}`}
                    href={href({ page: "about" })}
                    aria-current={current === "about" ? "page" : undefined}
                    title={about.latest?.newer ? t("Rackward {version} is available", { version: versionLabel(about.latest.version ?? "") }) : t("About Rackward")}
                  >
                    <Icon name="info" size={18} className="side-version-icon" />
                    <span className="side-label">Rackward {versionLabel(about.version)}</span>
                    {about.latest?.newer && <span className="side-badge side-label">{t("update")}</span>}
                  </a>
                )}
              </div>
            </div>
          </nav>

          <div className="content">
            {!showing && <TopBanner edits={edits} />}
            {/* The page itself, not the entry it lights up: a device page isn't the map. */}
            <PageContext.Provider value={page}>{children}</PageContext.Provider>
          </div>
        </div>
      </BackdropProvider>
    </LiveContext.Provider>
  );
}

/** A page's title row: heading, a short summary and its actions. Pages worth
 *  opening Rackward on also get "Make this my start page" here. */
export function PageHeader({ title, sub, className = "", children }: {
  title: ReactNode;
  sub?: ReactNode;
  className?: string;
  children?: ReactNode;
}) {
  const current = useContext(PageContext);
  return (
    <header className={`dev-head ${className}`}>
      <div className="dev-head-text">
        <h1>{title}</h1>
        {sub && <div className="muted dev-head-sub">{sub}</div>}
      </div>
      <div className="dev-head-actions">
        {children}
        <StartPageButton page={current as NavPage} />
      </div>
    </header>
  );
}
