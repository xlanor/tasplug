import { type FormEvent, useCallback, useEffect, useState } from "react";
import type { Api, AuthMethods } from "./api";

const problems: Record<string, string> = {
  expired: "That sign-in expired. Try again.",
  refused: "The sign-in provider refused the request.",
  not_allowed: "That account isn't allowed to use this app.",
  unavailable: "Could not reach the sign-in provider.",
  setup_first: "Create the local user first.",
  failed: "Sign-in failed. Try again.",
};

const returnedWith = new URLSearchParams(location.search).get("signin") ?? "";

export function SignIn({ api, onDone }: { api: Api; onDone: () => void }) {
  const [methods, setMethods] = useState<AuthMethods | null>(null);
  const [problem, setProblem] = useState(problems[returnedWith] ?? "");

  const load = useCallback(async () => {
    try {
      setMethods(await api.authMethods());
    } catch {
      setProblem("Could not reach the server.");
    }
  }, [api]);

  useEffect(() => {
    history.replaceState(null, "", "/");
    void load();
  }, [load]);

  return (
    <main className="sign-in">
      <h1>Tasplug</h1>
      <p className="problem" aria-live="polite">
        {problem}
      </p>
      {methods?.setup_required && <SetUp api={api} onDone={onDone} onCreated={load} onProblem={setProblem} />}
      {methods?.local && <LocalUser api={api} onDone={onDone} onProblem={setProblem} />}
      {methods?.oidc && (
        <a className="button primary" href="/auth/oidc">
          Sign in with {methods.oidc.name}
        </a>
      )}
    </main>
  );
}

interface FormProps {
  api: Api;
  onDone: () => void;
  onProblem: (problem: string) => void;
}

function useSubmit({ onProblem }: Pick<FormProps, "onProblem">, send: (fields: Record<string, string>) => Promise<void>) {
  const [busy, setBusy] = useState(false);
  const submit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const fields = Object.fromEntries([...new FormData(event.currentTarget)].map(([name, value]) => [name, String(value)]));
    setBusy(true);
    onProblem("");
    try {
      await send(fields);
    } catch (error) {
      onProblem(error instanceof Error ? error.message : "Something went wrong");
      setBusy(false);
    }
  };
  return { busy, submit };
}

function SetUp({ onCreated, ...props }: FormProps & { onCreated: () => Promise<void> }) {
  const { busy, submit } = useSubmit(props, async ({ code = "", username = "", password = "", repeat }) => {
    if (password !== repeat) throw new Error("The two passwords don't match.");
    await props.api.setUp(code, username.trim(), password);
    if ((await props.api.authMethods()).local) {
      await props.api.signIn(username.trim(), password);
      props.onDone();
    } else {
      await onCreated();
    }
  });
  return (
    <form onSubmit={submit}>
      <h2>Create the first user</h2>
      <p className="quiet">Every new install starts with a local user. The setup code is in the server's log.</p>
      <Field name="code" label="Setup code" autoComplete="off" />
      <Field name="username" label="Username" autoComplete="username" maxLength={60} />
      <Field name="password" label="Password, at least 12 characters" type="password" autoComplete="new-password" minLength={12} />
      <Field name="repeat" label="Repeat password" type="password" autoComplete="new-password" minLength={12} />
      <button type="submit" className="primary" disabled={busy}>
        {busy ? "Creating user" : "Create user"}
      </button>
    </form>
  );
}

function LocalUser(props: FormProps) {
  const { busy, submit } = useSubmit(props, async ({ username = "", password = "" }) => {
    await props.api.signIn(username.trim(), password);
    props.onDone();
  });
  return (
    <form onSubmit={submit}>
      <Field name="username" label="Username" autoComplete="username" />
      <Field name="password" label="Password" type="password" autoComplete="current-password" />
      <button type="submit" disabled={busy}>
        {busy ? "Signing in" : "Sign in"}
      </button>
    </form>
  );
}

interface FieldProps {
  name: string;
  label: string;
  autoComplete: string;
  type?: string;
  minLength?: number;
  maxLength?: number;
}

function Field({ name, label, type = "text", ...rest }: FieldProps) {
  return (
    <>
      <label htmlFor={name}>{label}</label>
      <input id={name} name={name} type={type} required {...rest} />
    </>
  );
}
