import { Component, useCallback, useEffect, useState, type FormEvent, type ReactNode } from "react";
import { ReactFlowProvider } from "@xyflow/react";
import { api, HttpError, type Session } from "./api";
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
import { FloorsPage } from "./FloorsPage";
import { HomePage } from "./HomePage";
import { DomainsPage } from "./DomainsPage";
import { Shell } from "./Shell";
import { GettingStarted } from "./GettingStarted";
import { AccountPage } from "./AccountPage";
import { Logo } from "./Icons";
import { navigate, useRoute } from "./route";

function LoginBrand() {
  return (
    <div className="login-brand">
      <Logo size={40} />
      <div>
        <h1>Rackward</h1>
        <p className="muted">Your homelab, mapped.</p>
      </div>
    </div>
  );
}

function Login({ session, onDone }: { session: Session; onDone: (s: Session) => void }) {
  const [user, setUser] = useState("");
  const [pw, setPw] = useState("");
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);

  if (session.mode === "proxy") {
    return (
      <div className="login">
        <LoginBrand />
        <p>This server expects a reverse proxy to log you in, and the proxy didn't identify you.</p>
        <p className="muted">Open Rackward through your proxy's address. If you are, check that it sends the configured user header.</p>
      </div>
    );
  }
  if (session.setup) return <CreateAccount onDone={onDone} />;

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setErr("");
    try {
      onDone(await api.login(user.trim(), pw));
    } catch (x) {
      setErr(x instanceof HttpError ? x.message : "Could not reach the server.");
    } finally {
      setBusy(false);
      setPw("");
    }
  };

  return (
    <form className="login" onSubmit={submit}>
      <LoginBrand />
      <label htmlFor="user">Username</label>
      <input id="user" autoComplete="username" autoFocus value={user} onChange={(e) => setUser(e.target.value)} />
      <label htmlFor="pw">Password</label>
      <input id="pw" type="password" autoComplete="current-password" value={pw} onChange={(e) => setPw(e.target.value)} />
      {err && <p className="error" role="alert">{err}</p>}
      <button type="submit" className="primary" disabled={busy || pw === ""}>
        {busy ? "Logging in…" : "Log in"}
      </button>
      <p className="muted small login-foot">
        Forgot it? On the Rackward host run <code>rackward reset-login</code>, restart Rackward and create a new account.
      </p>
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
  const short = pw !== "" && pw.length < 8;
  const differ = pw2 !== "" && pw !== pw2;

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setErr("");
    try {
      onDone(await api.setup(user.trim(), pw, pw2));
    } catch (x) {
      setErr(x instanceof HttpError ? x.message : "Could not reach the server.");
    } finally {
      setBusy(false);
    }
  };

  return (
    <form className="login" onSubmit={submit}>
      <LoginBrand />
      <div>
        <h2 className="login-title">Create your admin account</h2>
        <p className="muted small">
          Welcome. Rackward has no account yet: the one you create now is the only login to this server. Do it before
          anyone else on your network opens this page.
        </p>
      </div>
      <label htmlFor="user">Username</label>
      <input id="user" autoComplete="username" value={user} onChange={(e) => setUser(e.target.value)} required />
      <label htmlFor="pw">Password</label>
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
        At least 8 characters.
      </span>
      <label htmlFor="pw2">Password again</label>
      <input id="pw2" type="password" autoComplete="new-password" value={pw2} onChange={(e) => setPw2(e.target.value)} />
      {differ && <span className="small bad">The two passwords don't match.</span>}
      {err && <p className="error" role="alert">{err}</p>}
      <button type="submit" className="primary" disabled={busy || pw.length < 8 || pw !== pw2 || user.trim() === ""}>
        {busy ? "Creating…" : "Create account and continue"}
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
          <h3>This page hit a problem</h3>
          <p className="muted">The rest of Rackward still works: pick another page in the sidebar, or try this one again.</p>
          <pre className="al-body">{this.state.error.message}</pre>
          <button className="primary" onClick={() => this.setState({ error: null })}>
            Try again
          </button>
        </section>
      </main>
    );
  }
}

