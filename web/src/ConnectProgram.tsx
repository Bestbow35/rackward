// Connect a program (decision 0145): pick it, and Rackward makes a token for it under a view-only user and shows the
// finished configuration to copy. The token is in it once; afterwards only a fingerprint is kept.
import { t, tc } from "./i18n";
import { rich } from "./rich";
import { useState, type ReactNode } from "react";
import { api, HttpError, type TokenList, type UserList } from "./api";
import {
  cleanAddress, curlSnippet, freeName, homeAssistantSecret, homeAssistantSnippet, homepageSnippet, MONITORING, programs, prometheusSnippet,
  prometheusTokenCommand, telegrafSnippet, tokenOwners, uptimeKumaFields, zabbixFields, zabbixPatterns, type Program, type ProgramId,
} from "./connect";
import { CodeBlock, CopyButton } from "./CopyButton";
import { Icon } from "./Icons";

export function ConnectProgram({ users, tokens, onMade }: { users: UserList; tokens: TokenList; onMade: () => void }) {
  const [picked, setPicked] = useState<ProgramId | "">("");
  const [address, setAddress] = useState(window.location.origin);
  const [name, setName] = useState("");
  const [owner, setOwner] = useState("");
  const [made, setMade] = useState<{ token: string; name: string; owner: string } | null>(null);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");

  const program = programs.find((p) => p.id === picked);
  const origin = cleanAddress(address);
  const owners = tokenOwners(users.users);
  const chosen = owners.find((u) => String(u?.id ?? "new") === owner) ?? owners[0];
  const taken = tokens.tokens.filter((t) => t.status === "active" || t.status === "off").map((t) => t.name);

  const pick = (p: Program) => {
    setPicked(picked === p.id ? "" : p.id);
    setName(p.token && freeName(p.token, taken));
    setMade(null);
    setErr("");
  };
  const make = async () => {
    if (!program || chosen === undefined) return;
    setBusy(true);
    setErr("");
    try {
      const user = chosen ?? (await api.addUser({ name: MONITORING, comment: t("For programs that read Rackward") }));
      const r = await api.makeToken({ name: name.trim(), scopes: program.scopes, expires_days: 0, user_id: user.id });
      setMade({ token: r.token, name: r.item.name, owner: user.name });
    } catch (x) {
      setErr(x instanceof HttpError ? x.message : t("Could not make the token."));
    } finally {
      setBusy(false);
      onMade(); // also after a failure: the user may have been made
    }
  };

  return (
    <section className="card uac" aria-labelledby="uac-connect">
      <h3 id="uac-connect">{t("Connect a program")}</h3>
      <p className="muted small uac-intro">
        {t("Pick what should read Rackward. It gets a token of its own that can only look, and you get the finished configuration to copy.")}
      </p>
      <div className="uac-programs" role="group" aria-label={t("Program")}>
        {programs.map((p) => (
          <button key={p.id} aria-pressed={picked === p.id} onClick={() => pick(p)}>
            <strong>{p.label}</strong>
            <span className="muted small">{p.about}</span>
          </button>
        ))}
      </div>

      {program && !made && users.enabled && (
        <form
          className="uac-form"
          onSubmit={(e) => {
            e.preventDefault();
            void make();
          }}
        >
          <label>
            {t("Rackward's address, as {program} reaches it", { program: program.id === "other" ? t("the program") : program.label })}
            <input value={address} onChange={(e) => setAddress(e.target.value)} />
          </label>
          <label>
            {t("Name of the token")}
            <input value={name} maxLength={64} placeholder={t("What will use it")} onChange={(e) => setName(e.target.value)} />
          </label>
          <label>
            {t("View-only user")}
            <select value={chosen === undefined ? "" : String(chosen?.id ?? "new")} onChange={(e) => setOwner(e.target.value)}>
              {owners.map((u) => (
                <option key={u?.id ?? "new"} value={u?.id ?? "new"}>
                  {u?.name ?? t("{name} (made now)", { name: MONITORING })}
                </option>
              ))}
            </select>
          </label>
          <button className="primary" type="submit" disabled={busy || !origin || name.trim() === "" || chosen === undefined}>
            {busy ? t("Making…") : t("Make the token")}
          </button>
          {!origin && <p className="small bad uac-wide">{t("An address starts with http:// or https://.")}</p>}
          {origin && /^https?:\/\/(localhost|127\.|\[::1\])/.test(origin) && (
            <p className="small warn-text uac-wide">{t("Only programs on the Rackward machine itself reach that address. For any other, use its IP address or name.")}</p>
          )}
          {chosen === undefined && <p className="small bad uac-wide">{t("Every view-only user is switched off. Switch one on below.")}</p>}
        </form>
      )}
      {err && (
        <p className="error" role="alert">
          {err}
        </p>
      )}
      {program && made && (
        <div className="tok-made" role="status">
          <p>
            <strong>{t("Copy this now: the token in it is shown once.")}</strong> {t('It is called "{name}" and belongs to {owner}.', { name: made.name, owner: made.owner })}
          </p>
          <Configuration program={program.id} origin={origin} token={made.token} tokens={tokens} />
          <button onClick={() => (setMade(null), setPicked(""))}>
            <Icon name="check" size={15} /> {tc("API token", "I've copied it")}
          </button>
        </div>
      )}
      {program && !users.enabled && (
        <div className="uac-config">
          <p className="small">
            {t("This server has no login, so a token isn't needed or checked: leave out what mentions one.")}
          </p>
          <Configuration program={program.id} origin={origin || window.location.origin} token="rwt_…" tokens={tokens} />
        </div>
      )}
    </section>
  );
}

