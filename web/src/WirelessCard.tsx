// A device's Wi-Fi on its page (decision 0045): the access point it's on, or,
// for an access point, every device on it.
import { t } from "./i18n";
import { rich } from "./rich";
import type { WirelessLink } from "./api";
import { href } from "./route";
import { timeAgo } from "./time";
import { useState } from "react";
import { originText, qualityText, rateText, signalColor, signalText, wifiText } from "./wifi";
import { WifiByHand, WifiForm } from "./WifiForm";
import { useCanEdit } from "./role";

function Signal({ w }: { w: WirelessLink }) {
  return (
    <>
      <span className="wifi-dot" style={{ background: signalColor(w.quality) }} aria-hidden="true" />
      {signalText(w) || "—"} <span className="muted">{qualityText(w.quality) || originText(w)}</span>
    </>
  );
}

/** offer: nothing says how the device is connected, so its Wi-Fi can be said here. */
export function WirelessCard({ id, name, links, offer, onChanged }: { id: string; name: string; links: WirelessLink[]; offer: boolean; onChanged: () => void }) {
  const [adding, setAdding] = useState(false);
  const edits = useCanEdit();
  const mine = links.find((w) => w.device_id === id);
  const clients = links.filter((w) => w.ap_id === id);
  return (
    <>
      {!mine && offer && edits && (
        <section className="card">
          <h3>{t("Connection")}</h3>
          <p className="muted">{t("No source says how it is connected.")}</p>
          <button onClick={() => setAdding(true)}>{t("It's on Wi-Fi…")}</button>
          {adding && <WifiForm device={{ id, name }} onClose={() => setAdding(false)} onDone={() => (setAdding(false), onChanged())} />}
        </section>
      )}
      {mine && (
        <section className="card">
          <h3>{t("Wi-Fi")}</h3>
          <p>
            <span className="wifi-dot" style={{ background: signalColor(mine.quality) }} aria-hidden="true" />
            {rich("On {ap}", { ap: <a href={href({ page: "device", id: mine.ap_id })}>{mine.ap_name}</a> })} · {wifiText(mine)}
          </p>
          {mine.by_hand ? (
            <div className="row">
              <WifiByHand device={{ id, name }} ap={mine.ap_id} onDone={onChanged} />
            </div>
          ) : (
            <p className="muted small">
              {[rateText(mine), t("as {source} said {when}", { source: mine.source, when: timeAgo(mine.read_at) })].filter(Boolean).join(" · ")}
            </p>
          )}
        </section>
      )}
      {clients.length > 0 && (
        <section className="card">
          <h3>
            {t("On Wi-Fi here")} <span className="count">{clients.length}</span>
          </h3>
          <table className="tbl">
            <thead>
              <tr>
                <th>{t("Device")}</th>
                <th>{t("Band")}</th>
                <th>{t("Channel")}</th>
                <th>{t("Signal")}</th>
              </tr>
            </thead>
            <tbody>
              {clients.map((w) => (
                <tr key={w.device_id}>
                  <td>
                    <a href={href({ page: "device", id: w.device_id })}>{w.device_name}</a>
                  </td>
                  <td>{w.band ? `${w.band} GHz` : "—"}</td>
                  <td>{w.channel || "—"}</td>
                  <td>
                    <Signal w={w} />
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </section>
      )}
    </>
  );
}
