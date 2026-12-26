import { type FormEvent, useEffect, useRef, useState } from "react";
import type { Api, Message, Plug } from "./api";
import { atSecond } from "./format";
import { Payload } from "./Payload";

const kept = 200;
const layoutKey = "console-compact";
const answerWithin = 4000;

interface Exchange {
  command: string;
  answers: Message[];
  waiting: boolean;
}

const isAnswer = ({ topic }: Message) => /^stat\/[^/]+\/(RESULT|STATUS\d*|UPGRADE)$/.test(topic);
const withoutSecrets = (command: string) => (/password/i.test(command) ? command.trim().split(/\s+/)[0] ?? "" : command.trim());

function kindOf(topic: string) {
  const [prefix, , name] = topic.split("/");
  if (prefix === "cmnd") return "sent";
  if (prefix === "stat") return "answer";
  return name === "SENSOR" ? "sensor" : name === "STATE" ? "state" : "other";
}

export function Console({ api, plug }: { api: Api; plug: Plug }) {
  const [messages, setMessages] = useState<Message[]>([]);
  const [command, setCommand] = useState("");
  const [compact, setCompact] = useState(localStorage.getItem(layoutKey) === "yes");
  const [note, setNote] = useState("");
  const list = useRef<HTMLOListElement>(null);
  const atEnd = useRef(true);
  const timer = useRef(0);
  const [exchange, setExchange] = useState<Exchange | null>(null);

  useEffect(
    () =>
      api.messages(
        plug.topic,
        () => setMessages([]),
        (message) => {
          setMessages((all) => [...all, message].slice(-kept));
          if (isAnswer(message)) {
            setExchange((current) => (current?.waiting ? { ...current, answers: [...current.answers, message] } : current));
          }
        },
      ),
    [api, plug.topic],
  );

  useEffect(() => {
    if (atEnd.current) list.current?.scrollTo({ top: list.current.scrollHeight });
  }, [messages, compact]);

  const layOut = (value: boolean) => {
    localStorage.setItem(layoutKey, value ? "yes" : "no");
    setCompact(value);
  };

  const send = async (event: FormEvent) => {
    event.preventDefault();
    setNote("");
    clearTimeout(timer.current);
    setExchange({ command: withoutSecrets(command), answers: [], waiting: true });
    timer.current = window.setTimeout(() => setExchange((current) => current && { ...current, waiting: false }), answerWithin);
    try {
      await api.command(plug.topic, command);
      setCommand("");
    } catch (error) {
      setExchange(null);
      setNote(error instanceof Error ? error.message : "Could not send the command");
    }
  };

  return (
    <section className="panel">
      <div className="panel-top">
        <h2>Live MQTT messages</h2>
        <div className="segments" role="group" aria-label="Message layout">
          <button type="button" aria-pressed={!compact} onClick={() => layOut(false)}>
            Formatted
          </button>
          <button type="button" aria-pressed={compact} onClick={() => layOut(true)}>
            Compact
          </button>
        </div>
      </div>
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
          <li key={i} className={compact ? "compact" : undefined}>
            <span className="message-head">
              <time>{atSecond(message.at)}</time>
              <span className="path">{message.topic.slice(0, message.topic.lastIndexOf("/") + 1)}</span>
              <strong className={kindOf(message.topic)}>{message.topic.slice(message.topic.lastIndexOf("/") + 1)}</strong>
            </span>
            {message.payload && <Payload payload={message.payload} indented={!compact} />}
          </li>
        ))}
      </ol>
      {!plug.online ? (
        <p className="quiet">This plug is offline.</p>
      ) : (
        <>
          <form className="field" onSubmit={send}>
            <label htmlFor="command">Command</label>
            <div className="row">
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
            </div>
          </form>
          <p className="quiet">{plug.locked
              ? "This plug is locked, so only commands that read information work, such as Status 1 or PowerOnState."
              : "Commands that change MQTT or Wi-Fi settings can disconnect the plug."}</p>
        </>
      )}
      {exchange && (
        <section className="reply" aria-live="polite" aria-label="Reply">
          <h3>
            Reply to <code>{exchange.command}</code>
          </h3>
          {exchange.answers.map((answer, i) => (
            <Payload key={i} payload={answer.payload} indented />
          ))}
          {exchange.answers.length === 0 && (
            <p className="quiet">{exchange.waiting ? "Waiting for the plug" : "The plug did not reply. Check the command, or that the plug is still online."}</p>
          )}
        </section>
      )}
      <p className="quiet" aria-live="polite">
        {note}
      </p>
    </section>
  );
}
