// Settings (decisions 0044, 0144): the look in the corner, every page of the app with a switch that keeps it in the
// sidebar, the page Rackward opens on, the account, Home and exports. A view-only user gets the look and the pages (0145).
import type { ReactNode } from "react";
import { api, type Session } from "./api";
import { languageName, languagePickerReady, languages, t, tn, useLanguage } from "./i18n";
import { Toggle } from "./HomeDrawer";
import { Icon } from "./Icons";
import { fixedPage, groupLabel, groups, pages, type NavPage, type PageInfo } from "./pages";
import { deviceExportFormats, portMapFormats } from "./PortMapExport";
import { href, type Route } from "./route";
import { PageBar, PageHeader } from "./Shell";
import { useTheme, type Theme } from "./theme";
import { timeFormats, useTimeFormat, type TimeFormat } from "./timeFormat";
import { uiSizes, useUISize, type UISize } from "./uiSize";
import { useUI } from "./uiSettings";
import { versionLabel } from "./AboutPage";
import { useAbout } from "./aboutData";
import { useCanEdit } from "./role";

const themes: { theme: Theme; label: string; icon: "auto" | "sun" | "moon" }[] = [
  { theme: "auto", label: t("System"), icon: "auto" },
  { theme: "light", label: t("Light"), icon: "sun" },
  { theme: "dark", label: t("Dark"), icon: "moon" },
];

/** Light or dark, how big, how the time is written and in which language: in the page's corner, kept in this browser. */
function Appearance() {
  const [theme, pickTheme] = useTheme();
  const [size, pickSize] = useUISize();
  const [time, pickTime] = useTimeFormat();
  const [lang, pickLang] = useLanguage();
  return (
    <div className="st-look" role="group" aria-label={t("Appearance")} title={t("Kept in this browser")}>
      <div className="seg" role="group" aria-label={t("Theme")}>
        {themes.map((t) => (
          <button key={t.theme} aria-pressed={theme === t.theme} onClick={() => pickTheme(t.theme)}>
            <Icon name={t.icon} size={15} /> {t.label}
          </button>
        ))}
      </div>
      <label title={t("Auto draws a very large screen about as a 1440p one: bigger on 4K, the same on 1080p, 1440p and phones.")}>
        <span className="muted">{t("Size")}</span>
        <select value={size} onChange={(e) => pickSize(e.target.value as UISize)}>
          {uiSizes.map((z) => (
            <option key={z} value={z}>
              {z === "auto" ? t("Auto") : `${z} %`}
            </option>
          ))}
        </select>
      </label>
      <label title={t("Auto writes the time the way this browser's language does.")}>
        <span className="muted">{t("Time")}</span>
        <select value={time} onChange={(e) => pickTime(e.target.value as TimeFormat)}>
          {timeFormats.map((f) => (
            <option key={f} value={f}>
              {f === "auto" ? t("Auto") : f === "24" ? t("24-hour") : t("12-hour")}
            </option>
          ))}
        </select>
      </label>
      {languagePickerReady && languages.length > 1 && (
        <label title={t("What isn't translated yet stays English.")}>
          <span className="muted">{t("Language")}</span>
          <select value={lang} onChange={(e) => pickLang(e.target.value)}>
            {languages.map((l) => (
              <option key={l} value={l} lang={l}>
                {languageName(l)}
              </option>
            ))}
          </select>
        </label>
      )}
    </div>
  );
}

/** One row of the list of pages; children = what is at its end. */
function PageRow({ p, start, children }: { p: PageInfo; start?: boolean; children?: ReactNode }) {
  return (
    <li className="st-row">
      <a className="st-open" href={href({ page: p.page } as Route)}>
        <span className="st-icon">
          <Icon name={p.icon} />
        </span>
        <span className="st-text">
          <strong>
            {p.label}
            {start && <span className="badge st-badge">{t("start page")}</span>}
          </strong>
          <span className="muted small">{p.about}</span>
        </span>
      </a>
      {children}
    </li>
  );
}

