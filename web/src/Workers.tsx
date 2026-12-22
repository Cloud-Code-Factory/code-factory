import { type FormEvent, useCallback, useContext, useEffect, useId, useState } from "react";
import {
  addCloudWorker,
  addWorker,
  checkWorker,
  editWorker,
  getWorkers,
  type Readiness,
  removeWorker,
  setMachineSessions,
  type Worker,
  type WorkerAccount,
  type CloudWorkers,
  type Workers,
} from "./api";
import { Actions, Field } from "./Field";
import { dollars } from "./money";
import { errorMessage } from "./Pending";
import { SettingsTabLink } from "./SettingsTabLink";
import { SIGN_IN_ELSEWHERE, SignIn } from "./SignIn";
import { TerminalAllowed } from "./Terminal";

// accountItems are the server's missing items for the accounts on the worker alias (internal/workers missingSignIn and
// missingSetup), each with how the Not-ready line says it: the account, not signed in or not set up there. The
// command that fixes it is on the account's own line below the table.
function accountItems(r: Readiness, alias: string): Map<string, string> {
  const out = new Map<string, string>();
  for (const a of r.accounts ?? []) {
    const the = a.name === "" ? "the default account" : `the ${a.name} account`;
    const account = a.name === "" ? "Default account" : `${a.name} account`;
    out.set(
      `claude sign-in for ${the} (${a.dir} on ${alias})`,
      `${account} not signed in on ${alias}`,
    );
    out.set(
      `claude setup not finished for ${the} (${a.dir} on ${alias})`,
      `${account}'s claude setup not finished on ${alias}`,
    );
  }
  return out;
}

// readinessText is a readiness check as Settings says it: Ready with the worker's OS, CPU and CPUs, Not ready with
// each missing item (an account's as the account not signed in or set up on the worker alias), Unreachable with what
// ssh said, or Asleep: a Fly Sprite with no jobs, with what its last check found, if one ran.
export function readinessText(r: Readiness, alias: string): string {
  switch (r.status) {
    case "ready":
      return `Ready: ${r.os}/${r.arch}, ${r.cpus} CPUs`;
    case "not-ready": {
      const accounts = accountItems(r, alias);
      const missing = r.missing ?? [];
      const others = missing.filter((m) => !accounts.has(m));
      const parts = others.length > 0 ? [`missing ${others.join(", ")}`] : [];
      for (const m of missing) {
        const said = accounts.get(m);
        if (said) parts.push(said);
      }
      return `Not ready: ${parts.join("; ")}`;
    }
    case "asleep": {
      const asleep = "Asleep: no jobs, so it isn't checked until one starts";
      if (!r.lastStatus) return asleep;
      const last = `${asleep} (last check: ${readinessText({ ...r, status: r.lastStatus }, alias)})`;
      // Nothing checks it on a timer, which would keep it awake, so a fix there shows only once Test checks it.
      return r.lastStatus === "not-ready"
        ? `${last}. Press Test once that is fixed`
        : last;
    }
  }
  return r.error ? `Unreachable: ${r.error}` : "Unreachable";
}

// ReadinessLine is a worker's readiness. With onSignedIn (a worker in the list, not one being checked before it is
// added), each account signed out there has its Sign in, and onSignedIn reads the workers again once it ends.
function ReadinessLine({
  r,
  alias,
  onSignedIn,
}: {
  r?: Readiness;
  alias: string;
  onSignedIn?: () => Promise<unknown>;
}) {
  if (!r) return <span className="worker-readiness">Not checked yet</span>;
  return (
    <>
      <span className={`worker-readiness worker-${r.status}`}>
        {readinessText(r, alias)}
      </span>
      {(r.warnings ?? []).map((w) => (
        <span key={w} className="worker-note worker-warning" role="note">
          Warning: {w}
        </span>
      ))}
      {(r.notes ?? []).map((n) => (
        <span key={n} className="worker-note">
          {n}
        </span>
      ))}
      {(r.accounts ?? []).length > 0 && (
        <WorkerAccounts
          alias={alias}
          accounts={r.accounts ?? []}
          onSignedIn={onSignedIn}
        />
      )}
    </>
  );
}

