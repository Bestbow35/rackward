// Connect a program (decision 0145): pick it, and Rackward makes a token for it under a view-only user and shows the
// finished configuration to copy. The token is in it once; afterwards only a fingerprint is kept.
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
      const user = chosen ?? (await api.addUser({ name: MONITORING, comment: "For programs that read Rackward" }));
      const r = await api.makeToken({ name: name.trim(), scopes: program.scopes, expires_days: 0, user_id: user.id });
      setMade({ token: r.token, name: r.item.name, owner: user.name });
    } catch (x) {
      setErr(x instanceof HttpError ? x.message : "Could not make the token.");
    } finally {
      setBusy(false);
      onMade(); // also after a failure: the user may have been made
    }
  };

  return (
    <section className="card uac" aria-labelledby="uac-connect">
      <h3 id="uac-connect">Connect a program</h3>
      <p className="muted small uac-intro">
        Pick what should read Rackward. It gets a token of its own that can only look, and you get the finished configuration to copy.
      </p>
      <div className="uac-programs" role="group" aria-label="Program">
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
            Rackward&apos;s address, as {program.id === "other" ? "the program" : program.label} reaches it
            <input value={address} onChange={(e) => setAddress(e.target.value)} />
          </label>
          <label>
            Name of the token
            <input value={name} maxLength={64} placeholder="What will use it" onChange={(e) => setName(e.target.value)} />
          </label>
          <label>
            View-only user
            <select value={chosen === undefined ? "" : String(chosen?.id ?? "new")} onChange={(e) => setOwner(e.target.value)}>
              {owners.map((u) => (
                <option key={u?.id ?? "new"} value={u?.id ?? "new"}>
                  {u?.name ?? `${MONITORING} (made now)`}
                </option>
              ))}
            </select>
          </label>
          <button className="primary" type="submit" disabled={busy || !origin || name.trim() === "" || chosen === undefined}>
            {busy ? "Making…" : "Make the token"}
          </button>
          {!origin && <p className="small bad uac-wide">An address starts with http:// or https://.</p>}
          {origin && /^https?:\/\/(localhost|127\.|\[::1\])/.test(origin) && (
            <p className="small warn-text uac-wide">Only programs on the Rackward machine itself reach that address. For any other, use its IP address or name.</p>
          )}
          {chosen === undefined && <p className="small bad uac-wide">Every view-only user is switched off. Switch one on below.</p>}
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
            <strong>Copy this now: the token in it is shown once.</strong> It is called &quot;{made.name}&quot; and belongs to {made.owner}.
          </p>
          <Configuration program={program.id} origin={origin} token={made.token} tokens={tokens} />
          <button onClick={() => (setMade(null), setPicked(""))}>
            <Icon name="check" size={15} /> I&apos;ve copied it
          </button>
        </div>
      )}
      {program && !users.enabled && (
        <div className="uac-config">
          <p className="small">
            This server has no login, so a token isn&apos;t needed or checked: leave out what mentions one.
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
            <CopyButton text={f.value} title={`Copy: ${f.label}`} iconOnly />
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
            Add this to a group in Homepage&apos;s <code>services.yaml</code>:
            <CodeBlock code={homepageSnippet(origin, token)} />
          </li>
        </Steps>
      );
    case "prometheus":
      return (
        <Steps>
          <li>
            On the Prometheus machine, save the token in a file:
            <CodeBlock code={prometheusTokenCommand(token)} />
          </li>
          <li>
            Add this job to <code>prometheus.yml</code> and restart Prometheus:
            <CodeBlock code={prometheusSnippet(origin)} />
          </li>
          <li>For Grafana, use that Prometheus as the data source.</li>
        </Steps>
      );
    case "homeassistant":
      return (
        <Steps>
          <li>
            In <code>secrets.yaml</code>:
            <CodeBlock code={homeAssistantSecret(token)} />
          </li>
          <li>
            Add this to <code>configuration.yaml</code> and restart Home Assistant:
            <CodeBlock code={homeAssistantSnippet(origin)} />
          </li>
        </Steps>
      );
    case "uptimekuma":
      return (
        <Steps>
          <li>
            Add a monitor that goes down when a device is down:
            <Fields list={uptimeKumaFields(origin, token, "devices.down")} />
          </li>
          <li>
            For another one that goes down while an alert is open, the same with this query:
            <Fields list={[{ label: "Json Query Expression", value: "alerts.open" }]} />
          </li>
        </Steps>
      );
    case "telegraf":
      return (
        <Steps>
          <li>
            Add this to <code>telegraf.conf</code>, or a file in <code>telegraf.d</code>, and restart Telegraf:
            <CodeBlock code={telegrafSnippet(origin, token)} />
          </li>
          <li>The InfluxDB output you have in Telegraf gets the values with the rest.</li>
        </Steps>
      );
    case "zabbix":
      return (
        <Steps>
          <li>
            On a host in Zabbix, add an item:
            <Fields list={zabbixFields(origin, token)} />
          </li>
          <li>
            For each value you want, add a <b>dependent item</b> with that one as its master item, and the preprocessing step{" "}
            <b>Prometheus pattern</b>. Change the names to yours:
            <Fields list={zabbixPatterns.map((p) => ({ label: p.what, value: p.pattern }))} />
          </li>
        </Steps>
      );
    default:
      return (
        <>
          <Fields
            list={[
              { label: "Address", value: `${origin}/api/summary` },
              { label: "Header", value: `Authorization: Bearer ${token}` },
            ]}
          />
          <p className="small">From a shell, the summary and the inventory as CSV:</p>
          <CodeBlock code={curlSnippet(origin, token)} />
          <details className="small">
            <summary>Everything this token can read</summary>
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