/** For a view-only user: the look, and every page they can open. */
function ViewerSettings({ session, onLoggedOut }: { session: Session; onLoggedOut: () => void }) {
  return (
    <div className="page">
      <PageBar />
      <main className="page-body st">
        <PageHeader title={t("Settings")} sub={t("How Rackward looks in this browser, and every page you can open.")}>
          <Appearance />
        </PageHeader>
        <section className="card" aria-labelledby="st-pages">
          <h3 id="st-pages">{t("Pages")}</h3>
          {groups.map((g) => {
            const list = pages.filter((p) => p.group === g && p.viewer && p.page !== fixedPage);
            return (
              list.length > 0 && (
                <div className="st-group" key={g}>
                  <h4>{groupLabel[g]}</h4>
                  <ul className="st-list">
                    {list.map((p) => (
                      <PageRow key={p.page} p={p} />
                    ))}
                  </ul>
                </div>
              )
            );
          })}
        </section>
        {session.mode === "password" && (
          <div>
            <button onClick={() => api.logout().finally(onLoggedOut)}>
              <Icon name="logout" size={15} /> {t("Log out")}
            </button>
          </div>
        )}
      </main>
    </div>
  );
}

export function SettingsPage(props: { session: Session; onLoggedOut: () => void }) {
  return useCanEdit() ? <AdminSettings {...props} /> : <ViewerSettings {...props} />;
}

