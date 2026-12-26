import { useState } from "react";
import type { Api, History, Plug, Range } from "./api";
import { LineChart } from "./charts";
import { amps, atDate, atMoment, atTime, kwh, reactive, share, voltAmps, volts, watts } from "./format";
import { RangePicker } from "./RangePicker";
import { useHistory } from "./useHistory";

const options = ["1h", "24h", "7d", "30d", "90d"] as const satisfies readonly Range[];
const shortestView = 10 * 60;

export function Overview({ api, plug }: { api: Api; plug: Plug }) {
  const [range, setRange] = useState<(typeof options)[number]>("1h");
  const { history, loading, failed } = useHistory(api, plug.topic, range);
  const { reading, meter } = plug;
  const live = plug.online ? reading : null;

  return (
    <>
      <dl className="tiles">
        <div className="tile lead">
          <dt>Power now</dt>
          <dd>{live ? watts(live.power) : "No reading"}</dd>
        </div>
        <Tile name="Today" value={meter ? kwh(meter.today_kwh) : "Waiting"} />
        <Tile name="Yesterday" value={meter ? kwh(meter.yesterday_kwh) : "Waiting"} />
        <Tile name="Lifetime" value={reading ? kwh(reading.total_kwh) : "Waiting"} />
      </dl>

      <section className="panel">
        <div className="panel-top">
          <h2>Power</h2>
          <RangePicker options={options} value={range} onChange={setRange} />
        </div>
        {failed && <p className="problem">Could not load the history. Trying again shortly.</p>}
        {history && <PowerChart history={history} stale={loading} />}
      </section>

      <section className="panel">
        <h2>Electrical</h2>
        <dl className="facts">
          <Fact name="Voltage" value={live && volts(live.voltage)} />
          <Fact name="Current" value={live && amps(live.current)} />
          <Fact name="Power factor" value={live && share(live.factor)} />
          <Fact name="Apparent power" value={live && meter && voltAmps(meter.apparent_power)} />
          <Fact name="Reactive power" value={live && meter && reactive(meter.reactive_power)} />
        </dl>
      </section>
    </>
  );
}

function PowerChart({ history, stale }: { history: History; stale: boolean }) {
  const first = history.power[0];
  if (!first) return <p className="empty">No readings in this period yet.</p>;
  const from = Math.max(history.from, Math.min(first.at, history.to - shortestView));
  const newer = from > history.from + history.power_every;
  const mean = history.power.reduce((sum, p) => sum + p.average, 0) / history.power.length;
  const peak = Math.max(...history.power.map((p) => p.peak));
  const oneDay = history.to - from <= 86_400 * 1.2;
  return (
    <div className={stale ? "stale" : undefined}>
      <p className="quiet">
        Average {watts(mean)}, peak {watts(peak)}
        {newer && `. Recording since ${atMoment(first.at)}`}
      </p>
      <LineChart
        points={history.power.map((p) => ({ at: p.at, value: p.average, title: atMoment(p.at), detail: watts(p.average) }))}
        from={from}
        to={history.to}
        every={history.power_every}
        height={260}
        least={10}
        tick={oneDay ? atTime : atDate}
        label={`Power in watts. Average ${watts(mean)}, peak ${watts(peak)}.`}
      />
    </div>
  );
}

function Tile({ name, value }: { name: string; value: string }) {
  return (
    <div className="tile">
      <dt>{name}</dt>
      <dd>{value}</dd>
    </div>
  );
}

export function Fact({ name, value }: { name: string; value: string | false | null | undefined }) {
  return (
    <div>
      <dt>{name}</dt>
      <dd>{value || "Not known"}</dd>
    </div>
  );
}
