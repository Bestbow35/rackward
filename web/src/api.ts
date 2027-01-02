import type { Gear, OwnGear } from "./gear";
import { language, tr } from "./i18n";
// Types mirror internal/api (inventory.go, auth.go, stream.go).

export type DeviceKind = "switch" | "router" | "ap" | "server" | "nas" | "unmanaged" | "client" | "other";
export type Status = "up" | "down" | "unknown";
export type LinkSource = "lldp" | "lacp" | "fdb" | "manual";

export interface Point {
  x: number;
  y: number;
}

/** How a device's card looks on the map, when not as usual (decision 0123). */
export interface MapCard {
  w?: number; // map pixels; none: as wide as usual
  h?: number; // none: as tall as what it lists; a shorter one scrolls
  look?: ("all" | "no-running" | "no-pools" | "no-drives")[]; // listed in full, folded away
}

export interface TopoNode {
  id: string;
  wifi_only?: boolean; // on the map only because every Wi-Fi device was asked for
  anchor?: string; // a pinned Wi-Fi device: the access point it was on when put there. One that follows its switch: the zone it got this place in
  name: string;
  hardware?: string; // in the showcase, where names are made up: the model number the real one holds
  kind: DeviceKind;
  vendor?: string;
  model?: string;
  model_name?: string;
  mgmt_ip?: string;
  status: Status;
  present: boolean;
  observed?: boolean;
  source: string;
  sources: string[];
  ports: number;
  guests?: { total: number; running: number };
  health?: HealthBadge; // disks, pools, storage, backups (M7)
  position: Point | null;
  card?: MapCard;
  bmc?: BMCRef; // its iLO / iDRAC (decision 0019)
  bmc_of?: BMCHost; // it is the iLO / iDRAC of this
  no_data?: NoData;
  vpn?: { source: string; address?: string; online: boolean }; // in a private network over the internet too (decision 0178)
}

/** What is shown is old: the source that reports it doesn't answer (decision 0115). */
export interface NoData {
  since: string; // when it was last seen
  source: string; // the source that doesn't answer
}

// --- management controllers (decision 0019; internal/api/bmc.go) ---

/** A host's management controller (iLO, iDRAC, IPMI), as seen on the host. */
export interface BMCRef {
  device_id: string;
  name: string;
  vendor?: string;
  mgmt_ip?: string;
  status: "up" | "down" | "unknown" | "gone";
}

/** The machine a controller manages: a device, or a rack item that isn't one. */
export interface BMCHost {
  device_id?: string;
  item_id?: number;
  name: string; // "" = an unnamed rack item: name it from its preset
  vendor?: string;
  item_kind?: string;
  item_preset?: string;
}

export interface BMC {
  device_id: string;
  host_device_id?: string;
  host_item_id?: number;
}

// --- health (M7; internal/api/health.go) ---

export type HealthStatus = "unknown" | "ok" | "warning" | "degraded";
export type HealthKind = "restart" | "disk" | "pool" | "storage" | "filesystem" | "backup" | "cert" | "gateway" | "vpn" | "vpn_key" | "container" | "dns" | "ups" | "battery" | "sensor" | "psu" | "printer";

export interface HealthBadge {
  status: HealthStatus;
  ok: number;
  warning: number;
  degraded: number;
  unknown: number;
}

export interface HealthDTO {
  device_id: string;
  device_name: string;
  kind: HealthKind;
  name: string;
  status: HealthStatus;
  summary: string;
  reasons: string[];
  used_pct?: number;
  life_left_pct?: number;
  temp_c?: number;
  last_scrub?: string;
  last_success?: string;
  not_after?: string; // cert (M11)
  /** When it will be full at the rate it grows (decision 0133): the date, "full in about 3 weeks", what that rests on. */
  full_at?: string;
  full_in?: string;
  full_why?: string;
  detail?: Record<string, unknown>;
  source: string;
  since: string;
  read_at: string;
  /** The user said it is fine as it is (decision 0190): status is ok, was how bad it is. Lapsed: it counts again. */
  accepted?: { note?: string; by?: string; at: string; lapsed?: boolean };
  was?: HealthStatus;
}

export interface End {
  device_id: string;
  interface: string;
  label: string;
  bond?: string;
  is_bond?: boolean; // this interface is the aggregate, rather than a member
  speed_mbps?: number;
  ports?: string[]; // heard on a bond: the cable is in one of these
  bond_members?: string[]; // labels of all members, no pairing across the two ends
}

export interface TopoLink {
  aggregate_only?: boolean; // learned groups with unknown physical pairing
  id: string;
  a: End;
  b: End;
  source: LinkSource;
  confidence: number;
  status: "up" | "down";
  speed_mbps?: number;
  evidence?: string[];
  first_seen: string;
  last_seen: string;
  no_data?: NoData;
}

/** A device on Wi-Fi: the access point it's on, as the controller says (decision 0045). */
export interface WirelessLink {
  ap_id: string;
  ap_name: string;
  device_id: string;
  device_name: string;
  band?: "2.4" | "5" | "6";
  channel?: number;
  signal_dbm?: number; // none: nothing measured it
  quality?: "excellent" | "good" | "fair" | "weak" | "very weak";
  tx_mbps?: number;
  rx_mbps?: number;
  source: string;
  read_at: string;
  by_hand?: boolean; // said by hand, not reported (decision 0136)
}

/** A user-drawn frame on the map. Only direct members are stored, by device ID. */
export interface MapZone extends Point {
  id: string;
  name: string;
  color: string;
  parent?: string;
  w: number;
  h: number;
  locked: boolean;
  follow?: boolean; // the clients plugged into its switches belong to it too, without being members (decision 0205)
  members: string[];
}

/** A device and the machine it is plugged into over USB. Not a cable. */
export interface AttachedLink {
  device_id: string;
  device_name: string;
  host_id: string;
  host_name: string;
  type: "usb";
}

export interface Topology {
  zones?: MapZone[];
  zone_positions?: Record<string, Point & { anchor?: string }>; // of zone members now off the map, and of clients that followed their switch into the zone in anchor
  no_zone?: string[]; // set to "No zone" by hand: they don't follow their switch
  no_room?: Record<string, string>; // worked out by the map, never sent: those that stay out of the zone their switch is in, until it has room
  nodes: TopoNode[];
  links: TopoLink[];
  wireless: WirelessLink[];
  wifi_more: number; // devices on those access points that only ?wifi=1 shows
  attached?: AttachedLink[]; // what is plugged in over USB; an older server sends none
  last_cycle: string | null;
  wifi_groups: WiFiGroup[];
}

/** An access point's Wi-Fi group on the map (decision 0059): the grid its Wi-Fi devices are set out in, sorted by name. */
export interface WiFiGroup {
  ap_id: string;
  by: "rows" | "columns";
  count: number;
  gap_x: number;
  gap_y: number;
  dx: number; // the grid's top-left corner, relative to the access point
  dy: number;
  out: string[]; // taken out by hand: they stay out until added back
}

export interface DeviceDTO {
  id: string;
  name: string;
  kind: DeviceKind;
  hostname?: string;
  vendor?: string;
  model?: string;
  model_code?: string;
  model_name?: string;
  serial?: string;
  os?: string;
  os_version?: string;
  mgmt_ip?: string;
  macs?: string[];
  parent_id?: string;
  guest_kind?: "vm" | "lxc" | "container" | "app";
  guest_id?: string;
  image?: string; // a container's image (M14)
  image_digest?: string; // its registry digest
  status: Status;
  present: boolean;
  observed?: boolean;
  source: string;
  sources: string[];
  manual_fields: string[];
  reported_name?: string; // its source's name, when the user gave it another (decision 0142)
  reported_kind?: DeviceKind; // its source's kind, when the user chose another (decision 0209)
  first_seen: string;
  last_seen: string;
  no_data?: NoData;
  /** A guest that may be off (decision 0141). */
  fine_off?: boolean;
  usage?: UsageDTO;
}

/** What a machine uses now (decision 0156); what its sources don't say is left out. */
export interface UsageDTO {
  cpu_pct?: number; // of all its cores
  cpus?: number;
  load1?: number;
  mem_used?: number; // bytes
  mem_total?: number;
  mem_pct?: number;
  started?: string;
  outside?: boolean; // memory as its host sees it
  read_at: string;
}

export interface DOM {
  tx_dbm?: number;
  rx_dbm?: number;
  temp_c?: number;
  vendor?: string;
  part?: string;
  type?: string;
}

export interface InterfaceDTO {
  name: string;
  label?: string;
  display: string;
  aliases?: string[];
  mac?: string;
  kind?: string;
  port_index?: number;
  speed_mbps?: number;
  oper_up: boolean;
  poe_watts?: number;
  native_vlan?: number;
  tagged_vlans?: number[];
  vlan_all?: boolean; // passes every VLAN tag (M16)
  bond_parent?: string;
  bridge?: string;
  dom?: DOM;
  source: string;
}

export interface DeviceLink extends TopoLink {
  local: End;
  remote: End;
  remote_name: string;
}

export interface EventDTO {
  id: number;
  ts: string;
  kind: string;
  device_id?: string;
  link_id?: string;
  subject?: string;
  summary: string;
  before?: Record<string, unknown>;
  after?: Record<string, unknown>;
}

/** A manually confirmed NAS address. A zero port leaves the physical socket unknown. */
export interface NASPort {
  mac: string;
  port: number;
}

export interface DeviceDetail extends DeviceDTO {
  nas_ports?: NASPort[];
  wireless: WirelessLink[]; // the access point it's on, or every device on it
  attached?: AttachedLink[]; // the machine it's on over USB, or what is on it
  parent_name?: string;
  interfaces: InterfaceDTO[];
  addresses: { ip: string; prefix_len?: number; interface?: string }[];
  links: DeviceLink[];
  guests: DeviceDTO[];
  events: EventDTO[];
  services: ServiceDTO[];
  checks_off?: boolean; // services.checks: false in the config (M30)
  unchecked?: UncheckedDTO; // a running container without a service: why
  added_ports?: AddedPortDTO[]; // added by hand, no service there (yet)
  can_add_port?: boolean; // discovery runs, so a port added by hand is looked at
  health: HealthDTO[];
  health_badge?: HealthBadge;
  shares?: FolderDTO[]; // a NAS's shared folders or datasets (decision 0194)
  volumes?: FolderDTO[]; // the volumes, arrays and pools those are on
  bmc?: BMCRef;
  bmc_of?: BMCHost;
}

export interface FolderDTO {
  name: string;
  in?: string; // the volume, array or pool it is on
  source: string;
  used?: number; // bytes; left out when the NAS doesn't say
  free?: number;
}

// --- faceplates (M4; internal/faceplate, internal/api/ports.go) ---

export interface FaceplateGroup {
  type: string;
  count: number;
  rows?: number;
  order?: "sequential" | "odd-top" | "even-top" | "bottom-up";
  start?: number;
  cluster?: number;
  label?: string;
  /** Starts the group on a new line of the panel (decision 0083). */
  break?: boolean;
  /** Empty port widths before the group. */
  gap?: number;
  /** Under the group before it, not beside it (decision 0195). */
  below?: boolean;
  /** Controller port indices in physical order, when they differ from the socket positions. */
  port_indices?: number[];
  /** Per position, in order: a port pinned there and/or a name for it. */
  ports?: PortSpec[];
  name_pattern?: string;
  name_patterns?: Record<string, string>;
}

export interface PortSpec {
  interface?: string;
  label?: string;
}

export interface Layout {
  model: string;
  height_u: number;
  groups: FaceplateGroup[];
  look?: string;
}

export interface Slot {
  slot: number;
  /** Network port position (what collectors report as port_index); absent on a console group. */
  index?: number;
  number: number;
  row: number;
  col: number;
  label: string;
  kind: string;
  name?: string;
  poe?: boolean;
  /** Management-only in the port catalog, independent of the gear socket key. */
  mgmt_only?: boolean;
  /** The position's name for people ("1gb 12", "Uplink"). */
  title?: string;
  /** The live port the user pinned here. */
  pinned?: string;
  interface?: string;
  matched_by?: string;
  /** This position in the gear library: "p7", "ndc.p1". */
  socket?: string;
}

export interface Block {
  type: string;
  label?: string;
  rows: number;
  cols: number;
  cluster_cols?: number;
  break?: boolean;
  gap?: number;
  /** Under the block before it (decision 0195). */
  below?: boolean;
  ports: Slot[];
}

export interface ModelMatch {
  by: string;
  input: string;
  sku?: string;
  name?: string;
  slug?: string;
  manufacturer?: string;
  model?: string;
  part_number?: string;
}

export type FaceplateSource = "gear" | "override" | "local-hint" | "hint" | "photo" | "rule" | "catalog" | "generic";

export interface Faceplate {
  source: FaceplateSource;
  approximate: boolean;
  hint_file?: string;
  rule?: string;
  match: ModelMatch | null;
  height_u: number;
  /** The front's finish and shape ("silver screen right"). */
  look?: string;
  groups: Block[];
  extra: string[];
  layout: Layout | null;
  override?: { device_id: string; model?: string; parts?: Record<string, string>; layout?: Layout; updated_at: string };
  /** Its model in the gear library. */
  gear?: string;
  /** That model has a measured front, drawn as it really looks. */
  drawn?: boolean;
}

export interface PortDTO extends InterfaceDTO {
  physical: boolean;
  slot?: number;
  controller_id?: string; // dedicated jack on the chassis, owned by a separate controller
  links: DeviceLink[];
  jacks?: JackRef[]; // M23: wall jacks whose cable ends here
}

export interface Ports {
  device_id: string;
  name: string;
  kind: DeviceKind;
  faceplate: Faceplate | null;
  ports: PortDTO[];
  management_port?: PortDTO;
  unattached: DeviceLink[];
}

/** A layout to start a panel from (GET /api/faceplates/layouts, decision 0083). */
export interface LayoutTemplate {
  source: "hint" | "local-hint";
  vendor: string;
  name: string;
  ports: number;
  layout: Layout;
}

export interface SavedLayout {
  device_id: string;
  name: string;
  ports: number;
  layout: Layout;
}

export interface FaceplateRow {
  id: string;
  name: string;
  kind: DeviceKind;
  vendor?: string;
  model?: string;
  model_code?: string;
  match: ModelMatch | null;
  source: FaceplateSource;
  approximate: boolean;
  ports: number;
  placed: number;
  extra: number;
  overridden: boolean;
  gear?: string; // its model in the gear library (decision 0118)
  height_u?: number; // rack units from the layout or catalog
}

// --- racks (decision 0019; internal/api/racks.go) ---

export type RackItemKind =
  | "server" | "storage" | "switch" | "router" | "patch" | "ups" | "battery" | "pdu"
  | "kvm" | "console" | "shelf" | "cable" | "blank" | "fan" | "computer" | "other";

export interface RackItem {
  id: number;
  rack_id: number; // 0: it is in a room
  room_id?: number; // the room it is in, instead of a rack (decision 0215)
  spot?: string; // where in the room: "TV stand"
  kind: RackItemKind; // the hardware type
  panel_id?: string; // optional patch panel ID, e.g. A for ports A1, A2, …
  device_id?: string; // linked inventory device: live status and ports
  label?: string;
  model?: string;
  preset?: string; // hardware library look (hardware.ts)
  ports?: number;
  position: number; // lowest unit, U1 = bottom; in a media box the lowest hole
  height: number; // units, or holes
  /** In a media box (decision 0154): "" lies flat, or stands upright. */
  mount?: "" | "upright";
  /** In a media box: left, right or "" the middle. */
  across?: "" | "left" | "right";
  /** In a media box: the thirds of its width it takes, 1–3 (none = two flat, one upright). */
  cols?: number;
  /** In a media box: where its ports face ("" = up, or toward the middle when upright). */
  edge?: "" | "top" | "bottom" | "left" | "right";
  orientation?: "" | "horizontal" | "vertical"; // display on a rack shelf, empty follows the model
  shelf_id?: number; // stands on this item: its position, height and side are the shelf's (decision 0111)
  slot?: number; // its place on the shelf, 0 = left
  side?: "front" | "rear"; // the rails it's on
  depth?: "" | "full" | "half"; // "" = by kind; full depth blocks the other side too
  gear?: string; // exact model of the gear library (decision 0119); a linked device's own model goes first
  parts?: Record<string, string>; // its add-ons, slot → part, only what isn't usual
}

/** The last rack change, while it can still be undone. */
export interface RackUndo {
  id: number;
  what: string;
  at: string;
}

export interface Rack {
  id: number;
  name: string;
  units: number;
  width: 19 | 10; // inches: standard or mini rack
  form?: "box" | "din"; // a media box: units are the holes of its backboard; DIN rails: units are the rails
  room_id?: number; // the room it stands in
  items: RackItem[];
}

/** A room, or a place outside (decision 0215). Its items are only those not in a rack. */
export interface HomeRoom {
  id: number;
  name: string;
  group?: string; // "Upstairs"
  items: RackItem[];
}

export type RackItemInput = Omit<RackItem, "id">;

