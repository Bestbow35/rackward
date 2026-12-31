// The parts of a gear model (decision 0119): drive layout, network cards, power
// supplies. What isn't changed isn't saved.
import { baysOf, keepParts, partIn, useGear, type Gear, type Parts } from "./gear";
import { t } from "./i18n";

export function GearParts({ gear, parts = {}, onChange }: { gear: Gear; parts?: Parts; onChange: (p: Parts) => void }) {
  const { lib } = useGear();
  const set = (slot: string, part: string) => onChange(keepParts(gear, { ...parts, [slot]: part }));
  const slots = (gear.slots ?? []).filter((s) => lib.parts.some((p) => p.fits === s.type));
  if (!slots.length && (gear.bays?.length ?? 0) < 2) return null;
  return (
    <fieldset className="gear-parts">
      <legend>{t("What's in it")}</legend>
      {(gear.bays?.length ?? 0) > 1 && (
        <label>
          {t("Drive bays")}
          <select value={baysOf(gear, parts)?.id} onChange={(e) => set("bays", e.target.value)}>
            {gear.bays!.map((b) => (
              <option key={b.id} value={b.id}>
                {b.name}
              </option>
            ))}
          </select>
        </label>
      )}
      {slots.map((s) => (
        <label key={s.id}>
          {s.name}
          <select value={partIn(gear, s.id, parts)} onChange={(e) => set(s.id, e.target.value)}>
            <option value="">{t("Empty")}</option>
            {lib.parts
              .filter((p) => p.fits === s.type)
              .map((p) => (
                <option key={p.id} value={p.id}>
                  {[p.brand, p.name].filter(Boolean).join(" ")}
                </option>
              ))}
          </select>
        </label>
      ))}
    </fieldset>
  );
}
