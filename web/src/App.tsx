import { Component, useCallback, useEffect, useState, type FormEvent, type ReactNode } from "react";
import { ReactFlowProvider } from "@xyflow/react";
import { t } from "./i18n";
import { rich } from "./rich";
import { api, HttpError, setViewOnly, type AccountResult, type Session, type UISettings } from "./api";
import { Topology } from "./Topology";
import { DevicePage } from "./DevicePage";
import { ModelsPage } from "./ModelsPage";
import { ServicesPage } from "./ServicesPage";
import { AlertsPage } from "./AlertsPage";
import { MediaPage } from "./MediaPage";
import { SourcesPage } from "./SourcesPage";
import { HealthPage } from "./HealthPage";
import { IPAMPage } from "./IPAMPage";
import { BackupsPage } from "./BackupsPage";
import { PowerPage } from "./PowerPage";
import { AboutPage, WhatsNew } from "./AboutPage";
import { ReleaseQuestion } from "./UpdateNotice";
import { UpdatesPage } from "./UpdatesPage";
import { ConfigsPage } from "./ConfigsPage";
import { NotesPage } from "./NotesPage";
import { AssetsPage } from "./AssetsPage";
import { LabelsPage } from "./LabelsPage";
import { ShowcasePage } from "./ShowcasePage";
import { RecoveryPage } from "./RecoveryPage";
import { ExposurePage } from "./ExposurePage";
import { LogsPage } from "./LogsPage";
import { RacksPage } from "./RacksPage";
import { ClusterGraphPage } from "./ClusterGraphPage";
import { FloorsPage } from "./FloorsPage";
import { HomePage } from "./HomePage";
import { DomainsPage } from "./DomainsPage";
import { PageBar, Shell } from "./Shell";
import { GettingStarted } from "./GettingStarted";
import { onSignedOut } from "./live";
import { AccountPage } from "./AccountPage";
import { UsersPage } from "./UsersPage";
import { canEdit, RoleProvider, viewerMayOpen } from "./role";
import { Icon, Logo } from "./Icons";
import { navigate, useRoute, type Route } from "./route";
import { SettingsPage } from "./SettingsPage";
import { RecoveryCode } from "./RecoveryCode";
import { NoRecoveryCode, ResetPassword } from "./ResetPassword";
import { UIProvider, useUI } from "./uiSettings";
import { noticeBuild } from "./build";
import { showing } from "./showing";
import { leaveForSignIn, signInProblem } from "./signInReturn";

function LoginBrand() {
  return (
    <div className="login-brand">
      <Logo size={40} />
      <div>
        <h1>Rackward</h1>
        <p className="muted">{t("Your homelab, mapped.")}</p>
      </div>
    </div>
  );
}

const signedIn = ({ recovery_code: _, ...s }: AccountResult): Session => s;

/** After setup or a reset: the new recovery code, then into the app. */
function NewCode({ result, onDone }: { result: AccountResult; onDone: (s: Session) => void }) {
  return (
    <div className="login">
      <LoginBrand />
      <RecoveryCode
        username={result.user ?? ""}
        code={result.recovery_code!}
        done={t("I've saved it, continue")}
        onDone={() => onDone(signedIn(result))}
      />
    </div>
  );
}

