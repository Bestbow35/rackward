// Alert setup in the app (decision 0027): pick a notification service and fill
// in its few fields (Rackward builds the shoutrrr URL), send a test. And the
// form for one rule by hand; the switches are in AlertChoices.tsx.
import { useState, type FormEvent } from "react";
import { api, type AlertRuleDTO, type TargetInfo } from "./api";
import { tc, tr } from "./i18n";
import { Icon } from "./Icons";
import { RemindPick } from "./Remind";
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
    blurb: tr("Free push notifications to your phone. The easiest start."),
    steps: [
      tr("Install the ntfy app (Android, iOS) or open ntfy.sh in a browser."),
      tr("Subscribe to a topic: pick a long name nobody would guess, e.g. rackward-7f3k9q2m. On ntfy.sh anyone who knows the name can read it."),
      tr("Type the same topic here. Self-hosting ntfy? Put your server's address instead of ntfy.sh."),
    ],
    fields: [
      { name: "server", label: tr("Server"), default: "ntfy.sh", help: tr("ntfy.sh, or your own: https://ntfy.example.com (http:// works too)") },
      { name: "topic", label: tr("Topic"), placeholder: "rackward-7f3k9q2m" },
      { name: "token", label: tr("Access token"), secret: true, optional: true, help: tr("Only for a protected topic on your own server (tk_…).") },
    ],
    url: (v) => {
      if (!v.topic) return { error: tr("Enter the topic.") };
      if (!/^[A-Za-z0-9_-]{1,64}$/.test(v.topic)) return { error: tr("A topic uses letters, digits, - and _ only.") };
      const { host, http } = splitServer(v.server || "ntfy.sh");
      return `ntfy://${v.token ? `:${enc(v.token)}@` : ""}${host}/${v.topic}${http ? "?scheme=http" : ""}`;
    },
  },
  {
    id: "discord",
    label: "Discord",
    blurb: tr("A message in a Discord channel."),
    steps: [
      tr("In Discord, open the channel's settings (gear) → Integrations → Webhooks → New Webhook."),
      tr("Name it Rackward, then Copy Webhook URL."),
      tr("Paste it here."),
    ],
    fields: [{ name: "webhook", label: tr("Webhook URL"), secret: true, placeholder: "https://discord.com/api/webhooks/…/…" }],
    url: (v) => {
      const m = /discord(?:app)?\.com\/api\/webhooks\/(\d+)\/([A-Za-z0-9_-]+)/.exec(v.webhook ?? "");
      if (!m) return { error: tr("That doesn't look like a Discord webhook URL (…/api/webhooks/<id>/<token>).") };
      return `discord://${m[2]}@${m[1]}`;
    },
  },
  {
    id: "telegram",
    label: "Telegram",
    blurb: tr("A message from your own Telegram bot."),
    steps: [
      tr("In Telegram, talk to @BotFather: send /newbot and follow the prompts. It gives you the bot token."),
      tr("Open your new bot and send it any message (a bot can't write to you first)."),
      tr("Get your chat ID: talk to @userinfobot, or open https://api.telegram.org/bot<token>/getUpdates and look for \"chat\":{\"id\":…}."),
    ],
    fields: [
      { name: "token", label: tr("Bot token"), secret: true, placeholder: "123456789:AA…" },
      { name: "chat", label: tr("Chat ID"), placeholder: tr("123456789 (a group: -100…)") },
    ],
    url: (v) => {
      if (!/^\d+:[A-Za-z0-9_-]+$/.test(v.token ?? "")) return { error: tr("The bot token looks like 123456789:AA…") };
      if (!v.chat) return { error: tr("Enter the chat ID.") };
      return `telegram://${v.token}@telegram?chats=${enc(v.chat.trim())}`;
    },
  },
  {
    id: "email",
    label: tr("Email"),
    blurb: tr("An email through any SMTP server (Gmail, Outlook, your own)."),
    steps: [
      tr("Use your mail provider's SMTP server. Gmail: smtp.gmail.com, port 587, and an app password (Google Account → Security → App passwords), not your normal password."),
      tr("From is the sender address (usually the same account); To is where alerts go."),
    ],
    fields: [
      { name: "host", label: tr("SMTP server"), placeholder: "smtp.gmail.com" },
      { name: "port", label: tr("Port"), default: "587" },
      { name: "username", label: tr("Username"), placeholder: "you@gmail.com" },
      { name: "password", label: tr("Password / app password"), secret: true },
      { name: "from", label: tc("email", "From"), placeholder: "you@gmail.com" },
      { name: "to", label: tc("email", "To"), placeholder: tr("you@example.com (several: a,b)") },
    ],
    url: (v) => {
      if (!v.host || !v.from || !v.to) return { error: tr("Server, From and To are needed.") };
      const auth = v.username ? `${enc(v.username)}${v.password ? `:${enc(v.password)}` : ""}@` : "";
      return `smtp://${auth}${v.host.trim()}:${v.port || "587"}/?from=${enc(v.from.trim())}&to=${enc(v.to.replace(/\s+/g, ""))}`;
    },
  },
  {
    id: "slack",
    label: "Slack",
    blurb: tr("A message in a Slack channel."),
    steps: [
      tr("Go to api.slack.com/apps → Create New App → From scratch, pick your workspace."),
      tr("Incoming Webhooks → turn it on → Add New Webhook to Workspace → pick the channel."),
      tr("Copy the webhook URL (https://hooks.slack.com/services/…) and paste it here."),
    ],
    fields: [{ name: "webhook", label: tr("Webhook URL"), secret: true, placeholder: "https://hooks.slack.com/services/T…/B…/…" }],
    url: (v) => {
      const m = /hooks\.slack\.com\/services\/([A-Z0-9]+)\/([A-Z0-9]+)\/([A-Za-z0-9]+)/.exec(v.webhook ?? "");
      if (!m) return { error: tr("That doesn't look like a Slack webhook URL (…/services/T…/B…/…).") };
      return `slack://hook:${m[1]}-${m[2]}-${m[3]}@webhook`;
    },
  },
  {
    id: "gotify",
    label: "Gotify",
    blurb: tr("Your own self-hosted push server."),
    steps: [tr("In Gotify: Apps → Create Application, name it Rackward."), tr("Copy its token and your Gotify address.")],
    fields: [
      { name: "server", label: tr("Gotify address"), placeholder: "https://gotify.example.com" },
      { name: "token", label: tr("App token"), secret: true },
    ],
    url: (v) => {
      if (!v.server || !v.token) return { error: tr("Enter the address and the app token.") };
      const { host, http } = splitServer(v.server);
      return `gotify://${host}/${enc(v.token.trim())}${http ? "?disabletls=yes" : ""}`;
    },
  },
  {
    id: "pushover",
    label: "Pushover",
    blurb: tr("Push notifications through Pushover (paid app)."),
    steps: [
      tr("Your user key is on your Pushover dashboard (pushover.net)."),
      tr("Create an Application (bottom of the dashboard), name it Rackward, copy its API token."),
    ],
    fields: [
      { name: "user", label: tr("User key"), secret: true },
      { name: "token", label: tr("API token"), secret: true },
    ],
    url: (v) => (v.user && v.token ? `pushover://shoutrrr:${enc(v.token.trim())}@${enc(v.user.trim())}/` : { error: tr("Enter both keys.") }),
  },
  {
    id: "wecom",
    label: "WeCom （企业微信）",
    blurb: tr("A message in a WeCom group, through its group robot."),
    steps: [
      tr("In WeCom, open the group (or make a new one just for alerts) → group settings (top right) → Group robots （群机器人） → Add robot."),
      tr("Name it Rackward, then copy the webhook address it shows."),
      tr("Paste it here."),
    ],
    fields: [{ name: "webhook", label: tr("Webhook URL"), secret: true, placeholder: "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=…" }],
    url: (v) => {
      const m = /qyapi\.weixin\.qq\.com\/cgi-bin\/webhook\/send\?key=([A-Za-z0-9-]+)/.exec(v.webhook ?? "");
      if (!m) return { error: tr("That doesn't look like a WeCom robot webhook URL (…/webhook/send?key=…).") };
      return `wecom://${m[1]}`;
    },
  },
  {
    id: "feishu",
    label: "Feishu （飞书）",
    blurb: tr("A message in a Feishu group, through its custom bot."),
    steps: [
      tr("In Feishu, open the group → group settings → Bots （群机器人） → Add bot → Custom bot （自定义机器人）."),
      tr("Name it Rackward. If you turn on signature verification （签名校验）, copy the secret too."),
      tr("Copy the webhook address and paste it here."),
    ],
    fields: [
      { name: "webhook", label: tr("Webhook URL"), secret: true, placeholder: "https://open.feishu.cn/open-apis/bot/v2/hook/…" },
      { name: "secret", label: tr("Signing secret"), secret: true, optional: true, help: tr("Only if the bot uses signature verification （签名校验）.") },
    ],
    url: (v) => {
      const m = /open\.feishu\.cn\/open-apis\/bot\/v2\/hook\/([A-Za-z0-9-]+)/.exec(v.webhook ?? "");
      if (!m) return { error: tr("That doesn't look like a Feishu bot webhook URL (…/bot/v2/hook/…).") };
      return `feishu://${m[1]}${v.secret ? `?secret=${enc(v.secret.trim())}` : ""}`;
    },
  },
  {
    id: "dingtalk",
    label: "DingTalk （钉钉）",
    blurb: tr("A message in a DingTalk group, through its custom robot."),
    steps: [
      tr("In DingTalk, open the group → group settings → Group assistant （智能群助手） → Add robot → Custom （自定义）."),
      tr("Name it Rackward. Under security settings, pick signing （加签） and copy the secret — or a keyword every Rackward message contains."),
      tr("Copy the webhook address and paste it here."),
    ],
    fields: [
      { name: "webhook", label: tr("Webhook URL"), secret: true, placeholder: "https://oapi.dingtalk.com/robot/send?access_token=…" },
      { name: "secret", label: tr("Signing secret"), secret: true, optional: true, help: tr("Only if the robot uses signing （加签）, the SEC… value.") },
    ],
    url: (v) => {
      const m = /oapi\.dingtalk\.com\/robot\/send\?access_token=([A-Za-z0-9]+)/.exec(v.webhook ?? "");
      if (!m) return { error: tr("That doesn't look like a DingTalk robot webhook URL (…/robot/send?access_token=…).") };
      return `dingtalk://${m[1]}${v.secret ? `?secret=${enc(v.secret.trim())}` : ""}`;
    },
  },
  {
    id: "webhook",
    label: "Webhook",
    blurb: tr("POST the message to any URL (Home Assistant, n8n, your own script)."),
    steps: [tr("Rackward sends an HTTP POST with the message to this URL.")],
    fields: [{ name: "url", label: "URL", secret: true, placeholder: "https://example.com/hook" }],
    url: (v) => (/^https?:\/\/\S+$/.test(v.url ?? "") ? `generic+${v.url!.trim()}` : { error: tr("Enter an http:// or https:// URL.") }),
  },
  {
    id: "other",
    label: tc("notification service", "Other"),
    blurb: tr("Matrix, Teams, Mattermost and more: a shoutrrr URL."),
    steps: [tr("Any service shoutrrr supports works. Its URL format for each one is at shoutrrr.nickfedor.com → Services.")],
    fields: [{ name: "url", label: tr("Shoutrrr URL"), secret: true, placeholder: "matrix://user:password@host/?rooms=!room" }],
    url: (v) => (/^[a-z][a-z0-9+]*:\/\//i.test(v.url ?? "") ? v.url!.trim() : { error: tr("Enter a URL like service://…") }),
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
      setMsg(r.ok ? { ok: true, text: tr("Test message sent. Check that it arrived, then save.") } : { ok: false, text: r.error ?? tr("failed") });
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
        <p className="muted small">{replace ? tr("Where should {name} send from now on?", { name: replace }) : tr("Pick how you want to get messages:")}</p>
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
              {tr("Cancel")}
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
          {replace ? tr("New {service} settings for {name}", { service: svc.label, name: replace }) : tr("Send alerts with {service}", { service: svc.label })}{" "}
          <button type="button" className="linklike small" onClick={() => setSvc(null)}>
            {tr("pick another")}
          </button>
        </h4>
        <div className="ms-grid">
          {svc.fields.map((f) => (
            <label key={f.name} className="ms-wide">
              {f.label}
              {f.optional && <span className="muted"> {tr("(optional)")}</span>}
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
              {tr("Name")}
              <input value={name} onChange={(e) => setName(e.target.value)} required />
              <span className="muted small">{tr("What rules call it, e.g. phone or discord.")}</span>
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
            {busy === "test" ? tr("Sending…") : tr("Send a test message")}
          </button>
          <button type="submit" className={tested ? "primary" : ""} disabled={busy !== "" || !url}>
            {busy === "save" ? tr("Saving…") : tr("Save")}
          </button>
          {onCancel && (
            <button type="button" onClick={onCancel}>
              {tr("Cancel")}
            </button>
          )}
        </div>
        <p className="muted small">{tr("The settings carry your token: they're stored encrypted and never shown again.")}</p>
      </div>
      <aside className="sp-guide">
        <h4>
          <Icon name="book" size={16} /> {tr("How to set up {service}", { service: svc.label })}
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
  service_down: tr("a checked service stops answering"),
  guest_stopped: tr("a VM or container stops"),
  device_down: tr("a device is reported offline"),
  device_gone: tr("a device disappears from the network"),
  link_down: tr("a cable or link goes down"),
  health_degraded: tr("a disk, pool, storage, VPN tunnel or certificate is in trouble"),
  ups_on_battery: tr("a UPS loses mains power and runs on its battery"),
  ups_low_battery: tr("a UPS's battery is low (it will shut down soon)"),
  media_stage_down: tr("a media app stops working"),
  media_request_stuck: tr("a media request gets stuck"),
  device_new: tr("a new device appears"),
  ip_changed: tr("a device's IP address changes"),
  link_moved: tr("a device moves to another port"),
  health_warning: tr("an early health warning (disk filling up, certificate expiring soon)"),
  media_request_available: tr("a requested movie or show is ready to watch"),
  ip_conflict: tr("two devices use the same IP address"),
  ip_conflict_cleared: tr("an IP address is no longer shared"),
  own_blocked: tr("CrowdSec blocks one of your own devices or your internet address"),
  own_unblocked: tr("CrowdSec lets one of your own devices in again"),
  exposure_new: tr("something new is reachable from the internet (a port forward, a tunnel name, UPnP)"),
  exposure_gone: tr("something is no longer reachable from the internet"),
  backup_failed: tr("a backup, replication, sync or verify job fails, or a script says so"),
  backup_missing: tr("a VM, container or dataset has no recent backup, or a script didn't call"),
  restore_test_due: tr("it is time to try a restore from your backups"),
  version_changed: tr("a device's firmware, an app or a container image changed version"),
  config_changed: tr("a device's configuration changed (a setting changed by hand, a guest edited)"),
  warranty_ending: tr("an asset's warranty ends soon (Assets page), once per date"),
  wifi_roamed: tr("a device on Wi-Fi moves to another access point (phones do it all day: pick a rule with care)"),
  login_failures: tr("someone keeps failing to log in: 5 failed logins or SSH attempts from one address in 10 minutes"),
  port_down: tr("any switch port goes down"),
  port_up: tr("any switch port comes up"),
  port_speed: tr("a port changes speed"),
  port_flapping: tr("a port keeps going up and down (6 times in 30 minutes)"),
  source_failing: tr("Rackward can't read a source, 3 scans in a row"),
  source_answers: tr("Rackward can read that source again"),
  update_available: tr("an update is available for a system, an app or a container image"),
  security_issue: tr("a serious security hole becomes known in something you run (needs online version checks)"),
};
export const NOTICE_KINDS = ["device_new", "ip_changed", "link_moved", "media_request_available", "ip_conflict", "ip_conflict_cleared", "exposure_new", "exposure_gone", "backup_failed", "backup_missing", "restore_test_due", "version_changed", "config_changed", "warranty_ending", "wifi_roamed", "login_failures", "port_down", "port_up", "port_speed", "port_flapping", "source_failing", "source_answers", "update_available", "security_issue"];
export const PROBLEM_KINDS = Object.keys(KIND_TEXT).filter((k) => !NOTICE_KINDS.includes(k));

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
  const [remind, setRemind] = useState(rule?.remind_s ?? 0);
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
    remind_s: remind,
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
  const draft = useDraft(editing ? null : "alert-rule-new", { name, kinds, to, device, service, cooldown, immediate, remind }, (d) => {
    setName(d.name);
    setKinds(d.kinds);
    setTo(d.to.filter((t) => targets.some((x) => x.name === t)));
    setDevice(d.device);
    setService(d.service);
    setCooldown(d.cooldown);
    setImmediate(d.immediate);
    setRemind(d.remind ?? 0);
  });
  const save = async (e: FormEvent) => {
    e.preventDefault();
    if (editing) {
      await saver.flush();
      if (saver.state !== "error" && !saver.invalid) onSaved();
      return;
    }
    if (taken.includes(name.trim())) return setErr(tr("A rule with that name exists."));
    if (!okCooldown) return setErr(tr("Cooldown: 0 to 1440 minutes."));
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
      <h4>{editing ? tr("Edit {name}", { name: rule.name }) : tr("Add a rule")}</h4>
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
            setRemind(0);
          }}
        />
      )}
      <div className="ms-grid">
        <label className="ms-wide">
          {tr("Name")}
          <input value={name} onChange={(e) => setName(e.target.value)} disabled={editing} required placeholder={tr("Critical services")} />
        </label>
      </div>
      <h5 className="al-h5">{tr("Tell me when… (with a message when it's fixed)")}</h5>
      <div className="al-kinds">{PROBLEM_KINDS.map(box)}</div>
      <h5 className="al-h5">{tr("…or once when (no follow-up)")}</h5>
      <div className="al-kinds">{NOTICE_KINDS.map(box)}</div>
      <h5 className="al-h5">{tr("Send to")}</h5>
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
        <summary>{tr("Only for some devices or services, cooldown, reminders, urgent")}</summary>
        <div className="ms-grid">
          <label>
            {tr("Only these devices")}
            <input value={device} onChange={(e) => setDevice(e.target.value)} placeholder="plex, pve-*" />
            <span className="muted small">{tr("Names, comma separated; * matches anything. A VM also matches its host's name. Empty = all.")}</span>
          </label>
          <label>
            {tr("Only these services")}
            <input value={service} onChange={(e) => setService(e.target.value)} placeholder="HTTP*, SSH" />
            <span className="muted small">{tr("Service names as on the Services page. Empty = all.")}</span>
          </label>
          <label>
            {tr("Cooldown (minutes)")}
            <input inputMode="numeric" value={cooldown} onChange={(e) => setCooldown(e.target.value)} />
            <span className="muted small">{tr("After a message about something, wait this long before another about the same thing.")}</span>
          </label>
          <div className="rm-field">
            {tr("Remind me while it lasts")}
            <RemindPick key={draft.restored ? "draft" : "new"} value={remind} label={tr("Remind me while it lasts")} onChange={setRemind} />
            <span className="muted small">{tr("Until it is over, or somebody acknowledges the alert.")}</span>
          </div>
          <label className="small ms-wide">
            <input type="checkbox" checked={immediate} onChange={(e) => setImmediate(e.target.checked)} />{" "}
            {tr("Urgent: send as soon as it happens, without the ~1 minute Rackward normally waits to find the root cause and group related problems. For a few critical services; pair it with “Only these devices”.")}
          </label>
        </div>
      </details>
      {err && <p className="error">{err}</p>}
      <div className="svc-actions">
        {editing ? (
          <>
            <button type="submit" className="primary">
              {tr("Done")}
            </button>
            <SaveStatus state={saver.state} error={saver.error} />
            {(saver.invalid || !okCooldown) && (
              <span className="warn-text small">{tr("Not saved until it has something to tell, somewhere to send it and a cooldown of 0 to 1440 minutes.")}</span>
            )}
          </>
        ) : (
          <>
            <button type="submit" className="primary" disabled={busy || kinds.length === 0 || to.length === 0 || name.trim() === ""}>
              {busy ? tr("Saving…") : tr("Add the rule")}
            </button>
            <button type="button" onClick={() => (draft.clear(), onCancel())} title={tr("Close and forget what was set")}>
              {tr("Discard")}
            </button>
          </>
        )}
      </div>
    </form>
  );
}