function AdminSettings({ session, onLoggedOut }: { session: Session; onLoggedOut: () => void }) {
  const ui = useUI();
  const about = useAbout();
  const listed = pages.filter((p) => p.page !== "account" || session.mode === "password");
  const exports = [
    { name: t("Port map"), files: portMapFormats.map((f) => ({ ...f, url: api.portMapURL(f.format) })) },
    { name: t("Devices"), files: deviceExportFormats.map((f) => ({ ...f, url: api.deviceExportURL(f.format) })) },
  ];

  return (
    <div className="page">
      <PageBar />
      <main className="page-body st">
        <PageHeader title={t("Settings")} sub={t("Pages and sidebar, account and exports.")}>
          <Appearance />
        </PageHeader>
        {ui.error && (
          <p className="error" role="alert">
            {ui.error}
          </p>
        )}

        <div className="st-grid">
          <section className="card" aria-labelledby="st-pages">
            <div className="st-head">
              <h3 id="st-pages">{t("Pages")}</h3>
              <label className="st-start">
                {t("Rackward opens on")}
                <select value={ui.startPage} onChange={(e) => ui.setStartPage(e.target.value as NavPage)}>
                  {pages
                    .filter((p) => p.start)
                    .map((p) => (
                      <option key={p.page} value={p.page}>
                        {p.label}
                      </option>
                    ))}
                </select>
              </label>
              <button onClick={ui.resetPinned} disabled={!ui.customNav}>
                <Icon name="refresh" size={15} /> {t("Reset the sidebar")}
              </button>
            </div>
            <p className="muted small st-intro">
              {t("Switch a page on to keep it in the sidebar; the others open from here. Drag the tabs in the sidebar to change their order. It's the same in every browser.")}
            </p>
            {groups.map((g) => (
              <div className="st-group" key={g}>
                <h4>{groupLabel[g]}</h4>
                <ul className="st-list">
                  {listed
                    .filter((p) => p.group === g)
                    .map((p) => (
                      <PageRow key={p.page} p={p} start={ui.startPage === p.page}>
                        {p.page === fixedPage ? (
                          <span className="muted small st-fixed">{t("always there")}</span>
                        ) : (
                          <Toggle checked={ui.pinned.includes(p.page)} onChange={(on) => ui.setPinned(p.page, on)} title={t("In the sidebar")}>
                            <span className="sr-only">{t("{page} in the sidebar", { page: p.label })}</span>
                          </Toggle>
                        )}
                      </PageRow>
                    ))}
                </ul>
              </div>
            ))}
          </section>

          <div className="st-side">
            <section className="card" aria-labelledby="st-system">
              <h3 id="st-system">{t("Account and system")}</h3>
              <ul className="st-links">
                <li>
                  <Icon name={session.mode === "password" ? "user" : "lock"} />
                  {session.mode === "password" ? (
                    <>
                      <a href={href({ page: "account" })}>{t("Password and recovery code")}</a>
                      <span className="muted small">{session.user}</span>
                    </>
                  ) : (
                    <span className="muted small">
                      {session.mode === "proxy"
                        ? t("Your reverse proxy handles the login.")
                        : t("This server has no login (server.auth is none).")}
                    </span>
                  )}
                </li>
                <li>
                  <Icon name="lock" />
                  <a href={href({ page: "access" })}>{t("Users and access")}</a>
                  <span className="muted small">{t("view-only users, API tokens")}</span>
                </li>
                <li>
                  <Icon name="sources" />
                  <a href={href({ page: "sources" })}>{t("Sources")}</a>
                  <span className="muted small">{t("where the lab is read from")}</span>
                </li>
                <li>
                  <Icon name="info" />
                  <a href={href({ page: "about" })}>{t("About Rackward")}</a>
                  {about && <span className="muted small">{versionLabel(about.version)}</span>}
                </li>
              </ul>
              {session.mode === "password" && (
                <button onClick={() => api.logout().finally(onLoggedOut)}>
                  <Icon name="logout" size={15} /> {t("Log out")}
                </button>
              )}
            </section>

            <section className="card" aria-labelledby="st-home">
              <h3 id="st-home">{t("Home")}</h3>
              <Toggle checked={ui.ownIconFirst} onChange={ui.setOwnIconFirst}>
                {t("Show each app's own icon first")}
              </Toggle>
              <p className="muted small hd-toggle-help">
                {t("Before the icon that comes with Rackward. One you uploaded always wins.")}
              </p>
              <Toggle checked={ui.internetWidgets} onChange={ui.setInternetWidgets}>
                {t("Widgets that call internet services")}
              </Toggle>
              <p className="muted small hd-toggle-help">
                {t("Off: no widget request leaves your network, and these can't be added. On: each one you add calls its service with the key you give it.")}
                {ui.internetServices.some((s) => s.source) && ` ${t("One that uses a source you set up works either way.")}`}
              </p>
              {ui.internetServices.length > 0 && (
                <details className="st-calls small">
                  <summary>{tn(ui.internetServices.length, "The service and what it calls", "The {n} services and what they call")}</summary>
                  <ul className="muted">
                    {ui.internetServices.map((s) => (
                      <li key={s.slug}>
                        <strong>{s.name}</strong>: {s.calls.join(", ")}
                      </li>
                    ))}
                  </ul>
                </details>
              )}
            </section>

            <section className="card" aria-labelledby="st-export">
              <h3 id="st-export">{t("Export")}</h3>
              <p className="muted small">
                {t("What is plugged in where, and every device with its model, serial, addresses and place. One device's ports: the export button on its page.")}
              </p>
              {exports.map((g) => (
                <div className="st-group" key={g.name}>
                  <h4>{g.name}</h4>
                  <ul className="st-exports">
                    {g.files.map((f) => (
                      <li key={f.format}>
                        <a className="st-export" href={f.url} download>
                          <span className="st-icon">
                            <Icon name={f.icon} />
                          </span>
                          <span className="st-text">
                            <strong>{f.title}</strong>
                            <span className="muted small">{f.about}</span>
                          </span>
                          <Icon name="download" size={16} />
                        </a>
                      </li>
                    ))}
                  </ul>
                </div>
              ))}
            </section>
          </div>
        </div>
      </main>
    </div>
  );
}
