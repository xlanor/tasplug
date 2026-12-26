import { useCallback, useEffect, useState } from "react";
import type { Api, Connection, Plug, Range, User } from "./api";
import { PlugCard } from "./PlugCard";
import { PlugDetail } from "./PlugDetail";
import { SignIn } from "./SignIn";

type Session = { state: "checking" | "signed-out" | "unreachable" } | { state: "signed-in"; user: User };

export function App({ api }: { api: Api }) {
  const [session, setSession] = useState<Session>({ state: "checking" });

  const check = useCallback(async () => {
    try {
      const user = await api.user();
      setSession(user === null ? { state: "signed-out" } : { state: "signed-in", user });
    } catch {
      setSession({ state: "unreachable" });
    }
  }, [api]);

  useEffect(() => void check(), [check]);

  switch (session.state) {
    case "checking":
      return null;
    case "signed-out":
      return <SignIn api={api} onDone={check} />;
    case "unreachable":
      return (
        <main className="sign-in">
          <h1>Plugs</h1>
          <p>Could not reach the server.</p>
          <button type="button" onClick={check}>
            Try again
          </button>
        </main>
      );
    case "signed-in":
      return <Dashboard api={api} user={session.user} onSessionLost={check} />;
  }
}

function Dashboard({ api, user, onSessionLost }: { api: Api; user: User; onSessionLost: () => void }) {
  const [plugs, setPlugs] = useState<Record<string, Plug>>({});
  const [connection, setConnection] = useState<Connection>("live");
  const [selected, setSelected] = useState("");
  const [range, setRange] = useState<Range>("24h");

  useEffect(
    () =>
      api.watch(
        (plug) => setPlugs((all) => ({ ...all, [plug.topic]: plug })),
        (state) => (state === "lost" ? onSessionLost() : setConnection(state)),
      ),
    [api, onSessionLost],
  );

  const sorted = Object.values(plugs).sort((a, b) => a.name.localeCompare(b.name));
  const current = plugs[selected] ?? sorted[0];

  return (
    <main>
      <header>
        <h1>Plugs</h1>
        <p className="quiet">
          {user.name}
          {connection === "reconnecting" && ", reconnecting"}
        </p>
        {user.canSignOut && (
          <button type="button" onClick={() => void api.signOut().then(onSessionLost)}>
            Sign out
          </button>
        )}
      </header>
      {sorted.length === 0 && <p>No plugs yet. Point a Tasmota plug's MQTT settings at this server and it will appear here.</p>}
      <div className="cards">
        {sorted.map((plug) => (
          <PlugCard key={plug.topic} api={api} plug={plug} selected={plug === current} onSelect={() => setSelected(plug.topic)} />
        ))}
      </div>
      {current && <PlugDetail api={api} plug={current} range={range} onRange={setRange} />}
    </main>
  );
}