/** A patch cord between two drawn ports in one rack (port = interface name or a drawn key: "12", "p7", "s2"). */
export interface RackCable {
  id: number;
  a_item: number;
  a_port: string;
  b_item?: number; // none: the cable leaves the rack, to exit
  b_port?: string;
  b_room?: number; // it ends at this room, no gear chosen; exit is the room's name
  exit?: string;
  color: string;
  label?: string;
  media?: "" | "copper" | "fiber" | "dac";
  speed_mbps?: number; // 0 = from the live link
  link_id?: string; // the discovered link it carries
  jack_id?: number; // M23: the wall jack (a floor item) it runs to; exit names it
  jack_port?: number;
}

export interface CatalogEntry {
  slug: string;
  manufacturer: string;
  model: string;
  part_number?: string;
  u_height: number;
  ports: number;
}

export interface Session {
  mode: "password" | "proxy" | "none";
  authenticated: boolean;
  user?: string;
  role?: "admin" | "viewer"; // once signed in: a viewer only looks (decision 0145)
  demo?: boolean; // serve --demo: the built-in fake lab
  setup?: boolean; // no admin account yet: the first visitor creates it (decision 0027)
  account?: "app" | "config"; // where the password in use lives
  sign_in_app?: string; // not signed in: the app the sign-in page offers (decision 0146)
  via?: string; // the app this person signed in with
  recovery?: boolean; // a recovery code exists: a forgotten password can be reset here (decision 0044)
  ui?: string; // the web build the server serves; differs from this page's after an update
}

/** An answer that made a recovery code: shown once, only its hash is kept. */
export type AccountResult = Session & { recovery_code?: string };

/** The start page and the sidebar's pinned pages (internal/api/settings.go). */
export interface UISettings {
  default_page: string;
  nav: string[] | null; // null = the app's own choice
  setup_skipped?: string[]; // steps of Get started someone skipped
  own_icon_first?: boolean; // Home cards: the app's own icon before the bundled one (M32)
  /** Home widgets that call internet services are allowed (M34, off by default). */
  internet_widgets?: boolean;
  /** Those widgets and the hosts they call (read-only; the server's list). */
  internet_services?: InternetService[];
}

export interface InternetService {
  slug: string;
  name: string;
  calls: string[];
  /** It can also use a source that already calls the service, with the switch off. */
  source?: boolean;
}

export type PortMapFormat = "pdf" | "csv" | "cables";

export interface CycleInfo {
  started: string;
  took_ms: number;
  devices: number;
  links: number;
  events: number;
  failed?: string[];
}

export type CheckStatus = "unknown" | "up" | "down" | "paused";
export type UptimeWindow = "24h" | "7d" | "30d";

export interface CheckDTO {
  kind: "tcp" | "http" | "icmp";
  target: string;
  interval_s: number;
  timeout_s: number;
  expect?: string;
  enabled: boolean;
  insecure: boolean;
  manual: boolean;
  status: CheckStatus;
  fails: number;
  since: string | null;
  last_ts: string | null;
  last_ok: boolean;
  last_latency_ms: number | null;
  last_detail?: string;
}

export interface UptimeBar {
  start: string;
  ok: number;
  fail: number;
  pct: number | null;
}

export interface ServiceDTO {
  id: number;
  device_id?: string;
  device_name?: string;
  device_present: boolean;
  name: string;
  port?: number;
  protocol?: string;
  source: "scan" | "manual" | string;
  first_seen: string | null;
  last_seen: string | null;
  check: CheckDTO;
  uptime: Record<UptimeWindow, number | null>;
  p95_ms: number | null;
  bars?: UptimeBar[];
}

/** A port added by hand where no service was found (yet). */
export interface AddedPortDTO {
  port: number;
  looking: boolean; // added just now
}

/** A running container without a service, and why (decision 0125). */
export interface UncheckedDTO {
  device_id: string;
  name: string;
  host_id?: string;
  host_name?: string;
  reason: "looking" | "no_answer" | "host_network" | "no_address" | "shares" | "loopback" | "udp" | "unknown" | "no_ports";
  with?: string; // shares: the container whose network it uses
  ports?: number[]; // no_answer: the ports that were tried by name
  added?: AddedPortDTO[]; // those of it that were added by hand
}

export interface RemovedService {
  device_id: string;
  device_name: string;
  port: number;
  host?: string; // it was a domain name (decisions 0143, 0169)
  name: string;
  removed_at: string;
}

export interface ServiceList {
  window: UptimeWindow;
  now: string;
  summary: { up: number; down: number; unknown: number; paused: number };
  services: ServiceDTO[];
  checks_off?: boolean; // services.checks: false in the config (M30)
  unchecked?: UncheckedDTO[]; // running containers without a service
  removed?: RemovedService[]; // removed by hand: discovery leaves them alone
  can_add_port?: boolean; // discovery runs, so a port added by hand is looked at
}

export interface CheckResultDTO {
  ts: string;
  ok: boolean;
  latency_ms: number | null;
  detail?: string;
}

export interface ServiceDetail extends ServiceDTO {
  window: UptimeWindow;
  results: CheckResultDTO[];
}

export interface ServiceEdit {
  enabled?: boolean;
  kind?: CheckDTO["kind"];
  target?: string;
  expect?: string;
  interval_s?: number;
  timeout_s?: number;
  insecure?: boolean;
  reset?: boolean;
}

export interface ChecksInfo {
  at: string;
  ran: number;
  up: number;
  down: number;
  events: number;
}

// Media stack (M6b, internal/api/media.go).
export interface MediaIssue {
  level: "error" | "warning" | "info";
  source?: string;
  message: string;
}
/** Which folders the Proxmox containers have, and where the media apps keep things (decision 0099). */
export interface MediaGuestDTO {
  device_id: string;
  name: string;
  kind: "lxc" | "vm";
  id: string;
  host_id?: string;
  host?: string;
  ips: string[];
  known: boolean; // its config was read: mounts are all it has
  mounts: { key: string; source: string; path: string; read_only?: boolean }[];
}
export interface MediaAppFoldersDTO {
  app: string;
  kind: string;
  device_id?: string;
  downloads: string[];
  movies: string[];
  tv: string[];
  music: string[];
  books: string[];
}
export interface MediaFoldersDTO {
  guests: MediaGuestDTO[];
  apps: MediaAppFoldersDTO[];
}
export interface MediaStat {
  label: string;
  value: string;
  bad?: boolean;
}
/** A media server's library scan: running (percent when it says how far), or how the last one ended. */
export interface MediaScanDTO {
  running: boolean;
  percent?: number;
  ended_at?: string;
  result?: "ok" | "failed" | "cancelled";
}
export interface MediaAppDTO {
  name: string;
  kind: string;
  role: "requests" | "manage" | "indexers" | "proxy" | "download" | "process" | "library" | "asks";
  url: string;
  version?: string;
  status: "up" | "down";
  health: "ok" | "degraded" | "down";
  error?: string;
  since?: string;
  checked_at?: string;
  device_id?: string;
  service_id?: number;
  issues: MediaIssue[];
  stats: MediaStat[];
  requests: number;
  stuck: number;
  // A download client: the downloads on the NAS. areas make up used; within
  // hold them without a size of their own; both empty: not found.
  nas?: { areas: string[]; within: string[]; used: number; snapshots: number };
  scan?: MediaScanDTO;
  /** A media server with a music library. */
  music?: boolean;
  /** Radarr, Sonarr, Lidarr or Chaptarr without a library folder yet. */
  no_root?: boolean;
  /** People ask for titles in it: Seerr, or a media server that takes requests itself (decision 0127). */
  takes_requests?: boolean;
  /** A custom app of which nothing says whether it is up; status then says "up" (decision 0134). */
  unchecked?: boolean;
  /** A custom app's own icon, for light and for dark backgrounds (decision 0138). */
  icon?: string;
  icon_dark?: string;
}
export interface MediaEdgeDTO {
  from: string;
  to: string;
  role: string;
  detail: string;
}
export interface MediaStep {
  stage: string;
  app?: string;
  at: string;
}
export interface MediaRequestDTO {
  key: string;
  app: string;
  id: number;
  type: "movie" | "tv" | "music" | "book";
  title: string;
  year?: number;
  stage: string;
  stage_app?: string;
  since?: string;
  stuck?: boolean;
  blocked?: string;
  reason?: string;
  progress?: number;
  detail?: string;
  /** Where its file is in the library, once Radarr / Sonarr has it. */
  path?: string;
  /** Where the download client has it while it downloads or waits to be moved. */
  download_path?: string;
  /** The Sonarr / Radarr app that handles it, and its page there ("/movie/603"). */
  manager?: string;
  manager_path?: string;
  /** The app says something holds it up (detail), though not for long enough to be stuck. */
  held?: boolean;
  /** Someone has to add it by hand (detail says why): it is in no Radarr or Sonarr on this page (decision 0127). */
  waits?: boolean;
  /** No request behind it: Radarr / Sonarr found it itself, and `app` is that app. */
  monitored?: boolean;
  requested_at?: string;
  available_at?: string;
  steps: MediaStep[];
}
export interface MediaDTO {
  at?: string;
  every_s?: number; // seconds between reads while nobody looks
  apps: MediaAppDTO[];
  edges: MediaEdgeDTO[];
  requests: MediaRequestDTO[];
  stages: string[];
}

// Media libraries and NAS storage (decision 0046, internal/api/media_library.go).
export type MediaCategory = "movies" | "tv" | "music" | "books" | "downloads";
export interface MediaSettingsDTO {
  library_off: boolean;
  library_minutes: number;
  skip_sections: string[]; // media server libraries left out of the comparison
  // NAS area keys the user chose; a category left out is found automatically.
  storage: Partial<Record<MediaCategory, string[]>>;
}
export interface MediaTotals {
  titles: number;
  with_file: number;
  missing: number;
  episodes: number;
  wanted: number;
  size: number;
}
export interface MediaTorrentsDTO {
  total: number;
  downloading: number;
  stalled: number;
  metadata: number;
  seeding: number;
  queued: number;
  stopped: number;
  checking: number;
  errored: number;
  other: number;
  completed: number;
  size: number;
  done: number;
  completed_size: number;
}
export interface MediaDiffEntry {
  title: string;
  year?: number;
  app: string;
  where?: string;
  arr?: number;
  plex?: number;
}
export type MediaDiffList = "missing_in_plex" | "no_file_in_arr" | "only_in_plex" | "episodes" | "duplicates";
export type MediaComparisonDTO = Record<MediaDiffList, MediaDiffEntry[]> & {
  type: "movie" | "show";
  plex: string;
  arrs: string[];
  sections: string[];
  arr_has: number;
  plex_has: number;
  matched: number;
  read_at: string;
  more: Partial<Record<MediaDiffList, number>>;
};
export interface MediaAreaDTO {
  key: string;
  source: string;
  kind: "dataset" | "share" | "volume" | "array" | "pool";
  unsized?: boolean; // the NAS reports no size for it
  in?: string; // the volume, array or pool a share is on
  name: string;
  path?: string;
  used: number;
  available?: number;
  snapshots?: number;
  read_at?: string;
  device_id?: string;
  device_name?: string;
}
export interface MediaPickDTO {
  key: string;
  inside: boolean; // the files are in a folder inside it
  nested: boolean; // inside another counted area
  counted: boolean; // part of the total
  why?: string;
}
export interface MediaStorageDTO {
  auto: boolean;
  picks: MediaPickDTO[];
  gone: string[];
  counted: number;
  used: number;
  snapshots: number;
  ambiguous: { folder: string; keys: string[] }[];
  unmatched: string[];
}
export interface MediaLibraryDTO {
  settings: MediaSettingsDTO;
  /** An app here manages or plays music. */
  music?: boolean;
  /** The same for books. */
  books?: boolean;
  intervals: number[];
  apps: {
    name: string;
    kind: string;
    read_at?: string;
    error?: string;
    tried_at?: string;
    movies?: MediaTotals;
    shows?: MediaTotals;
    music?: MediaTotals; // artists; their tracks are its episodes
    books?: MediaTotals; // Chaptarr: authors, their books are its episodes; Audiobookshelf: the books
    scan?: MediaScanDTO;
  }[];
  sections: { app: string; id: string; title: string; type: "movie" | "show"; compared: boolean; totals: MediaTotals }[];
  downloads: { app: string; kind: string; torrents: MediaTorrentsDTO }[];
  comparisons: MediaComparisonDTO[];
  areas: MediaAreaDTO[];
  storage: Partial<Record<MediaCategory, MediaStorageDTO>>;
}

// Sources: collectors set up in the app (decision 0015). Secrets go in, never come back.
export interface SourceField {
  name: string;
  label: string;
  type: "text" | "password" | "bool" | "select" | "number";
  required?: boolean;
  secret?: boolean;
  options?: string[];
  default?: string | boolean;
  placeholder?: string;
  help?: string;
}
export interface GuideStep {
  text: string;
  code?: string;
}
// How to get a source working, step by step (internal/sources/guides.go).
/** What certificate a source's address presents: verified, or to be remembered. */
export interface CertificateCheck {
  state: "none" | "trusted" | "untrusted" | "wrong_name" | "expired" | "unreachable";
  /** What the checkbox should be; null = leave it. */
  insecure: boolean | null;
  /** The certificate's fingerprint, when one was read. */
  sha256?: string;
  /** Remember it unasked: this host has no other way to trust it. */
  remember?: boolean;
  message: string;
}
export interface GuideSection {
  title: string;
  intro?: string;
  steps: GuideStep[];
}
export interface SourceGuide {
  needs: string[];
  steps: GuideStep[];
  more?: GuideSection[];
  check?: string;
  tips?: string[];
  doc: string;
}
export interface SourceKind {
  kind: string;
  as?: string; // a preset of this collector (decision 0060)
  label: string;
  help: string;
  fields: SourceField[];
  category: string;
  /** What it adds in a few words, for the picker; `adds` says it in full. */
  short: string;
  adds: string;
  guide: SourceGuide;
  icon?: string; // its logo, for light and dark backgrounds
  icon_dark?: string;
}
export interface SourceCategory {
  id: string;
  label: string;
  help: string;
}
export interface RunInfo {
  started: string;
  finished: string;
  ok: boolean;
  error?: string;
  counts?: Record<string, number>;
}
export interface SourceInfo {
  name: string;
  kind: string;
  from: "config" | "ui";
  enabled: boolean;
  fields: Record<string, string | boolean | number>;
  secrets: Record<string, boolean>;
  secret_error?: string;
  last_run?: RunInfo;
}
export interface SourceInput {
  name?: string;
  kind?: string;
  fields?: Record<string, string | boolean>;
  secrets?: Record<string, string | null>;
  enabled?: boolean;
}
export interface FieldProblem {
  field: string;
  message: string;
}
export interface SourceTestResult {
  ok: boolean;
  error?: string;
  problems?: FieldProblem[];
  counts?: Record<string, number>;
  warnings?: string[];
  name?: string; // its one device's own name: what to call the source
  took_ms: number;
}

// Media app setup (decision 0014). Keys go in, never come back.
export interface MediaAppInfo {
  name: string;
  kind: string;
  url: string;
  insecure: boolean;
  enabled: boolean;
  from: "config" | "ui";
  key_set: boolean;
  key_error?: string;
  needs_key: boolean;
  /** A custom app's: what it runs on (a device's ID, or its name from config.yaml) and the app it sends requests to. */
  runs_on?: string;
  sends_to?: string;
  /** A custom app's icon: a bundled one's name, or "upload" with the image's hash (decision 0138). */
  icon?: string;
  icon_hash?: string;
}
export interface MediaAppInput {
  name?: string;
  kind?: string;
  url?: string;
  api_key?: string;
  insecure?: boolean;
  enabled?: boolean;
  runs_on?: string;
  sends_to?: string;
  icon?: string;
}
export interface MediaSuggestion {
  kind: string;
  url: string;
  device?: string;
  version?: string;
  name: string;
  also_at?: { url: string; device?: string }[]; // the same app through another host's port forward
  hidden?: boolean; // somebody hid it: set up already, or not wanted
}
export interface MediaTestResult {
  ok: boolean;
  version?: string;
  error?: string;
  issues?: MediaIssue[];
  stats?: MediaStat[];
}

// Alerts (M6, internal/api/alerts.go).
export interface AlertDTO {
  id: number;
  rule: string;
  topic?: string; // sent because this was chosen (decision 0122)
  topic_label?: string;
  event_id?: number;
  kind: string;
  subject: string;
  summary: string;
  state: "pending" | "root" | "suppressed" | "dropped";
  suppressed_by?: string;
  created_at: string;
  recovered_at?: string;
}

export interface NotificationDTO {
  id: number;
  incident_id?: number;
  rule?: string;
  target: string;
  kind: "problem" | "recovery" | "test";
  state: "queued" | "sent" | "failed" | "cancelled";
  due_at: string;
  sent_at?: string;
  attempts: number;
  error?: string;
  title?: string;
  body?: string;
  again?: "reminder" | "worse"; // one more message about the same problem
}

export interface IncidentDTO {
  id: number;
  key: string;
  title: string;
  cause?: string;
  state: "open" | "recovering" | "resolved";
  notice?: boolean;
  warning?: boolean; // needs a look but works (decision 0173)
  acked_at?: string; // somebody knows about it: no reminders
  acked_by?: string;
  device_id?: string;
  service_id?: number;
  link_id?: string;
  opened_at: string;
  cleared_at?: string;
  resolved_at?: string;
  note?: string;
  suppressed: number;
  sent: number;
  alerts: AlertDTO[];
  notifications: NotificationDTO[];
}

