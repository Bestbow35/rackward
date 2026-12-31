import { t } from "./i18n";
import { Icon } from "./Icons";
import { Menu } from "./Menu";
import { useCanEdit } from "./role";

interface Choice {
  id: string;
  path: string; // "Equipment room › Rack 01"
  color: string;
  locked: boolean;
}

export interface DeviceZone {
  zone?: Choice;
  follows: boolean; // on Wi-Fi only: it is where its access point is
  cable?: Choice; // the zone that the switch it is plugged into puts it in, unless another is chosen by hand (decision 0205)
  auto: boolean; // it goes there because of that. Without `zone` there is no room for it yet
  choices: Choice[];
  onSet: (id?: string) => void;
  onFollow: () => void;
  onNew: () => void;
}

const Name = ({ zone }: { zone?: Choice }) => (
  <>
    {zone && <span className="zone-dot" style={{ background: `var(--zone-${zone.color})` }} aria-hidden="true" />}
    <span className="zone-path">{zone?.path ?? t("No zone")}</span>
  </>
);

/** Puts several devices in one of these zones. */
export function ZoneMenu({ title, zones, className, onPick }: { title: string; zones: (Choice & { about?: string })[]; className?: string; onPick: (id: string) => void }) {
  return (
    <Menu align="left" className={className} title={title} label={<>{t("Add to zone")}<Icon name="chevronDown" size={15} /></>}>
      {zones.map((z) => (
        <button key={z.id} role="menuitem" className="zone-choice" disabled={z.locked} onClick={() => onPick(z.id)}>
          <Name zone={z.locked ? { ...z, path: t("{name} (locked)", { name: z.path }) } : z} />
          {z.about && <small>{z.about}</small>}
        </button>
      ))}
    </Menu>
  );
}

/** The zone of the device whose panel is open, to see and to change (decision 0191). */
export function ZoneField({ zone, follows, cable, auto, choices, onSet, onFollow, onNew }: DeviceZone) {
  const edits = useCanEdit();
  return (
    <section className="sp-zone">
      <h3>{t("Zone")}</h3>
      {edits && !follows && !zone?.locked ? (
        <Menu align="left" className="sp-zone-pick" title={t("Zone: {zone}", { zone: zone?.path ?? t("No zone") })}
          label={<><Name zone={zone} /><Icon name="chevronDown" size={15} /></>}>
          {cable && (
            <button role="menuitemradio" className="zone-choice" aria-checked={auto} disabled={cable.locked} onClick={onFollow}>
              <Name zone={{ ...cable, path: t("Follow its switch: {zone}", { zone: cable.locked ? t("{name} (locked)", { name: cable.path }) : cable.path }) }} />
              {auto && <Icon name="check" size={15} />}
            </button>
          )}
          {[undefined, ...choices].map((z) => (
            <button key={z?.id ?? ""} role="menuitemradio" className="zone-choice" aria-checked={!auto && z?.id === zone?.id} disabled={z?.locked} onClick={() => onSet(z?.id)}>
              <Name zone={z?.locked ? { ...z, path: t("{name} (locked)", { name: z.path }) } : z} />
              {!auto && z?.id === zone?.id && <Icon name="check" size={15} />}
            </button>
          ))}
          <button role="menuitem" className="zone-new" onClick={onNew}><Icon name="plus" size={15} />{t("New zone…")}</button>
        </Menu>
      ) : <p><Name zone={zone} /></p>}
      {follows && <p className="muted small">{t("Follows its access point")}</p>}
      {auto && zone && <p className="muted small">{t("Follows its switch")}</p>}
      {auto && !zone && cable && (
        <p className="muted small">{t("Follows its switch, but there's no room for it in {zone} yet.", { zone: cable.path })}
          {edits && <> {t("Make the zone larger, or clear some space beside it, and it moves in by itself.")}</>}</p>
      )}
      {edits && !follows && zone?.locked && <p className="muted small">{t("This zone is locked. Unlock it on the map to move the device.")}</p>}
    </section>
  );
}
