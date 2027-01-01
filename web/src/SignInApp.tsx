// Sign in with another app (decision 0146): pick the app, follow its steps, paste what it gives, check, save. One app at a time,
// and the name and password always stay. The secret goes to the server and never comes back.
import { t, tc } from "./i18n";
import { rich } from "./rich";
import { useState, type FormEvent, type ReactNode } from "react";
import { api, HttpError, type SignInApp, type SignInAppEdit } from "./api";
import { cleanAddress } from "./connect";
import { CodeBlock, CopyButton } from "./CopyButton";
import { Toggle } from "./HomeDrawer";
import { autheliaClient, autheliaSecretCommand, kindOf, originOf, returnAddress, signInApps, type SignInAppId } from "./signInApps";

const errText = (x: unknown) => (x instanceof HttpError ? x.message : t("Could not reach the server."));

export function SignInAppCard({ app, reload }: { app: SignInApp; reload: () => void }) {
  const [picked, setPicked] = useState<SignInAppId | "">("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const run = async (what: () => Promise<unknown>) => {
    setBusy(true);
    setErr("");
    try {
      await what();
    } catch (x) {
      setErr(errText(x));
    } finally {
      setBusy(false);
      reload();
    }
  };
  const remove = () => {
    if (window.confirm(t("Stop signing in with {app}, and forget its secret? Everyone who came in that way is signed out. They stay on the list of users, and tokens that belong to them keep working until you delete them there.", { app: app.name })))
      void run(() => api.removeSignInApp());
  };

  return (
    <section className="card tok" aria-labelledby="uac-signin">
      <h3 id="uac-signin">{t("Sign in with another app")}</h3>
      <p className="muted small tok-intro">
        {t("People at home sign in with the app they already use. Whoever that app lets in appears under Users, and looks without changing anything until you make them an admin. The name and password above keep working, also when the app is down.")}
      </p>
      {err && (
        <p className="error" role="alert">
          {err}
        </p>
      )}
      {picked ? (
        <SetUp key={picked} kind={picked} app={app} onCancel={() => setPicked("")} onSaved={() => (setPicked(""), reload())} />
      ) : app.set ? (
        <div className="uac-app">
          <div>
            <strong>{app.name}</strong> <span className="muted small">{app.issuer}</span>
            <p className="muted small">
              {app.new_people === "wait" ? t("New people wait for your OK.") : t("New people can look right away.")}{" "}
              {app.admin_group ? t("Members of {group} are admins.", { group: app.admin_group }) : t("You choose the admins under Users.")}
            </p>
          </div>
          <Toggle checked={app.enabled} onChange={(on) => !busy && void run(() => api.saveSignInApp({ enabled: on }))}
            title={app.enabled ? t("Switch off: everyone who came in that way is signed out") : t("Switch on: the button is back on the sign-in page")}>
            {t("On")}
          </Toggle>
          <button onClick={() => setPicked(kindOf(app.name, app.issuer))} disabled={busy}>
            {t("Edit")}
          </button>
          <button className="linklike danger" onClick={remove} disabled={busy}>
            {t("Remove")}
          </button>
        </div>
      ) : (
        <div className="uac-programs" role="group" aria-label={t("App")}>
          {signInApps.map((a) => (
            <button key={a.id} onClick={() => setPicked(a.id)}>
              <strong>{a.label}</strong>
              <span className="muted small">{a.about}</span>
            </button>
          ))}
        </div>
      )}
    </section>
  );
}