export interface AlertRuleDTO {
  name: string;
  kinds: string[];
  device?: string[];
  service?: string[];
  notify: string[];
  cooldown_s: number;
  remind_s?: number; // told again this often while it lasts; 0 or nothing = never
  immediate?: boolean;
  from?: "config" | "ui";
}

export interface TargetInfo {
  name: string;
  service: string;
  from: "config" | "ui";
  rules: string[];
  choices?: number; // how many chosen topics go there (decision 0122)
}

/** One switch under "Choose notifications" (decision 0122; internal/api/alertchoices.go). */
export interface AlertTopic {
  id: string;
  label: string;
  help?: string;
  level: "essential" | "recommended" | "optional";
  early_of?: string; // the early warning of that topic
  on: boolean;
  notify: string[]; // empty = every target
  reminds?: boolean; // it can last, so it can remind
  remind_s: number; // 0 = never
  often?: boolean;
  own?: boolean; // Rackward's own releases: always every target
  new?: boolean; // came with an update since the last choice
  past: number; // times in the last `days` days
  missing?: string; // what has to be set up before it can happen
  rules: string[]; // rules by hand that send some of it too
}

export interface AlertChoices {
  chosen: boolean;
  editable: boolean;
  days: number;
  targets: TargetInfo[];
  categories: { id: string; label: string; help: string; topics: AlertTopic[] }[];
}

export interface AlertList {
  open: number; // problems
  warnings?: number;
  incidents: IncidentDTO[];
  targets: TargetInfo[];
  tests: NotificationDTO[];
  rules: AlertRuleDTO[];
  rules_editable?: boolean; // rules can be added in the app (decision 0027)
  chosen?: boolean; // what to be told about was chosen (decision 0122)
  choices_on?: number;
  choices_of?: number;
  group_wait_s: number;
  recovery_wait_s: number;
}

// --- manual devices, cables and unmanaged-switch suggestions (M8; internal/api/manual.go) ---

export interface ManualDeviceInput {
  name: string;
  kind: DeviceKind;
  vendor?: string;
  model?: string;
  mgmt_ip?: string;
  ports: number;
  gear?: string; // its exact model: sets ports, and vendor and model when they are empty
  parts?: Record<string, string>;
  same_as?: string; // the device Rackward found that this one is; only when adding (decision 0217)
}

export interface CableEnd {
  device_id: string;
  interface?: string;
}

export interface SuggestionDTO {
  id: string;
  state: "open" | "dismissed" | "accepted";
  present: boolean;
  switch: End;
  switch_name: string;
  devices: { id: string; name: string; kind: DeviceKind }[];
  unknown: number;
  macs: string[];
  evidence: string;
  unmanaged_device_id?: string;
  first_seen: string;
  last_seen: string;
  decided_at?: string;
}

export const manualKinds: DeviceKind[] = ["unmanaged", "switch", "router", "ap", "server", "nas", "client", "other"];
/** What a device a source found can be changed to (decision 0209): no source sees an unmanaged switch. */
export const retypeKinds = manualKinds.filter((k) => k !== "unmanaged");

// --- logs (decision 0021) ---

export type LogCategory =
  | "login" | "access" | "port" | "network" | "device" | "client"
  | "service" | "health" | "task" | "config" | "security" | "system";
export type Severity = "debug" | "info" | "notice" | "warning" | "error" | "critical";

export interface LogEntryDTO {
  id: number;
  ts: string;
  received_at?: string;
  origin: string;
  source?: string;
  category: LogCategory;
  action?: string;
  severity: Severity;
  outcome?: "success" | "failure";
  device_id?: string;
  device_name?: string;
  host?: string;
  host_ip?: string;
  app?: string;
  actor?: string;
  remote?: string;
  subject?: string;
  message: string;
  attrs?: Record<string, unknown>;
  event_id?: number;
}

export interface LogBucket {
  t: string;
  info: number;
  warning: number;
  error: number;
}

export interface LogSummary {
  total: number;
  categories: Partial<Record<LogCategory, number>>;
  severities: Partial<Record<Severity, number>>;
  failures: number;
  failed_logins: { value: string; n: number }[];
  buckets: LogBucket[];
  bucket_s: number;
}

export interface LogRecurring {
  category: LogCategory;
  action?: string;
  severity: Severity;
  app?: string;
  subject?: string;
  actor?: string;
  remote?: string;
  message: string;
  n: number;
  device_ids: string[];
  device_names: string[];
  hosts: string[];
  last: string;
}

export interface LogSetup {
  syslog: { on: boolean; listen: string; port: number; allow: string[]; rate: number; error?: string };
  sources: { name: string; kind: string; reads: boolean; last_read?: string; problem?: string }[];
  retention_days: number;
  max_entries: number;
}

export interface LogSender {
  addr: string;
  host: string;
  device_id?: string;
  device_name?: string;
  last: string;
  count: number;
}

/** Filters shared by the list, the summary and the export. */
export interface LogFilter {
  range?: string; // 15m | 1h | 6h | 24h | 7d | 30d | 90d
  from?: string; // RFC 3339; with to, replaces range
  to?: string;
  category?: LogCategory[];
  severity?: Severity; // at least
  device?: string;
  origin?: string;
  source?: string;
  actor?: string;
  remote?: string;
  host?: string;
  outcome?: "success" | "failure";
  q?: string;
}

export function logParams(f: LogFilter): URLSearchParams {
  const p = new URLSearchParams();
  if (f.from && f.to) {
    p.set("from", f.from);
    p.set("to", f.to);
  } else if (f.range) p.set("range", f.range);
  if (f.category?.length) p.set("category", f.category.join(","));
  for (const k of ["severity", "device", "origin", "source", "actor", "remote", "host", "outcome", "q"] as const) {
    const v = f[k];
    if (v) p.set(k, v);
  }
  return p;
}

