// A device's power (M21, decision 0036): what it draws, the UPS it's on (with
// the runtime left), or, for a UPS / PDU / plug, its state and what it powers.
import { useEffect, useState } from "react";
import { api, type PowerReport } from "./api";
import { duration, watts } from "./PowerPage";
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
  return (
    <section className="card dv-power">
      <h3>
        <a href={href({ page: "power" })}>Power</a>
      </h3>
      {own.map((m) => (
        <p key={m.kind + m.name} className="small">
          {m.kind === "ups" ? (
            <>
              UPS {m.state === "on_battery" ? <span className="bad">on battery</span> : m.state === "online" ? "on mains" : m.state}
              {m.charge_pct !== undefined && <> · battery {Math.round(m.charge_pct)}%</>}
              {m.runtime_s !== undefined && <> · {duration(m.runtime_s)} runtime</>}
              {m.draw_w !== undefined && <> · {watts(m.draw_w, m.estimated)} out</>}
              {m.powers && m.powers.length > 0 && <> · powers {m.powers.map((t) => t.name).join(", ")}</>}
            </>
          ) : (
            <>
              {m.kind === "server" ? "Draws" : m.kind === "pdu" ? "PDU, delivering" : "Plug, delivering"} {watts(m.draw_w) || "—"}
              {m.avg_24h_w !== undefined && <> · {watts(m.avg_24h_w)} on average over 24 h</>}
              {m.kind !== "server" && m.powers && m.powers.length > 0 && <> · powers {m.powers.map((t) => t.name).join(", ")}</>}
            </>
          )}
        </p>
      ))}
      {draw && !own.some((m) => m.kind === "server") && draw.watts !== undefined && <p className="small">Draws {watts(draw.watts, draw.estimated)}</p>}
      {draw && (
        <p className="small muted">
          {draw.ups && draw.ups.length > 0
            ? `On ${draw.ups.map((k) => upsOf(k)?.device_name ?? "a UPS").join(" and ")}${draw.ups.length === 1 && upsOf(draw.ups[0] ?? "")?.runtime_s !== undefined ? `: ${duration(upsOf(draw.ups[0] ?? "")?.runtime_s)} of runtime left` : ""}.`
            : "Not on a UPS."}
        </p>
      )}
    </section>
  );
}