function Login({ session, onDone }: { session: Session; onDone: (s: Session) => void }) {
  const [user, setUser] = useState("");
  const [pw, setPw] = useState("");
  const [err, setErr] = useState(signInProblem); // signing in with the app didn't work
  const [busy, setBusy] = useState(false);
  const [forgot, setForgot] = useState(false);
  const [reset, setReset] = useState<AccountResult | null>(null);

  if (session.mode === "proxy") {
    return (
      <div className="login">
        <LoginBrand />
        <p>{t("This server expects a reverse proxy to log you in, and the proxy didn't identify you.")}</p>
        <p className="muted">{t("Open Rackward through your proxy's address. If you are, check that it sends the configured user header.")}</p>
      </div>
    );
  }
  if (session.setup) return <CreateAccount onDone={onDone} />;
  if (reset) return <NewCode result={reset} onDone={onDone} />;

  const back = (
    <button type="button" onClick={() => setForgot(false)}>
      {t("Back to log in")}
    </button>
  );
  if (forgot) {
    return (
      <div className="login">
        <LoginBrand />
        <h2 className="login-title">{t("Reset your password")}</h2>
        {session.recovery ? (
          <>
            <ResetPassword username={user} onReset={(r) => (r.recovery_code ? setReset(r) : onDone(signedIn(r)))}>
              {back}
            </ResetPassword>
            <details className="small">
              <summary>{t("No recovery code either?")}</summary>
              <NoRecoveryCode />
            </details>
          </>
        ) : (
          <>
            <p className="small">
              {t("This account has no recovery code, so the password can't be reset from here. Once you're back in, make one on the Account page: then this page can reset it.")}
            </p>
            <NoRecoveryCode />
            <p className="muted small">
              {rich("If the password is set in {file}, change it there instead ({command}).", {
                file: <code>config.yaml</code>,
                command: <code>rackward hash-password</code>,
              })}
            </p>
            {back}
          </>
        )}
      </div>
    );
  }

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setErr("");
    try {
      onDone(await api.login(user.trim(), pw));
    } catch (x) {
      setErr(x instanceof HttpError ? x.message : t("Could not reach the server."));
    } finally {
      setBusy(false);
      setPw("");
    }
  };

  return (
    <form className="login" onSubmit={submit}>
      <LoginBrand />
      <label htmlFor="user">{t("Username")}</label>
      <input id="user" autoComplete="username" autoFocus value={user} onChange={(e) => setUser(e.target.value)} />
      <label htmlFor="pw">{t("Password")}</label>
      <input id="pw" type="password" autoComplete="current-password" value={pw} onChange={(e) => setPw(e.target.value)} />
      {err && <p className="error" role="alert">{err}</p>}
      <button type="submit" className="primary" disabled={busy || pw === ""}>
        {busy ? t("Logging in…") : t("Log in")}
      </button>
      {session.sign_in_app && (
        <a className="button login-app" href="/api/oidc/start" onClick={leaveForSignIn}>
          {t("Sign in with {app}", { app: session.sign_in_app })}
        </a>
      )}
      <button type="button" className="linklike login-foot" onClick={() => (setForgot(true), setErr(""))}>
        {t("Forgot your password?")}
      </button>
    </form>
  );
}

/** First run (decision 0027): no account yet, so the first visitor makes one. */
function CreateAccount({ onDone }: { onDone: (s: Session) => void }) {
  const [user, setUser] = useState("admin");
  const [pw, setPw] = useState("");
  const [pw2, setPw2] = useState("");
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);
  const [made, setMade] = useState<AccountResult | null>(null);
  const short = pw !== "" && pw.length < 8;
  const differ = pw2 !== "" && pw !== pw2;

  if (made) return <NewCode result={made} onDone={onDone} />;

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setErr("");
    try {
      const r = await api.setup(user.trim(), pw, pw2);
      if (r.recovery_code) setMade(r);
      else onDone(signedIn(r));
    } catch (x) {
      setErr(x instanceof HttpError ? x.message : t("Could not reach the server."));
    } finally {
      setBusy(false);
    }
  };

  return (
    <form className="login" onSubmit={submit}>
      <LoginBrand />
      <div>
        <h2 className="login-title">{t("Create your admin account")}</h2>
        <p className="muted small">
          {t("Welcome. Rackward has no account yet: the one you create now is the only login to this server. Do it before anyone else on your network opens this page.")}
        </p>
      </div>
      <label htmlFor="user">{t("Username")}</label>
      <input id="user" autoComplete="username" value={user} onChange={(e) => setUser(e.target.value)} required />
      <label htmlFor="pw">{t("Password")}</label>
      <input
        id="pw"
        type="password"
        autoComplete="new-password"
        autoFocus
        value={pw}
        onChange={(e) => setPw(e.target.value)}
        aria-describedby="pw-help"
      />
      <span id="pw-help" className={`small ${short ? "bad" : "muted"}`}>
        {t("At least 8 characters.")}
      </span>
      <label htmlFor="pw2">{t("Password again")}</label>
      <input id="pw2" type="password" autoComplete="new-password" value={pw2} onChange={(e) => setPw2(e.target.value)} />
      {differ && <span className="small bad">{t("The two passwords don't match.")}</span>}
      {err && <p className="error" role="alert">{err}</p>}
      <button type="submit" className="primary" disabled={busy || pw.length < 8 || pw !== pw2 || user.trim() === ""}>
        {busy ? t("Creating…") : t("Create account and continue")}
      </button>
    </form>
  );
}

