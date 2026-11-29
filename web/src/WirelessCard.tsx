// A device's Wi-Fi on its page (decision 0045): the access point it's on, or,
// for an access point, every device on it.
import type { WirelessLink } from "./api";
import { href } from "./route";
import { timeAgo } from "./time";
import { rateText, signalColor, wifiText } from "./wifi";

function Signal({ w }: { w: WirelessLink }) {
  return (
    <>
      <span className="wifi-dot" style={{ background: signalColor(w.quality) }} aria-hidden="true" />
      {w.signal_dbm} dBm <span className="muted">{w.quality}</span>
    </>
  );
}

export function WirelessCard({ id, links }: { id: string; links: WirelessLink[] }) {
  const mine = links.find((w) => w.device_id === id);
  const clients = links.filter((w) => w.ap_id === id);
  return (
    <>
      {mine && (
        <section className="card">
          <h3>Wi-Fi</h3>
          <p>
            <span className="wifi-dot" style={{ background: signalColor(mine.quality) }} aria-hidden="true" />
            On <a href={href({ page: "device", id: mine.ap_id })}>{mine.ap_name}</a> · {wifiText(mine)}
          </p>
          <p className="muted small">
            {[rateText(mine), `as ${mine.source} said ${timeAgo(mine.read_at)}`].filter(Boolean).join(" · ")}
          </p>
        </section>
      )}
      {clients.length > 0 && (
        <section className="card">
          <h3>
            On Wi-Fi here <span className="count">{clients.length}</span>
          </h3>
          <table className="tbl">
            <thead>
              <tr>
                <th>Device</th>
                <th>Band</th>
                <th>Channel</th>
                <th>Signal</th>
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
