import { useState } from "react";
import type { Api, Plug } from "./api";
import { watts } from "./format";

interface Props {
  api: Api;
  plug: Plug;
  selected: boolean;
  onSelect: () => void;
}

function stateOf(plug: Plug) {
  if (!plug.online) return "Offline";
  if (plug.on === null) return "Checking";
  return `${plug.on ? "On" : "Off"}${plug.locked ? ", locked" : ""}`;
}

export function PlugCard({ api, plug, selected, onSelect }: Props) {
  const [wanted, setWanted] = useState<boolean | null>(null);
  const [problem, setProblem] = useState("");
  const on = wanted ?? plug.on ?? false;

  const toggle = async () => {
    setProblem("");
    setWanted(!on);
    try {
      await api.power(plug.topic, !on);
    } catch (error) {
      setProblem(error instanceof Error ? error.message : "Could not switch the plug");
    } finally {
      setWanted(null);
    }
  };

  return (
    <article className={selected ? "card selected" : "card"}>
      <div className="card-top">
        <button type="button" className="card-name" aria-pressed={selected} onClick={onSelect}>
          {plug.name}
        </button>
        {plug.online && !plug.locked && plug.on !== null && (
          <button
            type="button"
            className="switch"
            role="switch"
            aria-checked={on}
            aria-label={`${plug.name} power`}
            aria-busy={wanted !== null}
            disabled={wanted !== null}
            onClick={toggle}
          />
        )}
      </div>
      <p className="card-power">{plug.online && plug.reading ? watts(plug.reading.power) : "No reading"}</p>
      <p className="quiet">{wanted === null ? stateOf(plug) : `Turning ${wanted ? "on" : "off"}`}</p>
      <p className="problem" aria-live="polite">
        {problem}
      </p>
    </article>
  );
}
