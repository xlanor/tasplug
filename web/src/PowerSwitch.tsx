import { useState } from "react";
import type { Api, Plug } from "./api";
import { LockIcon } from "./icons";

interface Props {
  api: Api;
  plug: Plug;
  onProblem: (problem: string) => void;
}

export function PowerSwitch({ api, plug, onProblem }: Props) {
  const [wanted, setWanted] = useState<boolean | null>(null);
  if (plug.locked) {
    return (
      <span className="locked" title="Locked">
        <LockIcon />
        <span className="sr-only">Locked</span>
      </span>
    );
  }
  if (!plug.online || plug.on === null) return null;
  const on = wanted ?? plug.on;

  const toggle = async () => {
    onProblem("");
    setWanted(!on);
    try {
      await api.power(plug.topic, !on);
    } catch (error) {
      onProblem(`${plug.name}: ${error instanceof Error ? error.message : "could not switch the plug"}`);
    } finally {
      setWanted(null);
    }
  };

  return (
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
  );
}

export function PlugState({ plug, outlined = false }: { plug: Plug; outlined?: boolean }) {
  const active = plug.online && plug.on === true && (plug.reading?.power ?? 0) > 0;
  return (
    <span className={`state${active ? " active" : ""}${outlined ? " outlined" : ""}`}>
      <span className="light" aria-hidden="true" />
      {stateOf(plug)}
    </span>
  );
}

function stateOf(plug: Plug) {
  if (!plug.online) return "Offline";
  if (plug.on === null) return "Checking";
  if (!plug.on) return "Off";
  return plug.reading?.power === 0 ? "On, idle" : "On";
}
