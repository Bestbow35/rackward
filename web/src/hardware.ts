// The rack hardware library (decision 0019): what people put in homelab racks,
// each with its height and how to draw its front. Looks are approximations
// drawn from the item's type, port and bay counts; nothing is a photo.
// A preset is only the UI's drawing hint: the server stores its slug.
import { tr } from "./i18n";
import type { RackItemKind } from "./api";

export type Style =
  | "dell" | "hpe" | "supermicro" | "lenovo" | "cisco" | "synology" | "qnap" | "netapp"
  | "unifi" | "mikrotik" | "netgear" | "tplink" | "juniper" | "fortinet"
  | "apc" | "cyberpower" | "eaton" | "tripplite" | "generic" | "light";

export type Look =
  | { t: "server"; bays: number; bay: "lff" | "sff"; style: Style }
  | { t: "blade"; sleds: number; style: Style }
  | { t: "pc"; style: Style } // tower-style rackmount chassis: fans + 5.25" bays
  | { t: "switch"; sfp: number; style: Style; screen?: boolean }
  | { t: "patch"; fiber?: boolean }
  | { t: "ups"; style: Style }
  | { t: "battery"; style: Style }
  | { t: "pdu"; style: Style }
  | { t: "kvm" }
  | { t: "console" } // folding LCD keyboard drawer
  | { t: "monitor" } // fixed rack-mount screen
  | { t: "shelf"; holds?: "minipc" | "pi" | "desktop" | "din" }
  | { t: "pi" } // Raspberry Pi mount
  | { t: "brush" }
  | { t: "dring" }
  | { t: "blank"; vented?: boolean }
  | { t: "fan"; fans: number }
  | { t: "drawer" }
  | { t: "minipc" }
  | { t: "generic" };

export type Category = "servers" | "storage" | "network" | "cabling" | "power" | "console" | "other" | "mini";

export const categories: { id: Category; label: string }[] = [
  { id: "servers", label: tr("Servers") },
  { id: "storage", label: tr("Storage") },
  { id: "network", label: tr("Network") },
  { id: "cabling", label: tr("Patch & cabling") },
  { id: "power", label: tr("Power") },
  { id: "console", label: tr("KVM & console") },
  { id: "other", label: tr("Shelves & other") },
  { id: "mini", label: tr("Mini rack (10″)") },
];

export interface Preset {
  id: string;
  name: string;
  vendor?: string;
  category: Category;
  kind: RackItemKind;
  height: number;
  /** 10 = made for 10″ mini racks; 0 = fits either; default 19. */
  width?: 0 | 10 | 19;
  /** Ports, outlets or keystones drawn; editable where it varies. */
  ports?: number;
  editPorts?: number[];
  look: Look;
  /** Matched against a device's vendor + model to pick its look. */
  match?: RegExp;
}

const srv = (id: string, vendor: string, name: string, height: number, bays: number, bay: "lff" | "sff", style: Style, match?: RegExp): Preset => ({
  id, vendor, name, category: "servers", kind: "server", height, look: { t: "server", bays, bay, style }, match,
});
const sw = (id: string, vendor: string, name: string, ports: number, sfp: number, style: Style, match?: RegExp, extra: Partial<Preset> = {}): Preset => ({
  id, vendor, name, category: "network", kind: "switch", height: 1, ports, look: { t: "switch", sfp, style }, match, ...extra,
});

