import type { Api, Connection, History, Message, Plug, PlugChange, Range, Switch } from "./api";

interface DemoPlug {
  plug: Plug;
  watts: number;
  rhythm: "steady" | "daytime" | "evening" | "bursts";
  switches: Switch[];
}

const hour = 3600;
const day = 24 * hour;
const now = () => Math.floor(Date.now() / 1000);
const wait = (ms: number) => new Promise((done) => setTimeout(done, ms));

function noise(seed: number) {
  const x = Math.sin(seed * 12.9898) * 43758.5453;
  return x - Math.floor(x);
}

function demoPlug(topic: string, name: string, watts: number, rhythm: DemoPlug["rhythm"], extra: Partial<Plug> = {}): DemoPlug {
  const at = now();
  return {
    plug: {
      topic,
      name,
      locked: false,
      online: true,
      on: true,
      reading: { at, power: watts, voltage: 241, current: watts / 241, factor: 0.97, total_kwh: 128.4 },
      meter: { apparent_power: Math.round(watts / 0.97), reactive_power: Math.round(watts * 0.25), today_kwh: 0.71, yesterday_kwh: 1.32 },
      device: { firmware: "14.2.0(tasmota)", ip: "192.0.2.20", signal_dbm: -58, uptime: 12 * day + 4 * hour },
      ...extra,
    },
    watts,
    rhythm,
    switches: [
      { at: at - 5 * hour, on: true, actor: "alex" },
      { at: at - 15 * hour, on: false, actor: "alex" },
      { at: at - 29 * hour, on: true, actor: "" },
    ],
  };
}

export class DemoApi implements Api {
  private readonly plugs = [
    demoPlug("desk", "Desk", 86, "daytime"),
    demoPlug("fridge", "Fridge", 62, "steady", { locked: true }),
    demoPlug("lamp", "Living room lamp", 9, "evening"),
    demoPlug("washer", "Washing machine", 410, "bursts", { online: false, on: null }),
  ];
  private readonly listeners = new Map<(message: Message) => void, string>();
  private readonly watchers = new Set<(plug: Plug) => void>();

  async authMethods() {
    return { disabled: true, setup_required: false, local: false, oidc: null };
  }

  async user() {
    return { name: "Demo data", canSignOut: false };
  }

  async setUp() {}

  async signIn() {}

  async signOut() {}

  watch(onPlug: (plug: Plug) => void, onConnection: (state: Connection) => void) {
    this.watchers.add(onPlug);
    onConnection("live");
    this.plugs.forEach(({ plug }) => onPlug(plug));
    const timer = setInterval(() => this.plugs.filter(({ plug }) => plug.online).forEach((p) => this.measure(p)), 2000);
    return () => {
      clearInterval(timer);
      this.watchers.delete(onPlug);
    };
  }

  async update(topic: string, change: PlugChange) {
    return this.publish(this.find(topic), change);
  }

  async power(topic: string, on: boolean) {
    await wait(350);
    const found = this.find(topic);
    found.switches = [{ at: now(), on, actor: "alex" }, ...found.switches];
    this.publish(found, { on });
    this.measure(found);
    return found.plug;
  }

  async history(topic: string, range: Range): Promise<History> {
    const found = this.find(topic);
    const to = now();
    const days = range.endsWith("h") ? 0 : Number.parseInt(range);
    const midnight = new Date().setHours(0, 0, 0, 0) / 1000;
    const from = days ? midnight - (days - 1) * day : range === "1h" ? to - hour : to - (to % hour) - 23 * hour;
    const every = { "1h": 30, "24h": 300, "7d": 1800, "30d": 4 * hour, "90d": 12 * hour }[range];
    const period = days ? day : hour;

    const power = [];
    for (let at = from; at <= to; at += every) {
      const average = this.draw(found, at, every);
      power.push({ at, average, peak: average * (1.1 + 0.3 * noise(at)) });
    }
    const energy = Array.from({ length: days || 24 }, (_, i) => ({ at: from + i * period, kwh: 0 }));
    for (const point of power) {
      const slot = energy[Math.floor((point.at - from) / period)];
      if (slot) slot.kwh += (point.average * every) / hour / 1000;
    }
    return {
      from,
      to,
      power_every: every,
      power,
      energy_period: days ? "day" : "hour",
      energy,
      total_kwh: energy.reduce((sum, e) => sum + e.kwh, 0),
      peak_power: Math.max(...power.map((p) => p.peak)),
    };
  }