function Steps({ children }: { children: ReactNode }) {
  return <ol className="uac-steps">{children}</ol>;
}

/** Fields to fill in on another program's page, each with its copy button. */
function Fields({ list }: { list: { label: string; value: string }[] }) {
  return (
    <dl className="uac-fields">
      {list.map((f) => (
        <div key={f.label}>
          <dt>{f.label}</dt>
          <dd>
            <code>{f.value}</code>
            <CopyButton text={f.value} title={t("Copy: {label}", { label: f.label })} iconOnly />
          </dd>
        </div>
      ))}
    </dl>
  );
}

export function Configuration({ program, origin, token, tokens }: { program: ProgramId; origin: string; token: string; tokens: TokenList }) {
  switch (program) {
    case "homepage":
      return (
        <Steps>
          <li>
            {rich("Add this to a group in Homepage's {file}:", { file: <code>services.yaml</code> })}
            <CodeBlock code={homepageSnippet(origin, token)} />
          </li>
        </Steps>
      );
    case "prometheus":
      return (
        <Steps>
          <li>
            {t("On the Prometheus machine, save the token in a file:")}
            <CodeBlock code={prometheusTokenCommand(token)} />
          </li>
          <li>
            {rich("Add this job to {file} and restart Prometheus:", { file: <code>prometheus.yml</code> })}
            <CodeBlock code={prometheusSnippet(origin)} />
          </li>
          <li>{t("For Grafana, use that Prometheus as the data source.")}</li>
        </Steps>
      );
    case "homeassistant":
      return (
        <Steps>
          <li>
            {rich("In {file}:", { file: <code>secrets.yaml</code> })}
            <CodeBlock code={homeAssistantSecret(token)} />
          </li>
          <li>
            {rich("Add this to {file} and restart Home Assistant:", { file: <code>configuration.yaml</code> })}
            <CodeBlock code={homeAssistantSnippet(origin)} />
          </li>
        </Steps>
      );
    case "uptimekuma":
      return (
        <Steps>
          <li>
            {t("Add a monitor that goes down when a device is down:")}
            <Fields list={uptimeKumaFields(origin, token, "devices.down")} />
          </li>
          <li>
            {t("For another one that goes down while an alert is open, the same with this query:")}
            <Fields list={[{ label: t("Json Query Expression"), value: "alerts.open" }]} />
          </li>
        </Steps>
      );
    case "telegraf":
      return (
        <Steps>
          <li>
            {rich("Add this to {file}, or a file in {dir}, and restart Telegraf:", { file: <code>telegraf.conf</code>, dir: <code>telegraf.d</code> })}
            <CodeBlock code={telegrafSnippet(origin, token)} />
          </li>
          <li>{t("The InfluxDB output you have in Telegraf gets the values with the rest.")}</li>
        </Steps>
      );
    case "zabbix":
      return (
        <Steps>
          <li>
            {t("On a host in Zabbix, add an item:")}
            <Fields list={zabbixFields(origin, token)} />
          </li>
          <li>
            {rich("For each value you want, add a {item} with that one as its master item, and the preprocessing step {step}. Change the names to yours:", { item: <b>{t("dependent item")}</b>, step: <b>{t("Prometheus pattern")}</b> })}
            <Fields list={zabbixPatterns.map((p) => ({ label: p.what, value: p.pattern }))} />
          </li>
        </Steps>
      );
    default:
      return (
        <>
          <Fields
            list={[
              { label: t("Address"), value: `${origin}/api/summary` },
              { label: t("Header"), value: `Authorization: Bearer ${token}` },
            ]}
          />
          <p className="small">{t("From a shell, the summary and the inventory as CSV:")}</p>
          <CodeBlock code={curlSnippet(origin, token)} />
          <details className="small">
            <summary>{t("Everything this token can read")}</summary>
            <ul className="tok-routes">
              {tokens.scopes
                .find((s) => s.name === "read")
                ?.reads.map((r) => (
                  <li key={r}>
                    <code>{r}</code>
                  </li>
                ))}
            </ul>
          </details>
        </>
      );
  }
}
