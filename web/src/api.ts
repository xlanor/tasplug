export interface Reading {
  at: number;
  power: number;
  voltage: number;
  current: number;
  factor: number;
  total_kwh: number;
}

export interface Plug {
  topic: string;
  name: string;
  locked: boolean;
  online: boolean;
  on: boolean | null;
  reading: Reading | null;
  device: Device;
}

export interface Device {
  firmware?: string;
  ip?: string;
  signal_dbm?: number;
  uptime?: number;
}

export const ranges = { "24h": "24 hours", "7d": "7 days", "30d": "30 days", "90d": "90 days" } as const;
export type Range = keyof typeof ranges;

export interface History {
  from: number;
  to: number;
  power_every: number;
  power: { at: number; average: number; peak: number }[];
  energy_period: "hour" | "day";
  energy: { at: number; kwh: number }[];
  total_kwh: number;
  peak_power: number;
}

export interface Switch {
  at: number;
  on: boolean;
  actor: string;
}

export interface AuthMethods {
  disabled: boolean;
  setup_required: boolean;
  local: boolean;
  oidc: { name: string } | null;
}

export interface PlugChange {
  name?: string;
  locked?: boolean;
}

export interface User {
  name: string;
  canSignOut: boolean;
}

export type Connection = "live" | "reconnecting" | "lost";

export interface Api {
  authMethods(): Promise<AuthMethods>;
  user(): Promise<User | null>;
  setUp(code: string, username: string, password: string): Promise<void>;
  signIn(username: string, password: string): Promise<void>;
  signOut(): Promise<void>;
  watch(onPlug: (plug: Plug) => void, onConnection: (state: Connection) => void): () => void;
  update(topic: string, change: PlugChange): Promise<Plug>;
  power(topic: string, on: boolean): Promise<Plug>;
  history(topic: string, range: Range): Promise<History>;
  switches(topic: string): Promise<Switch[]>;
}

export class ApiError extends Error {
  constructor(
    readonly status: number,
    message: string,
  ) {
    super(message);
  }
}

export class HttpApi implements Api {
  authMethods() {
    return this.send<AuthMethods>("GET", "/api/v1/auth");
  }

  async user() {
    try {
      const [me, methods] = await Promise.all([this.send<{ user: string }>("GET", "/api/v1/me"), this.authMethods()]);
      return { name: me.user, canSignOut: !methods.disabled };
    } catch (error) {
      if (error instanceof ApiError && error.status === 401) return null;
      throw error;
    }
  }

  setUp(code: string, username: string, password: string) {
    return this.send<void>("POST", "/api/v1/setup", { code, username, password });
  }

  signIn(username: string, password: string) {
    return this.send<void>("POST", "/auth/session", { username, password });
  }

  signOut() {
    return this.send<void>("DELETE", "/api/v1/session");
  }

  watch(onPlug: (plug: Plug) => void, onConnection: (state: Connection) => void) {
    const events = new EventSource("/api/v1/events");
    events.addEventListener("plug", (event) => onPlug(JSON.parse(event.data) as Plug));
    events.onopen = () => onConnection("live");
    events.onerror = () => onConnection(events.readyState === EventSource.CLOSED ? "lost" : "reconnecting");
    return () => events.close();
  }

  update(topic: string, change: PlugChange) {
    return this.send<Plug>("PATCH", this.path(topic), change);
  }

  power(topic: string, on: boolean) {
    return this.send<Plug>("PUT", `${this.path(topic)}/power`, { on });
  }

  history(topic: string, range: Range) {
    return this.send<History>("GET", `${this.path(topic)}/history?range=${range}`);
  }

  switches(topic: string) {
    return this.send<Switch[]>("GET", `${this.path(topic)}/switches`);
  }

  private path(topic: string) {
    return `/api/v1/plugs/${encodeURIComponent(topic)}`;
  }

  private async send<T>(method: string, path: string, body?: unknown): Promise<T> {
    const response = await fetch(path, { method, body: body === undefined ? undefined : JSON.stringify(body) });
    if (response.status === 204) return undefined as T;
    const data: unknown = await response.json().catch(() => null);
    if (!response.ok) {
      const message = (data as { error?: string } | null)?.error ?? "The server did not respond properly";
      throw new ApiError(response.status, message);
    }
    return data as T;
  }
}
