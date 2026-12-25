import { type FormEvent, useEffect, useId, useRef, useState } from "react";
import { type CloudWorkers, checkWorker, type Readiness } from "./api";
import { ConnectMachine } from "./ConnectMachine";
import { Actions, Field } from "./Field";
import { errorMessage } from "./Pending";
import { WorkerReadiness } from "./WorkerReadiness";

// AddMachine is what Add a machine opens: a worker by its address and user, or by an SSH alias instead, and, where the Code Factory Cloud account includes
// them, a cloud worker by its name. Each add resolves true once it is added; refused, what was typed stays.
export function AddMachine({
  open,
  aliases,
  cloud,
  onAdd,
  onConnected,
  onAddCloud,
}: {
  open: boolean;
  aliases: string[];
  cloud?: CloudWorkers;
  onAdd: (alias: string, sessions: number) => Promise<boolean>;
  onConnected: (name: string) => Promise<unknown>;
  onAddCloud: (name: string) => Promise<boolean>;
}) {
  const [byAlias, setByAlias] = useState(false);
  const [alias, setAlias] = useState("");
  return (
    <>
      {byAlias ? (
        <AddWorker open={open} aliases={aliases} alias={alias} setAlias={setAlias} onAdd={onAdd} />
      ) : (
        <ConnectMachine
          open={open}
          onConnected={onConnected}
          onUseAlias={(a) => {
            setAlias(a);
            setByAlias(true);
          }}
        />
      )}
      <p>
        <button type="button" onClick={() => setByAlias(!byAlias)}>
          {byAlias ? "Use an address instead" : "Use an SSH alias instead"}
        </button>
      </p>
      {cloud?.error && <p role="note">Code Factory Cloud didn't answer about cloud workers: {cloud.error}</p>}
      {cloud?.included && <AddCloudWorker limit={cloud.limit} onAdd={onAddCloud} />}
    </>
  );
}

// AddWorker picks an alias (offered from ~/.ssh/config), checks it, which suggests sessions at once from its CPUs,
// and adds it; the check runs again on add. Its first field takes the focus each time it opens.
function AddWorker({
  open,
  aliases,
  alias,
  setAlias,
  onAdd,
}: {
  open: boolean;
  aliases: string[];
  alias: string;
  setAlias: (alias: string) => void;
  onAdd: (alias: string, sessions: number) => Promise<boolean>;
}) {
  const [sessions, setSessions] = useState("");
  const [found, setFound] = useState<Readiness | null>(null);
  const [checking, setChecking] = useState(false);
  const [problem, setProblem] = useState("");
  const listId = useId();
  const first = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (open) first.current?.focus();
  }, [open]);
  const check = async () => {
    setProblem("");
    setChecking(true);
    try {
      const r = await checkWorker(alias.trim());
      setFound(r);
      if (!sessions) setSessions(String(r.suggestedSessionsAtOnce));
    } catch (err: unknown) {
      setProblem(errorMessage(err));
    } finally {
      setChecking(false);
    }
  };
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (!(await onAdd(alias.trim(), Number(sessions) || 1))) return;
    setAlias("");
    setSessions("");
    setFound(null);
  };
  return (
    <form aria-label="Add worker" onSubmit={submit}>
      <Field label="SSH alias">
        {(id) => (
          <span className="inline">
            <input
              ref={first}
              id={id}
              type="text"
              list={listId}
              spellCheck={false}
              autoCapitalize="off"
              placeholder="mini"
              value={alias}
              onChange={(e) => {
                setAlias(e.target.value);
                setFound(null);
              }}
            />
            <datalist id={listId}>
              {aliases.map((a) => (
                <option key={a} value={a} />
              ))}
            </datalist>
            <button type="button" disabled={!alias.trim() || checking} onClick={() => void check()}>
              {checking ? "Checking…" : "Check"}
            </button>
          </span>
        )}
      </Field>
      {found && (
        <div className="worker-found">
          <WorkerReadiness r={found} alias={alias.trim()} />
        </div>
      )}
      {problem && <p role="alert">{problem}</p>}
      <Field label="Sessions at once">
        {(id) => <input id={id} type="number" min={1} value={sessions} placeholder="1" onChange={(e) => setSessions(e.target.value)} />}
      </Field>
      <Actions>
        <button type="submit" disabled={!alias.trim()}>
          Add worker
        </button>
      </Actions>
    </form>
  );
}

// AddCloudWorker is Add cloud worker (ADR 0013): a worker Code Factory Cloud runs, named here, with no machine, SSH key
// or ~/.ssh/config entry to set up.
function AddCloudWorker({ limit, onAdd }: { limit: number; onAdd: (name: string) => Promise<boolean> }) {
  const [name, setName] = useState("");
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (await onAdd(name.trim())) setName("");
  };
  return (
    <form aria-label="Add cloud worker" onSubmit={submit}>
      <p>
        A cloud worker is one Code Factory Cloud runs for you, billed by use: no machine, SSH key or ~/.ssh/config entry
        to set up. Your account includes up to {limit}.
      </p>
      <Field label="Name">
        {(id) => (
          <input id={id} type="text" spellCheck={false} autoCapitalize="off" placeholder="forge" value={name}
            onChange={(e) => setName(e.target.value)} />
        )}
      </Field>
      <Actions>
        <button type="submit" disabled={!name.trim()}>
          Add cloud worker
        </button>
      </Actions>
    </form>
  );
}
