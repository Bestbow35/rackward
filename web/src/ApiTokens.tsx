// API tokens (M27, decision 0055): read-only access for a dashboard, Prometheus, Home Assistant or an AI
// client. A card on the Settings page: make a token (shown once), see what each one last did, revoke it.
import { useCallback, useEffect, useState } from "react";
import { api, HttpError, type ApiToken, type Summary, type TokenList } from "./api";
import { CodeBlock } from "./CopyButton";
import { Icon } from "./Icons";
import { timeAgo } from "./time";

const expiries = [
  { days: 0, label: "Never" },
  { days: 30, label: "In 30 days" },
  { days: 90, label: "In 90 days" },
  { days: 365, label: "In a year" },
];

/** What reads Rackward with a token: one shown at a time. */
const uses = [
  { id: "homepage", label: "Homepage" },
  { id: "prometheus", label: "Prometheus" },
  { id: "homeassistant", label: "Home Assistant" },
  { id: "ai", label: "AI assistants" },
  { id: "routes", label: "Everything it can open" },
] as const;

/** The gethomepage `customapi` widget for this server and token. */
export function homepageSnippet(origin: string, token: string): string {
  return `- Rackward:
    icon: mdi-server-network
    href: ${origin}
    widget:
      type: customapi
      url: ${origin}/api/summary
      refreshInterval: 30000
      headers:
        Authorization: Bearer ${token}
      mappings:
        - field:
            devices: up
          label: Devices up
          format: number
        - field:
            devices: down
          label: Devices down
          format: number
        - field:
            services: down
          label: Services down
          format: number
        - field:
            alerts: open
          label: Alerts open
          format: number`;
}

/** A Prometheus scrape job for /metrics, reading the token from a file so it isn't in the config. */
export function prometheusSnippet(origin: string): string {
  const u = new URL(origin);
  return `scrape_configs:
  - job_name: rackward
    metrics_path: /metrics
    scrape_interval: 30s${u.protocol === "https:" ? "\n    scheme: https" : ""}
    authorization:
      type: Bearer
      credentials_file: /etc/prometheus/rackward.token   # holds only the token: rwt_…
    static_configs:
      - targets: ["${u.host}"]`;
}

/** Home Assistant's rest: configuration on the summary: sensors and binary sensors. */
export function homeAssistantSnippet(origin: string): string {
  return `# configuration.yaml
rest:
  - resource: ${origin}/api/summary
    scan_interval: 60
    headers:
      Authorization: !secret rackward_bearer   # secrets.yaml: rackward_bearer: "Bearer rwt_…"
    sensor:
      - name: Rackward devices down
        unique_id: rackward_devices_down
        value_template: "{{ value_json.devices.down }}"
        state_class: measurement
      - name: Rackward services down
        unique_id: rackward_services_down
        value_template: "{{ value_json.services.down }}"
        state_class: measurement
      - name: Rackward alerts open
        unique_id: rackward_alerts_open
        value_template: "{{ value_json.alerts.open }}"
        state_class: measurement
    binary_sensor:
      - name: Rackward lab healthy
        unique_id: rackward_lab_healthy
        value_template: >-
          {{ value_json.devices.down == 0 and value_json.services.down == 0
             and value_json.alerts.open == 0 and value_json.scan.failed == 0 }}
      - name: Rackward UPS on battery
        unique_id: rackward_ups_on_battery
        device_class: problem
        value_template: "{{ value_json.power.on_battery > 0 }}"`;
}

/** Claude Code: the HTTP transport straight to /mcp (M31). */
export function mcpClaudeCodeSnippet(origin: string, token: string): string {
  return `claude mcp add --transport http rackward ${origin}/mcp --header "Authorization: Bearer ${token}"`;
}

/** Claude Desktop and other clients that only start local commands: the
 *  stdio bridge, with the token in a file of its own (M31). */
export function mcpBridgeSnippet(origin: string): string {
  return JSON.stringify(
    {
      mcpServers: {
        rackward: {
          command: "/usr/local/bin/rackward",
          args: ["mcp", "-url", origin, "-token-file", "/path/to/rackward-mcp.token"],
        },
      },
    },
    null,
    2,
  );
}

function when(iso: string | null): string {
  return iso ? timeAgo(iso) : "never";
}

