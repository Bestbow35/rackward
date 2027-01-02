// API tokens (M27, decision 0055): read-only access for a dashboard, Prometheus, Home Assistant or an AI
// client. A card on Users and access: make a token (shown once), see whose each one is (decision 0145) and what it last did,
// revoke it. The setup for a known program is above it, in ConnectProgram.tsx.
import { dateLocale, tc, tr } from "./i18n";
import { rich } from "./rich";
import { useState } from "react";
import { api, HttpError, type ApiToken, type TokenList, type User } from "./api";
import { mcpBridgeSnippet, mcpClaudeCodeSnippet } from "./connect";
import { CodeBlock } from "./CopyButton";
import { Icon } from "./Icons";
import { timeAgo } from "./time";

const expiries = [
  { days: 0, label: tr("Never") },
  { days: 30, label: tr("In 30 days") },
  { days: 90, label: tr("In 90 days") },
  { days: 365, label: tr("In a year") },
];

/** One shown at a time. */
const uses = [
  { id: "ai", label: tr("AI assistants") },
  { id: "routes", label: tr("Everything it can open") },
] as const;

function when(iso: string | null): string {
  return iso ? timeAgo(iso) : tr("never");
}

export function ApiTokens({ list, users, admin, reload }: {
  list: TokenList;
  users: User[];
  /** The admin account's name: whose a token is that belongs to no user. */
  admin: string;
  reload: () => void;
}) {
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);
  const [name, setName] = useState("");
  const [days, setDays] = useState(0);
  const [picked, setPicked] = useState<string[]>(["read"]);
  const [owner, setOwner] = useState<number | null>(null); // null = not chosen: a view-only user, if there is one
  const [made, setMade] = useState<{ token: string; name: string; scopes: string[] } | null>(null);
  const [use, setUse] = useState<(typeof uses)[number]["id"] | "">("");
  const origin = window.location.origin;
  const owners = users.filter((u) => u.enabled);
  const user = owners.find((u) => u.id === owner) ?? (owner === null ? owners[0] : undefined);
  // AI assistants also read notes and the recovery plan, which a view-only user can't open.
  const closed = (scope: string) => scope === "mcp" && user?.role === "viewer";
  const scopes = picked.filter((x) => !closed(x));

  const make = async () => {
    setBusy(true);
    setErr("");
    try {
      const r = await api.makeToken({ name: name.trim(), scopes, expires_days: days, user_id: user?.id ?? 0 });
      setMade({ token: r.token, name: r.item.name, scopes: r.item.scopes });
      setName("");
      reload();
    } catch (x) {
      setErr(x instanceof HttpError ? x.message : tr("Could not make the token."));
    } finally {
      setBusy(false);
    }
  };
  const revoke = async (t: ApiToken) => {
    if (!window.confirm(tr("Revoke \"{name}\"? Whatever uses it stops working on its next request.", { name: t.name }))) return;
    setBusy(true);
    setErr("");
    try {
      await api.revokeToken(t.id);
      reload();
    } catch (x) {
      setErr(x instanceof HttpError ? x.message : tr("Could not revoke the token."));
    } finally {
      setBusy(false);
    }
  };

  const works = (t: ApiToken) => t.status === "active" || t.status === "off"; // off: once its user is on again
  const live = list.tokens.filter(works).length;
  const expires = (t: ApiToken) =>
    t.status === "expired" ? tr("expired") : t.status === "revoked" ? tr("revoked") : t.expires_at ? new Date(t.expires_at).toLocaleDateString(dateLocale) : tr("never");
  return (
    <section className="card tok" aria-labelledby="st-tokens">
      <h3 id="st-tokens">{tr("API tokens")}</h3>
      <p className="muted small tok-intro">
        {rich("A token lets a program read Rackward without a login. {readOnly}: it can't change anything, and it never sees config backups, logs, sources, alert targets or accounts. Switch its user off and it stops working.", { readOnly: <b>{tr("A token only reads")}</b> })}
      </p>
      {err && (
        <p className="error" role="alert">
          {err}
        </p>
      )}

      {list.enabled && (
        <>
          <form
            className="tok-new"
            onSubmit={(e) => {
              e.preventDefault();
              void make();
            }}
          >
            <fieldset className="tok-fields" >
              <label>
                {tr("Name")}
                <input
                  value={name}
                  maxLength={64}
                  placeholder="homepage"
                  onChange={(e) => setName(e.target.value)}
                  aria-describedby="tok-name-help"
                />
              </label>
              <label>
                {tr("Expires")}
                <select value={days} onChange={(e) => setDays(Number(e.target.value))}>
                  {expiries.map((x) => (
                    <option key={x.days} value={x.days}>
                      {x.label}
                    </option>
                  ))}
                </select>
              </label>
              <label>
                {tr("Belongs to")}
                <select value={user?.id ?? 0} onChange={(e) => setOwner(Number(e.target.value))}>
                  {owners.map((u) => (
                    <option key={u.id} value={u.id}>
                      {tr("{name} (view-only)", { name: u.name })}
                    </option>
                  ))}
                  <option value={0}>{tr("{name} (admin)", { name: admin })}</option>
                </select>
              </label>
              <button className="primary" type="submit" disabled={busy || name.trim() === "" || scopes.length === 0 || live >= list.max}>
                <Icon name="plus" size={15} /> {tr("Make a token")}
              </button>
              <p id="tok-name-help" className="muted small">
                {tr("Name it after what will use it. Up to {max} at a time.", { max: list.max })}
              </p>
            </fieldset>
            <fieldset className="tok-scopes" >
              <legend>{tr("Can read")}</legend>
              {list.scopes.map((sc) => (
                <label key={sc.name} className="tok-scope">
                  <input
                    type="checkbox"
                    checked={scopes.includes(sc.name)}
                    disabled={closed(sc.name)}
                    onChange={(e) => setPicked((p) => (e.target.checked ? [...p, sc.name] : p.filter((x) => x !== sc.name)))}
                  />
                  <span>
                    <strong>{tc("token scope", sc.label)}</strong>
                    <span className="muted small">
                      {closed(sc.name) ? tr("Only for a token of the admin's: assistants also read notes and the recovery plan.") : tc("token scope", sc.about)}
                    </span>
                  </span>
                </label>
              ))}
            </fieldset>
          </form>

          {made && (
            <div className="tok-made" role="status">
              <p>
                <strong>{tr('Copy the token for "{name}" now: it is shown once.', { name: made.name })}</strong> {tr("Rackward keeps only a fingerprint of it. Lose it and you make another.")}
              </p>
              <CodeBlock code={made.token} />
              <p className="small muted">
                {rich("Send it as {header}, never in an address.", { header: <code>Authorization: Bearer …</code> })}
              </p>
              {made.scopes.includes("mcp") && (
                <>
                  <p className="small muted">
                    {tr("For Claude Code, this adds Rackward's MCP server. What the assistant reads goes to its AI provider.")}
                  </p>
                  <CodeBlock code={mcpClaudeCodeSnippet(origin, made.token)} />
                </>
              )}
              <button onClick={() => setMade(null)}>
                <Icon name="check" size={15} /> {tc("API token", "I've copied it")}
              </button>
            </div>
          )}

          <h4>{tr("Your tokens")}</h4>
          {list.tokens.length === 0 && <p className="muted small">{tc("API tokens", "None yet.")}</p>}
          {list.tokens.length > 0 && (
            <table className="tbl tok-list">
              <thead>
                <tr>
                  <th>{tr("Name")}</th>
                  <th>{tr("Belongs to")}</th>
                  <th>{tr("Can read")}</th>
                  <th>{tr("Last used")}</th>
                  <th>{tr("Made")}</th>
                  <th>{tr("Expires")}</th>
                  <th aria-label={tr("Actions")} />
                </tr>
              </thead>
              <tbody>
                {list.tokens.map((t) => (
                  <tr key={t.id} className={works(t) && t.status !== "off" ? undefined : "muted"}>
                    <td>
                      <strong>{t.name}</strong> <span className="small muted mono">…{t.hint}</span>
                    </td>
                    <td data-label={tr("Belongs to")}>
                      {t.user || admin}
                      {t.status === "off" && <span className="muted small"> · {tr("switched off")}</span>}
                    </td>
                    <td data-label={tr("Can read")}>
                      {t.scopes.map((x) => {
                        const scope = list.scopes.find((sc) => sc.name === x);
                        return <span key={x} className="badge" title={x}>{scope ? tc("token scope", scope.label) : x}</span>;
                      })}
                    </td>
                    <td data-label={tr("Last used")}>
                      {when(t.last_used_at)}
                      {t.last_used_from && <span className="muted"> · {t.last_used_from}</span>}
                    </td>
                    <td data-label={tr("Made")}>
                      {timeAgo(t.created_at)}
                      {t.created_by && <span className="muted"> · {t.created_by}</span>}
                    </td>
                    <td data-label={tr("Expires")}>{expires(t)}</td>
                    <td className="tok-act">
                      {works(t) && (
                        <button className="linklike danger" onClick={() => void revoke(t)} disabled={busy}>
                          {tr("Revoke")}
                        </button>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </>
      )}

      <h4>{tr("More")}</h4>
      <div className="seg tok-tabs" role="group" aria-label={tr("More about tokens")}>
        {uses.map((u) => (
          <button key={u.id} aria-pressed={use === u.id} onClick={() => setUse(use === u.id ? "" : u.id)}>
            {u.label}
          </button>
        ))}
      </div>
      {use && <div className="tok-use">
        {use === "ai" && (
          <>
            <div>
              <p className="callout callout-warn small" role="note">
                <Icon name="info" size={16} />
                <span>
                  {rich("What an assistant reads through this goes to {provider}: device names, addresses, MACs, cabling, alerts, notes and the recovery plan. Make an {mcp} token only if you're fine with that, and revoke it when you stop.", { provider: <strong>{tr("its AI provider")}</strong>, mcp: <b>MCP</b> })}
                </span>
              </p>
              <p>
                {rich("Rackward's MCP server is at {url}. Make a token that can read {scope}, sent as {header}, never in the address.", {
                  url: <code>{origin}/mcp</code>,
                  scope: <b>{tc("token scope", "MCP (AI assistants)")}</b>,
                  header: <code>Authorization: Bearer rwt_…</code>,
                })}
              </p>
              <p className="muted small">
                {tr("It answers questions like \"what changed on the core switch this week\", \"what goes down if this host dies\" or \"where is 10.0.1.23 plugged in\". Its tools only read, and notes Rackward flags as holding a password are withheld. Streamable HTTP, MCP 2026-07-28, older clients too.")}
              </p>
            </div>
            <div>
              <h5>Claude Code</h5>
              <CodeBlock code={mcpClaudeCodeSnippet(origin, "rwt_…")} />
              <h5>{tr("Claude Desktop, or any client that starts a local command")}</h5>
              <p className="muted small">
                {rich("It runs the {command} binary as a bridge on that computer. Put only the token in a file there, readable by you alone ({mode}).", { command: <code>rackward</code>, mode: <code>chmod 600</code> })}
              </p>
              <CodeBlock code={mcpBridgeSnippet(origin)} />
            </div>
          </>
        )}
        {use === "routes" &&
          list.scopes.map((sc) => (
            <div key={sc.name}>
              <h5>
                {tc("token scope", sc.label)} <span className="muted">· {sc.name === "mcp" ? tr("its tools only read") : tr("GET only")}</span>
              </h5>
              <ul className="tok-routes">
                {sc.reads.map((r) => (
                  <li key={r}>
                    <code>{r}</code>
                  </li>
                ))}
              </ul>
            </div>
          ))}
      </div>}
      {use === "routes" && (
        <p className="muted small">{tr("Everything else, and every request that isn't a GET (but the MCP server's), answers 403.")}</p>
      )}
    </section>
  );
}
