// Sign in with another app (decision 0146): pick the app, follow its steps, paste what it gives, check, save. One app at a time,
// and the name and password always stay. The secret goes to the server and never comes back.
import { useState, type FormEvent, type ReactNode } from "react";
import { api, HttpError, type SignInApp, type SignInAppEdit } from "./api";
import { cleanAddress } from "./connect";
import { CodeBlock, CopyButton } from "./CopyButton";
import { Toggle } from "./HomeDrawer";
import { autheliaClient, autheliaSecretCommand, kindOf, originOf, returnAddress, signInApps, type SignInAppId } from "./signInApps";

const errText = (x: unknown) => (x instanceof HttpError ? x.message : "Could not reach the server.");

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
    if (window.confirm(`Stop signing in with ${app.name}, and forget its secret? Everyone who came in that way is signed out. They stay on the list of users, and tokens that belong to them keep working until you delete them there.`))
      void run(() => api.removeSignInApp());
  };

  return (
    <section className="card tok" aria-labelledby="uac-signin">
      <h3 id="uac-signin">Sign in with another app</h3>
      <p className="muted small tok-intro">
        People at home sign in with the app they already use. Whoever that app lets in appears under Users, and looks without changing
        anything until you make them an admin. The name and password above keep working, also when the app is down.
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
              {app.new_people === "wait" ? "New people wait for your OK." : "New people can look right away."}{" "}
              {app.admin_group ? `Members of ${app.admin_group} are admins.` : "You choose the admins under Users."}
            </p>
          </div>
          <Toggle checked={app.enabled} onChange={(on) => !busy && void run(() => api.saveSignInApp({ enabled: on }))}
            title={app.enabled ? "Switch off: everyone who came in that way is signed out" : "Switch on: the button is back on the sign-in page"}>
            On
          </Toggle>
          <button onClick={() => setPicked(kindOf(app.name, app.issuer))} disabled={busy}>
            Edit
          </button>
          <button className="linklike danger" onClick={remove} disabled={busy}>
            Remove
          </button>
        </div>
      ) : (
        <div className="uac-programs" role="group" aria-label="App">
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
      const groups = group.trim() && !r.groups ? " It doesn't say that it sends groups, so the admin group may not work." : "";
      setMsg({ ok: true, text: `A sign-in app answers there.${groups} Whether the client ID and secret are right shows at the first sign-in.` });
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
          Rackward&apos;s address, as people open it
          <input value={address} onChange={(e) => setAddress(e.target.value)} />
        </label>
        {!origin && <p className="small bad uac-wide">An address starts with http:// or https://.</p>}
        {/^http:/.test(origin) && (
          <p className="small warn-text uac-wide">
            Over plain http, others on the network can read along, and some apps accept only https here. With a reverse proxy in front, enter its https address.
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
          Name on the button
          <input value={name} maxLength={40} placeholder="Our login" onChange={(e) => setName(e.target.value)} required />
        </label>
        <label>
          The app&apos;s address (issuer)
          <input value={issuer} placeholder={about.issuer} onChange={(e) => setIssuer(e.target.value)} required />
          <span className="muted small">Its discovery address works too.</span>
        </label>
        <label>
          Client ID
          <input autoComplete="off" value={id} onChange={(e) => setId(e.target.value)} required />
        </label>
        <label>
          Client secret
          <input type="password" autoComplete="new-password" value={secret} disabled={none} onChange={(e) => setSecret(e.target.value)} />
          <span className="muted small">
            {keeps ? "Empty: it stays as it is." : app.has_secret ? "A new address needs the secret again." : "Kept encrypted, never shown again."}
          </span>
        </label>
        <label>
          Group whose members are admins
          <input value={group} placeholder="Optional" onChange={(e) => setGroup(e.target.value)} />
          <span className="muted small">{group.trim() ? `${about.group} Checked at every sign-in.` : "Empty: you choose the admins under Users."}</span>
        </label>
        <div className="uac-wide uac-checks">
          <Toggle checked={wait} onChange={setWait}>
            New people wait for my OK <span className="muted small">else they can look right away</span>
          </Toggle>
        </div>
        <details className="uac-wide">
          <summary className="small">Own certificate authority, other field names, no secret</summary>
          <div className="uac-form">
            <label>
              Field with the name
              <input value={nameField} onChange={(e) => setNameField(e.target.value)} required />
            </label>
            <label>
              Field with the groups
              <input value={groupsField} onChange={(e) => setGroupsField(e.target.value)} required />
            </label>
            <label className="uac-wide">
              Certificate of your own CA
              <textarea rows={4} spellCheck={false} value={ca} placeholder="-----BEGIN CERTIFICATE-----" onChange={(e) => setCa(e.target.value)} />
              <span className="muted small">Only if the app&apos;s certificate isn&apos;t from a known authority.</span>
            </label>
            <div className="uac-wide uac-checks">
              <Toggle checked={none} onChange={setNone}>
                No client secret <span className="muted small">a public client, which PKCE protects</span>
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
            {busy === "save" ? "Checking and saving…" : "Save"}
          </button>
          <button type="button" onClick={() => void check()} disabled={!!busy || issuer.trim() === ""}>
            {busy === "check" ? "Checking…" : "Check"}
          </button>
          <button type="button" onClick={onCancel}>
            Cancel
          </button>
        </div>
        <p className="muted small uac-wide">
          Someone you remove in the app stays signed in here until their session ends. Switch them off under Users to sign them out at once.
        </p>
      </div>
    </form>
  );
}

function Value({ children }: { children: string }) {
  return (
    <span className="uac-value">
      <code>{children}</code> <CopyButton text={children} iconOnly title={`Copy ${children}`} />
    </span>
  );
}

function Steps({ kind, back }: { kind: SignInAppId; back: string }): ReactNode {
  switch (kind) {
    case "pocket-id":
      return (
        <>
          <li>In Pocket ID, open <strong>Administration → Clients</strong> and click <strong>Add client</strong>.</li>
          <li>Name it Rackward and enter this Callback URL: <Value>{back}</Value></li>
          <li>Create it, and copy the client ID and the client secret. The secret is shown once.</li>
          <li>On the <strong>Access</strong> tab, tick the groups that may sign in, or pick <strong>All users</strong>.</li>
          <li>The address below is the one you open Pocket ID with.</li>
        </>
      );
    case "authentik":
      return (
        <>
          <li>In authentik&apos;s admin interface, open <strong>Applications → Applications</strong> and click <strong>New Application</strong>. Name it Rackward, with the slug <code>rackward</code>.</li>
          <li>Pick <strong>OAuth2/OIDC</strong> as the provider type.</li>
          <li>Enter this redirect URI, as <em>strict</em>: <Value>{back}</Value></li>
          <li>Choose a <strong>Signing Key</strong>. Without one, authentik signs in a way Rackward doesn&apos;t accept. Leave the issuer mode as it is.</li>
          <li>Copy the client ID and the client secret. The address below ends with the slug: <code>/application/o/rackward/</code></li>
        </>
      );
    case "authelia":
      return (
        <>
          <li>Make a secret. This prints it, and its digest: <CodeBlock code={autheliaSecretCommand} /></li>
          <li>Add this client to Authelia&apos;s configuration, with the digest, and restart Authelia: <CodeBlock code={autheliaClient(back)} /></li>
          <li>Below, enter the address you open Authelia with, the client ID <code>rackward</code>, and the secret itself (the random password, not the digest).</li>
        </>
      );
    default:
      return (
        <>
          <li>In the app, add a client (some call it an application) for a web server, with the authorization code flow and a client secret.</li>
          <li>Enter this return address (redirect URI, callback URL): <Value>{back}</Value></li>
          <li>Allow the scopes <code>openid</code>, <code>profile</code>, <code>email</code> and, for an admin group, <code>groups</code>. PKCE with S256 is used always.</li>
          <li>It has to sign with a key of its own (RS256, for example), not with the client secret (HS256).</li>
        </>
      );
  }
}