export function ApiTokens() {
  const [list, setList] = useState<TokenList | null>(null);
  const [summary, setSummary] = useState<Summary | null>(null);
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);
  const [name, setName] = useState("");
  const [days, setDays] = useState(0);
  const [picked, setPicked] = useState<string[]>(["read"]);
  const [made, setMade] = useState<{ token: string; name: string; scopes: string[] } | null>(null);
  const [use, setUse] = useState<(typeof uses)[number]["id"] | "">("");
  const origin = window.location.origin;

  const load = useCallback(() => {
    api
      .tokens()
      .then(setList)
      .catch((x) => setErr(x instanceof HttpError ? x.message : "Could not load the tokens."));
  }, []);
  useEffect(load, [load]);
  useEffect(() => {
    api
      .summary()
      .then(setSummary)
      .catch(() => setSummary(null));
  }, []);

  const make = async () => {
    setBusy(true);
    setErr("");
    try {
      const r = await api.makeToken({ name: name.trim(), scopes: picked, expires_days: days });
      setMade({ token: r.token, name: r.item.name, scopes: r.item.scopes });
      setName("");
      load();
    } catch (x) {
      setErr(x instanceof HttpError ? x.message : "Could not make the token.");
    } finally {
      setBusy(false);
    }
  };
  const revoke = async (t: ApiToken) => {
    if (!window.confirm(`Revoke "${t.name}"? Whatever uses it stops working on its next request.`)) return;
    setBusy(true);
    setErr("");
    try {
      await api.revokeToken(t.id);
      load();
    } catch (x) {
      setErr(x instanceof HttpError ? x.message : "Could not revoke the token.");
    } finally {
      setBusy(false);
    }
  };

  const live = list?.tokens.filter((t) => t.status === "active").length ?? 0;
  const expires = (t: ApiToken) =>
    t.status !== "active" ? t.status : t.expires_at ? new Date(t.expires_at).toLocaleDateString() : "never";
  return (
    <section className="card tok" aria-labelledby="st-tokens">
      <h3 id="st-tokens">API tokens</h3>
      <p className="muted small tok-intro">
        A token lets a dashboard, Prometheus, Home Assistant or an AI client read Rackward without a login. <b>A token only reads</b>: it
        can&apos;t change anything, and it never sees config backups, logs, sources, alert targets or accounts. None exists until you make
        one.
      </p>
      {err && (
        <p className="error" role="alert">
          {err}
        </p>
      )}

      {list && !list.enabled && (
        <p className="callout">
          <Icon name="info" size={16} />
          <span>
            {list.mode === "none"
              ? "Making tokens is off here: this server has no login (server.auth is none), so nothing asks for one and a widget can read /api/summary as it is. With a login, you make them below."
              : "Tokens aren't available on this server."}
          </span>
        </p>
      )}

      {list && (
        <>
          <form
            className="tok-new"
            onSubmit={(e) => {
              e.preventDefault();
              void make();
            }}
          >
            <fieldset className="tok-fields" disabled={!list.enabled}>
              <label>
                Name
                <input
                  value={name}
                  maxLength={64}
                  placeholder="homepage"
                  onChange={(e) => setName(e.target.value)}
                  aria-describedby="tok-name-help"
                />
              </label>
              <label>
                Expires
                <select value={days} onChange={(e) => setDays(Number(e.target.value))}>
                  {expiries.map((x) => (
                    <option key={x.days} value={x.days}>
                      {x.label}
                    </option>
                  ))}
                </select>
              </label>
              <button className="primary" type="submit" disabled={busy || name.trim() === "" || picked.length === 0 || live >= list.max}>
                <Icon name="plus" size={15} /> Make a token
              </button>
              <p id="tok-name-help" className="muted small">
                Name it after what will use it. Up to {list.max} at a time.
              </p>
            </fieldset>
            <fieldset className="tok-scopes" disabled={!list.enabled}>
              <legend>Can read</legend>
              {list.scopes.map((sc) => (
                <label key={sc.name} className="tok-scope">
                  <input
                    type="checkbox"
                    checked={picked.includes(sc.name)}
                    onChange={(e) => setPicked((p) => (e.target.checked ? [...p, sc.name] : p.filter((x) => x !== sc.name)))}
                  />
                  <span>
                    <strong>{sc.label}</strong>
                    <span className="muted small">{sc.about}</span>
                  </span>
                </label>
              ))}
            </fieldset>
          </form>

          {made && (
            <div className="tok-made" role="status">
              <p>
                <strong>Copy the token for &quot;{made.name}&quot; now: it is shown once.</strong> Rackward keeps only a fingerprint of
                it. Lose it and you make another.
              </p>
              <CodeBlock code={made.token} />
              <p className="small muted">
                Send it as <code>Authorization: Bearer …</code>, never in an address.
                {made.scopes.includes("read") && " For gethomepage, this is the whole widget:"}
                {!made.scopes.includes("read") && made.scopes.includes("metrics") && " For Prometheus, save it in a file of its own and scrape like this:"}
              </p>
              {made.scopes.includes("read") && <CodeBlock code={homepageSnippet(origin, made.token)} />}
              {made.scopes.includes("metrics") && <CodeBlock code={prometheusSnippet(origin)} />}
              {made.scopes.includes("mcp") && (
                <>
                  <p className="small muted">
                    For Claude Code, this adds Rackward&apos;s MCP server. What the assistant reads goes to its AI provider.
                  </p>
                  <CodeBlock code={mcpClaudeCodeSnippet(origin, made.token)} />
                </>
              )}
              <button onClick={() => setMade(null)}>
                <Icon name="check" size={15} /> I&apos;ve copied it
              </button>
            </div>
          )}

          {list.enabled && <h4>Your tokens</h4>}
          {list.enabled && list.tokens.length === 0 && <p className="muted small">None yet.</p>}
          {list.tokens.length > 0 && (
            <table className="tbl tok-list">
              <thead>
                <tr>
                  <th>Name</th>
                  <th>Can read</th>
                  <th>Last used</th>
                  <th>Made</th>
                  <th>Expires</th>
                  <th aria-label="Actions" />
                </tr>
              </thead>
              <tbody>
                {list.tokens.map((t) => (
                  <tr key={t.id} className={t.status === "active" ? undefined : "muted"}>
                    <td>
                      <strong>{t.name}</strong> <span className="small muted mono">…{t.hint}</span>
                    </td>
                    <td data-label="Can read">
                      {t.scopes.map((x) => (
                        <span key={x} className="badge">
                          {x}
                        </span>
                      ))}
                    </td>
                    <td data-label="Last used">
                      {when(t.last_used_at)}
                      {t.last_used_from && <span className="muted"> · {t.last_used_from}</span>}
                    </td>
                    <td data-label="Made">
                      {timeAgo(t.created_at)}
                      {t.created_by && <span className="muted"> · {t.created_by}</span>}
                    </td>
                    <td data-label="Expires">{expires(t)}</td>
                    <td className="tok-act">
                      {t.status === "active" && (
                        <button className="linklike danger" onClick={() => void revoke(t)} disabled={busy}>
                          Revoke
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

      <h4>Set up what reads it</h4>
      <div className="seg tok-tabs" role="group" aria-label="Set up what reads it">
        {uses.map((u) => (
          <button key={u.id} aria-pressed={use === u.id} onClick={() => setUse(use === u.id ? "" : u.id)}>
            {u.label}
          </button>
        ))}
      </div>
      {use && <div className="tok-use">
        {use === "homepage" && (
          <>
            <div>
              <p>
                For gethomepage, or any dashboard that reads JSON: <code>GET /api/summary</code> with a token that can read{" "}
                <b>Read</b>.
              </p>
              <p className="muted small">
                Counts only, from the lab as it is now. <code>v</code> stays 1 until a field is removed or renamed.
                {summary && summary.missing.length > 0 && ` Not counted here: ${summary.missing.join(", ")}.`}
              </p>
              {summary ? <CodeBlock code={JSON.stringify(summary, null, 2)} /> : <p className="muted small">The summary couldn&apos;t be read.</p>}
            </div>
            <CodeBlock code={homepageSnippet(origin, "<your token>")} />
          </>
        )}
        {use === "prometheus" && (
          <>
            <div>
              <p>
                Make a token that can read <b>Metrics</b>, put only the token in a file (<code>rackward.token</code>) and add this job.
              </p>
              <p className="muted small">
                The series are the lab as it is now: whether each device, service and link is up, UPS and power readings, disk and pool
                health, backup age, certificate expiry and how Rackward itself is running. History is Prometheus&apos;s job.
              </p>
            </div>
            <CodeBlock code={prometheusSnippet(origin)} />
          </>
        )}
        {use === "homeassistant" && (
          <>
            <div>
              <p>
                The summary as sensors: one call to <code>/api/summary</code> every minute, with a token that can read <b>Read</b>.
              </p>
              <p className="muted small">
                Put <code>rackward_bearer: &quot;Bearer rwt_…&quot;</code> in <code>secrets.yaml</code>.
              </p>
            </div>
            <CodeBlock code={homeAssistantSnippet(origin)} />
          </>
        )}
        {use === "ai" && (
          <>
            <div>
              <p className="callout callout-warn small" role="note">
                <Icon name="info" size={16} />
                <span>
                  What an assistant reads through this goes to <strong>its AI provider</strong>: device names, addresses, MACs, cabling,
                  alerts, notes and the recovery plan. Make an <b>MCP</b> token only if you&apos;re fine with that, and revoke it when
                  you stop.
                </span>
              </p>
              <p>
                Rackward&apos;s MCP server is at <code>{origin}/mcp</code>. Make a token that can read <b>MCP (AI assistants)</b>, sent as{" "}
                <code>Authorization: Bearer rwt_…</code>, never in the address.
              </p>
              <p className="muted small">
                It answers questions like &quot;what changed on the core switch this week&quot;, &quot;what goes down if this host
                dies&quot; or &quot;where is 10.0.1.23 plugged in&quot;. Its tools only read, and notes Rackward flags as holding a
                password are withheld. Streamable HTTP, MCP 2026-07-28, older clients too.
              </p>
            </div>
            <div>
              <h5>Claude Code</h5>
              <CodeBlock code={mcpClaudeCodeSnippet(origin, "rwt_…")} />
              <h5>Claude Desktop, or any client that starts a local command</h5>
              <p className="muted small">
                It runs the <code>rackward</code> binary as a bridge on that computer. Put only the token in a file there, readable by you
                alone (<code>chmod 600</code>).
              </p>
              <CodeBlock code={mcpBridgeSnippet(origin)} />
            </div>
          </>
        )}
        {use === "routes" &&
          (list?.scopes ?? []).map((sc) => (
            <div key={sc.name}>
              <h5>
                {sc.label} <span className="muted">· {sc.name === "mcp" ? "its tools only read" : "GET only"}</span>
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
        <p className="muted small">Everything else, and every request that isn&apos;t a GET (but the MCP server&apos;s), answers 403.</p>
      )}
    </section>
  );
}