function SetUp({ kind, app, onCancel, onSaved }: { kind: SignInAppId; app: SignInApp; onCancel: () => void; onSaved: () => void }) {
  const about = signInApps.find((a) => a.id === kind)!;
  const [address, setAddress] = useState(originOf(app.redirect_url) || window.location.origin);
  const [name, setName] = useState(app.name || (kind === "other" ? "" : about.label));
  const [issuer, setIssuer] = useState(app.issuer);
  const [id, setId] = useState(app.client_id);
  const [secret, setSecret] = useState("");
  const [none, setNone] = useState(app.set && !app.has_secret);
  const [wait, setWait] = useState(app.new_people === "wait");
  const [group, setGroup] = useState(app.admin_group);
  const [nameField, setNameField] = useState(app.username_claim);
  const [groupsField, setGroupsField] = useState(app.groups_claim);
  const [ca, setCa] = useState(app.ca_cert);
  const [busy, setBusy] = useState("");
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null);

  const origin = cleanAddress(address);
  const back = returnAddress(origin);
  const keeps = app.has_secret && issuer.trim() === app.issuer; // a new address needs the secret again
  const ready = !!origin && name.trim() !== "" && issuer.trim() !== "" && id.trim() !== "" && (none || keeps || secret.trim() !== "");

  const run = async (what: string, f: () => Promise<void>) => {
    setBusy(what);
    setMsg(null);
    try {
      await f();
    } catch (x) {
      setMsg({ ok: false, text: errText(x) });
    } finally {
      setBusy("");
    }
  };
  const check = () =>
    run("check", async () => {
      const r = await api.checkSignInApp(issuer, ca);
      setIssuer(r.issuer);
      const groups = group.trim() && !r.groups ? " " + t("It doesn't say that it sends groups, so the admin group may not work.") : "";
      setMsg({ ok: true, text: t("A sign-in app answers there.{groups} Whether the client ID and secret are right shows at the first sign-in.", { groups }) });
    });
  const save = (e: FormEvent) => {
    e.preventDefault();
    void run("save", async () => {
      const edit: SignInAppEdit = {
        name: name.trim(), issuer: issuer.trim(), client_id: id.trim(), redirect_url: back, username_claim: nameField.trim(),
        groups_claim: groupsField.trim(), admin_group: group.trim(), new_people: wait ? "wait" : "look", ca_cert: ca.trim(),
      };
      if (none) edit.client_secret = "";
      else if (secret.trim()) edit.client_secret = secret.trim();
      await api.saveSignInApp(edit);
      onSaved();
    });
  };

  return (
    <form onSubmit={save}>
      <div className="uac-form">
        <label>
          {t("Rackward's address, as people open it")}
          <input value={address} onChange={(e) => setAddress(e.target.value)} />
        </label>
        {!origin && <p className="small bad uac-wide">{t("An address starts with http:// or https://.")}</p>}
        {/^http:/.test(origin) && (
          <p className="small warn-text uac-wide">
            {t("Over plain http, others on the network can read along, and some apps accept only https here. With a reverse proxy in front, enter its https address.")}
          </p>
        )}
      </div>
      {origin && (
        <ol className="uac-steps">
          <Steps kind={kind} back={back} />
        </ol>
      )}
      <div className="uac-form">
        <label>
          {t("Name on the button")}
          <input value={name} maxLength={40} placeholder={t("Our login")} onChange={(e) => setName(e.target.value)} required />
        </label>
        <label>
          {t("The app's address (issuer)")}
          <input value={issuer} placeholder={about.issuer} onChange={(e) => setIssuer(e.target.value)} required />
          <span className="muted small">{t("Its discovery address works too.")}</span>
        </label>
        <label>
          {t("Client ID")}
          <input autoComplete="off" value={id} onChange={(e) => setId(e.target.value)} required />
        </label>
        <label>
          {t("Client secret")}
          <input type="password" autoComplete="new-password" value={secret} disabled={none} onChange={(e) => setSecret(e.target.value)} />
          <span className="muted small">
            {keeps ? t("Empty: it stays as it is.") : app.has_secret ? t("A new address needs the secret again.") : t("Kept encrypted, never shown again.")}
          </span>
        </label>
        <label>
          {t("Group whose members are admins")}
          <input value={group} placeholder={t("Optional")} onChange={(e) => setGroup(e.target.value)} />
          <span className="muted small">{group.trim() ? t("{group} Checked at every sign-in.", { group: about.group }) : t("Empty: you choose the admins under Users.")}</span>
        </label>
        <div className="uac-wide uac-checks">
          <Toggle checked={wait} onChange={setWait}>
            {t("New people wait for my OK")} <span className="muted small">{t("else they can look right away")}</span>
          </Toggle>
        </div>
        <details className="uac-wide">
          <summary className="small">{t("Own certificate authority, other field names, no secret")}</summary>
          <div className="uac-form">
            <label>
              {t("Field with the name")}
              <input value={nameField} onChange={(e) => setNameField(e.target.value)} required />
            </label>
            <label>
              {t("Field with the groups")}
              <input value={groupsField} onChange={(e) => setGroupsField(e.target.value)} required />
            </label>
            <label className="uac-wide">
              {t("Certificate of your own CA")}
              <textarea rows={4} spellCheck={false} value={ca} placeholder="-----BEGIN CERTIFICATE-----" onChange={(e) => setCa(e.target.value)} />
              <span className="muted small">{t("Only if the app's certificate isn't from a known authority.")}</span>
            </label>
            <div className="uac-wide uac-checks">
              <Toggle checked={none} onChange={setNone}>
                {t("No client secret")} <span className="muted small">{t("a public client, which PKCE protects")}</span>
              </Toggle>
            </div>
          </div>
        </details>
        {msg && (
          <p className={`uac-wide ${msg.ok ? "ok" : "error"}`} role={msg.ok ? "status" : "alert"}>
            {msg.text}
          </p>
        )}
        <div className="uac-wide form-actions">
          <button className="primary" type="submit" disabled={!!busy || !ready}>
            {busy === "save" ? t("Checking and saving…") : t("Save")}
          </button>
          <button type="button" onClick={() => void check()} disabled={!!busy || issuer.trim() === ""}>
            {busy === "check" ? t("Checking…") : tc("test sign-in", "Check")}
          </button>
          <button type="button" onClick={onCancel}>
            {t("Cancel")}
          </button>
        </div>
        <p className="muted small uac-wide">
          {t("Someone you remove in the app stays signed in here until their session ends. Switch them off under Users to sign them out at once.")}
        </p>
      </div>
    </form>
  );
}

