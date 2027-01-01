// What reads Rackward with a token (M27, decision 0145): each program's configuration for this server, ready to copy.
// Users and access shows them; docs/integrations.md has the same ones, and its Go tests compare them.
import { t } from "./i18n";
import type { User } from "./api";

/** The view-only user that programs get their tokens from, made with the first one. */
export const MONITORING = "monitoring";

export type ProgramId = "homepage" | "prometheus" | "homeassistant" | "uptimekuma" | "telegraf" | "zabbix" | "other";

export interface Program {
  id: ProgramId;
  label: string;
  /** What its token is called, unless someone types another name. */
  token: string;
  scopes: ("read" | "metrics")[];
  /** What it reads, in a line. */
  about: string;
}

export const programs: Program[] = [
  { id: "homepage", label: "Homepage", token: "Homepage", scopes: ["read"], about: t("A widget with what's up, what's down and the open alerts.") },
  { id: "prometheus", label: "Prometheus / Grafana", token: "Prometheus", scopes: ["metrics"], about: t("Every device, service, disk and backup as metrics, every 30 seconds.") },
  { id: "homeassistant", label: "Home Assistant", token: "Home Assistant", scopes: ["read"], about: t("Sensors for what's down, open alerts and a UPS on battery.") },
  { id: "uptimekuma", label: "Uptime Kuma", token: "Uptime Kuma", scopes: ["read"], about: t("Monitors that go down when a device is down or an alert is open.") },
  { id: "telegraf", label: "Telegraf / InfluxDB", token: "Telegraf", scopes: ["metrics"], about: t("Telegraf reads the metrics and passes them on to InfluxDB.") },
  { id: "zabbix", label: "Zabbix", token: "Zabbix", scopes: ["metrics"], about: t("One HTTP agent item, and dependent items for the values you want.") },
  { id: "other", label: t("Another program"), token: "", scopes: ["read"], about: t("Anything that can send a header and read JSON or CSV.") },
];

/** A token name nobody has yet: "Homepage", then "Homepage 2". */
export function freeName(name: string, taken: string[]): string {
  const used = new Set(taken.map((x) => x.toLowerCase()));
  if (!used.has(name.toLowerCase())) return name;
  for (let n = 2; ; n++) if (!used.has(`${name} ${n}`.toLowerCase())) return `${name} ${n}`;
}

/** Who a program's token can belong to: the view-only users that are on, "monitoring" first; null = make "monitoring" now. */
export function tokenOwners(users: User[]): (User | null)[] {
  const is = (u: User) => u.name.toLowerCase() === MONITORING;
  const on = users.filter((u) => u.role === "viewer" && u.enabled);
  const list: (User | null)[] = [...on.filter(is), ...on.filter((u) => !is(u))];
  return users.some(is) ? list : [null, ...list];
}

/** What was typed as Rackward's address, as programs need it; "" = not an address. */
export function cleanAddress(typed: string): string {
  try {
    const u = new URL(typed.trim());
    return u.protocol === "http:" || u.protocol === "https:" ? u.origin : "";
  } catch {
    return "";
  }
}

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

/** Home Assistant's secrets.yaml line. */
export function homeAssistantSecret(token: string): string {
  return `rackward_bearer: "Bearer ${token}"`;
}

/** Saves the token where the scrape job looks for it. */
export function prometheusTokenCommand(token: string): string {
  return `printf '%s' '${token}' | sudo tee /etc/prometheus/rackward.token > /dev/null`;
}

/** Uptime Kuma's fields for a monitor that goes down when a number in the summary isn't 0. */
export function uptimeKumaFields(origin: string, token: string, field: string): { label: string; value: string }[] {
  return [
    { label: t("Monitor Type"), value: "HTTP(s) - Json Query" },
    { label: "URL", value: `${origin}/api/summary` },
    { label: t("Json Query Expression"), value: field },
    { label: t("Expected Value"), value: "0" },
    { label: t("Headers"), value: JSON.stringify({ Authorization: `Bearer ${token}` }) },
  ];
}

/** Telegraf's prometheus input on /metrics. */
export function telegrafSnippet(origin: string, token: string): string {
  return `[[inputs.prometheus]]
  urls = ["${origin}/metrics"]
  bearer_token_string = "${token}"
  interval = "60s"`;
}

/** Zabbix: the HTTP agent item every other item depends on. */
export function zabbixFields(origin: string, token: string): { label: string; value: string }[] {
  return [
    { label: t("Type"), value: "HTTP agent" },
    { label: t("Key"), value: "rackward.metrics" },
    { label: t("Type of information"), value: "Text" },
    { label: "URL", value: `${origin}/metrics` },
    { label: t("Header name"), value: "Authorization" },
    { label: t("Header value"), value: `Bearer ${token}` },
    { label: t("Update interval"), value: "1m" },
  ];
}

/** Patterns for Zabbix's "Prometheus pattern" step, one dependent item each. */
export const zabbixPatterns = [
  { what: t("Is a device up (1) or down (0)"), pattern: 'rackward_device_up{device="nas-01"}' },
  { what: t("Open alerts"), pattern: 'rackward_alerts_open{state="open"}' },
  { what: t("How full a storage is, 0 to 1"), pattern: 'rackward_storage_used_ratio{name="tank"}' },
];

/** The inventory as a file, from a shell. */
export function curlSnippet(origin: string, token: string): string {
  return `curl -H "Authorization: Bearer ${token}" ${origin}/api/summary
curl -H "Authorization: Bearer ${token}" -o devices.csv ${origin}/api/devices.csv`;
}