/** Catches a page that fails to draw, so one bug can't blank the whole app. */
class PageBoundary extends Component<{ page: string; children: ReactNode }, { error: Error | null }> {
  state: { error: Error | null } = { error: null };
  static getDerivedStateFromError(error: Error) {
    return { error };
  }
  componentDidUpdate(prev: { page: string }) {
    if (prev.page !== this.props.page && this.state.error) this.setState({ error: null });
  }
  render() {
    if (!this.state.error) return this.props.children;
    return (
      <main className="page-body">
        <section className="card crash">
          <h3>{t("This page hit a problem")}</h3>
          <p className="muted">{t("The rest of Rackward still works: pick another page in the sidebar or under Settings, or try this one again.")}</p>
          <pre className="al-body">{this.state.error.message}</pre>
          <button className="primary" onClick={() => this.setState({ error: null })}>
            {t("Try again")}
          </button>
        </section>
      </main>
    );
  }
}

export function App() {
  const route = useRoute();
  const [session, setSessionNow] = useState<Session | null>(null);
  // A session answer from a server with a newer build loads it (build.ts):
  // signed out, there's nothing typed to lose.
  const setSession = useCallback((s: Session) => {
    if (noticeBuild(s.ui, s.authenticated)) return;
    setViewOnly(!canEdit(s));
    setSessionNow(s);
  }, []);
  const [err, setErr] = useState("");
  // The start page and the sidebar's pinned pages (decision 0044).
  const [settings, setSettings] = useState<UISettings | null>(null);
  // A new install with no sources opens on Get started (decision 0027).
  const [fresh, setFresh] = useState<boolean | null>(null);

  const check = useCallback(() => {
    api
      .session()
      .then((s) => (setSession(s), setErr("")))
      .catch(() => setErr(t("Could not reach the Rackward server.")));
  }, [setSession]);
  useEffect(check, [check]);
  useEffect(() => onSignedOut(check), [check]);
  const authed = !!session?.authenticated;
  const demo = !!session?.demo;
  const edits = !!session && canEdit(session);
  useEffect(() => {
    // Signed out: read them again next time, they may have changed elsewhere.
    if (!authed) return setSettings(null);
    api
      .settings()
      .then(setSettings)
      .catch(() => setSettings({ default_page: "map", nav: null }));
    if (demo || showing || !edits) return setFresh(false); // the demo's sources are built in; setting up is the admin's
    api
      .sources()
      .then((r) => setFresh(r.sources.length === 0))
      .catch(() => setFresh(false));
  }, [authed, demo, edits]);

  // Land a new install on Get started, with its address (so the sidebar marks it).
  useEffect(() => {
    if (fresh && route.page === "root") navigate({ page: "start" }, true);
  }, [fresh, route.page]);

  if (err) {
    return (
      <div className="login">
        <LoginBrand />
        <p className="error">{err}</p>
        <button className="primary" onClick={check}>{t("Try again")}</button>
      </div>
    );
  }
  if (!session) return null;
  if (!session.authenticated) return <Login session={session} onDone={setSession} />;
  if (!settings || fresh === null) return null;
  return (
    <RoleProvider session={session}>
      <UIProvider initial={settings} onLoggedOut={check}>
        <Pages route={route} session={session} fresh={fresh} onSession={setSession} onLoggedOut={check} />
      </UIProvider>
    </RoleProvider>
  );
}

