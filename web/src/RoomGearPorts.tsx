// Cabling: the ports of something in a room, as a list (decision 0210). Its tile has no drawn ports to click.
import { useState } from "react";
import { Icon } from "./Icons";
import { tr } from "./i18n";
import { rich } from "./rich";

export function RoomGearPorts({ name, choices, cableAt, from, onPort, onClose }: {
  name: string;
  choices: { name: string; label: string }[];
  cableAt: (port: string) => string | undefined; // the cable plugged in there, in words
  from?: string; // the port the cable in hand starts at
  onPort: (port: string) => void;
  onClose: () => void;
}) {
  const [typed, setTyped] = useState("");
  return (
    <div className="dock-body">
      <header className="dock-head">
        <h3>{name}</h3>
        <button className="icon-btn ghost" onClick={onClose} title={tr("Close (Esc)")} aria-label={tr("Close")}>
          <Icon name="close" size={16} />
        </button>
      </header>
      <p>{from ? rich("From {port}. Choose the port it goes to.", { port: <strong>{from}</strong> }) : tr("Choose the port a cable starts at, or one with a cable to change that cable.")}</p>
      <ul className="rk-insp-rows gear-ports">
        {choices.map((c) => {
          const cable = cableAt(c.name);
          return (
            <li key={c.name}>
              <button className="linklike" onClick={() => onPort(c.name)} title={cable}>
                {c.label}
              </button>
              <span className="muted">{cable ? tr("has a cable") : tr("free")}</span>
            </li>
          );
        })}
      </ul>
      <form
        className="dock-exit"
        onSubmit={(e) => {
          e.preventDefault();
          if (typed.trim()) onPort(typed.trim());
        }}
      >
        <label>
          {choices.length ? tr("Or another port") : tr("Its ports aren't known. Name the one to use")}
          <input value={typed} maxLength={64} placeholder={tr("e.g. HDMI 1, LAN")} onChange={(e) => setTyped(e.target.value)} />
        </label>
        <button type="submit" disabled={!typed.trim()}>
          {tr("Use this port")}
        </button>
      </form>
    </div>
  );
}