  async switches(topic: string) {
    return this.find(topic).switches;
  }

  async command(topic: string, command: string) {
    const [name = "", ...value] = command.trim().split(/\s+/);
    this.say(topic, `cmnd/${topic}/${name}`, "");
    await wait(200);
    this.say(topic, `stat/${topic}/RESULT`, JSON.stringify({ [name]: /password/i.test(name) ? "****" : value.join(" ") || "Demo" }));
  }

  messages(topic: string, onStart: () => void, onMessage: (message: Message) => void) {
    onStart();
    this.listeners.set(onMessage, topic);
    this.say(topic, `tele/${topic}/LWT`, this.find(topic).plug.online ? "Online" : "Offline");
    return () => void this.listeners.delete(onMessage);
  }

  async setWebPassword(topic: string) {
    this.say(topic, `stat/${topic}/RESULT`, '{"WebPassword":"****"}');
  }

  async upgrade(topic: string) {
    const found = this.find(topic);
    this.publish(found, { device: { ...found.plug.device, upgrade: "Successful. Restarting" } });
  }

  async backup() {
    return new Blob(["Demo backup"]);
  }

  private say(plug: string, topic: string, payload: string) {
    this.listeners.forEach((wanted, listener) => wanted === plug && listener({ at: now(), topic, payload }));
  }

  private find(topic: string) {
    const found = this.plugs.find(({ plug }) => plug.topic === topic);
    if (!found) throw new Error("no such plug");
    return found;
  }

  private publish(found: DemoPlug, change: Partial<Plug>) {
    found.plug = { ...found.plug, ...change };
    this.watchers.forEach((notify) => notify(found.plug));
    return found.plug;
  }

  private measure(found: DemoPlug) {
    const { topic } = found.plug;
    const power = found.plug.on ? Math.round(found.watts * (0.92 + 0.16 * Math.random())) : 0;
    const total = (found.plug.reading?.total_kwh ?? 0) + power / 1_800_000;
    this.publish(found, {
      reading: { at: now(), power, voltage: 240 + Math.round(Math.random() * 3), current: power / 241, factor: 0.97, total_kwh: total },
    });
    this.say(topic, `tele/${topic}/SENSOR`, JSON.stringify({ ENERGY: { Total: Number(total.toFixed(3)), Power: power, Voltage: 241 } }));
  }

  private draw(plug: DemoPlug, at: number, every: number): number {
    if (every > hour) {
      const hours = Array.from({ length: every / hour }, (_, i): number => this.draw(plug, at + i * hour, hour));
      return hours.reduce((sum, value) => sum + value, 0) / hours.length;
    }
    const { watts, rhythm } = plug;
    const clock = new Date(at * 1000).getHours();
    const vary = 0.85 + 0.3 * noise(at + watts);
    const idle = 0.04;
    switch (rhythm) {
      case "steady":
        return watts * vary * (every < hour && noise(Math.floor(at / 1500)) < 0.45 ? 0.08 : 1);
      case "daytime":
        return watts * vary * (clock >= 8 && clock < 23 ? 1 : idle);
      case "evening":
        return watts * vary * (clock >= 17 ? 1 : 0);
      case "bursts":
        return watts * vary * (noise(Math.floor(at / (2 * hour))) > 0.86 ? 1 : 0);
    }
  }
}
