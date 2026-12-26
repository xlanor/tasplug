import { type FormEvent, useState } from "react";
import type { Api, Plug, PlugChange } from "./api";
import { atMoment, duration, signal } from "./format";
import { Maintenance } from "./Maintenance";
import { Fact } from "./Overview";

export function Device({ api, plug }: { api: Api; plug: Plug }) {
  const { device, reading } = plug;
  return (
    <div className="columns">
      <Settings api={api} plug={plug} />
      <section className="panel">
        <h2>Hardware</h2>
        <dl className="facts stacked">
          <Fact name="Wi-Fi signal" value={plug.online && device.signal_dbm !== undefined && signal(device.signal_dbm)} />
          <Fact name="Running for" value={plug.online && device.uptime !== undefined && duration(device.uptime)} />
          <Fact name="Last reading" value={reading && atMoment(reading.at)} />
          <Fact name="Firmware" value={device.firmware} />
          <Fact name="IP address" value={device.ip} />
          <Fact name="MQTT topic" value={plug.topic} />
        </dl>
      </section>
      <Maintenance api={api} plug={plug} />
    </div>
  );
}

function Settings({ api, plug }: { api: Api; plug: Plug }) {
  const [name, setName] = useState(plug.name);
  const [note, setNote] = useState("");

  const save = async (change: PlugChange, done: string) => {
    try {
      await api.update(plug.topic, change);
      setNote(done);
    } catch (error) {
      setNote(error instanceof Error ? error.message : "Could not save");
    }
  };
  const rename = (event: FormEvent) => {
    event.preventDefault();
    void save({ name }, "Name saved");
  };

  return (
    <section className="panel">
      <h2>Settings</h2>
      <form className="field" onSubmit={rename}>
        <label htmlFor="plug-name">Name</label>
        <div className="row">
          <input id="plug-name" value={name} maxLength={60} required onChange={(event) => setName(event.target.value)} />
          <button type="submit" disabled={name === plug.name}>
            Save
          </button>
        </div>
      </form>
      <label className="lock">
        <input
          type="checkbox"
          checked={plug.locked}
          onChange={(event) => void save({ locked: event.target.checked }, event.target.checked ? "Plug locked" : "Plug unlocked")}
        />
        <span>
          Lock this plug
          <span className="quiet">Stops it being switched from here, the API or the relay. The button on the plug still works.</span>
        </span>
      </label>
      <p className="quiet" aria-live="polite">
        {note}
      </p>
    </section>
  );
}
