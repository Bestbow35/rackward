// A device's power (M21, decision 0036): what it draws, the UPS it's on (with
// the runtime left), or, for a UPS / PDU / plug, its state and what it powers.
import { t } from "./i18n";
import { useEffect, useState } from "react";
import { api, type PowerReport } from "./api";
import { duration, stateText, watts } from "./PowerPage";
import { href } from "./route";

export function PowerCard({ deviceId, refresh }: { deviceId: string; refresh?: string }) {
  const [rep, setRep] = useState<PowerReport | null>(null);
  useEffect(() => {
    let live = true;
    api
      .power()
      .then((r) => live && setRep(r))
      .catch(() => live && setRep(null));
    return () => {
      live = false;
    };
  }, [deviceId, refresh]);
  if (!rep) return null;
  const own = [...(rep.ups ?? []), ...(rep.meters ?? [])].filter((m) => m.device_id === deviceId);
  const draw = (rep.devices ?? []).find((d) => d.device_id === deviceId);
  if (own.length === 0 && !draw) return null;
  const upsOf = (key: string) => (rep.ups ?? []).find((u) => `ups:${u.device_id}/${u.name}` === key);
  const sources = draw?.ups?.map((key) => upsOf(key)?.device_name ?? t("a UPS"));
  const runtime = draw?.ups?.length === 1 ? upsOf(draw.ups[0]!)?.runtime_s : undefined;
  return (
    <section className="card dv-power">
      <h3>
        <a href={href({ page: "power" })}>{t("Power")}</a>
      </h3>
      {own.map((m) => (
        <p key={m.kind + m.name} className="small">
          {m.kind === "ups" ? (
            <>
              {t("UPS")} {m.state === "on_battery" ? <span className="bad">{t("on battery")}</span> : m.state === "online" ? t("on mains") : m.state && stateText[m.state]}
              {m.charge_pct !== undefined && <> · {t("battery {n}%", { n: Math.round(m.charge_pct) })}</>}
              {m.runtime_s !== undefined && <> · {t("{duration} runtime", { duration: duration(m.runtime_s) })}</>}
              {m.draw_w !== undefined && <> · {t("{power} out", { power: watts(m.draw_w, m.estimated) })}</>}
              {m.powers && m.powers.length > 0 && <> · {t("powers {devices}", { devices: m.powers.map((target) => target.name).join(", ") })}</>}
            </>
          ) : (
            <>
              {m.kind === "server" ? t("Draws {power}", { power: watts(m.draw_w) || "—" })
                : m.kind === "pdu" ? t("PDU, delivering {power}", { power: watts(m.draw_w) || "—" })
                : t("Plug, delivering {power}", { power: watts(m.draw_w) || "—" })}
              {m.avg_24h_w !== undefined && <> · {t("{power} on average over 24 h", { power: watts(m.avg_24h_w) })}</>}
              {m.kind !== "server" && m.powers && m.powers.length > 0 && <> · {t("powers {devices}", { devices: m.powers.map((target) => target.name).join(", ") })}</>}
            </>
          )}
        </p>
      ))}
      {draw && !own.some((m) => m.kind === "server") && draw.watts !== undefined && <p className="small">{t("Draws {power}", { power: watts(draw.watts, draw.estimated) })}</p>}
      {draw && (
        <p className="small muted">
          {sources?.length
            ? runtime !== undefined
              ? t("On {ups}: {duration} of runtime left.", { ups: sources[0]!, duration: duration(runtime) })
              : t("On {ups}.", { ups: sources.join(` ${t("and")} `) })
            : t("Not on a UPS.")}
        </p>
      )}
    </section>
  );
}