export const presets: Preset[] = [
  // --- servers ---
  srv("dell-r630", "Dell", "PowerEdge R630 (10× 2.5″)", 1, 10, "sff", "dell", /\bR630\b/i),
  srv("dell-r640", "Dell", "PowerEdge R640 (10× 2.5″)", 1, 10, "sff", "dell", /\bR640\b/i),
  srv("dell-r650", "Dell", "PowerEdge R650 (10× 2.5″)", 1, 10, "sff", "dell", /\bR650\b/i),
  srv("dell-r720-lff", "Dell", "PowerEdge R720 (8× 3.5″)", 2, 8, "lff", "dell", /\bR720\b(?!xd)/i),
  srv("dell-r720xd", "Dell", "PowerEdge R720xd (12× 3.5″)", 2, 12, "lff", "dell", /\bR720xd\b/i),
  srv("dell-r730-lff", "Dell", "PowerEdge R730 (8× 3.5″)", 2, 8, "lff", "dell", /\bR730\b(?!xd)/i),
  srv("dell-r730-sff", "Dell", "PowerEdge R730 (16× 2.5″)", 2, 16, "sff", "dell"),
  srv("dell-r730xd", "Dell", "PowerEdge R730xd (12× 3.5″)", 2, 12, "lff", "dell", /\bR730xd\b/i),
  srv("dell-r730xd-sff", "Dell", "PowerEdge R730xd (24× 2.5″)", 2, 24, "sff", "dell"),
  srv("dell-r740-lff", "Dell", "PowerEdge R740 (8× 3.5″)", 2, 8, "lff", "dell", /\bR740\b(?!xd)/i),
  srv("dell-r740-sff", "Dell", "PowerEdge R740 (16× 2.5″)", 2, 16, "sff", "dell"),
  srv("dell-r740xd", "Dell", "PowerEdge R740xd (12× 3.5″)", 2, 12, "lff", "dell", /\bR740xd\b(?!2)/i),
  srv("dell-r740xd2", "Dell", "PowerEdge R740xd2 (front 3.5″ bays)", 2, 12, "lff", "dell", /\bR740xd2\b/i),
  srv("dell-r540", "Dell", "PowerEdge R540 (12× 3.5″)", 2, 12, "lff", "dell", /\bR540\b/i),
  srv("dell-r750", "Dell", "PowerEdge R750 (12× 3.5″)", 2, 12, "lff", "dell", /\bR750\b/i),
  { id: "dell-fx2", vendor: "Dell", name: "PowerEdge FX2s (4 half-width sleds)", category: "servers", kind: "server", height: 2, look: { t: "blade", sleds: 4, style: "dell" }, match: /\bFX2s?\b/i },
  { id: "dell-fx2-2", vendor: "Dell", name: "PowerEdge FX2s (2 full-width sleds)", category: "servers", kind: "server", height: 2, look: { t: "blade", sleds: 2, style: "dell" } },
  srv("hpe-dl360-g9", "HPE", "ProLiant DL360 Gen9/Gen10 (8× 2.5″)", 1, 8, "sff", "hpe", /\bDL360\b/i),
  srv("hpe-dl380-sff", "HPE", "ProLiant DL380 Gen9/Gen10 (8× 2.5″)", 2, 8, "sff", "hpe", /\bDL380\b/i),
  srv("hpe-dl380-lff", "HPE", "ProLiant DL380 Gen9/Gen10 (12× 3.5″)", 2, 12, "lff", "hpe"),
  srv("hpe-dl20", "HPE", "ProLiant DL20 (2× 3.5″)", 1, 2, "lff", "hpe", /\bDL20\b/i),
  srv("lenovo-sr630", "Lenovo", "ThinkSystem SR630 (10× 2.5″)", 1, 10, "sff", "lenovo", /\bSR630\b/i),
  srv("lenovo-sr650", "Lenovo", "ThinkSystem SR650 (12× 3.5″)", 2, 12, "lff", "lenovo", /\bSR650\b/i),
  srv("cisco-c220", "Cisco", "UCS C220 M4/M5 (8× 2.5″)", 1, 8, "sff", "cisco", /\bC220\b/i),
  srv("cisco-c240", "Cisco", "UCS C240 M4/M5 (12× 3.5″)", 2, 12, "lff", "cisco", /\bC240\b/i),
  srv("sm-1u-4", "Supermicro", "1U, 4× 3.5″ (CSE-813)", 1, 4, "lff", "supermicro", /supermicro.*\b1U\b|SYS-1\d{3}/i),
  srv("sm-2u-12", "Supermicro", "2U, 12× 3.5″ (CSE-826)", 2, 12, "lff", "supermicro", /CSE-?826|SYS-6\d{3}/i),
  srv("sm-4u-24", "Supermicro", "4U, 24× 3.5″ (CSE-846)", 4, 24, "lff", "supermicro", /CSE-?846/i),
  srv("sm-4u-36", "Supermicro", "4U, 36× 3.5″ front (CSE-847)", 4, 24, "lff", "supermicro", /CSE-?847/i),
  { id: "sm-e300", vendor: "Supermicro", name: "SuperServer E300 (mini)", category: "servers", kind: "computer", height: 1, look: { t: "minipc" }, match: /E300/i },
  srv("generic-server-1u", "", tr("Server, 1U (4× 3.5″)"), 1, 4, "lff", "generic"),
  srv("generic-server-2u", "", tr("Server, 2U (8× 3.5″)"), 2, 8, "lff", "generic"),
  srv("generic-server-2u-sff", "", tr("Server, 2U (24× 2.5″)"), 2, 24, "sff", "generic"),
  { id: "rackpc-4u", name: tr("Rackmount PC case, 4U (Rosewill, Sliger…)"), category: "servers", kind: "server", height: 4, look: { t: "pc", style: "generic" } },
  { id: "rackpc-3u", name: tr("Rackmount PC case, 3U"), category: "servers", kind: "server", height: 3, look: { t: "pc", style: "generic" } },
  { id: "rackpc-2u", name: tr("Rackmount PC case, 2U"), category: "servers", kind: "server", height: 2, look: { t: "pc", style: "generic" } },

  // --- storage ---
  { id: "syno-rs822", vendor: "Synology", name: "RackStation RS822+ (4 bays)", category: "storage", kind: "storage", height: 1, look: { t: "server", bays: 4, bay: "lff", style: "synology" }, match: /\bRS8\d\d/i },
  { id: "syno-rs1221", vendor: "Synology", name: "RackStation RS1221+ (8 bays)", category: "storage", kind: "storage", height: 2, look: { t: "server", bays: 8, bay: "lff", style: "synology" }, match: /\bRS12\d\d/i },
  { id: "syno-rs2423", vendor: "Synology", name: "RackStation RS2423+ (12 bays)", category: "storage", kind: "storage", height: 2, look: { t: "server", bays: 12, bay: "lff", style: "synology" }, match: /\bRS2\d{3}/i },
  { id: "qnap-2u-8", vendor: "QNAP", name: "Rackmount NAS, 2U (8 bays)", category: "storage", kind: "storage", height: 2, look: { t: "server", bays: 8, bay: "lff", style: "qnap" }, match: /QNAP.*(U|RP)/i },
  { id: "qnap-2u-12", vendor: "QNAP", name: "Rackmount NAS, 2U (12 bays)", category: "storage", kind: "storage", height: 2, look: { t: "server", bays: 12, bay: "lff", style: "qnap" } },
  { id: "netapp-ds4246", vendor: "NetApp", name: "DS4246 disk shelf (24× 3.5″)", category: "storage", kind: "storage", height: 4, look: { t: "server", bays: 24, bay: "lff", style: "netapp" }, match: /DS424\d/i },
  { id: "dell-md1200", vendor: "Dell", name: "PowerVault MD1200 (12× 3.5″)", category: "storage", kind: "storage", height: 2, look: { t: "server", bays: 12, bay: "lff", style: "dell" }, match: /MD1200/i },
  { id: "dell-md1220", vendor: "Dell", name: "PowerVault MD1220 (24× 2.5″)", category: "storage", kind: "storage", height: 2, look: { t: "server", bays: 24, bay: "sff", style: "dell" }, match: /MD1220/i },
  { id: "unifi-unvr", vendor: "Ubiquiti", name: "UniFi NVR (4 bays)", category: "storage", kind: "storage", height: 1, look: { t: "server", bays: 4, bay: "lff", style: "unifi" }, match: /UNVR/i },
  { id: "generic-nas-1u", name: tr("NAS / JBOD, 1U (4 bays)"), category: "storage", kind: "storage", height: 1, look: { t: "server", bays: 4, bay: "lff", style: "generic" } },
  { id: "generic-nas-2u", name: tr("NAS / JBOD, 2U (12 bays)"), category: "storage", kind: "storage", height: 2, look: { t: "server", bays: 12, bay: "lff", style: "generic" } },
  { id: "generic-nas-4u", name: tr("NAS / JBOD, 4U (24 bays)"), category: "storage", kind: "storage", height: 4, look: { t: "server", bays: 24, bay: "lff", style: "generic" } },

  // --- network ---
  { id: "unifi-udm-pro", vendor: "Ubiquiti", name: "UniFi Dream Machine Pro / SE", category: "network", kind: "router", height: 1, ports: 8, look: { t: "switch", sfp: 2, style: "unifi", screen: true }, match: /\b(UDM|Dream Machine)(?!.*Max)/i },
  { id: "unifi-udm-pro-max", vendor: "Ubiquiti", name: "UniFi Dream Machine Pro Max", category: "network", kind: "router", height: 1, ports: 8, look: { t: "switch", sfp: 2, style: "unifi", screen: true }, match: /UDM-?Pro-?Max|Dream Machine Pro Max/i },
  sw("unifi-usw-pro-24", "Ubiquiti", "UniFi Switch Pro 24 (PoE)", 24, 2, "unifi", /USW-?Pro-?24\b|Switch Pro 24/i),
  sw("unifi-usw-pro-48", "Ubiquiti", "UniFi Switch Pro 48 (PoE)", 48, 4, "unifi", /USW-?Pro-?48\b|Switch Pro 48/i),
  sw("unifi-usw-pro-max-24", "Ubiquiti", "UniFi Switch Pro Max 24 (PoE)", 24, 2, "unifi", /Pro[- ]?Max[- ]?24|USPM24/i),
  sw("unifi-usw-pro-max-48", "Ubiquiti", "UniFi Switch Pro Max 48 (PoE)", 48, 4, "unifi", /Pro[- ]?Max[- ]?48|USPM48/i),
  sw("unifi-usw-24", "Ubiquiti", "UniFi Switch 24 PoE", 24, 2, "unifi", /USW-?24/i),
  sw("unifi-usw-agg", "Ubiquiti", "UniFi Switch Aggregation (8× SFP+)", 0, 8, "unifi", /USW-?Aggregation|Switch Aggregation|USL8A/i),
  sw("unifi-usw-pro-agg", "Ubiquiti", "UniFi Switch Pro Aggregation", 0, 32, "unifi", /Pro[- ]?Aggregation/i),
  sw("mikrotik-crs309", "MikroTik", "CRS309-1G-8S+ (8× SFP+)", 1, 8, "mikrotik", /CRS309/i),
  sw("mikrotik-crs317", "MikroTik", "CRS317-1G-16S+ (16× SFP+)", 1, 16, "mikrotik", /CRS317/i),
  sw("mikrotik-crs326", "MikroTik", "CRS326-24G-2S+", 24, 2, "mikrotik", /CRS326/i),
  sw("mikrotik-crs328", "MikroTik", "CRS328-24P-4S+ (PoE)", 24, 4, "mikrotik", /CRS328/i),
  sw("mikrotik-ccr2004", "MikroTik", "CCR2004-1G-12S+2XS (router)", 1, 14, "mikrotik", /CCR2004/i, { kind: "router" }),
  sw("cisco-2960x-24", "Cisco", "Catalyst 2960-X 24", 24, 4, "cisco", /2960.*24/i),
  sw("cisco-2960x-48", "Cisco", "Catalyst 2960-X 48", 48, 4, "cisco", /2960.*48/i),
  sw("cisco-3750x-48", "Cisco", "Catalyst 3750-X 48", 48, 4, "cisco", /3750/i),
  sw("cisco-9300-48", "Cisco", "Catalyst 9300 48", 48, 4, "cisco", /C?9300/i),
  sw("juniper-ex3300-48", "Juniper", "EX3300 48", 48, 4, "juniper", /EX3300/i),
  sw("netgear-gs724t", "Netgear", "GS724T (24 ports)", 24, 2, "netgear", /GS724/i),
  sw("netgear-gs752tp", "Netgear", "GS752TP (48 PoE)", 48, 4, "netgear", /GS752/i),
  sw("netgear-xs708t", "Netgear", "XS708T (8× 10G)", 8, 2, "netgear", /XS708/i),
  sw("tplink-sg3428", "TP-Link", "Omada SG3428 / SG3428X", 24, 4, "tplink", /SG3428/i),
  sw("tplink-sg3452", "TP-Link", "Omada SG3452 (48 ports)", 48, 4, "tplink", /SG3452/i),
  sw("tplink-sx3008f", "TP-Link", "TL-SX3008F (8× SFP+)", 0, 8, "tplink", /SX3008/i),
  sw("fortinet-1u", "Fortinet", "FortiGate (1U)", 8, 4, "fortinet", /FortiGate/i, { kind: "router" }),
  sw("generic-firewall", "", tr("Firewall appliance, 1U (pfSense, OPNsense)"), 6, 2, "generic", /pfsense|opnsense|netgate/i, { kind: "router" }),
  sw("generic-switch-8", "", tr("Switch, 8 ports"), 8, 0, "generic", undefined, { editPorts: [4, 5, 8, 10, 16] }),
  sw("generic-switch-16", "", tr("Switch, 16 ports"), 16, 2, "generic", undefined, { editPorts: [8, 16, 24] }),
  sw("generic-switch-24", "", tr("Switch, 24 ports"), 24, 4, "generic", undefined, { editPorts: [16, 24, 28, 48] }),
  sw("generic-switch-48", "", tr("Switch, 48 ports"), 48, 4, "generic", undefined, { editPorts: [24, 48, 52] }),
  sw("generic-sfp-switch", "", tr("Switch, SFP+ only"), 0, 16, "generic"),
  { id: "generic-router", name: tr("Router / gateway, 1U"), category: "network", kind: "router", height: 1, ports: 8, look: { t: "switch", sfp: 2, style: "generic", screen: true } },
  { id: "modem-shelf", name: tr("Modem / ONT on a shelf"), category: "network", kind: "other", height: 1, look: { t: "shelf", holds: "minipc" } },

  // --- patch & cabling ---
  { id: "patch-24", name: tr("Patch panel, 24 ports"), category: "cabling", kind: "patch", height: 1, width: 0, ports: 24, editPorts: [12, 16, 24, 32, 48], look: { t: "patch" } },
  { id: "patch-48-1u", name: tr("Patch panel, 48 ports (1U high density)"), category: "cabling", kind: "patch", height: 1, ports: 48, editPorts: [24, 48], look: { t: "patch" } },
  { id: "patch-48-2u", name: tr("Patch panel, 48 ports (2U)"), category: "cabling", kind: "patch", height: 2, ports: 48, editPorts: [24, 48, 64, 72, 96], look: { t: "patch" } },
  { id: "patch-keystone-24", name: tr("Keystone panel, 24 slots"), category: "cabling", kind: "patch", height: 1, ports: 24, editPorts: [12, 16, 24, 48], look: { t: "patch" } },
  { id: "patch-fiber-24", name: tr("Fiber patch panel (LC)"), category: "cabling", kind: "patch", height: 1, ports: 24, editPorts: [12, 24, 48], look: { t: "patch", fiber: true } },
  { id: "brush-1u", name: tr("Brush panel (cable pass-through)"), category: "cabling", kind: "cable", height: 1, width: 0, look: { t: "brush" } },
  { id: "dring-1u", name: tr("Cable manager, D-rings, 1U"), category: "cabling", kind: "cable", height: 1, width: 0, look: { t: "dring" } },
  { id: "dring-2u", name: tr("Cable manager, D-rings, 2U"), category: "cabling", kind: "cable", height: 2, look: { t: "dring" } },

  // --- power ---
  { id: "apc-smt1500rm2u", vendor: "APC", name: "Smart-UPS SMT1500RM2U", category: "power", kind: "ups", height: 2, look: { t: "ups", style: "apc" }, match: /SMT1500RM/i },
  { id: "apc-smt3000rm2u", vendor: "APC", name: "Smart-UPS SMT3000RM2U", category: "power", kind: "ups", height: 2, look: { t: "ups", style: "apc" }, match: /SMT[23]\d{3}RM/i },
  { id: "apc-smx1500rm2u", vendor: "APC", name: "Smart-UPS SMX1500RM2U", category: "power", kind: "ups", height: 2, look: { t: "ups", style: "apc" }, match: /SMX\d{3,4}RM/i },
  { id: "apc-srt", vendor: "APC", name: "Smart-UPS SRT (online), 2U", category: "power", kind: "ups", height: 2, look: { t: "ups", style: "apc" }, match: /\bSRT\d/i },
  { id: "apc-smx-ebm", vendor: "APC", name: "Expansion battery SMX48RMBP2U / SMX120RMBP2U", category: "power", kind: "battery", height: 2, look: { t: "battery", style: "apc" } },
  { id: "apc-srt-ebm", vendor: "APC", name: "Expansion battery SRT (2U)", category: "power", kind: "battery", height: 2, look: { t: "battery", style: "apc" } },
  { id: "cp-or1500", vendor: "CyberPower", name: "OR1500LCDRM1U", category: "power", kind: "ups", height: 1, look: { t: "ups", style: "cyberpower" }, match: /OR\d{3,4}.*RM1U/i },
  { id: "cp-pr1500rt2u", vendor: "CyberPower", name: "PR1500RT2U / CP1500PFCRM2U", category: "power", kind: "ups", height: 2, look: { t: "ups", style: "cyberpower" }, match: /(PR|CP)\d{3,4}.*2U/i },
  { id: "cp-ebm", vendor: "CyberPower", name: "Expansion battery (BP48V… 2U)", category: "power", kind: "battery", height: 2, look: { t: "battery", style: "cyberpower" } },
  { id: "eaton-5px", vendor: "Eaton", name: "5PX 1500/2200, 2U", category: "power", kind: "ups", height: 2, look: { t: "ups", style: "eaton" }, match: /\b5PX\b/i },
  { id: "eaton-5px-ebm", vendor: "Eaton", name: "5PX EBM expansion battery, 2U", category: "power", kind: "battery", height: 2, look: { t: "battery", style: "eaton" } },
  { id: "tripplite-ups-2u", vendor: "Tripp Lite", name: "SmartPro UPS, 2U", category: "power", kind: "ups", height: 2, look: { t: "ups", style: "tripplite" }, match: /SMART\d{3,4}/i },
  { id: "generic-ups-1u", name: tr("UPS, 1U"), category: "power", kind: "ups", height: 1, look: { t: "ups", style: "generic" } },
  { id: "generic-ups-2u", name: tr("UPS, 2U"), category: "power", kind: "ups", height: 2, look: { t: "ups", style: "generic" } },
  { id: "generic-ups-3u", name: tr("UPS, 3U"), category: "power", kind: "ups", height: 3, look: { t: "ups", style: "generic" } },
  { id: "generic-ebm-1u", name: tr("Expansion battery pack, 1U"), category: "power", kind: "battery", height: 1, look: { t: "battery", style: "generic" } },
  { id: "generic-ebm-2u", name: tr("Expansion battery pack, 2U"), category: "power", kind: "battery", height: 2, look: { t: "battery", style: "generic" } },
  { id: "generic-ebm-3u", name: tr("Expansion battery pack, 3U"), category: "power", kind: "battery", height: 3, look: { t: "battery", style: "generic" } },
  { id: "apc-ap7900", vendor: "APC", name: "Switched PDU AP7900 (8 outlets)", category: "power", kind: "pdu", height: 1, ports: 8, editPorts: [8, 16], look: { t: "pdu", style: "apc" }, match: /AP79\d\d/i },
  { id: "cp-cps1215", vendor: "CyberPower", name: "Power strip CPS1215RMS (12 outlets)", category: "power", kind: "pdu", height: 1, ports: 12, look: { t: "pdu", style: "cyberpower" } },
  { id: "generic-pdu", name: tr("PDU / power strip"), category: "power", kind: "pdu", height: 1, width: 0, ports: 8, editPorts: [4, 6, 8, 10, 12, 16], look: { t: "pdu", style: "generic" } },

  // --- KVM & console ---
  { id: "kvm-8", name: tr("KVM switch, 8 ports"), category: "console", kind: "kvm", height: 1, ports: 8, editPorts: [2, 4, 8, 16, 32], look: { t: "kvm" } },
  { id: "kvm-16", name: tr("KVM switch, 16 ports"), category: "console", kind: "kvm", height: 1, ports: 16, editPorts: [8, 16, 32], look: { t: "kvm" } },
  { id: "console-drawer", name: tr("LCD console drawer (rack monitor + keyboard), 1U"), category: "console", kind: "console", height: 1, look: { t: "console" } },
  { id: "console-drawer-kvm", name: tr("LCD console drawer with 8-port KVM, 1U"), category: "console", kind: "console", height: 1, ports: 8, look: { t: "console" } },
  { id: "rack-monitor", name: tr("Rack-mount monitor panel (17″–19″)"), category: "console", kind: "console", height: 8, look: { t: "monitor" } },
  { id: "keyboard-tray", name: tr("Keyboard tray, 1U"), category: "console", kind: "shelf", height: 1, look: { t: "drawer" } },

  // --- shelves & other ---
  { id: "shelf-1u", name: tr("Shelf, 1U"), category: "other", kind: "shelf", height: 1, width: 0, look: { t: "shelf" } },
  { id: "shelf-2u", name: tr("Shelf, 2U (vented)"), category: "other", kind: "shelf", height: 2, width: 0, look: { t: "shelf" } },
  { id: "shelf-minipc", name: tr("Shelf with mini PCs (Tiny, NUC, Mac mini)"), category: "other", kind: "computer", height: 2, width: 0, look: { t: "shelf", holds: "minipc" } },
  { id: "shelf-desktop", name: tr("Shelf with a desktop / small NAS"), category: "other", kind: "computer", height: 3, look: { t: "shelf", holds: "desktop" } },
  { id: "pi-mount-1u", name: tr("Raspberry Pi mount, 1U"), category: "other", kind: "computer", height: 1, width: 0, ports: 4, editPorts: [2, 3, 4, 6, 8, 10, 12], look: { t: "pi" } },
  { id: "drawer-2u", name: tr("Rack drawer, 2U"), category: "other", kind: "shelf", height: 2, look: { t: "drawer" } },
  { id: "fan-1u", name: tr("Fan panel, 1U"), category: "other", kind: "fan", height: 1, width: 0, look: { t: "fan", fans: 4 } },
  { id: "blank-1u", name: tr("Blank panel, 1U"), category: "other", kind: "blank", height: 1, width: 0, look: { t: "blank" } },
  { id: "blank-2u", name: tr("Blank panel, 2U"), category: "other", kind: "blank", height: 2, width: 0, look: { t: "blank" } },
  { id: "vent-1u", name: tr("Vented blank, 1U"), category: "other", kind: "blank", height: 1, width: 0, look: { t: "blank", vented: true } },
  { id: "generic-1u", name: tr("Other device, 1U"), category: "other", kind: "other", height: 1, width: 0, look: { t: "generic" } },
  { id: "generic-2u", name: tr("Other device, 2U"), category: "other", kind: "other", height: 2, width: 0, look: { t: "generic" } },

  // --- mini rack (10") ---
  { id: "mini-patch-12", name: tr("10″ patch panel, 12 ports"), category: "mini", kind: "patch", height: 1, width: 10, ports: 12, editPorts: [6, 8, 12], look: { t: "patch" } },
  { id: "mini-shelf", name: tr("10″ shelf"), category: "mini", kind: "shelf", height: 1, width: 10, look: { t: "shelf" } },
  { id: "mini-shelf-minipc", name: tr("10″ shelf with a mini PC (Beelink, NUC, Tiny)"), category: "mini", kind: "computer", height: 2, width: 10, look: { t: "shelf", holds: "minipc" } },
  { id: "mini-minipc", name: tr("10″ mini PC mount, 1U"), category: "mini", kind: "computer", height: 1, width: 10, look: { t: "minipc" } },
  { id: "mini-pi-4", name: tr("10″ Raspberry Pi mount (4 Pis)"), category: "mini", kind: "computer", height: 1, width: 10, ports: 4, editPorts: [1, 2, 3, 4], look: { t: "pi" } },
  { id: "mini-switch-8", name: tr("10″ switch, 8 ports"), category: "mini", kind: "switch", height: 1, width: 10, ports: 8, editPorts: [5, 8, 10], look: { t: "switch", sfp: 0, style: "generic" } },
  { id: "mini-switch-8-sfp", name: tr("10″ switch, 8 ports + 2 SFP+"), category: "mini", kind: "switch", height: 1, width: 10, ports: 8, look: { t: "switch", sfp: 2, style: "generic" } },
  { id: "mini-crs305", vendor: "MikroTik", name: "CRS305-1G-4S+ (10″ mount)", category: "mini", kind: "switch", height: 1, width: 10, ports: 1, look: { t: "switch", sfp: 4, style: "mikrotik" }, match: /CRS305/i },
  { id: "mini-router", name: tr("10″ router / firewall (mini PC)"), category: "mini", kind: "router", height: 1, width: 10, ports: 4, look: { t: "switch", sfp: 0, style: "generic" } },
  { id: "mini-pdu", name: tr("10″ PDU (4 outlets)"), category: "mini", kind: "pdu", height: 1, width: 10, ports: 4, editPorts: [3, 4, 5, 6], look: { t: "pdu", style: "generic" } },
  { id: "mini-ups", name: tr("10″ mini UPS / DC UPS"), category: "mini", kind: "ups", height: 2, width: 10, look: { t: "ups", style: "generic" } },
  { id: "mini-brush", name: tr("10″ brush panel"), category: "mini", kind: "cable", height: 1, width: 10, look: { t: "brush" } },
  { id: "mini-fan", name: tr("10″ fan panel"), category: "mini", kind: "fan", height: 1, width: 10, look: { t: "fan", fans: 2 } },
  { id: "mini-blank", name: tr("10″ blank panel"), category: "mini", kind: "blank", height: 1, width: 10, look: { t: "blank" } },
  { id: "mini-nas", name: tr("10″ NAS (4 bays on a shelf)"), category: "mini", kind: "storage", height: 2, width: 10, look: { t: "server", bays: 4, bay: "lff", style: "generic" } },
];