export class HttpError extends Error {
  status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

/** Where this browser keeps its choice of Home's layout (decision 0109). */
export const HOME_LAYOUT_KEY = "rackward.home.layout";

// The layout Home's requests go to ("" = the main one): this browser's choice, or one opened by URL in this tab.
let homeLayout = (() => {
  try {
    return localStorage.getItem(HOME_LAYOUT_KEY) ?? "";
  } catch {
    return "";
  }
})();

/** Sends Home's requests to a layout from now on ("" or "main" = the main one); remember: also this browser's choice. */
export function setHomeLayout(slug: string, remember = false) {
  homeLayout = slug === "main" ? "" : slug;
  if (!remember) return;
  try {
    if (homeLayout) localStorage.setItem(HOME_LAYOUT_KEY, homeLayout);
    else localStorage.removeItem(HOME_LAYOUT_KEY);
  } catch {
    /* private mode: this tab only */
  }
}

/** This browser's choice of Home's layout ("" = the main one). */
export function chosenHomeLayout(): string {
  try {
    return localStorage.getItem(HOME_LAYOUT_KEY) ?? "";
  } catch {
    return "";
  }
}

/** path with the layout Home's requests go to, for every /api/home route but the layouts' own (decision 0109). */
export function inHomeLayout(path: string, layout = homeLayout): string {
  if (!layout || !path.startsWith("/api/home") || path.startsWith("/api/home/layouts")) return path;
  return `${path}${path.includes("?") ? "&" : "?"}layout=${encodeURIComponent(layout)}`;
}

let viewOnly = false;
/** Tells call() whether the signed-in user only looks (decision 0145). */
export function setViewOnly(on: boolean) {
  viewOnly = on;
}
/** All a view-only user may send; the server has the same list (viewerWrites) and is what holds. */
const viewerWrites = ["/api/login", "/api/logout", "/api/account/password", "/api/account/reset", "/api/home/watch"];

async function call<T>(method: string, path: string, body?: unknown): Promise<T> {
  if (viewOnly && method !== "GET" && !viewerWrites.includes(path)) {
    throw new HttpError(403, tr("You have view-only access: only the admin can change this."));
  }
  path = inHomeLayout(path);
  const init: RequestInit = { method, credentials: "same-origin", headers: {} };
  if (body !== undefined) {
    init.body = JSON.stringify(body);
    (init.headers as Record<string, string>)["Content-Type"] = "application/json";
  }
  return answer<T>(await fetch(path, init));
}

async function answer<T>(res: Response): Promise<T> {
  const text = await res.text();
  let data: unknown = undefined;
  try {
    data = text ? JSON.parse(text) : undefined;
  } catch {
    /* not JSON */
  }
  if (!res.ok) {
    const msg = (data as { error?: string } | undefined)?.error ?? `${res.status} ${res.statusText}`;
    throw new HttpError(res.status, msg);
  }
  return data as T;
}

// --- floor plans (M23, decision 0038; internal/api/floors.go) ---

export type WallMaterial = "drywall" | "wood" | "glass" | "brick" | "concrete" | "metal";
export type Band = "2.4" | "5" | "6";
export interface Wall {
  x1: number;
  y1: number;
  x2: number;
  y2: number;
  material: WallMaterial;
}
export interface Room {
  name: string;
  points: [number, number][];
}
export interface Drawing {
  walls: Wall[];
  rooms: Room[];
}
export type FloorItemKind = "device" | "jack" | "rack" | "panel" | "other";
export interface JackPort {
  port: number;
  label?: string;
  cable_id?: number; // the in-wall run (a rack cable) …
  rack_item?: number; // … from this rack item's port
  rack_port?: string;
  device_id?: string; // or straight to a device's port
  iface?: string;
}
export interface FloorItem {
  id: number;
  floor_id: number;
  kind: FloorItemKind;
  device_id?: string;
  rack_id?: number;
  rack_item_id?: number;
  label?: string;
  icon?: string;
  ports?: number;
  x: number; // metres from the top-left corner
  y: number;
  jack_ports?: JackPort[];
}
export type FloorItemInput = Omit<FloorItem, "id" | "jack_ports">;
export interface Floor {
  id: number;
  name: string;
  width_m: number;
  height_m: number;
  drawing: Drawing;
  image_type?: string;
  image_sha?: string; // "" = no image
  updated_at: string;
  items: FloorItem[];
}
export interface TraceHop {
  kind: "jack" | "run" | "panel" | "cord" | "port";
  text: string;
  rack_id?: number;
  item_id?: number;
  port?: string;
  cable_id?: number;
  color?: string;
  device_id?: string;
  iface?: string;
}
export interface TracePeer {
  device_id: string;
  name: string;
  kind?: string;
  iface?: string;
  source?: string;
  up: boolean;
}
export interface TraceEnd {
  device_id?: string;
  name: string;
  kind?: string;
  iface?: string;
  label?: string;
  known: boolean;
  up: boolean;
  speed_mbps?: number;
  poe_watts?: number;
  item_id?: number;
  port?: string;
  peers: TracePeer[];
}
export interface Trace {
  jack_id: number;
  port: number;
  jack: string;
  floor: string;
  hops: TraceHop[];
  end?: TraceEnd;
  problem?: string;
}
export interface JackRef {
  floor_id: number;
  floor: string;
  jack_id: number;
  port: number;
  jack: string;
}
export interface RadioCoverage {
  band: Band;
  channel?: number;
  width_mhz?: number;
  tx_dbm: number;
  gain_dbi: number;
  assumed?: boolean;
  ref_dbm: number;
  clients: number;
  util_pct?: number;
  reach_m: number;
}
export interface ClientSignal {
  device_id?: string;
  mac: string;
  name: string;
  band?: Band;
  signal_dbm: number;
  placed: boolean;
}
export interface APCoverage {
  item_id: number;
  device_id: string;
  name: string;
  x: number;
  y: number;
  up: boolean;
  radios: RadioCoverage[];
  clients: ClientSignal[];
  read_at?: string;
}
export interface PlacedSignal {
  item_id: number;
  device_id: string;
  ap_item_id?: number;
  ap_name: string;
  band: Band;
  signal_dbm: number;
  dist_m?: number;
  walls_db?: number;
  expected_dbm?: number;
}
export interface CoverageFit {
  band: Band;
  exponent: number;
  basis: "measured" | "other bands" | "default";
  samples: number;
  mae_db?: number;
}
export interface FloorCoverage {
  floor_id: number;
  aps: APCoverage[];
  fits: CoverageFit[];
  clients: PlacedSignal[];
}
export interface FloorsReport {
  floors: Floor[];
  traces: Trace[];
  coverage: FloorCoverage[];
  kinds: FloorItemKind[];
  icons: string[];
  materials: WallMaterial[];
  wall_loss_db: Record<WallMaterial, Record<Band, number>>;
  band_mhz: Record<Band, number>;
  levels: { min_dbm: number; name: string }[];
  client_tx_dbm: number;
  max_image: number;
  max_m: number;
  max_ports: number;
}
export interface JackWire {
  label: string;
  rack_item?: number;
  rack_port?: string;
  device_id?: string;
  iface?: string;
}

async function putImage(path: string, file: Blob): Promise<void> {
  const res = await fetch(path, { method: "PUT", credentials: "same-origin", body: file });
  if (!res.ok) {
    let msg = `${res.status} ${res.statusText}`;
    try {
      msg = ((await res.json()) as { error?: string }).error ?? msg;
    } catch {
      /* not JSON */
    }
    throw new HttpError(res.status, msg);
  }
}

// --- domains (M11, decision 0025; internal/api/routes.go) ---

export interface RouteStep {
  kind: "domain" | "proxy" | "tunnel" | "service" | "backend" | "guest" | "host" | "device" | "port" | "forward" | "upnp" | "vpn";
  label: string;
  detail?: string;
  device_id?: string;
  service_id?: number;
  port?: string;
  status?: string;
}

export interface RouteCert {
  status: HealthStatus;
  issuer?: string;
  not_after?: string;
  days_left?: number;
  trusted: boolean;
  summary: string;
  read_at?: string;
}

export interface RouteDTO {
  host: string;
  path?: string;
  url: string;
  proxy: string;
  proxy_label: string;
  name?: string;
  source: string;
  enabled: boolean;
  tls: boolean;
  /** Empty when the source doesn't say. */
  backend: string;
  /** What a visitor must get past first: "none", or words after "asks for"; missing = not known (decision 0158). */
  login?: string;
  device_id?: string;
  service_id?: number;
  proxy_id?: string;
  cert?: RouteCert;
  chain: RouteStep[];
  resolved: boolean;
}

// --- DNS and DHCP servers (M15, decision 0030; internal/api/dns.go) ---

export interface DNSRecordDTO {
  name: string;
  type: "A" | "AAAA" | "CNAME";
  value: string;
  enabled: boolean;
  device_id?: string;
  device_name?: string;
}

export interface DHCPPoolDTO {
  name?: string;
  subnet?: string;
  start: string;
  end: string;
  gateway?: string;
  leased: number;
  size: number;
}

export interface DNSServerDTO {
  source: string;
  kind: string;
  kind_label: string;
  device_id?: string;
  device_name?: string;
  status?: string;
  version?: string;
  dns: boolean;
  dhcp: boolean;
  blocking?: "on" | "off" | "";
  blocking_until?: string;
  upstreams: string[];
  records: DNSRecordDTO[];
  pools: DHCPPoolDTO[];
  leases: RouterLease[];
  health: RouterGateway[];
  missing: string[];
}

// --- routers (M13, decision 0028; internal/api/routers.go) ---

export interface RouterNetwork {
  name: string;
  interface?: string;
  role: "lan" | "wan" | "vpn" | "other";
  vlan?: number;
  parent?: string;
  address?: string;
  cidr?: string;
  gateway?: string;
  up: boolean;
  dhcp_start?: string;
  dhcp_end?: string;
  address_kind?: "public" | "private" | "cgnat" | "";
  leases: number;
  hosts: number;
}

export interface RouterGateway {
  name: string;
  status: HealthStatus;
  summary: string;
  since: string;
  detail?: Record<string, unknown>;
}

export interface RouterLease {
  network?: string;
  ip: string;
  mac?: string;
  hostname?: string;
  expires?: string;
  static?: boolean;
  expired?: boolean;
  device_id?: string;
  device_name?: string;
}

export interface RouterForward {
  name?: string;
  interface?: string;
  protocol: string;
  ext_port: string;
  ext_ip?: string;
  from_net?: string;
  int_ip: string;
  int_port?: string;
  enabled: boolean;
  device_id?: string;
  device_name?: string;
  service_id?: number;
  service_name?: string;
}

export interface RouterPeer {
  kind: "wireguard" | "openvpn" | "ipsec";
  tunnel: string;
  name?: string;
  id: string;
  endpoint?: string;
  addresses?: string[];
  connected: boolean;
  last_seen?: string;
  rx_bytes?: number;
  tx_bytes?: number;
  status_known: boolean;
}

export interface RouterDTO {
  source: string;
  kind: string;
  kind_label: string;
  device_id?: string;
  device_name?: string;
  status?: string;
  networks: RouterNetwork[];
  gateways: RouterGateway[];
  leases: RouterLease[];
  forwards: RouterForward[];
  peers: RouterPeer[];
  missing: string[];
}

// --- private networks (decision 0178; internal/api/privatenet.go) ---

export interface NetMachine {
  id: string;
  name: string;
  hostname?: string;
  owner?: string;
  tags?: string[];
  addresses: string[];
  online: boolean;
  last_seen?: string;
  key_expires?: string;
  /** It signs in again all the time, by choice: nothing to warn about. */
  key_short?: boolean;
  ephemeral?: boolean;
  routes?: string[];
  waiting?: string[];
  exit_node?: boolean;
  exit_waiting?: boolean;
  device_id?: string;
  device_name?: string;
}

export interface PrivateNetDTO {
  source: string;
  kind: string;
  kind_label: string;
  version?: string;
  device_id?: string;
  device_name?: string;
  machines: NetMachine[];
  missing?: string[];
}

// --- start page (M10, decision 0024; internal/api/home.go, internal/home) ---

export interface HomeAlt {
  url: string;
  label: string;
}

export interface HomeTile {
  key: string;
  /** link: added by hand; card: the same without an address, for widgets (decision 0101). */
  kind: "service" | "source" | "link" | "card";
  name: string;
  app?: string;
  app_name?: string;
  category: string;
  url: string;
  icon_key?: string;
  icon_hash?: string;
  status: "up" | "down" | "unknown" | "paused" | "";
  uptime_24h: number | null;
  latency_ms: number | null;
  device_id?: string;
  device_name?: string;
  address?: string;
  domain?: string;
  service_id?: number;
  insecure?: boolean;
  also?: HomeAlt[];
  hidden: boolean;
  auto_hidden?: boolean;
  pinned: boolean;
  position: number;
  renamed?: boolean;
  custom_category?: boolean;
  members?: string[];
  // M32: the card's description, icons, guest line and widget values.
  description?: string;
  icon_choice?: string;
  icon?: string;
  icon_dark?: string;
  uploaded?: ("main" | "other")[];
  guest?: { kind: "vm" | "lxc" | "container"; status: "running" | "stopped" | "unknown"; host?: string };
  widgets: WidgetValues[];
  /** M36: what the container's homepage.* labels suggest (applied only when asked). */
  suggest?: LabelSuggestion;
  /** Decision 0073: grid columns the card takes (absent: one). */
  span?: number;
  /** Decision 0074: the card's own colour (#rrggbb; absent: the page's) and how it is laid on. */
  color?: string;
  color_style?: CardColorStyle;
  /** Decision 0104: the card's own choice of its lines (absent: the page's). */
  show?: CardShow;
  /** Decision 0101: live figures Rackward holds about it, and what needs looking at. */
  facts?: HomeFact[];
  problems?: HomeProblem[];
}

/** Decision 0104: the lines under a card's name. */
export const CARD_LINES = ["address", "device", "guest", "description"] as const;
export type CardLine = (typeof CARD_LINES)[number];
/** A card's own choice for each line: true shown, false hidden, absent as the page says. */
export type CardShow = Partial<Record<CardLine, boolean>>;

/** One live figure on a card (internal/home/live.go). */
export interface HomeFact {
  key: string;
  label: string;
  value: number | string | boolean | null;
  format: WidgetFormat | "ago";
  level?: "warn" | "danger";
  main?: boolean;
  href?: string;
}

/** Something that needs looking at, alert rule or not. */
export interface HomeProblem {
  key: string;
  level: "warning" | "problem";
  /** What it is about (decision 0114); the server sorts by it. */
  category: "down" | "storage" | "hardware" | "network" | "backup" | "source" | "other" | "app_message" | "stalled";
  title: string;
  text?: string;
  where?: string;
  since?: string;
  href?: string;
}

export type CardColorStyle = "" | "gradient" | "solid";

export interface HomeGroup {
  name: string;
  position: number;
  columns: number;
  collapsed: boolean;
  own: boolean;
  // M36: "" | "row" = cards side by side; "column" = stacked, beside other column groups.
  style: "" | "row" | "column";
  icon: string;
  tab: string;
  hide_header: boolean;
  /** Decision 0082: the group it sits inside ("" = the page) and its width in twelfths of its row (0 = automatic). */
  parent: string;
  width: number;
}

// Home as one YAML document (decision 0082; internal/homeyaml): what applying it changes, or its problems by line.
export interface YAMLProblem {
  line: number;
  text: string;
}
/** Decision 0107: what this host's default gateway's page says it is ("Find my router" on Get started). */
export interface GatewaySeen {
  address?: string;
  url?: string;
  title?: string;
  app?: string;
  app_name?: string;
  /** The source kind that reads it. */
  kind?: string;
  /** The page itself says which app it is. */
  sure: boolean;
  self_signed?: boolean;
  error?: string;
}

/** Decision 0106: a widget the page suggests for Arrange Home (allSuggested: a login a source or media app lends). */
export interface ArrangeSuggestion {
  tile: string;
  slug: string;
  borrow: { from: string; name: string };
  settings?: Record<string, string>;
  insecure?: boolean;
}

/** Decision 0106: what Arrange Home would change, and why it hides and adds what it does. */
export interface ArrangeProposal {
  changes: string[];
  reasons: string[];
  problems: YAMLProblem[];
}

/** Decision 0110: what importing a shared layout would do. */
export interface LayoutShare {
  matched: string[];
  missing: string[];
  staying: string[];
  changes: string[];
  problems: YAMLProblem[];
}

/** Decision 0105: a saved version of Home, as listed (its rows never leave the server). */
export interface HomeVersion {
  id: number;
  at: string;
  cause: "yaml" | "import" | "preset" | "arrange" | "restore" | "layout" | "share";
  /** What restoring it would change, in words. */
  changes: string[];
}

export interface YAMLPlan {
  changes: string[];
  problems: YAMLProblem[];
  warnings: YAMLProblem[]; // what Apply skips; they don't stop it (decision 0103)
}
export interface YAMLResult {
  done: string[];
  problems: YAMLProblem[];
  warnings: YAMLProblem[];
}

// --- Home's layout, info strip, bookmarks, import (M36, decision 0072; internal/api/homelayout.go) ---

export interface HomeLook {
  title: string;
  tabs: string[];
  target: "_blank" | "_self";
  status: "dot" | "text" | "off";
  stats: boolean;
  /** Decision 0101: live figures Rackward holds, and what needs looking at, on the cards. */
  live: boolean;
  problems: boolean;
  /** Decision 0141: the line under the title also counts what Exposure, Domains and Assets want looked at. */
  pages: boolean;
  /** Decision 0104: the lines under a card's name, for every card that doesn't choose its own. */
  show_address: boolean;
  show_device: boolean;
  show_guest: boolean;
  show_description: boolean;
  equal_heights: boolean;
  full_width: boolean;
  max_group_columns: number;
  bg_blur: number;
  bg_saturate: number;
  bg_brightness: number;
  bg_opacity: number;
  card_blur: "" | "sm" | "md" | "lg" | "xl";
  header_style: "underlined" | "boxed" | "clean";
  quick_launch: boolean;
  /** Decision 0073: cards small, as usual or large. */
  card_size: "" | "sm" | "lg";
  /** Decision 0074: the background behind every page ("") or Home only, the
   * sidebar's opacity over it, and the cards' colour ("" = the theme's) and opacity. */
  bg_scope: "" | "home";
  side_opacity: number;
  card_color: string;
  card_opacity: number;
  /** Decision 0108: a built-in wallpaper by name, drawn in place of an uploaded image ("" = the image, if any). */
  wallpaper: string;
}

/** The built-in wallpapers (home.Wallpapers; drawn by styles.css as --wp-<name>). */
export const WALLPAPERS = ["aurora", "dusk", "slate", "meadow", "ember", "tide"] as const;

/** What the app frame draws behind every page (GET /api/home/backdrop). */
export interface Backdrop {
  background?: string;
  look: HomeLook;
}

export type InfoKind = "greeting" | "datetime" | "logo" | "search" | "widget";

export interface HomeInfo {
  id: number;
  kind: InfoKind;
  settings: Record<string, string>;
  widget?: WidgetValues;
}

export interface HomeBookmark {
  id: number;
  group: string;
  name: string;
  abbr: string;
  icon: string;
  url: string;
  description: string;
  position: number;
  icon_url?: string;
  icon_dark?: string;
}

export interface LabelSuggestion {
  name?: string;
  group?: string;
  icon?: string;
  description?: string;
  href?: string;
  widgets: {
    type: string;
    slug?: string;
    name?: string;
    url?: string;
    settings: Record<string, string>;
    fields: FieldChoice[];
    missing?: string[];
    problem?: string;
  }[];
}

export interface ImportFiles {
  services: string;
  bookmarks: string;
  widgets: string;
  settings: string;
}

export interface ImportWidget {
  type: string;
  slug?: string;
  name?: string;
  keys?: string[];
  missing?: string[];
  borrow?: string;
  unknown?: string[];
  problem?: string;
}

export interface ImportPlan {
  vars: { name: string; file: boolean; set: boolean }[];
  groups: {
    name: string;
    layout?: { style: string; columns: number; icon?: string; tab?: string; collapsed?: boolean; hide_header?: boolean };
    cards: {
      name: string;
      group: string;
      href?: string;
      description?: string;
      icon?: string;
      action: "update" | "link" | "skip";
      match?: string;
      match_name?: string;
      match_by?: "address" | "container" | "link";
      why?: string;
      widgets: ImportWidget[];
    }[];
  }[];
  bookmarks: { name: string; items: (HomeBookmark & { why?: string })[] }[];
  info: { type: string; kind: InfoKind; settings: Record<string, string>; widget?: ImportWidget; problem?: string }[];
  look?: HomeLook;
  look_changes: string[];
  unknown: string[];
  conflicts: { id: string; what: string; current: string; new: string }[];
  problems: string[];
  counts: { groups: number; matched: number; links: number; skipped: number; widgets: number; bookmarks: number; info: number };
}

export interface ImportResult {
  groups: number;
  cards: number;
  links: number;
  widgets: number;
  bookmarks: number;
  info: number;
  hidden: number;
  look: boolean;
  kept: number;
  problems: string[];
  keys_needed: string[];
}

/** One of Home's layouts (decision 0109); the main one is first, with slug "main" and no new_cards. */
export interface HomeLayoutInfo {
  slug: string;
  name: string;
  new_cards?: "show" | "hide";
}

export interface HomeData {
  /** Home's layouts and the one shown (decision 0109). */
  layouts: HomeLayoutInfo[];
  layout: string;
  tiles: HomeTile[];
  categories: string[];
  groups: HomeGroup[];
  default_page: "map" | "home";
  identify: boolean;
  widgets: boolean;
  own_icon_first: boolean;
  /** Offer "Arrange Home for me", once, after a new install's first scan (decision 0106). */
  arrange_offer?: boolean;
  summary: { up: number; down: number; unknown: number; hidden: number };
  // M36
  look: HomeLook;
  background?: string;
  info: HomeInfo[];
  bookmarks: HomeBookmark[];
  /** Everything that needs looking at, worst first (decision 0101). */
  attention: HomeProblem[];
}

/** A look from the server, with what an older one lacks filled in. */
export function lookOf(l: Partial<HomeLook> | undefined): HomeLook {
  return {
    title: "", target: "_blank", status: "dot", stats: true, live: true, problems: true, pages: true,
    show_address: true, show_device: true, show_guest: true, show_description: true, equal_heights: false, full_width: false, max_group_columns: 4,
    bg_blur: 0, bg_saturate: 100, bg_brightness: 100, bg_opacity: 100, card_blur: "", header_style: "underlined",
    quick_launch: true, card_size: "", bg_scope: "", side_opacity: 55, card_color: "", card_opacity: 100, wallpaper: "",
    ...l,
    tabs: l?.tabs ?? [],
  };
}

export interface TileEdit {
  name: string;
  category: string;
  url?: string;
  hidden: boolean | null;
  pinned: boolean;
  description?: string;
  icon?: string;
  /** Decision 0073: grid columns (0 = one); absent keeps it. */
  span?: number;
  /** Decision 0074: the card's colour ("" = the page's) and its style; absent keeps them. */
  color?: string;
  color_style?: CardColorStyle;
  /** Decision 0104: the card's own lines (a line left out follows the page); absent keeps them. */
  show?: CardShow;
}

// --- home widgets (M32, decision 0065; internal/widgets, internal/api/widgets.go) ---

export type WidgetFormat =
  | "number"
  | "percent"
  | "bytes"
  | "bitrate"
  | "byterate"
  | "temperature"
  | "duration"
  | "date"
  | "text"
  | "list"
  | "table"
  | "month"
  | "agenda"
  | "frame"
  | "stream"
  | "clock"
  | "note"
  | "attention"
  | "weather";

/** A clock's settings: the page draws the time (decision 0101). */
export interface WidgetClock {
  zone: string;
  hours: "auto" | "24" | "12";
  seconds: boolean;
  label?: string;
}

/** What the "Needs attention" card lists (decision 0114). */
export interface WidgetAttention {
  max: number;
  stalled: boolean;
  app_messages: boolean;
}

/** The weather now and the days ahead. */
export interface WidgetWeather {
  place?: string;
  temp: number;
  unit: string;
  text: string;
  kind: string;
  night?: boolean;
  wind?: string;
  days: { date: string; text: string; kind: string; high: number; low: number; rain?: number }[];
}

/** A place found by name. */
export interface Place {
  name: string;
  region?: string;
  country?: string;
  latitude: number;
  longitude: number;
}

export interface WidgetItem {
  title: string;
  sub?: string;
  progress?: number;
  /** RFC 3339, or YYYY-MM-DD for an all-day event (M35). */
  date?: string;
  /** An http(s) address the row opens (checked by the server). */
  link?: string;
  /** A calendar event's kind: tv, movie, music, book or event. */
  tone?: string;
  done?: boolean;
  /** The device a row came from, when one widget reads several (a chip). */
  label?: string;
}

/** A table value: one row per title, one column per source. */
export interface WidgetTable {
  cols: string[];
  rows: { title: string; cells: string[] }[];
}

/** An embedded page's value (M35). */
export interface WidgetFrame {
  src: string;
  height: number;
  scroll: boolean;
}

export interface WidgetBlock {
  key: string;
  label: string;
  format: WidgetFormat;
  value: number | string | boolean | WidgetItem[] | WidgetTable | WidgetFrame | WidgetClock | WidgetWeather | WidgetAttention | null;
  level?: "good" | "warn" | "danger";
  value_only?: boolean;
  error?: string;
}

export interface WidgetValues {
  id: number;
  tile: string;
  slug: string;
  name: string;
  blocks: WidgetBlock[];
  stale: boolean;
  error?: string;
  at?: string;
  loading?: boolean;
}

export interface WidgetInput {
  name: string;
  label: string;
  type?: string;
  secret?: boolean;
  required?: boolean;
  options?: string[];
  default?: string;
  help?: string;
  /** A "rows" input: a small table set here, sent as JSON (M34: PromQL queries, Home Assistant states). */
  columns?: WidgetColumn[];
  max_rows?: number;
}

export interface WidgetColumn {
  name: string;
  label: string;
  options?: string[];
  help?: string;
}

export interface WidgetDef {
  slug: string;
  name: string;
  /** A key, token or password: always, only when the app's login is on, or none (decision 0078). */
  credentials: Credentials;
  credentials_what: string[];
  apps: string[];
  inputs: WidgetInput[];
  url_help?: string;
  no_url?: boolean;
  fields: { key: string; label: string; format: WidgetFormat; default: boolean }[];
  docs: string[];
  borrow: { from: "source" | "media"; kind: string; inputs: string[] }[];
  internet?: boolean;
  custom?: boolean;
  guide: { needs: string; steps: string[]; read_only: string; failures: string[] };
  /** Rows a list field shows unless the widget's list_len says. */
  list_len: number;
  /** Read no more often than this (seconds; a feed, M35). */
  min_interval?: number;
  /** Makes no request (an embedded page). */
  local?: boolean;
  /** A non-HTTP address: "tcp", "udp|tcp"… */
  scheme?: string;
  /** Can sit in Home's info strip too (M36). */
  info?: boolean;
}

export interface Lendable {
  from: "source" | "media";
  name: string;
  kind: string;
  url?: string;
}

export interface WidgetDefs {
  defs: WidgetDef[];
  lendables: Lendable[];
  min_interval: number;
  default_interval: number;
}

export interface NumRule {
  level: "good" | "warn" | "danger";
  when: "gt" | "gte" | "lt" | "lte" | "eq" | "ne" | "between" | "outside";
  value?: number;
  min?: number;
  max?: number;
  negate?: boolean;
}

export interface StrRule {
  level: "good" | "warn" | "danger";
  when: "equals" | "includes" | "startsWith" | "endsWith" | "regex";
  value: string;
  caseSensitive?: boolean;
  negate?: boolean;
}

export interface Highlight {
  numeric?: NumRule[];
  string?: StrRule[];
  valueOnly?: boolean;
}

export interface FieldChoice {
  key: string;
  label?: string;
  highlight?: Highlight;
  hide_zero?: boolean;
}

export interface CustomField {
  key: string;
  endpoint: string;
  path: string;
  label: string;
  format: WidgetFormat;
}

export interface WidgetConfig {
  id: number;
  tile: string;
  slug: string;
  url: string;
  insecure: boolean;
  settings: Record<string, string>;
  secrets_set?: Record<string, boolean>;
  secrets?: Record<string, string | null>;
  secret_error?: string;
  fields: FieldChoice[];
  custom: CustomField[];
  interval: number;
  list_len: number;
  borrow?: { from: "source" | "media"; name: string } | null;
  position: number;
}

export interface WidgetValue {
  key: string;
  label: string;
  format: WidgetFormat;
  value: WidgetBlock["value"];
  error?: string;
  custom?: boolean;
  /** Nothing to show with these settings (a query row that isn't set). */
  absent?: boolean;
  /** Label and format come from the settings (a query row's own). */
  dynamic?: boolean;
}

export interface WidgetTest {
  ok: boolean;
  error?: string;
  problems?: string[];
  values?: WidgetValue[];
  defaults?: string[];
}

/** What a pasted address is (POST /api/home/links/identify). */
/** A card's app can be read as a source or a media app (decision 0079). */
export interface SourceOffer {
  kind: string;
  label: string;
  media?: boolean;
  url: string;
  /** The source or media app that reads this address already; absent = none yet. */
  already?: string;
}

export interface LinkGuess {
  /** The address to save, with its scheme. */
  url: string;
  /** "" = nothing to go by. */
  name: string;
  app?: string;
  app_name?: string;
  category?: string;
  title?: string;
  /** A page answered. */
  answered: boolean;
  /** Why nothing answered. */
  error?: string;
  icon?: string;
  icon_dark?: string;
  /** The widget a recognised app gets, and what it needs. */
  widget?: { slug: string; name: string; credentials: Credentials; what?: string[]; needs?: string };
  /** The app can be read as a source or a media app (decision 0079). */
  source?: SourceOffer;
  /** A card already on Home at that address: "Add a link" offers to open it. */
  existing?: { key: string; name: string; hidden?: boolean };
}

export type Credentials = "required" | "optional" | "none";

export interface IconHit {
  app: string;
  name: string;
  aliases?: string[];
  url: string;
  url_dark: string;
}

// --- IPAM + VLAN matrix (M16, decision 0031; internal/ipam) ---

export type IPUse = "gateway" | "reserved" | "dynamic" | "pool" | "static" | "planned";

export interface IPDeviceRef {
  id: string;
  name: string;
  kind: string;
  interface?: string;
  present: boolean;
  status?: string;
  last_seen: string;
  from_lease?: boolean;
}

export interface IPRow {
  ip: string;
  use: IPUse;
  active: boolean;
  devices: IPDeviceRef[];
  lease?: { mac?: string; hostname?: string; static?: boolean; expires?: string; expired?: boolean; source: string };
  sources: string[];
  last_seen?: string;
  conflict?: boolean;
  record?: IPRecord;
}

/** What someone wrote down about an address (decision 0199), next to what was found there. */
export interface IPRecord {
  id: number;
  name?: string;
  status: "in_use" | "planned";
  description?: string;
  contact?: string; // who to ask about it
  device_id?: string;
  device_name?: string;
  device_gone?: boolean; // not in the inventory any more
  interface?: string;
  mac?: string;
  virtual?: boolean; // moves between devices: no conflict
  seen?: boolean; // something is on the address now
  match?: "expected" | "different"; // what is there against what was written down
  check?: IPCheck; // it and the network disagree
  updated_at?: string;
  updated_by?: string;
}

/** Where a record and the network disagree (decision 0206): one reason per address. */
export interface IPCheck {
  kind: "different" | "planned" | "moved" | "deleted" | "unseen";
  ip?: string; // moved: where the device is now
  since?: string; // moved: when it left; unseen: when it was last seen
}

export interface IPRecordInput {
  ip: string;
  name: string;
  description: string;
  contact: string;
  status: IPRecord["status"];
  device_id: string; // "" = none
  interface: string;
  mac: string;
  virtual: boolean;
}

export interface IPRange {
  start: string;
  end: string;
  count: number;
  in_pool?: boolean;
  source?: string;
}

export interface SubnetDTO {
  cidr: string;
  name?: string;
  named?: boolean; // someone gave it this name (decision 0200); its sources' own is then in `reported`
  reported?: string;
  role: "lan" | "wan" | "vpn" | "other" | "";
  vlan?: number;
  vlan_by_hand?: boolean; // said by hand
  vlan_found?: number; // what the sources report, when that differs
  gateway?: string;
  self?: string;
  sources: string[];
  also?: string[];
  pools?: IPRange[];
  ipv6?: boolean;
  size: number;
  used: number;
  planned?: number;
  counts: Record<Exclude<IPUse, "planned">, number>;
  ips: IPRow[];
  free: IPRange[];
  next_free?: string;
  free_all: number;
  scanned: boolean;
}

export interface IPConflictDTO {
  ip: string;
  devices: IPDeviceRef[];
  since: string;
  last_seen: string;
  fading?: boolean;
}

export interface VLANDTO {
  id: number;
  name?: string;
  subnets?: string[];
  ports: number;
  devices: IPDeviceRef[];
  found?: boolean; // a source reports it; else it is only what someone put a subnet on
}

export interface VLANPort {
  name: string;
  label?: string;
  index?: number;
  kind?: string;
  up: boolean;
  bond?: string;
  native?: number;
  tagged?: number[];
  all?: boolean;
  peer_id?: string;
  peer_name?: string;
  peer_port?: string;
}

export interface IPAMReport {
  subnets: SubnetDTO[];
  outside: IPRow[];
  conflicts: IPConflictDTO[];
  vlans: VLANDTO[];
  switches: { id: string; name: string; kind: string; ports: VLANPort[] }[];
  have: { routers: number; dhcp: number; port_vlans: number };
}

// --- Exposure (M17, decision 0032; internal/api/exposure.go) ---

export type ExposureKind = "forward" | "upnp" | "tunnel" | "domain" | "vpn";
export type ExposureLevel = "danger" | "warning" | "ok";

export interface ExposureDTO {
  key: string;
  kind: ExposureKind;
  source: string;
  router_id?: string;
  proxy_id?: string;
  label: string;
  protocol?: string;
  ext_port?: string;
  host?: string;
  path?: string;
  target_ip?: string;
  target_port?: number;
  backend?: string;
  tls?: boolean;
  via?: string;
  peer?: string;
  login?: string;
  level: ExposureLevel;
  reasons: string[];
  since?: string;
  router_name?: string;
  device_id?: string;
  device_name?: string;
  service_id?: number;
  service_name?: string;
  app?: string;
  chain: RouteStep[];
  /** The user said it is meant to be there (decision 0141); lapsed: it leads elsewhere now, or is graded worse. */
  accepted?: { note?: string; by?: string; at: string; lapsed?: boolean };
}

export interface BlockCount {
  scenario: string; // "" = by hand
  count: number;
}

export interface Blocked {
  id: number;
  scope: string; // ip | range | country | as
  value: string;
  type: string; // ban | captcha
  scenario?: string;
  by_hand?: boolean;
  until: string;
  own?: boolean;
  wan?: boolean;
  devices?: { device_id: string; device_name: string }[];
  more?: number;
}

export interface Blocker {
  source: string;
  kind: string;
  device_id?: string;
  device_name?: string;
  read_at: string;
  total: number;
  blocked: Blocked[];
  causes: BlockCount[];
  lists?: { read_at: string; total: number; lists: BlockCount[] };
}

export interface ExposureReport {
  items: ExposureDTO[];
  upnp: { source: string; router_id?: string; router_name?: string; enabled: boolean; mappings: number; mappings_unknown?: boolean }[];
  off: string[];
  /** Open to a private network's machines, not to the internet (decision 0178). */
  private: { key: string; label: string; source: string; device_id?: string; device_name?: string }[];
  /** What CrowdSec keeps out (decision 0211). */
  blockers: Blocker[];
  counts: { danger: number; warning: number; ok: number; accepted: number };
  have: { routers: number; proxies: number; tunnels: number };
}

// --- Backups (M18, decision 0033; internal/api/backups.go) ---

export type BackupStatus = "ok" | "pending" | "local" | "stale" | "failed" | "missing";
export type RunStatus = "ok" | "warning" | "failed" | "running" | "";

export interface BackupRef {
  source: string;
  kind: string;
  job?: string;
  dest?: string;
  last_run?: string;
  last_status?: RunStatus;
  last_error?: string;
  last_success?: string;
  count?: number;
  size?: number;
  verified?: "ok" | "failed" | "";
}

export interface BackupItem {
  key: string;
  target: string; // "ct/101", "vm/102", "dataset/tank/media"
  name?: string;
  device_id?: string;
  device_name?: string;
  origin: string;
  system: string;
  host_id?: string;
  host_name?: string;
  covered: boolean;
  status: BackupStatus;
  reasons: string[];
  last_success?: string;
  copies: BackupRef[];
  since?: string;
  flagged: boolean;
  ignored?: boolean; // needs no backup, by the user's word (decision 0135)
}

export interface BackupOther {
  target: string;
  name?: string;
  dest?: string;
  last_run?: string;
  last_status?: RunStatus;
  last_error?: string;
  last_success?: string;
  count?: number;
  size?: number;
  verified?: string;
  source: string;
  kind: string;
  system_name: string;
  device_id?: string;
  device_name?: string;
  stale: boolean;
}

export interface BackupJob {
  id: string;
  name?: string;
  type: "backup" | "replication" | "cloudsync" | "snapshot" | "verify" | "prune" | "gc" | "sync";
  schedule?: string;
  enabled: boolean;
  dest?: string;
  all?: boolean;
  targets?: string[];
  exclude?: string[];
  last_run?: string;
  last_status?: RunStatus;
  last_error?: string;
  last_success?: string;
  next_run?: string;
  failed?: string[];
  source: string;
  system: string;
  system_name: string;
  device_id?: string;
}

export interface BackupStoreDTO {
  name: string;
  total?: number;
  used?: number;
  groups?: number;
  snapshots?: number;
  last_gc?: string;
  gc_status?: RunStatus;
  unverified?: number;
  verify_failed?: number;
  source: string;
  used_pct?: number;
  full_in?: string; // by the server's own reckoning (decision 0133)
  level: "ok" | "warning" | "degraded";
  reasons: string[];
}

// Power (M21, decision 0036).
export type PowerOutlet = { id: string; name?: string; on?: boolean; watts?: number };
export type PowerTarget = {
  device_id?: string;
  rack_item_id?: number;
  name: string;
  kind: string;
  outlet?: string;
  watts?: number;
  up: boolean;
  feed?: string;
  children?: PowerTarget[];
};
export type PowerStep = { at: string; after_s?: number; what: string; targets: string[] };
export type PowerMeter = {
  device_id: string;
  device_name: string;
  source: string;
  kind: "ups" | "pdu" | "plug" | "server";
  name: string;
  model?: string;
  vendor?: string;
  via?: string;
  watts?: number;
  rated_w?: number;
  energy_kwh?: number;
  volts_in?: number;
  volts_out?: number;
  amps?: number;
  on?: boolean;
  state?: "online" | "on_battery" | "bypass" | "off" | "unknown";
  flags?: string[];
  low_battery?: boolean;
  replace_battery?: boolean;
  overload?: boolean;
  charge_pct?: number;
  load_pct?: number;
  runtime_s?: number;
  low_runtime_s?: number;
  on_battery_s?: number;
  temp_c?: number;
  test_result?: string;
  test_date?: string;
  outlets?: PowerOutlet[];
  read_at: string;
  draw_w?: number;
  estimated?: boolean;
  rated_set?: number;
  powers?: PowerTarget[];
  clients?: string[];
  shutdown?: PowerStep[];
  avg_24h_w?: number;
};
export type PowerDraw = {
  device_id?: string;
  rack_item_id?: number;
  name: string;
  kind: string;
  watts?: number;
  via?: string;
  ups?: string[];
  rack?: string;
  estimated?: boolean;
};
export type PowerTotal = { watts: number; estimated?: boolean; meters: number };
export type PowerFeedRow = { id: number; feed: string; outlet?: string; device_id?: string; rack_item_id?: number };
export type PowerChoice = { device_id?: string; rack_item_id?: number; name: string; kind: string; rack?: string };
export type PowerReport = {
  lab: PowerTotal;
  kwh_30d: number;
  hours_30d: number;
  avg_w_30d: number;
  kwh_month: number;
  cost_month: number;
  ups: PowerMeter[] | null;
  meters: PowerMeter[] | null;
  devices: PowerDraw[] | null;
  racks: { id: number; name: string; total: PowerTotal; items: number; unmeasured: number }[] | null;
  no_ups: PowerDraw[] | null;
  history: { hour: string; watts: number }[] | null;
  price_per_kwh: number;
  currency: string;
  feeds: PowerFeedRow[];
  choices: PowerChoice[];
  sources: number;
};

export interface BackupsReport {
  items: BackupItem[];
  others: BackupOther[];
  jobs: BackupJob[];
  stores: BackupStoreDTO[];
  missing: string[];
  ignored: number; // not in counts
  counts: Partial<Record<BackupStatus, number>>;
  max_age: string;
  have: Record<string, number>;
  check_ins: CheckIn[];
  restores: RestoreTest[];
  restore_days: number; // 0 = no reminder
}

/** A script with a check-in link (decision 0157; internal/api/checkins.go). */
export interface CheckIn {
  id: number;
  name: string;
  device_id?: string;
  device_name?: string;
  every_min: number;
  late_min: number;
  created: string;
  last_at?: string;
  last_ok?: string;
  last_status?: "ok" | "failed";
  last_code?: number;
  state: "waiting" | "ok" | "failed" | "late";
  due_at: string;
}
export type CheckInInput = Pick<CheckIn, "name" | "every_min" | "late_min"> & { device_id: string };
/** Holds the link's secret: shown once. */
export interface CheckInMade {
  id: number;
  path: string;
  base?: string;
}
export interface RestoreTest {
  key: string;
  name: string;
  kind: string;
  device_id?: string;
  tested?: string; // YYYY-MM-DD
  note?: string;
  by?: string;
  due?: string;
  over: boolean;
}

// --- Updates and versions (M19, decision 0034; internal/api/updates.go) ---

export type UpdateStatus = "outdated" | "current" | "unknown";

export interface Vuln {
  id: string;
  severity?: string;
  score?: number;
  summary?: string;
  fixed?: string;
}

/** How a guest was put there, when its source says (model.Install, decision 0183). */
export interface Install {
  by: "compose" | "swarm" | "run" | "script" | "kubectl" | "helm" | "gitops" | "k3s";
  dir?: string;
  files?: string[];
  project?: string;
  service?: string;
  namespace?: string;
  workload?: string;
  container?: string;
  release?: string;
  k3s?: boolean;
}

export interface UpdateItem {
  key: string;
  device_id?: string;
  kind: "os" | "firmware" | "container" | "app" | "media";
  name: string;
  product?: string;
  version: string;
  since?: string;
  status: UpdateStatus;
  latest?: string;
  from?: "device" | "release" | "registry";
  packages?: number;
  notes?: string;
  url?: string;
  checked?: string;
  cves?: Vuln[];
  ignored?: UpdateIgnore; // decision 0135
  device_name?: string;
  host_name?: string;
  /** How it is installed (decision 0183). */
  host_os?: string;
  guest_kind?: DeviceDTO["guest_kind"];
  guest_id?: string;
  image?: string;
  install?: Install;
}

/** How an update is ignored: until something newer is known, or for good. */
export type UpdateIgnore = "version" | "always";

export interface UpdatesReport {
  online: boolean;
  cves: boolean;
  rackward_releases: boolean;
  checking: boolean;
  can_check: boolean;
  items: UpdateItem[];
  /** Apps Rackward recognises that didn't say their version: they want a login, or the read failed (decision 0147). */
  unread: { name: string; device_id?: string; device_name?: string; login?: boolean; error?: string }[];
  summary: { outdated: number; current: number; unknown: number; vulnerable: number; ignored: number };
  last_checked?: string;
  errors: string[];
  recent: EventDTO[];
}

export interface ChangelogSection {
  version: string;
  date?: string;
  body: string;
}

export interface ReleaseRef {
  version: string;
  url?: string;
  published?: string;
}

export interface AboutReport {
  version: string;
  commit: string;
  date: string;
  schema: number;
  release: boolean;
  rackward_releases: boolean;
  ask_releases?: boolean; // nobody has said yet: the app asks
  release_alerts: boolean; // a new release also goes to the alert targets
  alert_targets: number;
  latest?: { version?: string; url?: string; published?: string; newer: boolean; dismissed?: boolean; checked: string; error?: string;
    /** Every release newer than what runs, newest first, when there is more than one (decision 0177). */
    releases?: ReleaseRef[] };
  whats_new?: { from: string; to: string; sections: ChangelogSection[] };
  changelog: ChangelogSection[];
  last_upgrade?: { from_schema: number; to_schema: number; at: string; by?: string };
  /** In the container image (decision 0150). failed: an update that didn't start, while the version before it runs. */
  container?: {
    failed?: { version: string; at: string };
    not_kept?: string;
    /** The image's version, when a release installed from the app runs in its place (decision 0168). */
    image?: string;
  };
  /** Where Rackward can be updated from the app, or could be after one command (decision 0164). */
  one_click?: OneClick;
}

export interface OneClick {
  state: "off" | "ready" | "running" | "failed";
  to?: string; // running, failed: the release asked for
  reason?: string; // failed
}

// --- Config backups and diffs (M20, decision 0035; internal/api/configs.go) ---

export interface ConfigInfo {
  key: string;
  device_id?: string;
  device_name?: string;
  device_kind?: string;
  source: string;
  name: string;
  format: string;
  ext: string;
  hash: string;
  masked: number;
  size: number;
  since: string;
  checked: string;
  versions: number;
}

export interface ConfigsReport {
  configs: ConfigInfo[];
  recent: EventDTO[];
}

export interface ConfigVersion {
  id: number;
  hash: string;
  at: string;
  added: number;
  removed: number;
  size: number;
}

export interface DiffCell {
  n: number;
  text: string;
}

export interface DiffRow {
  kind: "same" | "changed" | "removed" | "added" | "skip";
  left?: DiffCell;
  right?: DiffCell;
  skip?: number;
}

export interface ConfigDiff {
  from: string;
  to: string;
  added: number;
  removed: number;
  sections: string[];
  rows: DiffRow[];
}

function configQuery(p: Record<string, string | undefined>): string {
  const q = new URLSearchParams();
  for (const [k, v] of Object.entries(p)) if (v !== undefined) q.set(k, v);
  return q.toString();
}

/** The URL of a config version's text (download: as a file to save). */
export function configTextURL(key: string, hash?: string, download = false): string {
  return "/api/configs/text?" + configQuery({ key, hash, download: download ? "1" : undefined });
}

// --- notes, runbooks, blast radius, DR document (M22, decision 0037; internal/api/notes.go) ---

export type NoteKind = "note" | "runbook";

export interface Attachment {
  id: number;
  note_id: number;
  name: string;
  type: string;
  size: number;
  sha256: string;
  created_at: string;
  created_by?: string;
}

export interface Note {
  id: number;
  subject: string; // device:<id> | service:<id> | "" (the whole lab)
  kind: NoteKind;
  title: string;
  body: string;
  version: number;
  created_at: string;
  created_by?: string;
  updated_at: string;
  updated_by?: string;
  attachments: Attachment[];
  subject_name?: string;
  subject_gone?: boolean;
  device_id?: string;
  snippet?: string;
  secret_warning?: boolean;
  /** Months between reviews: 0 (never), 3, 6 or 12 (M29, decision 0057). */
  review_every: number;
  reviewed_at: string;
  /** When it should be read again; absent when it has no schedule. */
  due_at?: string;
  /** That date has passed. */
  due?: boolean;
  /** The notes that link here (a single note only, without their text). */
  linked_from?: Note[];
}

export interface NoteVersion {
  version: number;
  kind: NoteKind;
  title: string;
  body?: string;
  at: string;
  author?: string;
  size: number;
}

export interface CredentialRef {
  subject: string;
  location: string;
  updated_at: string;
  updated_by?: string;
}

export interface NoteList {
  notes: Note[];
  credentials: CredentialRef[];
  max_attachment: number;
  /** How many of the notes listed are due for review. */
  due_count: number;
  /** With device=: notes about something else that link to the device or its services. */
  mentioned?: Note[];
}

export interface NoteInput {
  subject: string;
  kind: NoteKind;
  title: string;
  body: string;
  version?: number;
  /** Absent keeps the note's schedule. */
  review_every?: number;
}

/** Everything a [[link]] can point at (GET /api/notes/targets). */
export interface LinkTargets {
  notes: { id: number; title: string; kind: NoteKind; about?: string }[];
  devices: { id: string; name: string; kind: DeviceKind; guest?: boolean; present: boolean }[];
  services: { id: number; name: string; device_id?: string; device_name?: string }[];
}

export type NoteChangeCategory = "config" | "version" | "link" | "address" | "guest";

/** What changed on a note's device since the note was edited or reviewed. */
export interface NoteChanges {
  since: string;
  device_id: string;
  device_name: string;
  total: number;
  counts: Partial<Record<NoteChangeCategory, number>>;
  items: { ts: string; category: NoteChangeCategory; kind: string; summary: string; device_id: string; device_name: string }[];
}

export interface ImpactDevice {
  id: string;
  name: string;
  kind: DeviceKind;
  guest?: boolean;
  reason: "runs_on" | "cut_off" | "power" | "attached";
  via: string;
  via_id: string;
  status: string;
  still?: string[];
}

export interface Impact {
  subject: string;
  name: string;
  devices: ImpactDevice[];
  degraded: ImpactDevice[];
  services: { id: number; name: string; device_id?: string; device_name?: string; target?: string }[];
  apps: string[];
  domains: { host: string; url: string }[];
}

/** An opt-in action offered now (M26, internal/api/actions.go). */
export interface Action {
  kind: string;
  verb: string;
  arg?: string;
  label: string;
  target: string;
  via: string;
  detail: string;
  /** The target's name must be typed. */
  dangerous: boolean;
  /** Devices whose blast radius the confirm dialog shows. */
  affects?: string[];
}

export interface DRGap {
  kind: "credentials" | "runbook" | "backup";
  device_id?: string;
  name: string;
  text: string;
}

export interface DRDoc {
  title: string;
  markdown: string;
  gaps: DRGap[];
  devices: number;
  guests: number;
  services: number;
  documented: number;
  generated_at: string;
}

/** Every note as Markdown files in a zip (M29). */
export const notesExportURL = "/api/notes/export.zip";

function noteQuery(p: Record<string, string | undefined>): string {
  const q = new URLSearchParams();
  for (const [k, v] of Object.entries(p)) if (v) q.set(k, v);
  return q.toString();
}

/** Uploads a file to a note (multipart). */
export async function uploadAttachment(noteId: number, file: File): Promise<Attachment> {
  const fd = new FormData();
  fd.append("file", file, file.name);
  const res = await fetch(`/api/notes/${noteId}/attachments`, { method: "POST", body: fd, credentials: "same-origin" });
  const text = await res.text();
  let data: unknown = undefined;
  try {
    data = text ? JSON.parse(text) : undefined;
  } catch {
    /* not JSON */
  }
  if (!res.ok) throw new HttpError(res.status, (data as { error?: string } | undefined)?.error ?? `${res.status} ${res.statusText}`);
  return data as Attachment;
}

export const attachmentURL = (id: number, inline = false) => `/api/attachments/${id}${inline ? "?inline=1" : ""}`;


// --- assets and labels (M24, decision 0039; internal/api/assets.go, labels.go) ---

export type AssetStatus = "in_use" | "spare" | "retired";
export type DateState = "none" | "ok" | "ending" | "ended";

export interface AssetInput {
  device_id: string; // "" = not an inventory device
  name: string;
  status: AssetStatus;
  vendor: string;
  model: string;
  serial: string;
  quantity: number;
  purchased: string; // YYYY-MM-DD or ""
  price_cents: number | null; // per unit
  seller: string;
  warranty_until: string;
  eol: string;
  location: string;
  bin: string;
  note: string;
}

export interface Asset extends Omit<AssetInput, "price_cents" | "device_id"> {
  id: number;
  device_id?: string;
  price_cents?: number;
  warned_for?: string;
  created_at: string;
  updated_at: string;
  updated_by?: string;
  // judged
  device_name?: string;
  device_kind?: string;
  device_gone?: boolean;
  rack?: string; // where its device is mounted
  discovered?: { vendor?: string; model?: string; serial?: string };
  warranty: DateState;
  warranty_days?: number; // days left (negative = ended)
  eol_state: DateState;
  eol_days?: number;
  /** Used past its end of life on purpose; it holds for that date, and until review. */
  eol_accepted?: { for: string; note?: string; by?: string; at: string; review?: string };
  /** Why that doesn't hold any more. */
  eol_lapsed?: "date" | "review";
  total_cents?: number;
  age_months?: number;
}

export interface AssetDevice {
  id: string;
  name: string;
  kind: DeviceKind;
  vendor?: string;
  model?: string;
  serial?: string;
  present: boolean;
  guest?: boolean;
  location?: string;
}

export interface Money {
  cents: number;
  count: number;
  units: number;
  unpriced: number;
}

export interface AssetGroup {
  name: string;
  cost: Money;
  items: number[];
}

export interface AssetsReport {
  items: Asset[];
  totals: { in_use: Money; spare: Money; owned: Money; retired: Money; all: Money };
  warranties: number[];
  end_of_life: number[];
  locations: AssetGroup[];
  bins: AssetGroup[];
  untracked: AssetDevice[];
  devices: AssetDevice[];
  warranty_window_days: number;
  counts: {
    warranty_active: number;
    warranty_ending: number;
    warranty_ended: number;
    warranty_none: number;
    eol_soon: number;
    eol_past: number;
    eol_accepted: number;
  };
  currency: string;
  today: string;
}

export interface LabelSize {
  id: string;
  brand: string;
  name: string;
  w: number;
  h: number;
  tape?: boolean;
}

export interface LabelEnd {
  device_id: string;
  device: string;
  iface?: string;
  port?: string;
}

export interface LabelOptions {
  sizes: LabelSize[];
  sheets: string[];
  base?: string;
  devices: { id: string; name: string; kind: DeviceKind; model?: string; address?: string; location?: string; guest?: boolean; present: boolean }[];
  cables: { id: string; tag: string; a: LabelEnd; b: LabelEnd; speed?: string; source: string }[];
  ports: Record<string, { iface: string; port: string; peer?: string }[]>;
}

export type QRMode = "devices" | "all" | "none";

export interface LabelRequest {
  size: string;
  w?: number;
  h?: number;
  sheet?: string;
  qr?: QRMode;
  base?: string;
  devices?: string[];
  cables?: string[];
  ports?: string[]; // "<device>|<iface>"
}

export interface Label {
  kind: "device" | "cable" | "port";
  ref: string;
  w: number;
  h: number;
  qr?: { x: number; y: number; size: number; module: number; rows: string[]; link: string };
  lines: { x: number; y: number; size: number; bold?: boolean; text: string; width: number }[];
  warning?: string;
}

/** The labels as a PDF to print. */
export async function labelsPDF(req: LabelRequest): Promise<Blob> {
  const res = await fetch("/api/labels.pdf", {
    method: "POST",
    credentials: "same-origin",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(req),
  });
  if (!res.ok) {
    let msg = `${res.status} ${res.statusText}`;
    try {
      msg = ((await res.json()) as { error?: string }).error ?? msg;
    } catch {
      /* not JSON */
    }
    throw new HttpError(res.status, msg);
  }
  return res.blob();
}

/** An amount in the lab's currency: "€ 1,234.50" style, by the browser's locale. */
export function money(cents: number | undefined, currency: string): string {
  if (cents === undefined) return "—";
  const n = (cents / 100).toLocaleString(language, { minimumFractionDigits: cents % 100 === 0 ? 0 : 2, maximumFractionDigits: 2 });
  return currency ? `${n} ${currency}` : n;
}

// --- API tokens and the summary (M27, decision 0055; internal/api/tokens.go, summary.go) ---

export interface TokenScope {
  name: string;
  label: string;
  about: string;
  reads: string[]; // the routes it may GET
}
export interface ApiToken {
  id: number;
  name: string;
  hint: string; // the last characters of the secret
  scopes: string[];
  status: "active" | "off" | "expired" | "revoked"; // off: its user is switched off
  user_id: number; // whose it is; 0 = the admin
  user?: string;
  created_at: string;
  created_by?: string;
  expires_at: string | null;
  last_used_at: string | null;
  last_used_from?: string;
  revoked_at: string | null;
}
export interface TokenList {
  /** False with server.auth: none: nothing is asked for, so tokens aren't needed. */
  enabled: boolean;
  mode: string;
  max: number;
  scopes: TokenScope[];
  tokens: ApiToken[];
}

// --- view-only users (decision 0145; internal/api/users.go) ---

export interface User {
  id: number;
  name: string;
  role: "viewer" | "admin";
  enabled: boolean;
  password: boolean; // has one: can sign in
  stay: boolean; // stays signed in for a year
  comment?: string;
  created_at: string;
  created_by?: string;
  last_login_at: string | null;
  tokens: number; // that still work
  via?: string; // the app they sign in with (decision 0146)
  waiting?: boolean; // signed in there, and waits for the admin's OK
}
export interface UserList {
  /** False with server.auth: none, where nobody is asked who they are. */
  enabled: boolean;
  mode: Session["mode"];
  admin?: string; // the admin account's name
  admin_group?: string; // the sign-in app's group that decides who is an admin
  max: number;
  users: User[];
}
/** What's left out stays as it is; password "" = none. */
export interface UserEdit {
  name?: string;
  password?: string;
  enabled?: boolean;
  stay?: boolean;
  comment?: string;
  role?: User["role"]; // only of people who sign in with another app
}

/** The app people sign in with (decision 0146, internal/api/oidc.go). */
export interface SignInApp {
  available: boolean; // only with server.auth: password
  mode: Session["mode"];
  set: boolean;
  enabled: boolean;
  name: string;
  issuer: string;
  client_id: string;
  has_secret: boolean; // the secret itself is never sent
  redirect_url: string;
  username_claim: string;
  groups_claim: string;
  admin_group: string;
  new_people: "look" | "wait";
  ca_cert: string;
}
/** What's left out stays as it is. */
export type SignInAppEdit = Partial<Omit<SignInApp, "available" | "mode" | "set" | "has_secret">> & { client_secret?: string };

export interface Summary {
  v: number;
  generated_at: string;
  devices: { total: number; up: number; down: number; unknown: number };
  guests: { total: number; running: number };
  services: { total: number; up: number; down: number; unknown: number; paused: number };
  alerts: { open: number; recovering: number };
  updates: { available: number; vulnerable: number };
  exposures: { fix: number; check: number };
  backups: { failing: number; missing: number };
  certificates: { expiring: number; expired: number };
  assets: { eol_soon: number; eol_past: number };
  scan: { last: string | null; sources: number; failed: number; failed_names: string[] };
  missing: string[];
}

// --- showcase (M25, decisions 0041 and 0132; internal/api/showcase.go) ---

export type ShowSize = "desktop" | "large" | "phone";
/** What a link shows and how. items: a page ("map", "services" …), "rack:<id>" or "card". */
export interface ShowSpec {
  items: string[];
  hide_names?: boolean; // kinds instead of made-up names
  models?: boolean; // default true
  addresses?: boolean; // made-up ones
  titles?: boolean; // real names of films and series
  dark?: boolean;
  size?: ShowSize;
  whole?: string[]; // items shown from top to bottom
  sidebar?: boolean;
  title?: string;
}
export interface ShareLink {
  id: number;
  token: string;
  title: string;
  path: string; // "/share/<token>"
  show: ShowSpec;
  created_at: string;
  updated_at: string;
  expires_at: string | null;
  expired: boolean;
  created_by?: string;
  views: number;
  last_viewed: string | null;
}
export interface ShowcaseReport {
  sharing: boolean;
  racks: { id: number; name: string; units: number; form?: "box" | "din" }[];
  summary: string;
  shares: ShareLink[];
  base_url?: string;
  title: string; // the stats card's heading when none is given
}
/** A picture for a link; text is everything it shows, which the server searches for real names. */
export interface SharePicture {
  item: string;
  png: Blob;
  text: string;
  width: number;
}

function sendShare<T>(path: string, body: object, pictures: SharePicture[]): Promise<T> {
  const f = new FormData();
  f.append("share", JSON.stringify({ ...body, pictures: pictures.map(({ item, text, width }) => ({ item, text, width })) }));
  pictures.forEach((p, i) => f.append(`png${i}`, p.png, `${i}.png`));
  return fetch(path, { method: "POST", credentials: "same-origin", body: f }).then((r) => answer<T>(r));
}

/** The stats card, drawn by the server. A title that names the lab is a 422 HttpError. */
export async function statsCard(dark: boolean, title: string): Promise<string> {
  const q = new URLSearchParams({ theme: dark ? "dark" : "light", title });
  const res = await fetch("/api/showcase/card?" + q.toString(), { credentials: "same-origin" });
  return res.ok ? res.text() : answer<string>(res);
}

export const api = {
  tokens: () => call<TokenList>("GET", "/api/tokens"),
  users: () => call<UserList>("GET", "/api/users"),
  addUser: (u: UserEdit) => call<User>("POST", "/api/users", u),
  saveUser: (id: number, u: UserEdit) => call<void>("PUT", `/api/users/${id}`, u),
  removeUser: (id: number) => call<void>("DELETE", `/api/users/${id}`),
  signInApp: () => call<SignInApp>("GET", "/api/sign-in-app"),
  saveSignInApp: (a: SignInAppEdit) => call<SignInApp>("PUT", "/api/sign-in-app", a),
  removeSignInApp: () => call<void>("DELETE", "/api/sign-in-app"),
  checkSignInApp: (issuer: string, ca_cert: string) =>
    call<{ issuer: string; pkce: boolean; groups: boolean }>("POST", "/api/sign-in-app/check", { issuer, ca_cert }),
  makeToken: (t: { name: string; scopes: string[]; expires_days: number; user_id: number }) =>
    call<{ token: string; item: ApiToken }>("POST", "/api/tokens", t),
  revokeToken: (id: number) => call<void>("DELETE", `/api/tokens/${id}`),
  summary: () => call<Summary>("GET", "/api/summary"),
  showcase: () => call<ShowcaseReport>("GET", "/api/showcase"),
  showcaseSettings: (sharing: boolean) => call<void>("PUT", "/api/showcase/settings", { sharing }),
  /** The last look at a picture's text before it is saved: 422 = it names something real. */
  checkShown: (text: string) =>
    fetch("/api/showcase/check", { method: "POST", credentials: "same-origin", headers: { "Content-Type": "text/plain" }, body: text }).then((r) => answer<void>(r)),
  addShare: (sp: ShowSpec & { expires_days: number }, pictures: SharePicture[]) =>
    sendShare<{ id: number; token: string; path: string }>("/api/shares", sp, pictures),
  refreshShare: (id: number, pictures: SharePicture[]) => sendShare<void>(`/api/shares/${id}/refresh`, {}, pictures),
  revokeShare: (id: number) => call<void>("DELETE", `/api/shares/${id}`),
  assets: () => call<AssetsReport>("GET", "/api/assets"),
  addAsset: (a: AssetInput) => call<{ id: number }>("POST", "/api/assets", a),
  saveAsset: (id: number, a: AssetInput) => call<void>("PUT", `/api/assets/${id}`, a),
  removeAsset: (id: number) => call<void>("DELETE", `/api/assets/${id}`),
  assetSettings: (s: { currency?: string; warranty_window_days?: number }) => call<void>("PUT", "/api/assets/settings", s),
  labelOptions: () => call<LabelOptions>("GET", "/api/labels/options"),
  labels: (req: LabelRequest) => call<{ labels: Label[] }>("POST", "/api/labels", req).then((r) => r.labels ?? []),
  notes: (p: { q?: string; subject?: string; lab?: boolean; kind?: string; device?: string; due?: boolean } = {}) =>
    call<NoteList>("GET", "/api/notes?" + noteQuery({ ...p, lab: p.lab ? "1" : undefined, due: p.due ? "1" : undefined })),
  noteTargets: () => call<LinkTargets>("GET", "/api/notes/targets"),
  noteReviewed: (id: number) => call<Note>("POST", `/api/notes/${id}/reviewed`),
  noteChanges: (id: number) => call<NoteChanges>("GET", `/api/notes/${id}/changes`),
  note: (id: number) => call<Note>("GET", `/api/notes/${id}`),
  addNote: (n: NoteInput) => call<Note>("POST", "/api/notes", n),
  saveNote: (id: number, n: NoteInput) => call<Note>("PUT", `/api/notes/${id}`, n),
  removeNote: (id: number) => call<void>("DELETE", `/api/notes/${id}`),
  noteVersions: (id: number) => call<{ versions: NoteVersion[] }>("GET", `/api/notes/${id}/versions`).then((r) => r.versions ?? []),
  noteVersion: (id: number, v: number) => call<NoteVersion>("GET", `/api/notes/${id}/versions/${v}`),
  removeAttachment: (id: number) => call<void>("DELETE", `/api/attachments/${id}`),
  setCredentials: (subject: string, location: string) =>
    call<void>("PUT", `/api/credentials/${encodeURIComponent(subject)}`, { location }),
  impact: (subject: string) => call<Impact>("GET", "/api/impact?" + noteQuery({ subject })),
  dr: () => call<DRDoc>("GET", "/api/dr"),
  configs: (device?: string) => call<ConfigsReport>("GET", "/api/configs?" + configQuery({ device })),
  configVersions: (key: string) =>
    call<{ config: ConfigInfo; versions: ConfigVersion[] }>("GET", "/api/configs/versions?" + configQuery({ key })),
  configDiff: (key: string, to?: string, from?: string, context?: number | "all") =>
    call<ConfigDiff>(
      "GET",
      "/api/configs/diff?" + configQuery({ key, to, from, context: context === undefined ? undefined : String(context) }),
    ),
  session: () => call<Session>("GET", "/api/session"),
  updates: () => call<UpdatesReport>("GET", "/api/updates"),
  updateSettings: (b: { online?: boolean; rackward_releases?: boolean; release_alerts?: boolean }) =>
    call<void>("PUT", "/api/updates/settings", b),
  checkUpdates: () => call<void>("POST", "/api/updates/check", {}),
  /** "" shows it again. */
  ignoreUpdate: (key: string, ignore: UpdateIgnore | "") => call<void>("PUT", "/api/updates/ignored", { key, ignore }),
  ignoreBackup: (key: string, ignored: boolean) => call<void>("PUT", "/api/backups/ignored", { key, ignored }),
  addCheckIn: (b: CheckInInput) => call<CheckInMade>("POST", "/api/backups/checkins", b),
  saveCheckIn: (id: number, b: CheckInInput) => call<void>("PUT", `/api/backups/checkins/${id}`, b),
  newCheckInLink: (id: number) => call<CheckInMade>("POST", `/api/backups/checkins/${id}/link`),
  deleteCheckIn: (id: number) => call<void>("DELETE", `/api/backups/checkins/${id}`),
  saveRestoreTest: (b: { key: string; tested: string; note: string }) => call<void>("PUT", "/api/backups/restores", b),
  setRestoreDays: (days: number) => call<void>("PUT", "/api/backups/restores/reminder", { days }),
  deviceVersions: (id: string) =>
    call<{ items: UpdateItem[]; history: EventDTO[] }>("GET", `/api/devices/${encodeURIComponent(id)}/versions`),
  actions: (subject: string) =>
    call<{ actions: Action[] }>("GET", "/api/actions?" + noteQuery({ subject })).then((r) => r.actions ?? []),
  runAction: (b: { subject: string; kind: string; verb: string; arg?: string; confirm?: string }) =>
    call<{ message: string; pending?: boolean }>("POST", "/api/actions", b),
  about: () => call<AboutReport>("GET", "/api/about"),
  aboutSeen: () => call<void>("POST", "/api/about/seen", {}),
  /** Look for a newer Rackward now; answers when done. */
  checkRelease: () => call<void>("POST", "/api/about/check", {}),
  dismissRelease: (version: string) => call<void>("POST", "/api/about/dismiss", { version }),
  login: (username: string, password: string) => call<Session>("POST", "/api/login", { username, password }),
  setup: (username: string, password: string, confirm: string) =>
    call<AccountResult>("POST", "/api/setup", { username, password, confirm }),
  changeAccount: (b: { current: string; password?: string; confirm?: string; username?: string }) =>
    call<Session>("POST", "/api/account/password", b),
  newRecoveryCode: (current: string) => call<AccountResult>("POST", "/api/account/recovery", { current }),
  resetPassword: (b: { username: string; code: string; password: string; confirm: string }) =>
    call<AccountResult>("POST", "/api/account/reset", b),
  portMapURL: (format: PortMapFormat, device?: string) =>
    `/api/portmap?format=${format}${device ? `&device=${encodeURIComponent(device)}` : ""}`,
  logout: () => call<Session>("POST", "/api/logout", {}),
  /** allWiFi: also every device on one of the map's access points. */
  topology: (allWiFi = false) => call<Topology>("GET", allWiFi ? "/api/topology?wifi=1" : "/api/topology"),
  device: (id: string) => call<DeviceDetail>("GET", `/api/devices/${encodeURIComponent(id)}`),
  health: () => call<{ items: HealthDTO[]; counts: HealthBadge }>("GET", "/api/health"),
  events: (limit = 40) => call<{ events: EventDTO[] }>("GET", `/api/events?limit=${limit}`),
  logs: (f: LogFilter, before = "", limit = 200) => {
    const p = logParams(f);
    p.set("limit", String(limit));
    if (before) p.set("before", before);
    return call<{ entries: LogEntryDTO[]; next?: string }>("GET", `/api/logs?${p}`).then((r) => ({ ...r, entries: r.entries ?? [] }));
  },
  logSummary: (f: LogFilter) =>
    call<{ summary: LogSummary; recurring?: LogRecurring[]; from: string; to: string }>("GET", `/api/logs/summary?${logParams(f)}`),
  deviceList: () => call<{ devices: DeviceDTO[] }>("GET", "/api/devices").then((r) => r.devices ?? []),
  /** The device inventory as a file (M30): one row per device. */
  deviceExportURL: (format: "csv" | "md") => `/api/devices.${format}`,
  logSetup: () => call<{ setup: LogSetup; senders: LogSender[] }>("GET", "/api/logs/setup"),
  logExportURL: (f: LogFilter, format: "csv" | "json") => {
    const p = logParams(f);
    p.set("format", format);
    return `/api/logs/export?${p}`;
  },
  saveLayout: (positions: { device_id: string; x: number; y: number; anchor?: string }[], clear: string[] = [], cards: ({ device_id: string } & MapCard)[] = [], zones?: MapZone[], no_zone?: string[]) =>
    call<{ saved: number; skipped: string[] }>("PUT", "/api/layout", { positions, clear, cards, zones, no_zone }),
  saveWiFiGroup: (ap: string, c: Omit<WiFiGroup, "ap_id" | "out">) =>
    call<{ saved: boolean }>("PUT", `/api/wifi-groups/${encodeURIComponent(ap)}`, c),
  deleteWiFiGroup: (ap: string) => call<{ deleted: boolean }>("DELETE", `/api/wifi-groups/${encodeURIComponent(ap)}`),
  setWiFiGroupOut: (ap: string, device_id: string, out: boolean) =>
    call<{ saved: boolean }>("PUT", `/api/wifi-groups/${encodeURIComponent(ap)}/out`, { device_id, out }),
  scan: () => call<{ queued: boolean }>("POST", "/api/scan", {}),
  ports: (id: string) => call<Ports>("GET", `/api/devices/${encodeURIComponent(id)}/ports`),
  gearFromNetBox: (slug: string) => call<Gear>("GET", `/api/gear/nb/${encodeURIComponent(slug)}`),
  gearCopy: (id: string) => call<Gear & OwnGear>("GET", `/api/gear/copy?id=${encodeURIComponent(id)}`),
  previewGear: (g: OwnGear) => call<Gear>("POST", "/api/gear/preview", g),
  saveGear: (slug: string, g: OwnGear) => call<Gear>("PUT", `/api/gear/my/${encodeURIComponent(slug)}`, g),
  removeGear: (slug: string) => call<void>("DELETE", `/api/gear/my/${encodeURIComponent(slug)}`),
  saveFaceplate: (id: string, faceplate: { model?: string; parts?: Record<string, string>; layout?: Layout | null } | null) =>
    call<{ faceplate: Faceplate }>("PUT", `/api/devices/${encodeURIComponent(id)}`, { faceplate }),
  faceplateLayouts: () => call<{ builtin: LayoutTemplate[]; saved: SavedLayout[] }>("GET", "/api/faceplates/layouts"),
  faceplates: () => call<{ devices: FaceplateRow[]; catalog: { commit: string; commit_date: string; types: number } }>("GET", "/api/faceplates"),
  catalogSearch: (q: string, vendor = "") =>
    call<{ types: CatalogEntry[] }>("GET", `/api/catalog/search?q=${encodeURIComponent(q)}&vendor=${encodeURIComponent(vendor)}`),
  exportURL: (id: string) => `/api/devices/${encodeURIComponent(id)}/faceplate.yaml`,
  routes: () => call<{ routes: RouteDTO[] }>("GET", "/api/routes").then((r) => r.routes ?? []),
  dnsServers: (device?: string) =>
    call<{ servers: DNSServerDTO[] }>("GET", "/api/dns" + (device ? `?device=${encodeURIComponent(device)}` : "")).then((r) => r.servers ?? []),
  ipam: () => call<IPAMReport>("GET", "/api/ipam"),
  addressesURL: "/api/ipam.csv",
  addIPRecord: (x: IPRecordInput) => call<{ id: number }>("POST", "/api/ip-records", x),
  saveIPRecord: (id: number, x: IPRecordInput) => call<void>("PUT", `/api/ip-records/${id}`, x),
  removeIPRecord: (id: number) => call<void>("DELETE", `/api/ip-records/${id}`),
  nameSubnet: (cidr: string, name: string) => call<void>("PUT", "/api/ip-subnets", { cidr, name }),
  setSubnetVLAN: (cidr: string, vlan: number) => call<void>("PUT", "/api/subnet-vlans", { cidr, vlan }),
  exposure: () => call<ExposureReport>("GET", "/api/exposure"),
  acceptExposure: (key: string, accepted: boolean, note = "") => call<void>("PUT", "/api/exposure/accepted", { key, accepted, note }),
  acceptHealth: (h: Pick<HealthDTO, "device_id" | "kind" | "name">, accepted: boolean, note = "") =>
    call<void>("PUT", "/api/health/accepted", { device_id: h.device_id, kind: h.kind, name: h.name, accepted, note }),
  fineOff: (devices: string[], fine: boolean) => call<void>("PUT", "/api/guests/fine-off", { devices, fine }),
  backups: () => call<BackupsReport>("GET", "/api/backups"),
  power: () => call<PowerReport>("GET", "/api/power"),
  powerSettings: (b: { price_per_kwh?: number; currency?: string; rated?: Record<string, number | null> }) =>
    call<void>("PUT", "/api/power/settings", b),
  powerFeeds: (feed: string, targets: { device_id?: string; rack_item_id?: number; outlet?: string }[]) =>
    call<void>("PUT", "/api/power/feeds", { feed, targets }),
  privateNets: (device?: string) =>
    call<{ private_nets: PrivateNetDTO[] }>("GET", "/api/private-nets" + (device ? `?device=${encodeURIComponent(device)}` : "")).then((r) => r.private_nets ?? []),
  routers: (device?: string) =>
    call<{ routers: RouterDTO[] }>("GET", "/api/routers" + (device ? `?device=${encodeURIComponent(device)}` : "")).then((r) => r.routers ?? []),
  home: () =>
    call<HomeData>("GET", "/api/home").then((h) => ({
      ...h,
      tiles: (h.tiles ?? []).map((t) => ({ ...t, widgets: t.widgets ?? [] })),
      categories: h.categories ?? [],
      groups: h.groups ?? [],
      info: h.info ?? [],
      bookmarks: h.bookmarks ?? [],
      attention: h.attention ?? [],
      layouts: h.layouts?.length ? h.layouts : [{ slug: "main", name: "Main" }],
      layout: h.layout || "main",
      look: lookOf(h.look),
    })),
  homeBackdrop: () => call<Backdrop>("GET", "/api/home/backdrop").then((b) => ({ ...b, look: lookOf(b.look) })),
  homeIconURL: (key: string, hash?: string) => `/api/home/icon/${encodeURIComponent(key)}${hash ? `?v=${hash}` : ""}`,
  saveTile: (key: string, t: TileEdit) => call<void>("PUT", `/api/home/tiles/${encodeURIComponent(key)}`, t),
  resetTile: (key: string) => call<void>("DELETE", `/api/home/tiles/${encodeURIComponent(key)}`),
  addLink: (t: { name: string; url: string; category: string; pinned: boolean; description?: string; icon?: string; card?: boolean }) =>
    call<{ key: string }>("POST", "/api/home/links", t),
  places: (q: string) => call<Place[]>("GET", `/api/home/places?q=${encodeURIComponent(q)}`),
  /** What a pasted address is: its page read on a local address (decision 0077). */
  identifyLink: (address: string, except?: string) =>
    call<LinkGuess>("POST", "/api/home/links/identify", except ? { address, except } : { address }),
  tileSource: (key: string) => call<SourceOffer | null>("GET", `/api/home/tiles/${encodeURIComponent(key)}/source`),
  orderTiles: (keys: string[]) => call<void>("PUT", "/api/home/order", { keys }),
  refreshHome: () => call<void>("POST", "/api/home/refresh", {}),
  watchHome: () => call<void>("PUT", "/api/home/watch", {}),
  widgetDefs: () => call<WidgetDefs>("GET", "/api/home/widget-defs"),
  widgets: () => call<WidgetConfig[]>("GET", "/api/home/widgets"),
  addWidget: (w: Partial<WidgetConfig>) => call<{ id: number }>("POST", "/api/home/widgets", w),
  saveWidget: (id: number, w: Partial<WidgetConfig>) => call<void>("PUT", `/api/home/widgets/${id}`, w),
  removeWidget: (id: number) => call<void>("DELETE", `/api/home/widgets/${id}`),
  testWidget: (w: Partial<WidgetConfig>) => call<WidgetTest>("POST", "/api/home/widgets/test", w),
  saveGroup: (
    name: string,
    g: { columns: number; collapsed: boolean; own?: boolean; style?: string; icon?: string; tab?: string; hide_header?: boolean; parent?: string; width?: number },
  ) => call<void>("PUT", `/api/home/groups/${encodeURIComponent(name)}`, g),
  saveLook: (l: HomeLook) => call<void>("PUT", "/api/home/look", l),
  uploadBackground: (file: Blob) =>
    fetch("/api/home/background", { method: "PUT", body: file, credentials: "same-origin" }).then(async (r) => {
      if (!r.ok) throw new HttpError(r.status, ((await r.json().catch(() => ({}))) as { error?: string }).error ?? r.statusText);
    }),
  removeBackground: () => call<void>("DELETE", "/api/home/background"),
  addInfo: (kind: InfoKind, settings: Record<string, string>) => call<{ id: number }>("POST", "/api/home/info", { kind, settings }),
  saveInfo: (id: number, settings: Record<string, string>) => call<void>("PUT", `/api/home/info/${id}`, { settings }),
  removeInfo: (id: number) => call<void>("DELETE", `/api/home/info/${id}`),
  orderInfo: (ids: number[]) => call<void>("PUT", "/api/home/info-order", { ids }),
  addBookmark: (b: Omit<HomeBookmark, "id" | "position">) => call<{ id: number }>("POST", "/api/home/bookmarks", b),
  saveBookmark: (id: number, b: Omit<HomeBookmark, "id" | "position">) => call<void>("PUT", `/api/home/bookmarks/${id}`, b),
  removeBookmark: (id: number) => call<void>("DELETE", `/api/home/bookmarks/${id}`),
  orderBookmarks: (ids: number[]) => call<void>("PUT", "/api/home/bookmarks-order", { ids }),
  previewImport: (files: ImportFiles, vars: Record<string, string>) =>
    call<ImportPlan>("POST", "/api/home/import/preview", { files, vars }),
  applyImport: (files: ImportFiles, vars: Record<string, string>, overwrite: string[], hide_others: boolean) =>
    call<ImportResult>("POST", "/api/home/import", { files, vars, overwrite, hide_others }),
  homeExportURL: () => "/api/home/export",
  // Home as YAML (decision 0082).
  homeYAML: () => call<{ yaml: string }>("GET", "/api/home/yaml"),
  homeVersions: () => call<HomeVersion[]>("GET", "/api/home/versions"),
  saveHomeVersion: (cause: "preset") => call<{ id: number; saved: boolean }>("POST", "/api/home/versions", { cause }),
  restoreHomeVersion: (id: number) => call<void>("POST", `/api/home/versions/${id}/restore`),
  addHomeLayout: (name: string, from: string) => call<HomeLayoutInfo>("POST", "/api/home/layouts", { name, from }),
  saveHomeLayout: (slug: string, l: { name: string; new_cards?: "show" | "hide" }) =>
    call<void>("PUT", `/api/home/layouts/${encodeURIComponent(slug)}`, l),
  removeHomeLayout: (slug: string) => call<void>("DELETE", `/api/home/layouts/${encodeURIComponent(slug)}`),
  orderHomeLayouts: (slugs: string[]) => call<void>("PUT", "/api/home/layouts-order", { slugs }),
  shareLayout: () => call<{ yaml: string }>("GET", "/api/home/share").then((r) => r.yaml),
  checkSharedLayout: (yaml: string) => call<LayoutShare>("POST", "/api/home/share/check", { yaml }),
  importSharedLayout: (yaml: string, changes: string[]) =>
    call<{ done: string[]; problems: YAMLProblem[]; version: number }>("POST", "/api/home/share", { yaml, changes }),
  seeGateway: () => call<GatewaySeen>("POST", "/api/setup/gateway"),
  checkArrange: (suggested: ArrangeSuggestion[]) => call<ArrangeProposal>("POST", "/api/home/arrange/check", { suggested }),
  applyArrange: (suggested: ArrangeSuggestion[], changes: string[]) =>
    call<{ done: string[]; problems: YAMLProblem[]; version: number }>("POST", "/api/home/arrange", { suggested, changes }),
  arrangeOffered: () => call<void>("POST", "/api/home/arrange/offered"),
  checkHomeYAML: (yaml: string) => call<YAMLPlan>("POST", "/api/home/yaml/check", { yaml }),
  applyHomeYAML: (yaml: string) => call<YAMLResult>("PUT", "/api/home/yaml", { yaml }),
  removeGroup: (name: string) => call<void>("DELETE", `/api/home/groups/${encodeURIComponent(name)}`),
  orderGroups: (names: string[]) => call<void>("PUT", "/api/home/groups-order", { names }),
  searchIcons: (q: string) => call<IconHit[]>("GET", `/api/home/icons/search?q=${encodeURIComponent(q)}`),
  uploadIcon: (key: string, variant: "main" | "other", file: Blob) => putImage(`/api/home/icons/upload/${encodeURIComponent(key)}/${variant}`, file),
  uploadMediaIcon: (app: string, file: Blob) => putImage(`/api/media/apps/${encodeURIComponent(app)}/icon`, file),
  removeIcon: (key: string, variant: "main" | "other") =>
    call<void>("DELETE", `/api/home/icons/upload/${encodeURIComponent(key)}/${variant}`),
  settings: () => call<UISettings>("GET", "/api/settings"),
  saveSettings: (s: Partial<UISettings>) => call<void>("PUT", "/api/settings", s),
  services: (window: UptimeWindow) => call<ServiceList>("GET", `/api/services?window=${window}`),
  service: (id: number, window: UptimeWindow) => call<ServiceDetail>("GET", `/api/services/${id}?window=${window}`),
  editService: (id: number, edit: ServiceEdit) => call<ServiceDetail>("PUT", `/api/services/${id}`, edit),
  addServicePort: (device_id: string, port: number) => call<{ port: number }>("POST", "/api/services", { device_id, port }),
  removeServicePort: (device: string, port: number) =>
    call<{ removed: number }>("DELETE", `/api/services/ports/${encodeURIComponent(device)}/${port}`),
  /** Removed for good; again: found again once it answers. */
  removeService: (id: number, again = false) => call<{ removed: number }>("DELETE", `/api/services/${id}${again ? "?again=1" : ""}`),
  restoreService: (device: string, port: number, host = "") =>
    call<void>("DELETE", `/api/services/removed/${encodeURIComponent(device)}/${port}${host ? `?host=${encodeURIComponent(host)}` : ""}`),
  alerts: (limit = 50, before = 0) =>
    call<AlertList>("GET", `/api/alerts?limit=${limit}${before ? `&before=${before}` : ""}`).then((l) => ({
      ...l,
      // Older servers sent null for an empty list.
      incidents: l.incidents ?? [],
      targets: (l.targets ?? []).map((t) => ({ ...t, rules: t.rules ?? [] })),
      tests: l.tests ?? [],
      rules: l.rules ?? [],
    })),
  openIncidents: () => call<AlertList>("GET", "/api/alerts?open=1&limit=200").then((l) => l.incidents ?? []),
  incident: (id: number) => call<IncidentDTO>("GET", `/api/alerts/${id}`),
  /** watch: the page is on screen, so the apps are read more often (decision 0121). */
  media: (watch = false) => call<MediaDTO>("GET", watch ? "/api/media?watch=1" : "/api/media"),
  mediaFolders: () => call<MediaFoldersDTO>("GET", "/api/media/folders"),
  mediaLibrary: () => call<MediaLibraryDTO>("GET", "/api/media/library"),
  saveMediaSettings: (s: MediaSettingsDTO) => call<void>("PUT", "/api/media/library/settings", s),
  readMediaLibrary: () => call<void>("POST", "/api/media/library/read"),
  mediaApps: () => call<{ apps: MediaAppInfo[]; kinds: string[] }>("GET", "/api/media/apps"),
  hideMediaSuggestion: (url: string, hidden: boolean) => call<{ hidden: boolean }>("PUT", "/api/media/suggestions/hidden", { url, hidden }),
  mediaSuggestions: (again = false) => call<{ suggestions: MediaSuggestion[] }>("GET", `/api/media/suggestions${again ? "?again=1" : ""}`),
  addMediaApp: (a: MediaAppInput) => call<{ added: string }>("POST", "/api/media/apps", a),
  editMediaApp: (name: string, a: MediaAppInput) =>
    call<{ saved: string }>("PUT", `/api/media/apps/${encodeURIComponent(name)}`, a),
  removeMediaApp: (name: string) => call<{ removed: string }>("DELETE", `/api/media/apps/${encodeURIComponent(name)}`),
  testMediaApp: (a: MediaAppInput) => call<MediaTestResult>("POST", "/api/media/test", a),
  testTarget: (target: string) => call<{ ok: boolean; error?: string }>("POST", "/api/alerts/test", { target }),
  testTargetURL: (url: string) => call<{ ok: boolean; error?: string }>("POST", "/api/alerts/test", { url }),
  saveTarget: (name: string, url: string) =>
    call<{ saved: string }>("PUT", `/api/alerts/targets/${encodeURIComponent(name)}`, { url }),
  removeTarget: (name: string) => call<{ removed: string }>("DELETE", `/api/alerts/targets/${encodeURIComponent(name)}`),
  alertChoices: () => call<AlertChoices>("GET", "/api/alerts/choices"),
  ackAlert: (id: number, acked: boolean) => call<IncidentDTO>("POST", `/api/alerts/${id}/ack`, { acked }),
  chooseAlerts: (set: Record<string, { on: boolean; notify: string[]; remind_s: number }>) => call<AlertChoices>("PUT", "/api/alerts/choices", { set }),
  saveRule: (r: AlertRuleDTO) => call<{ saved: string }>("PUT", `/api/alerts/rules/${encodeURIComponent(r.name)}`, r),
  removeRule: (name: string) => call<{ removed: string }>("DELETE", `/api/alerts/rules/${encodeURIComponent(name)}`),
  sources: () =>
    call<{ sources: SourceInfo[]; kinds: SourceKind[]; categories?: SourceCategory[] }>("GET", "/api/sources").then((r) => ({
      ...r,
      categories: r.categories ?? [],
    })),
  addSource: (s: SourceInput) => call<{ added: string }>("POST", "/api/sources", s),
  editSource: (name: string, s: SourceInput) => call<{ saved: string }>("PUT", `/api/sources/${encodeURIComponent(name)}`, s),
  removeSource: (name: string) => call<{ removed: string }>("DELETE", `/api/sources/${encodeURIComponent(name)}`),
  testSource: (s: SourceInput) => call<SourceTestResult>("POST", "/api/sources/test", s),
  checkCertificate: (kind: string, url: string) => call<CertificateCheck>("POST", "/api/sources/certificate", { kind, url }),
  addDevice: (d: ManualDeviceInput) => call<{ id: string }>("POST", "/api/devices", d),
  /** A device added by hand is this found one; "" parts the two (decision 0217). */
  sameDevice: (id: string, found: string) => call<{ id: string }>("PUT", `/api/devices/${encodeURIComponent(id)}`, { same_as: found }),
  editDevice: (id: string, d: ManualDeviceInput) => call<{ id: string }>("PUT", `/api/devices/${encodeURIComponent(id)}`, { manual: d }),
  /** "" takes back the name its source reports. */
  renameDevice: (id: string, name: string) => call<{ id: string }>("PUT", `/api/devices/${encodeURIComponent(id)}`, { name }),
  setDeviceKind: (id: string, kind: DeviceKind | "") => call<{ id: string }>("PUT", `/api/devices/${encodeURIComponent(id)}`, { kind }),
  removeDevice: (id: string) => call<void>("DELETE", `/api/devices/${encodeURIComponent(id)}`),
  clusterGraph: () => call<{ clusters: ClusterDTO[] }>("GET", "/api/cluster-graph"),
  addCable: (a: CableEnd, b: CableEnd, speedMbps?: number) =>
    call<{ id: string }>("POST", "/api/links", { a, b, ...(speedMbps ? { speed_mbps: speedMbps } : {}) }),
  setWiFi: (id: string, ap: string) => call<void>("PUT", `/api/devices/${encodeURIComponent(id)}/wifi`, { ap_id: ap }),
  setNASPorts: (id: string, serial: string, ports: NASPort[]) => call<void>("PUT", `/api/devices/${encodeURIComponent(id)}/nas-ports`, { serial, ports }),
  removeWiFi: (id: string) => call<void>("DELETE", `/api/devices/${encodeURIComponent(id)}/wifi`),
  removeCable: (id: string) => call<void>("DELETE", `/api/links/${encodeURIComponent(id)}`),
  suggestions: (all = false) => call<{ suggestions: SuggestionDTO[] }>("GET", `/api/suggestions${all ? "?all=1" : ""}`),
  acceptEol: (asset: number, accepted: boolean, note = "", review = "") => call<void>("PUT", `/api/assets/${asset}/eol-accepted`, { accepted, note, review }),
  acceptSuggestion: (id: string, name: string, gear = "") =>
    call<{ id: string }>("POST", `/api/suggestions/${encodeURIComponent(id)}/accept`, { name, gear }),
  dismissSuggestion: (id: string) => call<void>("POST", `/api/suggestions/${encodeURIComponent(id)}/dismiss`, {}),
  floors: () => call<FloorsReport>("GET", "/api/floors"),
  addFloor: (name: string, width_m: number, height_m: number) => call<{ id: number }>("POST", "/api/floors", { name, width_m, height_m }),
  editFloor: (id: number, f: { name: string; width_m: number; height_m: number; drawing?: Drawing }) =>
    call<void>("PUT", `/api/floors/${id}`, f),
  scaleFloor: (id: number, factor: number) => call<void>("POST", `/api/floors/${id}/scale`, { factor }),
  removeFloor: (id: number) => call<void>("DELETE", `/api/floors/${id}`),
  floorImage: (id: number, file: Blob) => putImage(`/api/floors/${id}/image`, file),
  removeFloorImage: (id: number) => call<void>("DELETE", `/api/floors/${id}/image`),
  place: (it: FloorItemInput) => call<{ id: number }>("POST", "/api/floor-items", it),
  // Only the input's fields are sent: callers pass a whole FloorItem, and the API refuses its id and jack_ports.
  editPlaced: (id: number, { floor_id, kind, device_id, rack_id, rack_item_id, label, icon, ports, x, y }: FloorItemInput) =>
    call<void>("PUT", `/api/floor-items/${id}`, { floor_id, kind, device_id, rack_id, rack_item_id, label, icon, ports, x, y }),
  unplace: (id: number) => call<void>("DELETE", `/api/floor-items/${id}`),
  wireJack: (id: number, port: number, w: JackWire) => call<Trace>("PUT", `/api/floor-items/${id}/ports/${port}`, w),
  racks: () => call<{ racks: Rack[]; rooms: HomeRoom[]; cables: RackCable[]; undo: RackUndo | null; kinds: RackItemKind[]; colors: string[]; max_units: number }>("GET", "/api/racks"),
  patch: (c: Omit<RackCable, "id">) => call<{ id: number }>("POST", "/api/rack-cables", c),
  bmcs: () => call<{ bmcs: BMC[] }>("GET", "/api/bmcs").then((r) => r.bmcs ?? []),
  setBmc: (device: string, host: { host_device_id: string } | { host_item_id: number }) =>
    call<{ device_id: string }>("PUT", `/api/bmcs/${encodeURIComponent(device)}`, host),
  clearBmc: (device: string) => call<void>("DELETE", `/api/bmcs/${encodeURIComponent(device)}`),
  editPatch: (
    id: number,
    l: { color: string; label: string; media: string; speed_mbps: number; exit: string; a_port?: string; b_port?: string; b_item?: number; b_room?: number; leaves?: boolean },
  ) =>
    call<{ id: number }>("PUT", `/api/rack-cables/${id}`, l),
  route: (cables: Omit<RackCable, "id">[]) => call<{ ids: number[] }>("POST", "/api/rack-routes", { cables }),
  unroute: (link: string) => call<{ removed: number }>("DELETE", `/api/rack-routes/${encodeURIComponent(link)}`),
  unpatch: (id: number) => call<void>("DELETE", `/api/rack-cables/${id}`),
  addRack: (name: string, units: number, width: number, form?: "box" | "din", room_id = 0) => call<{ id: number }>("POST", "/api/racks", { name, units, width, form: form ?? "", room_id }),
  editRack: (id: number, name: string, units: number, width: number, room_id: number) =>
    call<{ id: number }>("PUT", `/api/racks/${id}`, { name, units, width, room_id }),
  addRoom: (name: string, group: string) => call<{ id: number }>("POST", "/api/rooms", { name, group }),
  editRoom: (id: number, name: string, group: string) => call<{ id: number }>("PUT", `/api/rooms/${id}`, { name, group }),
  removeRoom: (id: number) => call<void>("DELETE", `/api/rooms/${id}`),
  removeRack: (id: number) => call<void>("DELETE", `/api/racks/${id}`),
  mount: (it: RackItemInput) => call<{ id: number }>("POST", "/api/rack-items", it),
  editItem: (id: number, it: RackItemInput) => call<{ id: number }>("PUT", `/api/rack-items/${id}`, it),
  swapItems: (id: number, other: number) => call<void>("POST", `/api/rack-items/${id}/swap`, { with: other }),
  undoRack: (id: number) => call<{ what: string }>("POST", "/api/racks/undo", { id }),
  unmount: (id: number) => call<void>("DELETE", `/api/rack-items/${id}`),
  restoreSuggestion: (id: string) => call<void>("POST", `/api/suggestions/${encodeURIComponent(id)}/restore`, {}),
};

/** Words for a guest's kind, and whether its ID is worth showing (a Proxmox VMID, not a UUID or a name). */
export const guestWord: Record<string, string> = { vm: "VM", lxc: "LXC", container: tr("container"), app: tr("app") };
export function guestIdShown(g: { guest_id?: string; name?: string }): string {
  const id = g.guest_id ?? "";
  return id && id !== g.name && id.length <= 8 ? id : "";
}

/** An app of a Kubernetes cluster, or a domain name that leads to one (decision 0139). */
export interface ClusterNode {
  id: string;
  name: string;
  namespace?: string;
  kind: string;
  role: string;
  /** Its column: 0 names, 1 apps, 2 what apps use. */
  layer: number;
  /** off: scaled to 0 on purpose. */
  status?: "up" | "warning" | "down" | "off";
  ready: number;
  want: number;
  reasons: string[];
  image?: string;
  device_id?: string;
  hosts: { name: string; device_id?: string }[];
  system?: boolean;
  icon?: string;
  icon_dark?: string;
  /** A domain that is checked: its address and how fast it answered. */
  url?: string;
  latency_ms?: number;
}
export interface ClusterEdge {
  from: string;
  to: string;
  protocol: string;
  via: "ingress" | "env" | "traffic";
  service?: string;
  env?: string;
  requests?: number;
  errors?: number;
}
export interface ClusterDTO {
  source: string;
  device_id?: string;
  read_at: string;
  nodes: ClusterNode[];
  edges: ClusterEdge[];
  namespaces: string[];
}
