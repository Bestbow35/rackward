// "Add a card" (decision 0101): the kinds of card that need no app behind
// them. Picking one makes the card; a kind that needs a setting (a place, a
// feed's address) opens its settings next.
import { useState } from "react";
import { api, type WidgetDefs } from "./api";
import { GroupPicker } from "./HomeCardEditor";
import { blankSettings } from "./HomeWidgets";
import { Drawer, errText } from "./HomeDrawer";
import { Icon } from "./Icons";
import { useUI } from "./uiSettings";

interface Kind {
  slug: string;
  name: string;
  icon: string;
  text: string;
  /** The fields to show, when not the widget's usual ones. */
  fields?: string[];
  span?: number;
}

export const cardKinds: Kind[] = [
  { slug: "openmeteo", name: "Weather", icon: "weather", text: "Now and the next days, for any place", fields: ["forecast"] },
  { slug: "calendar", name: "Calendar", icon: "calendar", text: "What Sonarr, Radarr, Lidarr and your own calendars (iCal) have coming" },
  { slug: "clock", name: "Clock", icon: "clock", text: "The time here or in up to three places" },
  { slug: "note", name: "Note", icon: "note", text: "Your own text: a reminder, a phone number, links" },
  { slug: "attention", name: "Needs attention", icon: "alerts", text: "Everything down, full, failing or stuck, with no alert to set up" },
  { slug: "overview", name: "Network overview", icon: "map", text: "Devices up, guests running, Wi-Fi clients, the fullest storage" },
  { slug: "resources", name: "This host", icon: "health", text: "CPU, memory, disks and network of the machine Rackward runs on" },
  { slug: "feed", name: "News feed", icon: "rss", text: "The latest from any RSS or Atom feed" },
  { slug: "mjpeg", name: "Camera", icon: "camera", text: "A live picture from a camera that streams MJPEG" },
  { slug: "iframe", name: "A web page", icon: "layout", text: "Another page shown inside a card, like a Grafana panel" },
  { slug: "customapi", name: "Numbers from an API", icon: "code", text: "Values picked from any JSON answer" },
];

/** A card's drawing when it has no icon of its own: its first widget's kind. */
export const cardGlyph = (slug?: string) => cardKinds.find((k) => k.slug === slug)?.icon ?? "layout";

/** Where a new card goes when no group was asked for. */
const ownGroup = "At a glance";

export function AddCardDrawer({ groups, group, own, defs, onDefs, onLink, onMade, onClose }: {
  groups: string[];
  group?: string;
  /** A group that has such cards already. */
  own?: string;
  defs: WidgetDefs | null;
  /** The widget kinds changed (internet widgets were switched on). */
  onDefs: (d: WidgetDefs) => void;
  onLink: (group?: string) => void;
  /** The card exists; slug: the widget still to set up on it. */
  onMade: (key: string, slug?: string) => void;
  onClose: () => void;
}) {
  const ui = useUI();
  const [cat, setCat] = useState(group || own || ownGroup);
  const [busy, setBusy] = useState("");
  const [err, setErr] = useState("");
  const [ask, setAsk] = useState(false);

  /** Switches internet widgets on and waits for their kinds to appear. */
  const allow = async (): Promise<WidgetDefs | null> => {
    ui.setInternetWidgets(true);
    for (let i = 0; i < 12; i++) {
      await new Promise((r) => window.setTimeout(r, 250));
      const d = await api.widgetDefs();
      if (d.defs.some((x) => x.slug === "openmeteo")) return onDefs(d), d;
    }
    return null;
  };

  const pick = async (k: Kind, allowed = false) => {
    setErr("");
    if (!defs) return;
    let d = defs.defs.find((x) => x.slug === k.slug);
    if (!d && !allowed) return setAsk(true);
    setBusy(k.slug);
    try {
      if (!d) d = (await allow())?.defs.find((x) => x.slug === k.slug);
      if (!d) throw new Error("Internet widgets could not be switched on: try it under Settings.");
      const { key } = await api.addLink({ name: k.name, url: "", category: cat, pinned: false, card: true });
      // Nothing to fill in: its widget goes on at once.
      const asks = d.inputs.some((i) => i.required && !i.default) || !d.no_url;
      if (!asks) {
        const fields = (k.fields ?? d.fields.filter((f) => f.default).map((f) => f.key)).map((f) => ({ key: f }));
        await api.addWidget({ tile: key, slug: k.slug, url: "", settings: blankSettings(d), secrets: {}, fields, custom: [], list_len: 0, borrow: null,
          interval: Math.max(defs.default_interval, d.min_interval ?? 0) });
      }
      onMade(key, asks ? k.slug : undefined);
    } catch (x) {
      setErr(x instanceof Error && !("status" in x) ? x.message : errText(x, "Could not add the card."));
      setBusy("");
    }
  };

  return (
    <Drawer title="Add a card" sub="A link to an app, or a card that needs no app at all." onClose={onClose}
      footer={<button type="button" onClick={onClose}>Close</button>}>
      <section className="hd-sec">
        <div className="hd-field-col">
          Group
          <GroupPicker value={cat} groups={groups} onChange={setCat} />
        </div>
      </section>
      <section className="hd-sec">
        <ul className="card-kinds">
          <li>
            <button type="button" onClick={() => onLink(group || (cat !== ownGroup && cat !== own ? cat : undefined))} disabled={!!busy}>
              <Icon name="external" size={20} />
              <span>
                <b>An app or website</b>
                <small>A link by its address; Rackward fills in its name and icon</small>
              </span>
            </button>
          </li>
          {cardKinds.map((k) => (
            <li key={k.slug}>
              <button type="button" onClick={() => void pick(k)} disabled={!!busy || !defs}>
                <Icon name={k.icon} size={20} />
                <span>
                  <b>{k.name}</b>
                  <small>{busy === k.slug ? "Adding…" : k.text}</small>
                </span>
              </button>
              {k.slug === "openmeteo" && ask && (
                <div className="callout card-kind-ask" role="note">
                  <Icon name="info" />
                  <div>
                    <p className="small">
                      The weather comes from <b>Open-Meteo</b>, a free service on the internet that needs no account. It gets the
                      place you pick, every few minutes while Home is open. This also lets you add Rackward's other internet
                      widgets; each calls out only once you add it. Switch it off again under Settings.
                    </p>
                    <span className="hd-inline">
                      <button type="button" className="primary" disabled={!!busy} onClick={() => void pick(k, true)}>
                        Allow it and add the weather
                      </button>
                      <button type="button" onClick={() => setAsk(false)}>
                        Not now
                      </button>
                    </span>
                  </div>
                </div>
              )}
            </li>
          ))}
        </ul>
        <p className="muted small">
          Any of Rackward's widgets can sit on such a card too: open the card and use <em>Add a widget</em>.
        </p>
      </section>
      {err && <p className="error small">{err}</p>}
    </Drawer>
  );
}
