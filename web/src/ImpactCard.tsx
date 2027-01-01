// Blast radius (M22, decision 0037): "if this goes down, these go down with
// it", from the alert dependency graph walked downwards plus the power feeds.
// Shown on the device page and in the map's side panel.
import { useEffect, useState } from "react";
import { api, type Impact, type ImpactDevice } from "./api";
import { t, tn } from "./i18n";
import { rich } from "./rich";
import { href } from "./route";
import { Icon } from "./Icons";

const reasonText: Record<ImpactDevice["reason"], string> = {
  runs_on: t("runs on {name}"),
  cut_off: t("cut off behind {name}"),
  power: t("loses power from {name}"),
  attached: t("attached to {name}"),
};

export function useImpact(subject: string, refresh?: string): Impact | null {
  const [im, setIm] = useState<Impact | null>(null);
  useEffect(() => {
    let live = true;
    api
      .impact(subject)
      .then(
        (x) =>
          live &&
          setIm({ ...x, devices: x.devices ?? [], degraded: x.degraded ?? [], services: x.services ?? [], apps: x.apps ?? [], domains: x.domains ?? [] }),
      )
      .catch(() => live && setIm(null));
    return () => {
      live = false;
    };
  }, [subject, refresh]);
  return im;
}

export function summary(im: Impact): string {
  const guests = im.devices.filter((d) => d.guest).length;
  const others = im.devices.length - guests;
  const parts: string[] = [];
  if (others) parts.push(tn(others, "{n} device", "{n} devices"));
  if (guests) parts.push(tn(guests, "{n} guest", "{n} guests"));
  if (im.services.length) parts.push(tn(im.services.length, "{n} service", "{n} services"));
  if (im.domains.length) parts.push(tn(im.domains.length, "{n} domain", "{n} domains"));
  return parts.join(", ");
}

/** Every affected service, grouped by the device it runs on. */
function ServiceList({ im }: { im: Impact }) {
  const by = new Map<string, Impact["services"]>();
  for (const v of im.services) {
    const k = v.device_name || "—";
    by.set(k, [...(by.get(k) ?? []), v]);
  }
  return (
    <ul className="plain impact-services">
      {[...by.entries()].map(([dev, vs]) => (
        <li key={dev}>
          <span className="muted small">{dev}</span>
          <span className="impact-chips">
            {vs.map((v) => (
              <a key={v.id} className="chip" href={href({ page: "services", id: v.id })} title={v.target}>
                {v.name}
              </a>
            ))}
          </span>
        </li>
      ))}
    </ul>
  );
}

/** The device page's card. */
export function ImpactCard({ deviceId, refresh }: { deviceId: string; refresh?: string }) {
  const im = useImpact(`device:${deviceId}`, refresh);
  const [all, setAll] = useState(false);
  if (!im) return null;
  const nothing = im.devices.length + im.services.length + im.degraded.length + im.apps.length === 0;
  const shown = all ? im.devices : im.devices.slice(0, 12);
  return (
    <section className="card impact-card">
      <h3>{t("If this goes down")}</h3>
      {nothing ? (
        <p className="muted small">{t("Nothing else depends on it, as far as Rackward can see.")}</p>
      ) : (
        <>
          <p className="impact-sum">
            {rich("{what} go down with it.", { what: <strong>{summary(im) || t("Nothing")}</strong> })}
          </p>
          {im.devices.length > 0 && (
            <>
              <h4>{t("Devices")}</h4>
              <ul className="plain impact-devs small">
                {shown.map((d) => (
                  <li key={d.id}>
                    <a href={href({ page: "device", id: d.id })}>{d.name}</a>{" "}
                    <span className="muted">
                      {reasonText[d.reason].replace("{name}", () => d.via ?? "")}
                    </span>
                  </li>
                ))}
              </ul>
              {im.devices.length > shown.length && (
                <button className="linklike small" onClick={() => setAll(true)}>
                  {t("Show all {n}", { n: im.devices.length })}
                </button>
              )}
            </>
          )}
          {im.services.length > 0 && (
            <>
              <h4>{t("Services")}</h4>
              <ServiceList im={im} />
            </>
          )}
          {im.apps.length > 0 && (
            <p className="small">
              <strong>{t("Media apps:")}</strong> {im.apps.join(", ")}
            </p>
          )}
          {im.domains.length > 0 && (
            <p className="small">
              <strong>{t("Domains:")}</strong> {im.domains.map((d) => d.host).join(", ")}
            </p>
          )}
          {im.degraded.length > 0 && (
            <p className="small muted">
              {t("Lose redundancy but stay up:")}{" "}
              {im.degraded.map((d, i) => (
                <span key={d.id}>
                  {i > 0 && ", "}
                  {d.reason === "power"
                    ? rich("{device} (still powered by {what})", { device: <a href={href({ page: "device", id: d.id })}>{d.name}</a>, what: d.still?.join(", ") })
                    : rich("{device} (still reached through {what})", { device: <a href={href({ page: "device", id: d.id })}>{d.name}</a>, what: d.still?.join(", ") })}
                </span>
              ))}
            </p>
          )}
        </>
      )}
    </section>
  );
}

/** The map side panel's section: the counts and every affected service. */
export function ImpactSection({ deviceId, refresh, onShow }: { deviceId: string; refresh?: string; onShow?: () => void }) {
  const im = useImpact(`device:${deviceId}`, refresh);
  const [open, setOpen] = useState(true);
  if (!im || im.devices.length + im.services.length === 0) return null;
  return (
    <section className="sp-sec impact-sec">
      <h3>
        <button className="linklike" aria-expanded={open} onClick={() => setOpen(!open)}>
          {t("If this goes down")}
        </button>{" "}
        <span className="count bad">{summary(im)}</span>
      </h3>
      {onShow && (
        <button className="small impact-show" onClick={onShow}>
          <Icon name="map" size={14} /> {t("Show on the map")}
        </button>
      )}
      {open && im.services.length > 0 && <ServiceList im={im} />}
      {open && im.services.length === 0 && (
        <p className="small muted">
          {im.devices
            .slice(0, 8)
            .map((d) => d.name)
            .join(", ")}
          {im.devices.length > 8 ? "…" : ""}
        </p>
      )}
    </section>
  );
}
