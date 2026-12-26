import { type FormEvent, useEffect, useState } from "react";
import { type Api, type History, type Plug, type PlugChange, type Range, ranges, type Switch } from "./api";
import { BarChart, LineChart } from "./charts";
import { Console } from "./Console";
import { Maintenance } from "./Maintenance";
import { amps, atDate, atMoment, atTime, duration, kwh, share, reactive, signal, voltAmps, volts, watts } from "./format";

const refreshEvery = 60_000;

interface Props {
  api: Api;
  plug: Plug;
  range: Range;
  onRange: (range: Range) => void;
}

export function PlugDetail({ api, plug, range, onRange }: Props) {
  const [history, setHistory] = useState<History | null>(null);
  const [switches, setSwitches] = useState<Switch[]>([]);
  const [loading, setLoading] = useState(true);
  const [problem, setProblem] = useState("");

  useEffect(() => {
    let current = true;
    const load = async () => {
      try {
        const [nextHistory, nextSwitches] = await Promise.all([api.history(plug.topic, range), api.switches(plug.topic)]);
        if (!current) return;
        setHistory(nextHistory);
        setSwitches(nextSwitches);
        setProblem("");
      } catch {
        if (current) setProblem("Could not load the history. It will try again in a minute.");
      } finally {
        if (current) setLoading(false);
      }
    };
    setLoading(true);
    void load();
    const timer = setInterval(load, refreshEvery);
    return () => {
      current = false;
      clearInterval(timer);
    };
  }, [api, plug.topic, plug.on, range]);

  return (
    <section className="detail" aria-label={plug.name}>
      <div className="detail-top">
        <h2>{plug.name}</h2>
        <div className="ranges" role="group" aria-label="Time range">
          {(Object.keys(ranges) as Range[]).map((key) => (
            <button type="button" key={key} aria-pressed={key === range} onClick={() => onRange(key)}>
              {ranges[key]}
            </button>
          ))}
        </div>
      </div>
      <p className="problem" aria-live="polite">
        {problem}
      </p>
      {history && <Charts history={history} plug={plug} stale={loading} />}
      <h3>Switch history</h3>
      {switches.length === 0 && <p className="quiet">No changes recorded yet.</p>}
      <ul className="log">
        {switches.slice(0, 10).map((change, i) => (
          <li key={`${change.at}-${switches.length - i}`}>
            <span>
              Turned {change.on ? "on" : "off"} {change.actor ? `by ${change.actor}` : "at the plug"}
            </span>
            <time className="quiet">{atMoment(change.at)}</time>
          </li>
        ))}
      </ul>
      <About plug={plug} />
      <Settings key={plug.topic} api={api} plug={plug} />
      <Maintenance key={`maintenance-${plug.topic}`} api={api} plug={plug} />
      <Console key={`console-${plug.topic}`} api={api} plug={plug} />
    </section>
  );
}

function Charts({ history, plug, stale }: { history: History; plug: Plug; stale: boolean }) {
  const hourly = history.energy_period === "hour";
  const tick = hourly ? atTime : atDate;
  const power = history.power.map((p) => ({ at: p.at, value: p.average, title: atMoment(p.at), detail: watts(p.average) }));
  const energy = history.energy.map((p) => ({ at: p.at, value: p.kwh, title: hourly ? atMoment(p.at) : atDate(p.at), detail: kwh(p.kwh) }));
  return (
    <div className={stale ? "stale" : undefined}>
      <dl className="stats">
        <Stat name="Energy used" value={kwh(history.total_kwh)} />
        <Stat name="Peak power" value={watts(history.peak_power)} />
        <Stat name="Voltage now" value={plug.online && plug.reading ? volts(plug.reading.voltage) : "Offline"} />
        <Stat name="Current now" value={plug.online && plug.reading ? amps(plug.reading.current) : "Offline"} />
      </dl>
      <h3>Average power, watts</h3>
      {power.length === 0 ? (
        <p className="quiet">No readings in this period.</p>
      ) : (
        <LineChart
          points={power}
          from={history.from}
          to={history.to}
          every={history.power_every}
          height={220}
          least={10}
          tick={tick}
          label={`Average power. Peak ${watts(history.peak_power)}.`}
        />
      )}
      <h3>Energy per {history.energy_period}, kWh</h3>
      <BarChart points={energy} height={180} least={0.01} tick={tick} label={`Energy per ${history.energy_period}. Total ${kwh(history.total_kwh)}.`} />
      <details>
        <summary>Show energy as a table</summary>
        <table>
          <thead>
            <tr>
              <th scope="col">{hourly ? "Hour" : "Day"}</th>
              <th scope="col">Energy</th>
            </tr>
          </thead>
          <tbody>
            {energy.map((point) => (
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

function Stat({ name, value }: { name: string; value: string }) {
  return (
    <div>
      <dt>{name}</dt>
      <dd>{value}</dd>
    </div>
  );
}

function About({ plug }: { plug: Plug }) {
  const { reading, meter, device } = plug;
  const facts = [
    ["Lifetime energy", reading && kwh(reading.total_kwh)],
    ["Energy today", meter && kwh(meter.today_kwh)],
    ["Energy yesterday", meter && kwh(meter.yesterday_kwh)],
    ["Apparent power", plug.online && meter && voltAmps(meter.apparent_power)],
    ["Reactive power", plug.online && meter && reactive(meter.reactive_power)],
    ["Power factor", plug.online && reading && share(reading.factor)],
    ["Wi-Fi signal", plug.online && device.signal_dbm && signal(device.signal_dbm)],
    ["Running for", plug.online && device.uptime !== undefined && duration(device.uptime)],
    ["Last reading", reading && atMoment(reading.at)],
    ["Firmware", device.firmware],
    ["IP address", device.ip],
    ["MQTT topic", plug.topic],
  ] as const;
  return (
    <>
      <h3>About this plug</h3>
      <dl className="facts">
        {facts.map(([name, value]) => (
          <div key={name}>
            <dt>{name}</dt>
            <dd>{value || "Not known"}</dd>
          </div>
        ))}
      </dl>
    </>
  );
}

function Settings({ api, plug }: { api: Api; plug: Plug }) {
  const [name, setName] = useState(plug.name);
  const [message, setMessage] = useState("");

  const save = async (change: PlugChange, done: string) => {
    try {
      await api.update(plug.topic, change);
      setMessage(done);
    } catch (error) {
      setMessage(error instanceof Error ? error.message : "Could not save");
    }
  };
  const rename = (event: FormEvent) => {
    event.preventDefault();
    void save({ name }, "Name saved");
  };

  return (
    <>
      <h3>Settings</h3>
      <form className="settings" onSubmit={rename}>
        <label htmlFor="plug-name">Name</label>
        <input id="plug-name" value={name} maxLength={60} required onChange={(event) => setName(event.target.value)} />
        <button type="submit">Save name</button>
      </form>
      <label className="lock">
        <input
          type="checkbox"
          checked={plug.locked}
          onChange={(event) => void save({ locked: event.target.checked }, event.target.checked ? "Plug locked" : "Plug unlocked")}
        />
        Lock this plug so it can't be switched from here
      </label>
      <p className="quiet" aria-live="polite">
        {message}
      </p>
    </>
  );
}
