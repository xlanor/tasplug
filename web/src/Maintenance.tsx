import { type FormEvent, type ReactNode, useState } from "react";
import type { Api, Plug } from "./api";
import { OpenIcon } from "./icons";

const ipv4 = /^\d{1,3}(\.\d{1,3}){3}$/;

export function Maintenance({ api, plug }: { api: Api; plug: Plug }) {
  const { ip, firmware, upgrade } = plug.device;
  return (
    <section className="panel wide">
      <h2>Maintenance</h2>
      <div className="tasks">
        {ip && ipv4.test(ip) && (
          <a href={`http://${ip}/`} target="_blank" rel="noreferrer">
            Open the plug's own page <OpenIcon />
          </a>
        )}
        <Task title="Reset plug password" action="Set new password" ready={plug.online} done="Sent to the plug. Sign in to its page as admin with the new password."
          run={async (fields) => {
            if (fields.password !== fields.repeat) throw new Error("The two passwords don't match.");
            await api.setWebPassword(plug.topic, fields.password ?? "");
          }}
        >
          <p className="quiet">This is the password for the plug's own page. You don't need the old one. Use 8 to 32 letters and numbers.</p>
          <Password id="plug-password" name="password" label="New password" strict />
          <Password id="plug-password-repeat" name="repeat" label="Repeat password" strict />
        </Task>
        <Task title="Download backup" action="Download" ready={plug.online} done="Backup downloaded."
          run={async ({ password = "" }) => save(await api.backup(plug.topic, password), `${plug.topic}-${new Date().toISOString().slice(0, 10)}.dmp`)}
        >
          <p className="quiet">Saves all of the plug's settings so they can be restored from its own page. Keep the file private: it contains your Wi-Fi password.</p>
          <Password id="backup-password" name="password" label="The plug's password" />
        </Task>
        <Task title="Upgrade firmware" action="Upgrade now" ready={plug.online && !plug.locked} done="The plug is upgrading. It can take a few minutes to come back."
          run={() => api.upgrade(plug.topic)}
        >
          <p>
            <strong>This restarts the plug and can cut the power to {plug.name} for a moment.</strong> Download a backup first.
          </p>
          <p className="quiet">
            Installed: {firmware ?? "not known"}.{upgrade && ` Last report: ${upgrade}.`} The plug downloads the new version itself, so it needs internet access.
          </p>
          {plug.locked && <p className="quiet">Unlock this plug first.</p>}
        </Task>
      </div>
    </section>
  );
}

interface TaskProps {
  title: string;
  action: string;
  ready: boolean;
  done: string;
  run: (fields: Record<string, string>) => Promise<void> | void;
  children: ReactNode;
}

function Task({ title, action, ready, done, run, children }: TaskProps) {
  const [busy, setBusy] = useState(false);
  const [note, setNote] = useState("");

  const submit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const form = event.currentTarget;
    const fields = Object.fromEntries([...new FormData(form)].map(([name, value]) => [name, String(value)]));
    setBusy(true);
    setNote("");
    try {
      await run(fields);
      form.reset();
      setNote(done);
    } catch (error) {
      setNote(error instanceof Error ? error.message : "Something went wrong");
    } finally {
      setBusy(false);
    }
  };

  return (
    <details>
      <summary>{title}</summary>
      <form className="body" onSubmit={submit}>
        {children}
        {ready && (
          <button type="submit" disabled={busy}>
            {busy ? "Working" : action}
          </button>
        )}
        <p className="quiet" aria-live="polite">
          {note}
        </p>
      </form>
    </details>
  );
}

function Password({ id, name, label, strict = false }: { id: string; name: string; label: string; strict?: boolean }) {
  return (
    <div className="field">
      <label htmlFor={id}>{label}</label>
      <input
        id={id}
        name={name}
        type="password"
        required
        autoComplete={strict ? "new-password" : "off"}
        {...(strict && { minLength: 8, maxLength: 32, pattern: "[A-Za-z0-9]+", title: "8 to 32 letters and numbers" })}
      />
    </div>
  );
}

function save(file: Blob, name: string) {
  const link = document.createElement("a");
  link.href = URL.createObjectURL(file);
  link.download = name;
  link.click();
  setTimeout(() => URL.revokeObjectURL(link.href), 1000);
}
