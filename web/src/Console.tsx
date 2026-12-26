import { type FormEvent, useEffect, useRef, useState } from "react";
import type { Api, Message, Plug } from "./api";
import { atTime } from "./format";

const kept = 200;

export function Console({ api, plug }: { api: Api; plug: Plug }) {
  const [open, setOpen] = useState(false);
  return (
    <details className="console" onToggle={(event) => event.target === event.currentTarget && setOpen(event.currentTarget.open)}>
      <summary>Console</summary>
      {open && <OpenConsole api={api} plug={plug} />}
    </details>
  );
}

function OpenConsole({ api, plug }: { api: Api; plug: Plug }) {
  const [messages, setMessages] = useState<Message[]>([]);
  const [command, setCommand] = useState("");
  const [note, setNote] = useState("");
  const list = useRef<HTMLOListElement>(null);
  const atEnd = useRef(true);

  useEffect(
    () =>
      api.messages(
        plug.topic,
        () => setMessages([]),
        (message) => setMessages((all) => [...all, message].slice(-kept)),
      ),
    [api, plug.topic],
  );

  useEffect(() => {
    if (atEnd.current) list.current?.scrollTo({ top: list.current.scrollHeight });
  }, [messages]);

  const send = async (event: FormEvent) => {
    event.preventDefault();
    setNote("");
    try {
      await api.command(plug.topic, command);
      setCommand("");
    } catch (error) {
      setNote(error instanceof Error ? error.message : "Could not send the command");
    }
  };

  return (
    <>
      <ol
        className="messages"
        ref={list}
        tabIndex={0}
        aria-label="MQTT messages"
        onScroll={({ currentTarget: box }) => {
          atEnd.current = box.scrollHeight - box.scrollTop - box.clientHeight < 24;
        }}
      >
        {messages.map((message, i) => (
          <li key={i} className={message.topic.startsWith("cmnd/") ? "sent" : undefined}>
            <span className="quiet">{atTime(message.at)}</span> {message.topic} {message.payload}
          </li>
        ))}
      </ol>
      {!plug.online ? (
        <p className="quiet">This plug is offline.</p>
      ) : (
        <>
          <form className="settings" onSubmit={send}>
            <label htmlFor="command">Command</label>
            <input
              id="command"
              value={command}
              required
              maxLength={500}
              placeholder="Status 2"
              autoComplete="off"
              autoCapitalize="off"
              spellCheck={false}
              onChange={(event) => setCommand(event.target.value)}
            />
            <button type="submit">Send</button>
          </form>
          <p className="quiet">{plug.locked
              ? "This plug is locked, so only commands that read information work, such as Status 1 or PowerOnState."
              : "Commands that change MQTT or Wi-Fi settings can disconnect the plug."}</p>
        </>
      )}
      <p className="quiet" aria-live="polite">
        {note}
      </p>
    </>
  );
}
