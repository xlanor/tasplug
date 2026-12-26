import type { Api, Plug } from "./api";
import { watts } from "./format";
import { PlugState, PowerSwitch } from "./PowerSwitch";

interface Props {
  api: Api;
  plugs: Plug[];
  current: Plug | undefined;
  onSelect: (topic: string) => void;
  onProblem: (problem: string) => void;
}

export function PlugList({ api, plugs, current, onSelect, onProblem }: Props) {
  const total = plugs.reduce((sum, plug) => sum + (plug.online && plug.reading ? plug.reading.power : 0), 0);
  return (
    <nav className="plugs" aria-label="Plugs">
      {plugs.length > 1 && (
        <p className="total">
          <span className="quiet">All plugs</span>
          <strong>{watts(total)}</strong>
        </p>
      )}
      <ul>
        {plugs.map((plug) => (
          <li key={plug.topic} className={plug === current ? "current" : undefined}>
            <button type="button" className="pick" aria-current={plug === current ? "true" : undefined} onClick={() => onSelect(plug.topic)}>
              <span className="pick-name">{plug.name}</span>
              <span className="quiet">
                <PlugState plug={plug} />
                {plug.online && plug.on && plug.reading && plug.reading.power > 0 && ` ${watts(plug.reading.power)}`}
              </span>
            </button>
            <PowerSwitch api={api} plug={plug} onProblem={onProblem} />
          </li>
        ))}
      </ul>
    </nav>
  );
}
