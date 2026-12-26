import { useEffect, useState } from "react";
import type { Api, Plug, Switch } from "./api";
import { atMoment } from "./format";

export function Activity({ api, plug }: { api: Api; plug: Plug }) {
  const [changes, setChanges] = useState<Switch[] | null>(null);
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    let current = true;
    api.switches(plug.topic).then(
      (found) => {
        if (!current) return;
        setChanges(found);
        setFailed(false);
      },
      () => current && setFailed(true),
    );
    return () => {
      current = false;
    };
  }, [api, plug.topic, plug.on]);

  return (
    <section className="panel">
      <h2>On and off</h2>
      {failed && <p className="problem">Could not load the activity.</p>}
      {changes?.length === 0 && <p className="empty">Nothing has switched this plug yet. Changes will be listed here with who made them.</p>}
      {changes && changes.length > 0 && (
        <ul className="log">
          {changes.map((change, i) => (
            <li key={`${change.at}-${changes.length - i}`}>
              <span className={`light ${change.on ? "on" : "off"}`} aria-hidden="true" />
              <span>
                Turned {change.on ? "on" : "off"} {change.actor ? `by ${change.actor}` : "at the plug"}
              </span>
              <time className="quiet">{atMoment(change.at)}</time>
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}