export function App() {
  const route = useRoute();
  const [session, setSession] = useState<Session | null>(null);
  const [err, setErr] = useState("");
  // The page #/ opens (M10): the map until the user picks the start page.
  const [defaultPage, setDefaultPage] = useState<"map" | "home" | null>(null);
  // A new install with no sources opens on Get started (decision 0027).
  const [fresh, setFresh] = useState<boolean | null>(null);

  const check = useCallback(() => {
    api
      .session()
      .then((s) => (setSession(s), setErr("")))
      .catch(() => setErr("Could not reach the Rackward server."));
  }, []);
  useEffect(check, [check]);
  const authed = !!session?.authenticated;
  useEffect(() => {
    if (!authed) return;
    api
      .settings()
      .then((s) => setDefaultPage(s.default_page === "home" ? "home" : "map"))
      .catch(() => setDefaultPage("map"));
    api
      .sources()
      .then((r) => setFresh(r.sources.length === 0))
      .catch(() => setFresh(false)); // the demo's sources are built in
  }, [authed]);

  // Land a new install on Get started, with its address (so the sidebar marks it).
  useEffect(() => {
    if (fresh && route.page === "root") navigate({ page: "start" }, true);
  }, [fresh, route.page]);

  if (err) {
    return (
      <div className="login">
        <LoginBrand />
        <p className="error">{err}</p>
        <button className="primary" onClick={check}>Try again</button>
      </div>
    );
  }
  if (!session) return null;
  if (!session.authenticated) return <Login session={session} onDone={setSession} />;
  if (!defaultPage || fresh === null) return null;
  const which = route.page === "root" ? (fresh ? "start" : defaultPage) : route.page;
  let page;
  if (which === "start") page = <GettingStarted onLoggedOut={check} />;
  else if (which === "account") page = <AccountPage session={session} onChanged={setSession} />;
  else if (which === "home")
    page = <HomePage defaultPage={defaultPage} onDefaultPage={setDefaultPage} onLoggedOut={check} />;
  else if (which === "domains") page = <DomainsPage onLoggedOut={check} />;
  else if (route.page === "device") page = <DevicePage id={route.id} port={route.port} onLoggedOut={check} />;
  else if (route.page === "models") page = <ModelsPage onLoggedOut={check} />;
  else if (route.page === "racks") page = <RacksPage onLoggedOut={check} />;
  else if (route.page === "floors") page = <FloorsPage floorId={route.id} itemId={route.item} onLoggedOut={check} />;
  else if (route.page === "services") page = <ServicesPage open={route.id} onLoggedOut={check} />;
  else if (route.page === "alerts") page = <AlertsPage open={route.id} onLoggedOut={check} />;
  else if (route.page === "media") page = <MediaPage open={route.id} onLoggedOut={check} />;
  else if (route.page === "sources") page = <SourcesPage add={route.add} onLoggedOut={check} />;
  else if (route.page === "health") page = <HealthPage onLoggedOut={check} />;
  else if (route.page === "exposure") page = <ExposurePage onLoggedOut={check} />;
  else if (route.page === "backups") page = <BackupsPage onLoggedOut={check} />;
  else if (route.page === "power") page = <PowerPage onLoggedOut={check} />;
  else if (route.page === "updates") page = <UpdatesPage onLoggedOut={check} />;
  else if (route.page === "about") page = <AboutPage onLoggedOut={check} />;
  else if (route.page === "configs") page = <ConfigsPage onLoggedOut={check} cfgKey={route.key} to={route.to} from={route.from} />;
  else if (route.page === "notes") page = <NotesPage id={route.id} subject={route.subject} q={route.q} onLoggedOut={check} />;
  else if (route.page === "recovery") page = <RecoveryPage onLoggedOut={check} />;
  else if (route.page === "assets") page = <AssetsPage id={route.id} device={route.device} onLoggedOut={check} />;
  else if (route.page === "labels") page = <LabelsPage device={route.device} kind={route.kind} onLoggedOut={check} />;
  else if (route.page === "showcase") page = <ShowcasePage what={route.what} onLoggedOut={check} />;
  else if (route.page === "ipam") page = <IPAMPage tab={route.tab} onLoggedOut={check} />;
  else if (route.page === "logs") page = <LogsPage query={route.q} onLoggedOut={check} />;
  else
    page = (
      <ReactFlowProvider>
        <Topology onLoggedOut={check} />
      </ReactFlowProvider>
    );
  return (
    <Shell route={route} session={session} defaultPage={defaultPage} onLoggedOut={check}>
      <PageBoundary page={which}>{page}</PageBoundary>
      <WhatsNew />
    </Shell>
  );
}