function Pages({ route: asked, session, fresh, onSession, onLoggedOut: check }: {
  route: Route;
  session: Session;
  fresh: boolean;
  onSession: (s: Session) => void;
  onLoggedOut: () => void;
}) {
  const { startPage } = useUI();
  // #/ shows the start page as chosen when you got there: its address stays #/,
  // so changing the choice there doesn't move the page being looked at.
  const [home, setHome] = useState(startPage);
  const [seen, setSeen] = useState(asked);
  if (asked !== seen) {
    setSeen(asked);
    if (asked.page === "root") setHome(startPage);
  }
  const route: Route = asked.page === "root" ? ({ page: fresh ? "start" : home } as Route) : asked;
  const edits = canEdit(session);
  let page;
  if (!edits && !viewerMayOpen(route.page)) page = <NotForViewers />;
  else if (route.page === "start") page = <GettingStarted demo={!!session.demo} onLoggedOut={check} />;
  else if (route.page === "account") page = <AccountPage session={session} onChanged={onSession} />;
  else if (route.page === "access") page = <UsersPage onLoggedOut={check} />;
  else if (route.page === "settings") page = <SettingsPage session={session} onLoggedOut={check} />;
  else if (route.page === "home") page = <HomePage onLoggedOut={check} layout={route.layout} />;
  else if (route.page === "domains") page = <DomainsPage onLoggedOut={check} />;
  else if (route.page === "device") page = <DevicePage id={route.id} port={route.port} onLoggedOut={check} />;
  else if (route.page === "models") page = <ModelsPage onLoggedOut={check} />;
  else if (route.page === "racks") page = <RacksPage target={route} onLoggedOut={check} />;
  else if (route.page === "cluster") page = <ClusterGraphPage onLoggedOut={check} />;
  else if (route.page === "floors") page = <FloorsPage floorId={route.id} itemId={route.item} onLoggedOut={check} />;
  else if (route.page === "services") page = <ServicesPage open={route.id} onLoggedOut={check} />;
  else if (route.page === "alerts") page = <AlertsPage open={route.id} tab={route.tab} topic={route.topic} onLoggedOut={check} />;
  else if (route.page === "media") page = <MediaPage open={route.id} add={route.add} url={route.url} setup={!!route.setup || !!route.add} demo={!!session.demo} onLoggedOut={check} />;
  else if (route.page === "sources") page = <SourcesPage add={route.add} url={route.url} demo={!!session.demo} onLoggedOut={check} />;
  else if (route.page === "health") page = <HealthPage tab={route.tab} onLoggedOut={check} />;
  else if (route.page === "exposure") page = <ExposurePage onLoggedOut={check} />;
  else if (route.page === "backups") page = <BackupsPage onLoggedOut={check} />;
  else if (route.page === "power") page = <PowerPage onLoggedOut={check} />;
  else if (route.page === "updates") page = <UpdatesPage onLoggedOut={check} />;
  else if (route.page === "about") page = <AboutPage onLoggedOut={check} />;
  else if (route.page === "configs") page = <ConfigsPage onLoggedOut={check} cfgKey={route.key} to={route.to} from={route.from} />;
  else if (route.page === "notes") page = <NotesPage id={route.id} subject={route.subject} q={route.q} title={route.title} due={route.due} onLoggedOut={check} />;
  else if (route.page === "recovery") page = <RecoveryPage onLoggedOut={check} />;
  else if (route.page === "assets") page = <AssetsPage id={route.id} device={route.device} onLoggedOut={check} />;
  else if (route.page === "labels") page = <LabelsPage device={route.device} kind={route.kind} onLoggedOut={check} />;
  else if (route.page === "showcase") page = <ShowcasePage what={route.what} onLoggedOut={check} />;
  else if (route.page === "ipam") page = <IPAMPage tab={route.tab} onLoggedOut={check} />;
  else if (route.page === "logs") page = <LogsPage query={route.q} onLoggedOut={check} />;
  else
    page = (
      <ReactFlowProvider>
        <Topology device={route.page === "map" ? route.device : undefined} onLoggedOut={check} />
      </ReactFlowProvider>
    );
  const shown = route.page === "root" ? "map" : route.page;
  return (
    <Shell route={asked} page={shown} session={session} onLoggedOut={check}>
      <PageBoundary page={shown}>{page}</PageBoundary>
      {/* What is answered or closed here counts for everyone, so only the admin is asked. */}
      {!showing && edits && <ReleaseQuestion />}
      {!showing && edits && <WhatsNew />}
    </Shell>
  );
}

function NotForViewers() {
  return (
    <div className="page">
      <PageBar />
      <main className="page-body">
        <section className="card">
          <h3>
            <Icon name="lock" size={18} /> {t("This page isn't part of view-only access")}
          </h3>
          <p className="muted">{t("You can look at the lab, not at notes, logs, config backups or the setup. Pick another page in the sidebar or under Settings.")}</p>
        </section>
      </main>
    </div>
  );
}