/** A rail of a wall with DIN rails (decision 0195): it comes with the wall, so it isn't among the choices. */
export const dinRail: Preset = { id: "din-rail", name: "DIN rail", category: "other", kind: "shelf", height: 1, width: 0, look: { t: "shelf", holds: "din" } };

export const presetById = new Map([...presets, dinRail].map((p) => [p.id, p]));

/** Fits a rack of this width? */
export function fitsWidth(p: Preset, width: number): boolean {
  const w = p.width ?? 19;
  return w === 0 || w === width;
}

const kindDefault: Record<RackItemKind, string> = {
  server: "generic-server-2u",
  storage: "generic-nas-2u",
  switch: "generic-switch-24",
  router: "generic-router",
  patch: "patch-24",
  ups: "generic-ups-2u",
  battery: "generic-ebm-2u",
  pdu: "generic-pdu",
  kvm: "kvm-8",
  console: "console-drawer",
  shelf: "shelf-1u",
  cable: "brush-1u",
  blank: "blank-1u",
  fan: "fan-1u",
  computer: "shelf-minipc",
  other: "generic-1u",
};

/** The preset to draw an item with: its own, or the default for its kind and height. */
export function presetFor(kind: RackItemKind, preset: string | undefined, height: number): Preset {
  const p = preset ? presetById.get(preset) : undefined;
  if (p) return p;
  if (kind === "server") return presetById.get(height >= 4 ? "rackpc-4u" : height === 1 ? "generic-server-1u" : "generic-server-2u")!;
  if (kind === "storage") return presetById.get(height >= 4 ? "generic-nas-4u" : height === 1 ? "generic-nas-1u" : "generic-nas-2u")!;
  if (kind === "ups") return presetById.get(height === 1 ? "generic-ups-1u" : "generic-ups-2u")!;
  if (kind === "battery") return presetById.get(height === 1 ? "generic-ebm-1u" : "generic-ebm-2u")!;
  return presetById.get(kindDefault[kind] ?? "generic-1u")!;
}

/** A device's look from its reported vendor and model, if one is known. */
export function matchPreset(text: string): Preset | undefined {
  if (!text.trim()) return undefined;
  return presets.find((p) => p.match?.test(text));
}

/** The hardware type for an inventory device kind. */
export function kindForDevice(k: string): RackItemKind {
  switch (k) {
    case "switch":
    case "unmanaged":
      return "switch";
    case "router":
      return "router";
    case "server":
      return "server";
    case "nas":
      return "storage";
    case "client":
      return "computer";
    default:
      return "other";
  }
}

export const kindNames: Record<RackItemKind, string> = {
  server: tr("Server"),
  storage: tr("Storage / NAS"),
  switch: tr("Switch"),
  router: tr("Router / firewall"),
  patch: tr("Patch panel"),
  ups: tr("UPS"),
  battery: tr("UPS expansion battery"),
  pdu: tr("PDU / power strip"),
  kvm: tr("KVM switch"),
  console: tr("Console / monitor"),
  shelf: tr("Shelf"),
  cable: tr("Cable management"),
  blank: tr("Blank panel"),
  fan: tr("Fan panel"),
  computer: tr("Computer"),
  other: tr("Other"),
};
