import { useState } from "react";
import type { Api, History, Plug, Range } from "./api";
import { BarChart } from "./charts";
import { atDate, atMoment, atTime, kwh } from "./format";
import { RangePicker } from "./RangePicker";
import { useHistory } from "./useHistory";

const options = ["24h", "7d", "30d", "90d"] as const satisfies readonly Range[];
const fewestBars = 7;

export function Energy({ api, plug }: { api: Api; plug: Plug }) {
  const [range, setRange] = useState<(typeof options)[number]>("7d");
  const { history, loading, failed } = useHistory(api, plug.topic, range);
  return (
    <section className="panel">
      <div className="panel-top">
        <h2>Energy used</h2>
        <RangePicker options={options} value={range} onChange={setRange} />
      </div>
      {failed && <p className="problem">Could not load the history. Trying again shortly.</p>}
      {history && <EnergyChart history={history} stale={loading} />}
    </section>
  );
}

function EnergyChart({ history, stale }: { history: History; stale: boolean }) {
  const hourly = history.energy_period === "hour";
  const first = history.energy.findIndex((p) => p.kwh > 0);
  if (first < 0) return <p className="empty">No energy recorded in this period yet.</p>;
  const shown = history.energy.slice(Math.min(first, Math.max(0, history.energy.length - fewestBars)));
  const points = shown.map((p) => ({ at: p.at, value: p.kwh, title: hourly ? atMoment(p.at) : atDate(p.at), detail: kwh(p.kwh) }));
  return (
    <div className={stale ? "stale" : undefined}>
      <p className="figure">
        {kwh(history.total_kwh)} <span className="quiet">in total, counted since this plug joined</span>
      </p>
      <BarChart
        points={points}
        height={260}
        least={0.01}
        tick={hourly ? atTime : atDate}
        label={`Energy per ${history.energy_period} in kilowatt hours. Total ${kwh(history.total_kwh)}.`}
      />
      <details>
        <summary>Show as a table</summary>
        <table>
          <thead>
            <tr>
              <th scope="col">{hourly ? "Hour" : "Day"}</th>
              <th scope="col">Energy</th>
            </tr>
          </thead>
          <tbody>
            {points.map((point) => (
              <tr key={point.at}>
                <td>{point.title}</td>
                <td>{point.detail}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </details>
    </div>
  );
}
