type Kind = "key" | "text" | "number" | "word" | "mark";

interface Token {
  kind: Kind;
  text: string;
}

const pattern = /"(?:[^"\\]|\\.)*"|-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?|true|false|null|[{}[\],:]/g;

function isStructured(payload: string) {
  if (!/^\s*[{[]/.test(payload)) return false;
  try {
    JSON.parse(payload);
    return true;
  } catch {
    return false;
  }
}

function tokens(payload: string): Token[] {
  const parts = payload.match(pattern) ?? [];
  return parts.map((text, i) => {
    if (text.startsWith('"')) return { kind: parts[i + 1] === ":" ? "key" : "text", text };
    if (/^[-\d]/.test(text)) return { kind: "number", text };
    return { kind: /^[a-z]/.test(text) ? "word" : "mark", text };
  });
}

function laidOut(parts: Token[], indented: boolean) {
  let depth = 0;
  const line = () => (indented ? `\n${"  ".repeat(depth)}` : "");
  return parts.map(({ kind, text }, i): Token => {
    const next = parts[i + 1]?.text;
    if (text === "{" || text === "[") {
      const empty = next === "}" || next === "]";
      if (!empty) depth++;
      return { kind, text: empty ? text : text + line() };
    }
    if (text === "}" || text === "]") {
      const previous = parts[i - 1]?.text;
      if (previous === "{" || previous === "[") return { kind, text };
      depth--;
      return { kind, text: line() + text };
    }
    if (text === ",") return { kind, text: indented ? text + line() : ", " };
    return { kind, text: text === ":" ? ": " : text };
  });
}

export function Payload({ payload, indented }: { payload: string; indented: boolean }) {
  if (!isStructured(payload)) return <span className="payload plain">{payload}</span>;
  return (
    <code className={indented ? "payload indented" : "payload"}>
      {laidOut(tokens(payload), indented).map(({ kind, text }, i) => (
        <span key={i} className={`json-${kind}`}>
          {text}
        </span>
      ))}
    </code>
  );
}
