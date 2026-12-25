import { useEffect, useRef, useState } from "react";
import { connectWorker, type WorkerConnect } from "./api";
import { CopyButton } from "./CopyButton";
import { Actions, Field } from "./Field";
import { PendingButton, usePendingSubmit } from "./Pending";

const EMPTY = { name: "", address: "", user: "", port: "" };

// ConnectMachine adds a machine by its address and user (ADR 0007). Connect reads its host key, whose fingerprint the
// operator confirms; then Code Factory connects with their own SSH key and adds it. What went wrong is said here, with the
// commands that put their key on it when it was refused, and Try again. Its first field takes the focus each time it
// opens.
export function ConnectMachine({
  open,
  onConnected,
  onUseAlias,
}: {
  open: boolean;
  onConnected: (name: string) => Promise<unknown>;
  onUseAlias: (alias: string) => void;
}) {
  const [typed, setTyped] = useState(EMPTY);
  const [answer, setAnswer] = useState<WorkerConnect | null>(null);
  const [hostKey, setHostKey] = useState(""); // the one confirmed, until something is typed
  const [problem, setProblem] = useState<string | null>(null);
  const first = useRef<HTMLInputElement>(null);
  const asked = useRef(0); // the last question: an answer to one from before something was typed is dropped
  useEffect(() => {
    if (open) first.current?.focus();
  }, [open]);
  const forget = () => {
    asked.current++;
    setAnswer(null);
    setHostKey("");
    setProblem(null);
  };
  const type = (field: keyof typeof EMPTY) => (value: string) => {
    forget();
    setTyped({ ...typed, [field]: value });
  };
  const name = typed.name.trim();
  const connect = async (confirmed: string) => {
    const mine = ++asked.current;
    setAnswer(null);
    const port = typed.port.trim();
    const a = await connectWorker({
      name,
      address: typed.address.trim(),
      user: typed.user.trim(),
      ...(port && { port: Number(port) }),
      ...(confirmed && { hostKey: confirmed }),
    });
    if (a.outcome === "connected") {
      // It is a worker now, whatever was typed since.
      if (mine === asked.current) setTyped(EMPTY);
      forget();
      await onConnected(name);
      return;
    }
    if (mine !== asked.current) return;
    // Another host key than the one confirmed: the new one is read and shown before anything else.
    setHostKey(a.outcome === "host-key-changed" ? "" : confirmed);
    setAnswer(a);
  };
  const [pending, submit] = usePendingSubmit(
    () => connect(answer?.outcome === "confirm" ? (answer.hostKey ?? "") : hostKey),
    setProblem,
  );
  const confirming = answer?.outcome === "confirm";
  const again = answer !== null && answer.outcome !== "alias";
  return (
    <form aria-label="Connect a machine" onSubmit={submit}>
      <Field label="Name" hint="What Code Factory calls it: lowercase letters, digits and hyphens.">
        {(id) => <Text id={id} ref={first} placeholder="mini" value={typed.name} onChange={type("name")} />}
      </Field>
      <Field label="Address" hint="Its host name or IP address.">
        {(id) => <Text id={id} placeholder="mini.local" value={typed.address} onChange={type("address")} />}
      </Field>
      <Field label="User" hint="The user you sign in to it as.">
        {(id) => <Text id={id} placeholder="me" value={typed.user} onChange={type("user")} />}
      </Field>
      <Field label="Port">
        {(id) => (
          <input id={id} type="number" min={1} max={65535} placeholder="22" value={typed.port} onChange={(e) => type("port")(e.target.value)} />
        )}
      </Field>
      {confirming && (
        <div role="group" aria-label="Confirm its host key" className="connect-answer">
          <p>
            {typed.address.trim()} shows this {answer.keyType} host key. Is it your machine's?
          </p>
          <p>
            <code className="worker-command">{answer.fingerprint}</code>
          </p>
          <p className="field-hint">
            To check, run this on the machine itself:{" "}
            <code className="worker-command">ssh-keygen -lf /etc/ssh/ssh_host_{(answer.keyType ?? "").toLowerCase()}_key.pub</code>
          </p>
        </div>
      )}
      {answer?.text && <p role="alert">{answer.text}</p>}
      {answer?.outcome === "key-refused" && <KeyCommands commands={answer.commands ?? []} />}
      {problem && <p role="alert">{problem}</p>}
      <Actions>
        <PendingButton type="submit" pending={pending} busyLabel="Connecting…" disabled={!name || !typed.address.trim() || !typed.user.trim()}>
          {confirming ? "Yes, connect" : again ? "Try again" : "Connect"}
        </PendingButton>
        {confirming && (
          <button type="button" disabled={pending} onClick={forget}>
            Cancel
          </button>
        )}
        {answer?.outcome === "alias" && (
          <button type="button" onClick={() => onUseAlias(name)}>
            Use the alias {name}
          </button>
        )}
      </Actions>
    </form>
  );
}

function Text({
  id,
  ref,
  placeholder,
  value,
  onChange,
}: {
  id: string;
  ref?: React.Ref<HTMLInputElement>;
  placeholder: string;
  value: string;
  onChange: (value: string) => void;
}) {
  return (
    <input ref={ref} id={id} type="text" spellCheck={false} autoCapitalize="off" autoCorrect="off" autoComplete="off" placeholder={placeholder}
      value={value} onChange={(e) => onChange(e.target.value)} />
  );
}

// KeyCommands are the commands that put the operator's SSH key on the machine, run in the Mac's terminal.
function KeyCommands({ commands }: { commands: string[] }) {
  return (
    <div className="connect-answer">
      <p>
        {commands.length > 1 ? "Run these in a terminal on the Mac, one at a time" : "Run this in a terminal on the Mac"} to put your key on the
        machine. It asks for your password there, which Code Factory never sees. Then try again.
      </p>
      <ol className="connect-commands">
        {commands.map((c) => (
          <li key={c}>
            <code className="worker-command">{c}</code> <CopyButton text={c} />
          </li>
        ))}
      </ol>
      <p className="field-hint">
        If your key is there already, check the user. A key with a passphrase must be in your SSH agent: run ssh-add first.
      </p>
    </div>
  );
}
