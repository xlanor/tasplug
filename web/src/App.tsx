import { useCallback, useEffect, useState } from "react";
import type { Api, Connection, Plug, User } from "./api";
import { PlugIcon } from "./icons";
import { PlugList } from "./PlugList";
import { isTab, PlugView, type Tab } from "./PlugView";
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
          <h1>Tasplug</h1>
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

interface Place {
  topic: string;
  tab: Tab;
}

function placeInAddress(): Place {
  const [topic = "", tab] = location.hash.slice(1).split("/").map(decodeURIComponent);
  return { topic, tab: isTab(tab) ? tab : "overview" };
}

function usePlace() {
  const [place, setPlace] = useState(placeInAddress);
  useEffect(() => {
    const follow = () => setPlace(placeInAddress());
    addEventListener("hashchange", follow);
    return () => removeEventListener("hashchange", follow);
  }, []);
  const go = ({ topic, tab }: Place) => {
    location.hash = `${encodeURIComponent(topic)}/${tab}`;
  };
  return [place, go] as const;
}

function Dashboard({ api, user, onSessionLost }: { api: Api; user: User; onSessionLost: () => void }) {
  const [plugs, setPlugs] = useState<Record<string, Plug>>({});
  const [connection, setConnection] = useState<Connection | "connecting">("connecting");
  const [problem, setProblem] = useState("");
  const [place, go] = usePlace();

  useEffect(
    () =>
      api.watch(
        (plug) => setPlugs((all) => ({ ...all, [plug.topic]: plug })),
        (state) => (state === "lost" ? onSessionLost() : setConnection(state)),
      ),
    [api, onSessionLost],
  );

  const sorted = Object.values(plugs).sort((a, b) => a.name.localeCompare(b.name));
  const current = plugs[place.topic] ?? sorted[0];

  return (
    <div className="app">
      <header className="bar">
        <span className="brand">
          <PlugIcon /> Tasplug
        </span>
        {connection === "reconnecting" && <span className="notice">Reconnecting</span>}
        <span className="quiet who">{user.name}</span>
        {user.canSignOut && (
          <button type="button" onClick={() => void api.signOut().then(onSessionLost)}>
            Sign out
          </button>
        )}
      </header>
      {current ? (
        <div className="body-grid">
          <PlugList api={api} plugs={sorted} current={current} onSelect={(topic) => go({ topic, tab: place.tab })} onProblem={setProblem} />
          <div>
            <p className="problem banner" aria-live="polite">
              {problem}
            </p>
            <PlugView api={api} plug={current} tab={place.tab} onTab={(tab) => go({ topic: current.topic, tab })} onProblem={setProblem} />
          </div>
        </div>
      ) : (
        connection === "live" && (
          <main className="welcome">
            <h1>Connect your first plug</h1>
            <p>
              Open the plug's own page, go to Configuration, then MQTT, and enter this server's address, the username <code>plugs</code> and your MQTT
              password. The plug appears here as soon as it connects.
            </p>
          </main>
        )
      )}
    </div>
  );
}
