// What a device is, for the picture on its card (decision 0130): from its model, else its maker and name. Generic rules,
// and only what is said plainly: a device that isn't recognized keeps the icon of its kind. No React here.
import type { DeviceKind } from "./api";
import { t } from "./i18n";

export type Picture =
  | "ap" | "bullet" | "dome" | "mini" | "doorbell" | "hub" | "chime" | "ups" | "printer" | "phone" | "tablet"
  | "laptop" | "tv" | "speaker" | "dimmer" | "plug" | "thermostat" | "car";

/** What the picture shows, in words. */
export const pictureName: Record<Picture, string> = {
  ap: t("Access point"), bullet: t("Camera"), dome: t("Camera"), mini: t("Indoor camera"), doorbell: t("Doorbell"), hub: t("Door hub"), chime: t("Chime"),
  ups: t("UPS"), printer: t("Printer"), phone: t("Phone"), tablet: t("Tablet"), laptop: t("Computer"), tv: t("TV"), speaker: t("Speaker"),
  dimmer: t("Light switch"), plug: t("Smart plug"), thermostat: t("Thermostat"), car: t("Car"),
};

export interface Pictured {
  kind: DeviceKind;
  name?: string;
  vendor?: string;
  model?: string;
  model_name?: string;
}

// The end of a word, also where a name goes on with a number or an underscore ("cam_2", "cam2").
const E = "(?![a-z])";
const re = (...parts: string[]) => new RegExp(`(?<![a-z])(?:${parts.join("|")})`, "i");

const round = re(`dome${E}`, `turret${E}`, `ptz${E}`, `360${E}`, "fisheye");
const small = re(`instant${E}`, `micro${E}`, `indoor${E}`, "mini[-_ ]?cam");
/** Models that say it: UniFi Protect's cameras are only called "G4 Pro", "AI Bullet". */
const protect = /^(?:UVC[- ])?(?:G\d|AI)[- ](?:pro|bullet|dome|turret|instant|flex|micro|ptz|360|dslr|theta|lpr)/i;
const cameras = re(`cam(?:era)?s?${E}`, `ipcam${E}`, "webcam", "reolink", "hikvision", "dahua", "amcrest", "foscam", "ezviz", "lorex", "RLC-", "DS-2[CD]", "IPC-[HK]");

// The first that fits is used, so the narrower come first.
const rules: [Picture, RegExp][] = [
  ["chime", re(`chime${E}`)],
  ["doorbell", re("doorbell(?![-_ ]?hub)", "G\\d pro entry", "video[-_ ]?door")],
  ["hub", re("door(?:bell)?[-_ ]?hub", "UA[- ](?:hub|gate|ultra)", "access hub")],
  ["thermostat", re("thermostat", "ecobee", "honeywell lyric", "tado")],
  ["printer", re("printer", "laserjet", "officejet", "deskjet", "ecotank", "pixma", "MFC-", "HL-L?\\d", "DCP-", "[A-Z]\\d{3,4}c?dn?w")],
  ["ups", re(`ups${E}`, "smart-ups", "back-ups", "powerwalker")],
  ["dimmer", re("dimmer", "light[-_ ]?switch", "KS2\\d\\d", "HS2\\d\\d", "S5\\d\\dD?(?![0-9a-z])", "caseta")],
  ["plug", re("smart[-_ ]?plug", `plug(?:s|${E})`, "SNPL-", "SHPLG", "HS1\\d\\d", "KP1\\d\\d", "EP\\d\\d(?!\\d)")],
  ["tablet", re("ipad", "tablet", "galaxy[-_ ]tab", "tab[-_ ][as]\\d", "SM-[TX]\\d")],
  ["phone", re("iphone", "smartphone", "galaxy[-_ ](?:s|a|z|note|fold|flip)", "pixel[-_ ]?\\d", "S2\\d[-_ ](?:ultra|plus|fe)", "SM-[AFGNS]\\d", "oneplus")],
  ["tv", re(`tv${E}`, "(?:apple|android|google|fire)[-_ ]?tv", "roku", "chromecast", "bravia", "firestick", "htpc", "vizio", "webos")],
  ["speaker", re("speaker", "soundbar", "sonos", "homepod", "echo[-_ ](?:dot|show|studio|pop)", "RX-[VA]\\d", "AVR-", "HEOS")],
  ["laptop", re("macbook", "imac", "laptop", "desktop", "notebook", "thinkpad", "workstation", "ws[-_]?\\d", `pc${E}`)],
];
/** Makers of one kind of thing. */
const makers: [Picture, RegExp][] = [
  ["speaker", re("sonos", "bose", "denon", "marantz")],
  ["ups", re("american power conversion", `apc${E}`, "cyberpower", "cyber power")],
  ["thermostat", re("ecobee")],
  ["bullet", re("reolink", "hikvision", "hangzhou hikvision", "dahua", "amcrest", "axis communications", "foscam")],
];

/** The picture for a device, or undefined for the icon of its kind. */
export function pictureOf(d: Pictured): Picture | undefined {
  if (d.kind === "ap") return "ap";
  if (d.kind !== "client" && d.kind !== "other") return undefined;
  const model = d.model_name || d.model || "";
  const camera = (s: string): Picture => (round.test(s) ? "dome" : small.test(s) ? "mini" : "bullet");
  // Its model first: a name may only say where it is ("Garage door").
  for (const s of [model, d.name ?? ""]) {
    if (!s) continue;
    if (s === model && protect.test(s) && !/entry/i.test(s)) return camera(s);
    const it = rules.find(([, r]) => r.test(s))?.[0];
    if (it) return it;
    if (cameras.test(s)) return camera(`${model} ${s}`);
  }
  const maker = d.vendor ?? "";
  // A car, and not what charges it.
  if (/\b(?:tesla|rivian|lucid motors|polestar)\b/i.test(`${maker} ${d.name ?? ""}`)) return /connector|charger|powerwall|gateway/i.test(`${model} ${d.name ?? ""}`) ? undefined : "car";
  const says = makers.find(([, r]) => r.test(maker))?.[0];
  // The same makers have power strips.
  return says === "ups" && (/pdu|^AP[789]\d{3}/i.test(`${model} ${d.name ?? ""}`) || /^AP[789]\d{3}/i.test(model)) ? undefined : says;
}