function Value({ children }: { children: string }) {
  return (
    <span className="uac-value">
      <code>{children}</code> <CopyButton text={children} iconOnly title={t("Copy {value}", { value: children })} />
    </span>
  );
}

function Steps({ kind, back }: { kind: SignInAppId; back: string }): ReactNode {
  switch (kind) {
    case "pocket-id":
      return (
        <>
          <li>{rich("In Pocket ID, open {clients} and click {add}.", {
            clients: <strong>{t("Administration → Clients")}</strong>,
            add: <strong>{t("Add client")}</strong>,
          })}</li>
          <li>{rich("Name it Rackward and enter this Callback URL: {url}", { url: <Value>{back}</Value> })}</li>
          <li>{t("Create it, and copy the client ID and the client secret. The secret is shown once.")}</li>
          <li>{rich("On the {access} tab, tick the groups that may sign in, or pick {all}.", { access: <strong>{t("Access")}</strong>, all: <strong>{t("All users")}</strong> })}</li>
          <li>{t("The address below is the one you open Pocket ID with.")}</li>
        </>
      );
    case "authentik":
      return (
        <>
          <li>{rich("In authentik's admin interface, open {apps} and click {add}. Name it Rackward, with the slug {slug}.", {
            apps: <strong>{t("Applications → Applications")}</strong>,
            add: <strong>{t("New Application")}</strong>,
            slug: <code>rackward</code>,
          })}</li>
          <li>{rich("Pick {type} as the provider type.", { type: <strong>OAuth2/OIDC</strong> })}</li>
          <li>{rich("Enter this redirect URI, as {mode}: {uri}", { mode: <em>{t("strict")}</em>, uri: <Value>{back}</Value> })}</li>
          <li>{rich("Choose a {key}. Without one, authentik signs in a way Rackward doesn't accept. Leave the issuer mode as it is.", { key: <strong>{t("Signing Key")}</strong> })}</li>
          <li>{rich("Copy the client ID and the client secret. The address below ends with the slug: {path}", { path: <code>/application/o/rackward/</code> })}</li>
        </>
      );
    case "authelia":
      return (
        <>
          <li>{t("Make a secret. This prints it, and its digest:")} <CodeBlock code={autheliaSecretCommand} /></li>
          <li>{t("Add this client to Authelia's configuration, with the digest, and restart Authelia:")} <CodeBlock code={autheliaClient(back)} /></li>
          <li>{rich("Below, enter the address you open Authelia with, the client ID {id}, and the secret itself (the random password, not the digest).", { id: <code>rackward</code> })}</li>
        </>
      );
    default:
      return (
        <>
          <li>{t("In the app, add a client (some call it an application) for a web server, with the authorization code flow and a client secret.")}</li>
          <li>{rich("Enter this return address (redirect URI, callback URL): {url}", { url: <Value>{back}</Value> })}</li>
          <li>{rich("Allow the scopes {openid}, {profile}, {email} and, for an admin group, {groups}. PKCE with S256 is used always.", {
            openid: <code>openid</code>,
            profile: <code>profile</code>,
            email: <code>email</code>,
            groups: <code>groups</code>,
          })}</li>
          <li>{t("It has to sign with a key of its own (RS256, for example), not with the client secret (HS256).")}</li>
        </>
      );
  }
}
