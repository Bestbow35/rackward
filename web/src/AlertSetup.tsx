// Alert setup in the app (decision 0027): pick a notification service and fill
// in its few fields (Rackward builds the shoutrrr URL), pick what to be told
// about in plain words (each choice becomes a rule), send a test.
import { useState, type FormEvent } from "react";
import { api, type AlertRuleDTO, type TargetInfo } from "./api";
import { Icon } from "./Icons";
import { DraftNote, SaveStatus, useDraft, useSavedValue } from "./autosave";

// --- where messages go ---------------------------------------------------------------

interface SvcField {
  name: string;
  label: string;
  placeholder?: string;
  secret?: boolean;
  optional?: boolean;
  help?: string;
  default?: string;
}
interface TargetService {
  id: string;
  label: string;
  blurb: string;
  steps: string[];
  fields: SvcField[];
  /** Builds the shoutrrr URL, or returns an error text. */
  url: (v: Record<string, string>) => string | { error: string };
}

const enc = encodeURIComponent;

/** "https://host:port/path" → { host: "host:port/path", http: false } */
function splitServer(s: string): { host: string; http: boolean } {
  const t = s.trim().replace(/\/+$/, "");
  const http = /^http:\/\//i.test(t);
  return { host: t.replace(/^https?:\/\//i, ""), http };
}

export const TARGET_SERVICES: TargetService[] = [
  {
    id: "ntfy",
    label: "ntfy",
    blurb: "Free push notifications to your phone. The easiest start.",
    steps: [
      "Install the ntfy app (Android, iOS) or open ntfy.sh in a browser.",
      "Subscribe to a topic: pick a long name nobody would guess, e.g. rackward-7f3k9q2m. On ntfy.sh anyone who knows the name can read it.",
      "Type the same topic here. Self-hosting ntfy? Put your server's address instead of ntfy.sh.",
    ],
    fields: [
      { name: "server", label: "Server", default: "ntfy.sh", help: "ntfy.sh, or your own: https://ntfy.example.com (http:// works too)" },
      { name: "topic", label: "Topic", placeholder: "rackward-7f3k9q2m" },
      { name: "token", label: "Access token", secret: true, optional: true, help: "Only for a protected topic on your own server (tk_…)." },
    ],
    url: (v) => {
      if (!v.topic) return { error: "Enter the topic." };
      if (!/^[A-Za-z0-9_-]{1,64}$/.test(v.topic)) return { error: "A topic uses letters, digits, - and _ only." };
      const { host, http } = splitServer(v.server || "ntfy.sh");
      return `ntfy://${v.token ? `:${enc(v.token)}@` : ""}${host}/${v.topic}${http ? "?scheme=http" : ""}`;
    },
  },
  {
    id: "discord",
    label: "Discord",
    blurb: "A message in a Discord channel.",
    steps: [
      "In Discord, open the channel's settings (gear) → Integrations → Webhooks → New Webhook.",
      "Name it Rackward, then Copy Webhook URL.",
      "Paste it here.",
    ],
    fields: [{ name: "webhook", label: "Webhook URL", secret: true, placeholder: "https://discord.com/api/webhooks/…/…" }],
    url: (v) => {
      const m = /discord(?:app)?\.com\/api\/webhooks\/(\d+)\/([A-Za-z0-9_-]+)/.exec(v.webhook ?? "");
      if (!m) return { error: "That doesn't look like a Discord webhook URL (…/api/webhooks/<id>/<token>)." };
      return `discord://${m[2]}@${m[1]}`;
    },
  },
  {
    id: "telegram",
    label: "Telegram",
    blurb: "A message from your own Telegram bot.",
    steps: [
      "In Telegram, talk to @BotFather: send /newbot and follow the prompts. It gives you the bot token.",
      "Open your new bot and send it any message (a bot can't write to you first).",
      "Get your chat ID: talk to @userinfobot, or open https://api.telegram.org/bot<token>/getUpdates and look for \"chat\":{\"id\":…}.",
    ],
    fields: [
      { name: "token", label: "Bot token", secret: true, placeholder: "123456789:AA…" },
      { name: "chat", label: "Chat ID", placeholder: "123456789 (a group: -100…)" },
    ],
    url: (v) => {
      if (!/^\d+:[A-Za-z0-9_-]+$/.test(v.token ?? "")) return { error: "The bot token looks like 123456789:AA…" };
      if (!v.chat) return { error: "Enter the chat ID." };
      return `telegram://${v.token}@telegram?chats=${enc(v.chat.trim())}`;
    },
  },
  {
    id: "email",
    label: "Email",
    blurb: "An email through any SMTP server (Gmail, Outlook, your own).",
    steps: [
      "Use your mail provider's SMTP server. Gmail: smtp.gmail.com, port 587, and an app password (Google Account → Security → App passwords), not your normal password.",
      "From is the sender address (usually the same account); To is where alerts go.",
    ],
    fields: [
      { name: "host", label: "SMTP server", placeholder: "smtp.gmail.com" },
      { name: "port", label: "Port", default: "587" },
      { name: "username", label: "Username", placeholder: "you@gmail.com" },
      { name: "password", label: "Password / app password", secret: true },
      { name: "from", label: "From", placeholder: "you@gmail.com" },
      { name: "to", label: "To", placeholder: "you@example.com (several: a,b)" },
    ],
    url: (v) => {
      if (!v.host || !v.from || !v.to) return { error: "Server, From and To are needed." };
      const auth = v.username ? `${enc(v.username)}${v.password ? `:${enc(v.password)}` : ""}@` : "";
      return `smtp://${auth}${v.host.trim()}:${v.port || "587"}/?from=${enc(v.from.trim())}&to=${enc(v.to.replace(/\s+/g, ""))}`;
    },
  },
  {
    id: "slack",
    label: "Slack",
    blurb: "A message in a Slack channel.",
    steps: [
      "Go to api.slack.com/apps → Create New App → From scratch, pick your workspace.",
      "Incoming Webhooks → turn it on → Add New Webhook to Workspace → pick the channel.",
      "Copy the webhook URL (https://hooks.slack.com/services/…) and paste it here.",
    ],
    fields: [{ name: "webhook", label: "Webhook URL", secret: true, placeholder: "https://hooks.slack.com/services/T…/B…/…" }],
    url: (v) => {
      const m = /hooks\.slack\.com\/services\/([A-Z0-9]+)\/([A-Z0-9]+)\/([A-Za-z0-9]+)/.exec(v.webhook ?? "");
      if (!m) return { error: "That doesn't look like a Slack webhook URL (…/services/T…/B…/…)." };
      return `slack://hook:${m[1]}-${m[2]}-${m[3]}@webhook`;
    },
  },
  {
    id: "gotify",
    label: "Gotify",
    blurb: "Your own self-hosted push server.",
    steps: ["In Gotify: Apps → Create Application, name it Rackward.", "Copy its token and your Gotify address."],
    fields: [
      { name: "server", label: "Gotify address", placeholder: "https://gotify.example.com" },
      { name: "token", label: "App token", secret: true },
    ],
    url: (v) => {
      if (!v.server || !v.token) return { error: "Enter the address and the app token." };
      const { host, http } = splitServer(v.server);
      return `gotify://${host}/${enc(v.token.trim())}${http ? "?disabletls=yes" : ""}`;
    },
  },
  {
    id: "pushover",
    label: "Pushover",
    blurb: "Push notifications through Pushover (paid app).",
    steps: [
      "Your user key is on your Pushover dashboard (pushover.net).",
      "Create an Application (bottom of the dashboard), name it Rackward, copy its API token.",
    ],
    fields: [
      { name: "user", label: "User key", secret: true },
      { name: "token", label: "API token", secret: true },
    ],
    url: (v) => (v.user && v.token ? `pushover://shoutrrr:${enc(v.token.trim())}@${enc(v.user.trim())}/` : { error: "Enter both keys." }),
  },
  {
    id: "webhook",
    label: "Webhook",
    blurb: "POST the message to any URL (Home Assistant, n8n, your own script).",
    steps: ["Rackward sends an HTTP POST with the message to this URL."],
    fields: [{ name: "url", label: "URL", secret: true, placeholder: "https://example.com/hook" }],
    url: (v) => (/^https?:\/\/\S+$/.test(v.url ?? "") ? `generic+${v.url!.trim()}` : { error: "Enter an http:// or https:// URL." }),
  },
  {
    id: "other",
    label: "Other",
    blurb: "Matrix, Teams, Mattermost and more: a shoutrrr URL.",
    steps: ["Any service shoutrrr supports works. Its URL format for each one is at shoutrrr.nickfedor.com → Services."],
    fields: [{ name: "url", label: "Shoutrrr URL", secret: true, placeholder: "matrix://user:password@host/?rooms=!room" }],
    url: (v) => (/^[a-z][a-z0-9+]*:\/\//i.test(v.url ?? "") ? v.url!.trim() : { error: "Enter a URL like service://…" }),
  },
];

function freeTarget(base: string, taken: string[]): string {
  let n = base;
  for (let i = 2; taken.includes(n); i++) n = `${base}-${i}`;
  return n;
}

/** Add a target (or a new URL for one): service tiles → its fields → test → save. */
export function TargetPicker({
  taken,
  replace,
  onSaved,
  onCancel,
}: {
  taken: string[];
  replace?: string; // a target's name: give it a new URL
  onSaved: (name: string) => void;
  onCancel?: () => void;
}) {
  const [svc, setSvc] = useState<TargetService | null>(null);
  const [vals, setVals] = useState<Record<string, string>>({});
  const [name, setName] = useState(replace ?? "");
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null);
  const [busy, setBusy] = useState("");
  const [tested, setTested] = useState(false);

  const choose = (s: TargetService) => {
    setSvc(s);
    const v: Record<string, string> = {};
    for (const f of s.fields) if (f.default) v[f.name] = f.default;
    setVals(v);
    setMsg(null);
    setTested(false);
    if (!replace) setName(freeTarget(s.id === "other" || s.id === "webhook" ? "phone" : s.id, taken));
  };
  const built = svc ? svc.url(vals) : { error: "" };
  const url = typeof built === "string" ? built : "";

  const test = async () => {
    if (!url) return setMsg({ ok: false, text: (built as { error: string }).error });
    setBusy("test");
    setMsg(null);
    try {
      const r = await api.testTargetURL(url);
      setTested(r.ok);
      setMsg(r.ok ? { ok: true, text: "Test message sent. Check that it arrived, then save." } : { ok: false, text: r.error ?? "failed" });
    } catch (e) {
      setMsg({ ok: false, text: e instanceof Error ? e.message : String(e) });
    } finally {
      setBusy("");
    }
  };
  const save = async (e: FormEvent) => {
    e.preventDefault();
    if (!url) return setMsg({ ok: false, text: (built as { error: string }).error });
    setBusy("save");
    setMsg(null);
    try {
      await api.saveTarget(name.trim(), url);
      onSaved(name.trim());
    } catch (x) {
      setMsg({ ok: false, text: x instanceof Error ? x.message : String(x) });
    } finally {
      setBusy("");
    }
  };

  if (!svc) {
    return (
      <div className="al-pick">
        <p className="muted small">{replace ? `Where should ${replace} send from now on?` : "Pick how you want to get messages:"}</p>
        <div className="sp-kinds">
          {TARGET_SERVICES.map((s) => (
            <button key={s.id} type="button" className="sp-kind" onClick={() => choose(s)}>
              <strong>{s.label}</strong>
              <span className="muted small">{s.blurb}</span>
            </button>
          ))}
        </div>
        {onCancel && (
          <div className="svc-actions">
            <button type="button" onClick={onCancel}>
              Cancel
            </button>
          </div>
        )}
      </div>
    );
  }

  return (
    <form className="sp-setup al-target-form" onSubmit={save}>
      <div className="ms-form">
        <h4>
          {replace ? `New ${svc.label} settings for ${replace}` : `Send alerts with ${svc.label}`}{" "}
          <button type="button" className="linklike small" onClick={() => setSvc(null)}>
            pick another
          </button>
        </h4>
        <div className="ms-grid">
          {svc.fields.map((f) => (
            <label key={f.name} className="ms-wide">
              {f.label}
              {f.optional && <span className="muted"> (optional)</span>}
              <input
                type={f.secret ? "password" : "text"}
                autoComplete="off"
                value={vals[f.name] ?? ""}
                placeholder={f.placeholder}
                onChange={(e) => (setVals({ ...vals, [f.name]: e.target.value }), setTested(false))}
              />
              {f.help && <span className="muted small">{f.help}</span>}
            </label>
          ))}
          {!replace && (
            <label className="ms-wide">
              Name
              <input value={name} onChange={(e) => setName(e.target.value)} required />
              <span className="muted small">What rules call it, e.g. phone or discord.</span>
            </label>
          )}
        </div>
        {msg && (
          <p className={msg.ok ? "ok" : "bad"} role="status">
            {msg.text}
          </p>
        )}
        <div className="svc-actions">
          <button type="button" className={tested ? "" : "primary"} onClick={test} disabled={busy !== ""}>
            {busy === "test" ? "Sending…" : "Send a test message"}
          </button>
          <button type="submit" className={tested ? "primary" : ""} disabled={busy !== "" || !url}>
            {busy === "save" ? "Saving…" : "Save"}
          </button>
          {onCancel && (
            <button type="button" onClick={onCancel}>
              Cancel
            </button>
          )}
        </div>
        <p className="muted small">The settings carry your token: they're stored encrypted and never shown again.</p>
      </div>
      <aside className="sp-guide">
        <h4>
          <Icon name="book" size={16} /> How to set up {svc.label}
        </h4>
        <ol className="sp-steps small">
          {svc.steps.map((s) => (
            <li key={s}>{s}</li>
          ))}
        </ol>
      </aside>
    </form>
  );
}

// --- what to be told about -----------------------------------------------------------

/** What each event kind means, in plain words. */
export const KIND_TEXT: Record<string, string> = {
  service_down: "a checked service stops answering",
  guest_stopped: "a VM or container stops",
  device_down: "a device is reported offline",
  device_gone: "a device disappears from the network",
  link_down: "a cable or link goes down",
  health_degraded: "a disk, pool, storage, VPN tunnel or certificate is in trouble",
  ups_on_battery: "a UPS loses mains power and runs on its battery",
  ups_low_battery: "a UPS's battery is low (it will shut down soon)",
  media_stage_down: "a media app stops working",
  media_request_stuck: "a media request gets stuck",
  device_new: "a new device appears",
  ip_changed: "a device's IP address changes",
  link_moved: "a device moves to another port",
  health_warning: "an early health warning (disk filling up, certificate expiring soon)",
  media_request_available: "a requested movie or show is ready to watch",
  ip_conflict: "two devices use the same IP address",
  ip_conflict_cleared: "an IP address is no longer shared",
  exposure_new: "something new is reachable from the internet (a port forward, a tunnel name, UPnP)",
  exposure_gone: "something is no longer reachable from the internet",
  backup_failed: "a backup, replication, sync or verify job fails",
  backup_missing: "a VM, container or dataset has no recent backup",
  version_changed: "a device's firmware, an app or a container image changed version",
  config_changed: "a device's configuration changed (a setting changed by hand, a guest edited)",
  warranty_ending: "an asset's warranty ends soon (Assets page), once per date",
  wifi_roamed: "a device on Wi-Fi moves to another access point (phones do it all day: pick a rule with care)",
  login_failures: "someone keeps failing to log in: 5 failed logins or SSH attempts from one address in 10 minutes",
};
export const NOTICE_KINDS = ["device_new", "ip_changed", "link_moved", "health_warning", "media_request_available", "ip_conflict", "ip_conflict_cleared", "exposure_new", "exposure_gone", "backup_failed", "backup_missing", "version_changed", "config_changed", "warranty_ending", "wifi_roamed", "login_failures"];
export const PROBLEM_KINDS = Object.keys(KIND_TEXT).filter((k) => !NOTICE_KINDS.includes(k));

interface Preset {
  id: string;
  name: string; // the rule's name
  label: string;
  help: string;
  kinds: string[];
  on: boolean; // ticked by default
}

export const PRESETS: Preset[] = [
  {
    id: "services",
    name: "Services down",
    label: "A web app or service stops answering",
    help: "Plex, Home Assistant, SSH… anything Rackward checks. Detected in under 2 minutes.",
    kinds: ["service_down"],
    on: true,
  },
  {
    id: "devices",
    name: "Devices offline",
    label: "A server, VM, container or network device goes offline",
    help: "One message for the root cause: a host going down doesn't send one per VM on it.",
    kinds: ["device_down", "device_gone", "guest_stopped"],
    on: true,
  },
  { id: "links", name: "Links down", label: "A cable or network link goes down", help: "A switch port, an uplink or a bond member.", kinds: ["link_down"], on: true },
  {
    id: "health",
    name: "Health problems",
    label: "Disk, pool, storage or certificate trouble",
    help: "A failing disk, a degraded pool, a full storage, a certificate about to expire.",
    kinds: ["health_degraded"],
    on: true,
  },
  {
    id: "backups",
    name: "Backups",
    label: "A backup fails, or something has no recent backup",
    help: "One message per failed run (Proxmox, PBS, TrueNAS, Synology, your scripts), and one when a VM, container or dataset goes without a good copy for too long.",
    kinds: ["backup_failed", "backup_missing"],
    on: true,
  },
  {
    id: "power",
    name: "Power cuts",
    label: "A power cut: a UPS goes on battery, or its battery runs low",
    help: "One message when the mains goes (with the runtime left), one when the battery is low, and one when the power is back.",
    kinds: ["ups_on_battery", "ups_low_battery"],
    on: true,
  },
  {
    id: "warranties",
    name: "Warranties",
    label: "A warranty is about to end",
    help: "One message per asset when its warranty enters the warning window set on the Assets page (30 days by default).",
    kinds: ["warranty_ending"],
    on: false,
  },
  {
    id: "media",
    name: "Media problems",
    label: "The media stack has a problem",
    help: "A media app stops working, or a request gets stuck at one stage.",
    kinds: ["media_stage_down", "media_request_stuck"],
    on: false,
  },
  {
    id: "warnings",
    name: "Health warnings",
    label: "Early warnings",
    help: "A disk filling up, a certificate with 14 days left. One message each, no recovery message.",
    kinds: ["health_warning"],
    on: false,
  },
  {
    id: "new",
    name: "New devices",
    label: "A new device joins the network",
    help: "A one-off message per new device: handy to spot something you didn't plug in.",
    kinds: ["device_new"],
    on: false,
  },
  {
    id: "exposure",
    name: "Internet exposure",
    label: "Something new is reachable from the internet",
    help: "A new port forward, a new name on a tunnel or a proxy the internet reaches, a port a device opened with UPnP.",
    kinds: ["exposure_new"],
    on: true,
  },
  {
    id: "logins",
    name: "Failed logins",
    label: "Someone keeps failing to log in",
    help: "5 failed logins or SSH attempts from one address within 10 minutes, on any machine whose logs Rackward gets (Logs page). One message per address per hour at most.",
    kinds: ["login_failures"],
    on: true,
  },
  {
    id: "conflicts",
    name: "IP conflicts",
    label: "Two devices use the same IP address",
    help: "A message when it starts and one when it's cleared. Usually a static address inside the DHCP pool.",
    kinds: ["ip_conflict", "ip_conflict_cleared"],
    on: true,
  },
  {
    id: "changes",
    name: "Network changes",
    label: "A device changes IP or moves to another port",
    help: "A one-off message each time.",
    kinds: ["ip_changed", "link_moved"],
    on: false,
  },
  {
    id: "ready",
    name: "Media ready",
    label: "A requested movie or show is ready",
    help: "A one-off message when it's playable.",
    kinds: ["media_request_available"],
    on: false,
  },
];

/** Tick what to be told about; each ticked choice becomes a rule sending to the chosen targets. */
export function RulePresets({
  targets,
  existing,
  onSaved,
}: {
  targets: TargetInfo[];
  existing: AlertRuleDTO[];
  onSaved: () => void;
}) {
  const have = (p: Preset) => existing.some((r) => r.name === p.name);
  const [on, setOn] = useState<Record<string, boolean>>(() =>
    Object.fromEntries(PRESETS.map((p) => [p.id, existing.length ? have(p) : p.on])),
  );
  const [to, setTo] = useState<string[]>(() => targets.map((t) => t.name));
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null);

  const save = async () => {
    setBusy(true);
    setMsg(null);
    try {
      for (const p of PRESETS) {
        if (on[p.id]) await api.saveRule({ name: p.name, kinds: p.kinds, notify: to, cooldown_s: 600 });
        else if (have(p) && existing.find((r) => r.name === p.name)?.from === "ui") await api.removeRule(p.name);
      }
      setMsg({ ok: true, text: "Saved. Alerts are on." });
      onSaved();
    } catch (e) {
      setMsg({ ok: false, text: e instanceof Error ? e.message : String(e) });
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="al-presets">
      <ul className="plain">
        {PRESETS.map((p) => (
          <li key={p.id}>
            <label className="al-preset">
              <input type="checkbox" checked={!!on[p.id]} onChange={(e) => setOn({ ...on, [p.id]: e.target.checked })} />
              <span>
                <strong>{p.label}</strong>
                <span className="muted small"> · {p.help}</span>
              </span>
            </label>
          </li>
        ))}
      </ul>
      {targets.length > 1 && (
        <p className="small">
          Send to:{" "}
          {targets.map((t) => (
            <label key={t.name} className="al-to">
              <input
                type="checkbox"
                checked={to.includes(t.name)}
                onChange={(e) => setTo(e.target.checked ? [...to, t.name] : to.filter((x) => x !== t.name))}
              />{" "}
              {t.name}
            </label>
          ))}
        </p>
      )}
      {msg && (
        <p className={msg.ok ? "ok" : "bad"} role="status">
          {msg.text}
        </p>
      )}
      <div className="svc-actions">
        <button className="primary" onClick={save} disabled={busy || to.length === 0 || !Object.values(on).some(Boolean)}>
          {busy ? "Saving…" : "Save and turn on alerts"}
        </button>
      </div>
    </div>
  );
}

/** One rule, by hand: what, where to, and optional narrowing. A rule being edited saves by itself; a new one is
 *  added with Add, and what was set is kept as a draft until then (decision 0075). */
export function RuleForm({
  rule,
  targets,
  taken,
  onSaved,
  onStored,
  onCancel,
}: {
  rule?: AlertRuleDTO;
  targets: TargetInfo[];
  taken: string[];
  /** Added (or Done): close. */
  onSaved: () => void;
  /** An edit was saved; the form stays open. */
  onStored: () => void;
  onCancel: () => void;
}) {
  const [name, setName] = useState(rule?.name ?? "");
  const [kinds, setKinds] = useState<string[]>(rule?.kinds ?? ["service_down"]);
  const [to, setTo] = useState<string[]>(rule?.notify ?? targets.map((t) => t.name));
  const [device, setDevice] = useState((rule?.device ?? []).join(", "));
  const [service, setService] = useState((rule?.service ?? []).join(", "));
  const [cooldown, setCooldown] = useState(String(Math.round((rule?.cooldown_s ?? 600) / 60)));
  const [immediate, setImmediate] = useState(!!rule?.immediate);
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);
  const editing = !!rule;

  const list = (s: string) =>
    s
      .split(",")
      .map((x) => x.trim())
      .filter(Boolean);
  const min = Number(cooldown);
  const body = {
    name: name.trim(),
    kinds,
    notify: to,
    device: list(device),
    service: list(service),
    cooldown_s: Math.round(min * 60),
    immediate,
  };
  const okCooldown = Number.isFinite(min) && min >= 0 && min <= 1440;
  const saver = useSavedValue(
    body,
    async (b) => {
      await api.saveRule(b);
      onStored();
    },
    { delay: 800, enabled: editing, valid: (b) => b.kinds.length > 0 && b.notify.length > 0 && Number.isFinite(b.cooldown_s) && b.cooldown_s >= 0 && b.cooldown_s <= 86400 },
  );
  const draft = useDraft(editing ? null : "alert-rule-new", { name, kinds, to, device, service, cooldown, immediate }, (d) => {
    setName(d.name);
    setKinds(d.kinds);
    setTo(d.to.filter((t) => targets.some((x) => x.name === t)));
    setDevice(d.device);
    setService(d.service);
    setCooldown(d.cooldown);
    setImmediate(d.immediate);
  });
  const save = async (e: FormEvent) => {
    e.preventDefault();
    if (editing) {
      await saver.flush();
      if (saver.state !== "error" && !saver.invalid) onSaved();
      return;
    }
    if (taken.includes(name.trim())) return setErr("A rule with that name exists.");
    if (!okCooldown) return setErr("Cooldown: 0 to 1440 minutes.");
    setBusy(true);
    setErr("");
    try {
      await api.saveRule(body);
      draft.clear();
      onSaved();
    } catch (x) {
      setErr(x instanceof Error ? x.message : String(x));
    } finally {
      setBusy(false);
    }
  };
  const box = (k: string) => (
    <label key={k} className="al-preset">
      <input type="checkbox" checked={kinds.includes(k)} onChange={(e) => setKinds(e.target.checked ? [...kinds, k] : kinds.filter((x) => x !== k))} />
      <span>{KIND_TEXT[k]}</span>
    </label>
  );

  return (
    <form className="card ms-form" onSubmit={save}>
      <h4>{editing ? `Edit ${rule.name}` : "Add a rule"}</h4>
      {draft.restored && (
        <DraftNote
          onDiscard={() => {
            draft.clear();
            setName("");
            setKinds(["service_down"]);
            setTo(targets.map((t) => t.name));
            setDevice("");
            setService("");
            setCooldown("10");
            setImmediate(false);
          }}
        />
      )}
      <div className="ms-grid">
        <label className="ms-wide">
          Name
          <input value={name} onChange={(e) => setName(e.target.value)} disabled={editing} required placeholder="Critical services" />
        </label>
      </div>
      <h5 className="al-h5">Tell me when… (with a message when it's fixed)</h5>
      <div className="al-kinds">{PROBLEM_KINDS.map(box)}</div>
      <h5 className="al-h5">…or once when (no follow-up)</h5>
      <div className="al-kinds">{NOTICE_KINDS.map(box)}</div>
      <h5 className="al-h5">Send to</h5>
      <div className="al-kinds">
        {targets.map((t) => (
          <label key={t.name} className="al-preset">
            <input type="checkbox" checked={to.includes(t.name)} onChange={(e) => setTo(e.target.checked ? [...to, t.name] : to.filter((x) => x !== t.name))} />
            <span>
              {t.name} <span className="muted small">({t.service})</span>
            </span>
          </label>
        ))}
      </div>
      <details className="al-more">
        <summary>Only for some devices or services, cooldown, urgent</summary>
        <div className="ms-grid">
          <label>
            Only these devices
            <input value={device} onChange={(e) => setDevice(e.target.value)} placeholder="plex, pve-*" />
            <span className="muted small">Names, comma separated; * matches anything. A VM also matches its host's name. Empty = all.</span>
          </label>
          <label>
            Only these services
            <input value={service} onChange={(e) => setService(e.target.value)} placeholder="HTTP*, SSH" />
            <span className="muted small">Service names as on the Services page. Empty = all.</span>
          </label>
          <label>
            Cooldown (minutes)
            <input inputMode="numeric" value={cooldown} onChange={(e) => setCooldown(e.target.value)} />
            <span className="muted small">After a message about something, wait this long before another about the same thing.</span>
          </label>
          <label className="small ms-wide">
            <input type="checkbox" checked={immediate} onChange={(e) => setImmediate(e.target.checked)} /> Urgent: send as soon as it
            happens, without the ~1 minute Rackward normally waits to find the root cause and group related problems. For a
            few critical services; pair it with “Only these devices”.
          </label>
        </div>
      </details>
      {err && <p className="error">{err}</p>}
      <div className="svc-actions">
        {editing ? (
          <>
            <button type="submit" className="primary">
              Done
            </button>
            <SaveStatus state={saver.state} error={saver.error} />
            {(saver.invalid || !okCooldown) && (
              <span className="warn-text small">Not saved until it has something to tell, somewhere to send it and a cooldown of 0 to 1440 minutes.</span>
            )}
          </>
        ) : (
          <>
            <button type="submit" className="primary" disabled={busy || kinds.length === 0 || to.length === 0 || name.trim() === ""}>
              {busy ? "Saving…" : "Add the rule"}
            </button>
            <button type="button" onClick={() => (draft.clear(), onCancel())} title="Close and forget what was set">
              Discard
            </button>
          </>
        )}
      </div>
    </form>
  );
}