// WorkerAccounts is each account the repos use as the worker has it: its config folder there (the same folder
// under the worker's home), and whether it is signed in there, as which login, and, signed in as another login than
// here, both. Below the table, each signed-out account, and each signed in as another login than here (its usage
// there isn't counted, and Auto places none of its jobs there), has a line of its own with the command that signs it in,
// and with onSignedIn its Sign in, which runs claude's sign-in on the worker from here. So does each signed in
// with claude's first-run setup not finished there, with the command that finishes it. A worker whose Keychain
// is locked offers no sign-in: the check gives no command then. A remote device without the live terminal gets no
// Sign in, and SIGN_IN_ELSEWHERE in its place (ADR 0009).
function WorkerAccounts({
  alias,
  accounts,
  onSignedIn,
}: {
  alias: string;
  accounts: WorkerAccount[];
  onSignedIn?: () => Promise<unknown>;
}) {
  const signInHere = useContext(TerminalAllowed);
  const here = signInHere ? onSignedIn : undefined;
  return (
    <>
      <table className="worker-accounts" aria-label={`Accounts on ${alias}`}>
        <thead>
          <tr>
            <th scope="col">Account</th>
            <th scope="col">Folder</th>
            <th scope="col">Signed in</th>
          </tr>
        </thead>
        <tbody>
          {accounts.map((a) => (
            <tr key={a.name}>
              <td>{a.name === "" ? "Default" : a.name}</td>
              <td>
                <code>{a.dir}</code>
              </td>
              <td>
                {a.signedIn ? (
                  <>
                    {a.login ? `Yes, as ${a.login}` : "Yes"}
                    {a.differs && (
                      <span className="worker-warning">
                        {" "}
                        (here: {a.differs})
                      </span>
                    )}
                  </>
                ) : (
                  "No"
                )}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      {accounts
        .filter((a) => (!a.signedIn || a.differs) && a.signIn)
        .map((a) => {
          const account =
            a.name === "" ? "the default account" : `the ${a.name} account`;
          const Account = account.charAt(0).toUpperCase() + account.slice(1);
          return (
            <div
              key={a.name}
              role="group"
              aria-label={`Sign in ${account} on ${alias}`}
              className="worker-sign-in"
            >
              <span>
                {a.signedIn
                  ? `${Account} is signed in on ${alias} as another login than on the Mac, so its usage there isn't counted and Auto starts none of its jobs there:`
                  : `${Account} isn't signed in on ${alias}:`}
              </span>{" "}
              {here && (
                <SignIn
                  configDir={a.dir}
                  worker={alias}
                  onSignedIn={async () => void (await here())}
                />
              )}
              {here && " "}
              <span className="worker-by-hand">
                {here
                  ? "or in a terminal on the Mac: "
                  : "in a terminal on the Mac: "}
                <code className="worker-command">{a.signIn}</code>
              </span>
              {onSignedIn && !signInHere && (
                <p className="sign-in">{SIGN_IN_ELSEWHERE}</p>
              )}
            </div>
          );
        })}
      {accounts
        .filter((a) => a.signedIn && a.setup)
        .map((a) => {
          const account =
            a.name === "" ? "the default account" : `the ${a.name} account`;
          const Account = account.charAt(0).toUpperCase() + account.slice(1);
          return (
            <div
              key={`setup-${a.name}`}
              role="group"
              aria-label={`Finish setup of ${account} on ${alias}`}
              className="worker-sign-in"
            >
              <span>{`${Account}'s setup isn't finished on ${alias}:`}</span>{" "}
              <span className="worker-by-hand">
                run <code className="worker-command">{a.setup}</code>, finish
                it, then /exit
              </span>
            </div>
          );
        })}
    </>
  );
}

// WorkersSettings is the Settings modal's Workers section (ADR 0007): the other machines that run sessions for this
// one, each by its alias from ~/.ssh/config, with its own sessions at once, implementers at once and readiness,
// and this machine's own sessions at once (none: no cap) and implementers at once. Only this machine's console adds,
// tests, changes or removes them; a remote device sees them read-only.
export function WorkersSettings() {
  const [view, setView] = useState<Workers | null>(null);
  const [problem, setProblem] = useState("");
  const [note, setNote] = useState("");
  const [machine, setMachine] = useState("");
  const [machineImplementers, setMachineImplementers] = useState("");

  const load = useCallback(async () => {
    const v = await getWorkers();
    setView(v);
    return v;
  }, []);
  useEffect(() => {
    load()
      .then((v) => {
        setMachine(
          v.machineSessionsAtOnce > 0 ? String(v.machineSessionsAtOnce) : "",
        );
        setMachineImplementers(
          String(v.machineImplementersAtOnce),
        );
      })
      .catch((err: unknown) => setProblem(errorMessage(err)));
  }, [load]);

  // A cloud worker being made or checked: its card follows it until its readiness is in.
  const busy = view?.workers.some((w) => w.state === "creating" || w.state === "checking") ?? false;
  useEffect(() => {
    if (!busy) return;
    const t = setInterval(() => load().catch(() => {}), CLOUD_POLL_MS);
    return () => clearInterval(t);
  }, [busy, load]);

  // Cloud workers' usage and availability are read from the account again while Settings is open.
  const hasCloud = view?.workers.some((w) => w.cloud) ?? false;
  useEffect(() => {
    if (!hasCloud) return;
    const t = setInterval(() => load().catch(() => {}), CLOUD_REFRESH_MS);
    return () => clearInterval(t);
  }, [hasCloud, load]);

  const act = async (what: () => Promise<unknown>, done: string) => {
    setProblem("");
    setNote("");
    try {
      await what();
      await load();
      setNote(done);
    } catch (err: unknown) {
      setProblem(errorMessage(err));
    }
  };

  if (!view) {
    return (
      <section aria-labelledby="settings-workers">
        <h3 id="settings-workers">Workers</h3>
        {problem ? <p role="alert">{problem}</p> : <p>Loading…</p>}
      </section>
    );
  }
  const ro = !view.canEdit;
  return (
    <section aria-labelledby="settings-workers" className="workers-settings">
      <h3 id="settings-workers">Workers</h3>
      <p>
        Other machines that run jobs' sessions for the Mac, each reached by its
        alias in ~/.ssh/config with a key and no prompt.{" "}
        {ro
          ? "Only the Mac's console can add, change or remove workers."
          : "Each needs tmux, git, gh signed in, and claude signed in for the repos' accounts: each account's config folder is the same folder under the worker's home, signed in there on its own, ideally to the same login as on the Mac."}
      </p>
      {view.workers.length === 0 ? (
        <p>No workers yet: every job runs on the Mac.</p>
      ) : (
        <ul aria-label="Workers" className="workers">
          {view.workers.map((w) => (
            <WorkerRow
              key={w.alias}
              worker={w}
              readOnly={ro}
              act={act}
              reload={load}
            />
          ))}
        </ul>
      )}
      {problem && <p role="alert">{problem}</p>}
      {note && <p role="status">{note}</p>}
      {!ro && (
        <>
          {/* Each field has its own form and Save, which sends only its own value (the server keeps the other), so
              saving one never saves the other's unsaved edit. The group keeps the one name both had as one form. */}
          <div role="group" aria-label="The Mac">
            <form
              onSubmit={(e) => {
                e.preventDefault();
                // Empty is no cap (0), as the placeholder says.
                void act(() => setMachineSessions({ sessionsAtOnce: Number(machine) || 0 }), "Saved.");
              }}
            >
              <Field label="The Mac's sessions at once">
                {(id) => (
                  <span className="inline">
                    <input id={id} type="number" min={1} placeholder="No cap" value={machine} onChange={(e) => setMachine(e.target.value)} />
                    <button type="submit" aria-label="Save the Mac's sessions at once">
                      Save
                    </button>
                  </span>
                )}
              </Field>
            </form>
            <form
              onSubmit={(e) => {
                e.preventDefault();
                // Empty is the default, as the placeholder says: the server takes 0 for it.
                const n = machineImplementers.trim() === "" ? 0 : Number(machineImplementers);
                void act(() => setMachineSessions({ implementersAtOnce: n }), "Saved.");
              }}
            >
              <Field label="The Mac's implementers at once" hint={IMPLEMENTERS_HINT}>
                {(id) => (
                  <span className="inline">
                    <input id={id} type="number" min={1} max={10} placeholder={String(DEFAULT_IMPLEMENTERS)} value={machineImplementers}
                      onChange={(e) => setMachineImplementers(e.target.value)} />
                    <button type="submit" aria-label="Save the Mac's implementers at once">
                      Save
                    </button>
                  </span>
                )}
              </Field>
            </form>
          </div>
          <AddWorker aliases={view.aliases} onAdd={(alias, n) => act(() => addWorker(alias, n), `Added ${alias}.`)} />
          {view.cloud && (
            <AddCloudWorker cloud={view.cloud} onAdd={(name) => act(() => addCloudWorker(name), `Adding ${name}.`)} />
          )}
        </>
      )}
    </section>
  );
}

const CLOUD_POLL_MS = 1000; // how often a cloud worker being made or checked is looked at again
const CLOUD_REFRESH_MS = 30_000; // how often cloud workers' usage and availability are read again

// AddCloudWorker is Add cloud worker, on the Mac's console while it is signed in to Code Factory Cloud: a worker
// Code Factory Cloud runs, named here, with no machine, SSH key or ~/.ssh/config entry to set up. Without cloud
// workers on the account, it says so instead.
function AddCloudWorker({ cloud, onAdd }: { cloud: CloudWorkers; onAdd: (name: string) => Promise<void> }) {
  const [name, setName] = useState("");
  if (cloud.error) return <p role="note">Code Factory Cloud didn't answer about cloud workers: {cloud.error}</p>;
  if (!cloud.included) {
    return (
      <p>
        Your Code Factory Cloud account doesn't include cloud workers: see <SettingsTabLink tab="cloud">the Cloud tab</SettingsTabLink>.
      </p>
    );
  }
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    await onAdd(name.trim());
    setName("");
  };
  return (
    <form aria-label="Add cloud worker" onSubmit={submit}>
      <p>
        A cloud worker is one Code Factory Cloud runs for you, billed by use: no machine, SSH key or ~/.ssh/config entry
        to set up. Your account includes up to {cloud.limit}.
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

// cloudStateText is a cloud worker's card while it is made and checked.
function cloudStateText(w: Worker): string {
  switch (w.state) {
    case "creating":
      return "Creating: Code Factory Cloud is making it…";
    case "checking":
      return "Checking…";
    case "failed":
      return `Failed: ${w.error ?? "Code Factory Cloud couldn't make it"}`;
  }
  return "";
}

// Implementers at once, 5 unless set, and the hint under each machine's field saying what it caps.
const DEFAULT_IMPLEMENTERS = 5;
const IMPLEMENTERS_HINT = "Implementers at once: how many implementer subagents a job on the machine runs together, 1 to 10.";
// The hint under a worker's sessions at once.
const SESSIONS_HINT = "Sessions at once: how many jobs' sessions the worker runs together.";

function WorkerRow({
  worker,
  readOnly,
  act,
  reload,
}: {
  worker: Worker;
  readOnly: boolean;
  act: (what: () => Promise<unknown>, done: string) => Promise<void>;
  reload: () => Promise<unknown>;
}) {
  const [sessions, setSessions] = useState(String(worker.sessionsAtOnce));
  const implementersNow = worker.implementersAtOnce;
  const [implementers, setImplementers] = useState(String(implementersNow));
  const [testing, setTesting] = useState(false);
  const id = useId();
  const implementersId = useId();
  const test = async () => {
    setTesting(true);
    await act(() => checkWorker(worker.alias), `Checked ${worker.alias}.`);
    setTesting(false);
  };
  return (
    <li aria-label={worker.alias} className="worker">
      <div className="worker-header">
        <span className="worker-alias">{worker.alias}</span>
        {worker.cloud && <span className="worker-cloud"> · Cloud worker</span>}
        {readOnly ? (
          <span>
            {" "}
            · {worker.sessionsAtOnce} sessions at once, {implementersNow}{" "}
            implementers at once
          </span>
        ) : null}
      </div>
      {worker.state ? (
        <span className={`worker-readiness worker-${worker.state}`} role="status">
          {cloudStateText(worker)}
        </span>
      ) : (
        <ReadinessLine
          r={worker.readiness}
          alias={worker.alias}
          onSignedIn={reload}
        />
      )}
      {worker.unavailable && (
        <span className="worker-unavailable" role="note">
          Takes no jobs: {worker.unavailable}
        </span>
      )}
      {worker.usageCents !== undefined && (
        <span className="worker-usage">{dollars(worker.usageCents)} this month</span>
      )}
      {worker.jobs.length > 0 && (
        <span className="worker-jobs">Jobs: {worker.jobs.join(", ")}</span>
      )}
      {!readOnly && (
        <div
          role="group"
          aria-label={`Controls for ${worker.alias}`}
          className="worker-controls"
        >
          {/* Each field with its own hint under it. */}
          <span className="worker-field">
            <span className="inline">
              <label htmlFor={id} className="visually-hidden">
                Sessions at once for {worker.alias}
              </label>
              <input
                id={id}
                type="number"
                min={1}
                value={sessions}
                aria-describedby={`${id}-hint`}
                onChange={(e) => setSessions(e.target.value)}
              />
              <span aria-hidden="true">sessions at once</span>
            </span>
            <span id={`${id}-hint`} className="field-hint">
              {SESSIONS_HINT}
            </span>
          </span>
          <span className="worker-field">
            <span className="inline">
              <label htmlFor={implementersId} className="visually-hidden">
                Implementers at once for {worker.alias}
              </label>
              <input
                id={implementersId}
                type="number"
                min={1}
                max={10}
                value={implementers}
                aria-describedby={`${implementersId}-hint`}
                onChange={(e) => setImplementers(e.target.value)}
              />
              <span aria-hidden="true">implementers at once</span>
            </span>
            <span id={`${implementersId}-hint`} className="field-hint">
              {IMPLEMENTERS_HINT}
            </span>
          </span>
          <button
            type="button"
            onClick={() =>
              void act(
                () =>
                  editWorker(
                    worker.alias,
                    Number(sessions) || 0,
                    Number(implementers) || 0,
                  ),
                "Saved.",
              )
            }
          >
            Save
          </button>
          <button type="button" disabled={testing} onClick={() => void test()}>
            {testing ? "Testing…" : "Test"}
          </button>
          <button
            type="button"
            className="danger"
            onClick={() =>
              void act(
                () => removeWorker(worker.alias),
                `Removed ${worker.alias}.`,
              )
            }
          >
            Remove
          </button>
        </div>
      )}
    </li>
  );
}

// AddWorker picks an alias (offered from ~/.ssh/config), checks it, which suggests sessions at once from its CPUs,
// and adds it; the check runs again on add.
function AddWorker({
  aliases,
  onAdd,
}: {
  aliases: string[];
  onAdd: (alias: string, sessions: number) => Promise<void>;
}) {
  const [alias, setAlias] = useState("");
  const [sessions, setSessions] = useState("");
  const [found, setFound] = useState<Readiness | null>(null);
  const [checking, setChecking] = useState(false);
  const [problem, setProblem] = useState("");
  const listId = useId();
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
    await onAdd(alias.trim(), Number(sessions) || 1);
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
            <button
              type="button"
              disabled={!alias.trim() || checking}
              onClick={() => void check()}
            >
              {checking ? "Checking…" : "Check"}
            </button>
          </span>
        )}
      </Field>
      {found && (
        <div className="worker-found">
          <ReadinessLine r={found} alias={alias.trim()} />
        </div>
      )}
      {problem && <p role="alert">{problem}</p>}
      <Field label="Sessions at once">
        {(id) => (
          <input
            id={id}
            type="number"
            min={1}
            value={sessions}
            placeholder="1"
            onChange={(e) => setSessions(e.target.value)}
          />
        )}
      </Field>
      <Actions>
        <button type="submit" disabled={!alias.trim()}>
          Add worker
        </button>
      </Actions>
    </form>
  );
}
