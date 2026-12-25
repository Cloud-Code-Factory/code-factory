import { type FormEvent, useEffect, useId, useRef, useState } from "react";
import {
  cancelCapacityTest,
  type CapacityTest as Test,
  dismissCapacityTest,
  getCapacityTest,
  type Numbers,
  startCapacityTest,
  type Worker,
  type WorkerRepo,
} from "./api";
import { Output } from "./InstallTools";
import { errorMessage, PendingButton, usePending } from "./Pending";
import { formatBytes } from "./Resources";
import { loginPoll } from "./SignIn";

const live = (t: Test | null) => !!t && t.phase !== "" && t.phase !== "done";

export const numbersText = ({ sessions, implementers }: Numbers) =>
  `${sessions} ${sessions === 1 ? "session" : "sessions"}, ${implementers} ${implementers === 1 ? "implementer" : "implementers"}`;

const copiesText = (n: number) => (n === 1 ? "1 copy" : `${n} copies`);

const secondsText = (s: number) => {
  const all = Math.round(s);
  return s < 10 ? `${s.toFixed(1)} s` : all < 60 ? `${all} s` : `${Math.floor(all / 60)} min ${all % 60} s`;
};

// phaseText is what a running test is doing.
function phaseText(t: Test, worker: string): string {
  switch (t.phase) {
    case "starting":
      return `Checking ${worker}…`;
    case "cloning":
      return `Cloning ${t.repo} on ${worker}…`;
    case "warming":
      return "Running the command once first, which isn't counted…";
    case "ending":
      return `Removing the test's clones from ${worker}…`;
  }
  return `Running ${copiesText(t.rounds.at(-1)?.copies ?? 1)} at once…`;
}

// killed is the exit code of a command ended by a kill, as a machine out of memory does.
const killed = 137;

// stopText is why a test ended. Only a stop for memory blames memory; a copy that was killed may have been for it.
function stopText(t: Test, worker: string): string {
  const copies = t.rounds.at(-1)?.copies ?? 1;
  const passed = t.rounds.filter((r) => r.passed).length;
  switch (t.stopped) {
    case "most":
      return `All ${copiesText(copies)} passed, the most a test tries.`;
    case "memory":
      return t.rounds.length === 0
        ? `${worker} has too little memory available for even one copy beside a session.`
        : `It stopped at ${copiesText(copies)}: too little memory was left available.`;
    case "pressure":
      return `It stopped at ${copiesText(copies)}: ${worker} came under memory pressure.`;
    case "slow":
      return `It stopped at ${copiesText(copies)}: they took over twice as long as one alone.`;
    case "failed":
      if (t.exitCode === killed) {
        const maybe = `${worker} may have run out of memory faster than the test could see, or something else ended it.`;
        return passed === 0
          ? `The command was killed on its own on ${worker}, with exit code ${killed}, so nothing is suggested. ${maybe}`
          : `A copy was killed, with exit code ${killed}, at ${copiesText(copies)} at once. ${maybe}`;
      }
      return passed === 0
        ? `The command fails on its own on ${worker}${t.exitCode ? `, with exit code ${t.exitCode}` : ""}, so nothing is suggested.`
        : `The command failed only with ${copiesText(copies)} at once, and passed with ${copiesText(passed)}. Copies may share something, such as a port or a file outside the clone.`;
    case "time":
      return "It ended at its time limit of 30 minutes.";
    case "canceled":
      return "The test was canceled.";
  }
  return `The test couldn't go on: ${t.error ?? "no reason was given"}`;
}

// CapacityTest is Test capacity: it runs copies of a repo's own command on the worker, more each time, and suggests the two
// numbers from the most it kept up with. The operator uses them, sets others in the fields beside it, or ignores them:
// nothing is saved without a click. save saves the two numbers. A test under way, or the last one, shows again when Settings
// opens again. Nothing on a cloud worker or a Fly Sprite, which are billed by use, and which the server refuses too.
export function CapacityTest({ worker, repos, save }: { worker: Worker; repos: WorkerRepo[]; save: (n: Numbers) => Promise<boolean> }) {
  const { alias } = worker;
  const offered = !worker.cloud && !worker.readiness?.sprite;
  const [test, setTest] = useState<Test | null>(null);
  const [open, setOpen] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const id = useId();
  const button = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    if (!offered) return;
    let stop = false;
    getCapacityTest(alias).then(
      (t) => !stop && t.phase !== "" && setTest((cur) => cur ?? t),
      () => {}, // Start still starts or rejoins one
    );
    return () => {
      stop = true;
    };
  }, [alias, offered]);

  const polled = live(test);
  useEffect(() => {
    if (!polled) return;
    let stop = false;
    const tick = window.setInterval(() => {
      getCapacityTest(alias).then(
        (t) => {
          if (stop) return;
          setProblem(null);
          setTest(t.phase === "" ? null : t);
        },
        (err: unknown) => !stop && setProblem(errorMessage(err)),
      );
    }, loginPoll.ms);
    return () => {
      stop = true;
      window.clearInterval(tick);
    };
  }, [polled, alias]);

  if (!offered) return null;
  const attempt = async (f: () => Promise<void>) => {
    setProblem(null);
    try {
      await f();
    } catch (err: unknown) {
      setProblem(errorMessage(err));
    }
  };
  const start = (repo: string, command: string) =>
    attempt(async () => {
      setTest(await startCapacityTest(alias, repo, command));
      setOpen(false);
    });
  const cancel = () => attempt(async () => setTest(await cancelCapacityTest(alias)));
  // The buttons go with the test: the focus moves to the one that stays.
  const dismiss = () =>
    attempt(async () => {
      await dismissCapacityTest(alias);
      button.current?.focus();
      setTest(null);
    });
  const use = async (n: Numbers) => {
    if (await save(n)) await dismiss();
  };
  if (live(test)) {
    return (
      <section aria-label={`Capacity test on ${alias}`} className="capacity-test">
        <p role="status">{phaseText(test!, alias)}</p>
        <Rounds test={test!} />
        <p className="machine-text">{alias} takes no jobs until it ends.</p>
        {test!.phase !== "ending" && (
          <PendingButton busyLabel="Canceling…" onClick={cancel}>
            Cancel the test
          </PendingButton>
        )}
        {problem && <p role="alert">{problem}</p>}
      </section>
    );
  }
  const signedOut = worker.setup.some((s) => s.step === "github" && s.state === "needs-you");
  const allowed = repos.filter((r) => r.whereJobsRun !== "mac");
  const { suggested } = test ?? {};
  return (
    <section aria-label={`Capacity test on ${alias}`} className="capacity-test">
      {test && (
        <>
          <p role="status">{stopText(test, alias)}</p>
          <Rounds test={test} />
          {test.stopped === "failed" && <Output text={test.output || "It printed nothing."} />}
          {test.left && (
            <p className="machine-text">
              The test's folder is still on {alias}, at <code>{test.left}</code>: Code Factory tries to
              remove it once it reaches the machine, and each time it starts. If it stays, delete it there yourself.
            </p>
          )}
          {suggested && <p>The test suggests {numbersText(suggested)} at once. To use other numbers, change them in the fields here.</p>}
          <div className="capacity-actions">
            {suggested && (
              <PendingButton busyLabel="Saving…" onClick={() => use(suggested)}>
                Use these numbers
              </PendingButton>
            )}
            <PendingButton busyLabel="Closing…" onClick={dismiss}>
              {suggested ? "Ignore" : "Close"}
            </PendingButton>
          </div>
        </>
      )}
      <button ref={button} type="button" aria-expanded={open} aria-controls={id} onClick={() => (setProblem(null), setOpen(!open))}>
        {test ? "Test again" : "Test capacity"} <span aria-hidden="true">{open ? "▾" : "▸"}</span>
      </button>
      <div id={id} hidden={!open}>
        {open &&
          (allowed.length === 0 ? (
            <p>No repo's jobs may run on workers yet: a test needs one that may.</p>
          ) : signedOut ? (
            <p>The test clones a repo with gh, which isn't signed in to GitHub there yet: do that first, in the GitHub step.</p>
          ) : (
            <Ask alias={alias} repos={allowed.map((r) => r.name)} last={test} onStart={start} />
          ))}
      </div>
      {problem && <p role="alert">{problem}</p>}
    </section>
  );
}

// Ask is what a test needs: a repo and its build or test command, and what running it does.
function Ask({ alias, repos, last, onStart }: { alias: string; repos: string[]; last: Test | null; onStart: (repo: string, command: string) => Promise<void> }) {
  const [repo, setRepo] = useState(last?.repo && repos.includes(last.repo) ? last.repo : repos[0]!);
  const [command, setCommand] = useState(last?.command ?? "");
  const [starting, run] = usePending();
  const id = useId();
  const submit = (e: FormEvent) => {
    e.preventDefault();
    void run(() => onStart(repo, command));
  };
  return (
    <form aria-label={`Test the capacity of ${alias}`} className="capacity-form" onSubmit={submit}>
      <p>
        Optional. It runs your command in clones of the repo on {alias}, one copy, then two, up to 10, until the machine can't keep up. It uses no Claude usage and takes
        30 minutes at most. {alias} must have no jobs, and takes none until it ends. The clones are removed afterwards.
      </p>
      <label htmlFor={`${id}repo`}>Repo</label>
      <select id={`${id}repo`} value={repo} onChange={(e) => setRepo(e.target.value)}>
        {repos.map((r) => (
          <option key={r}>{r}</option>
        ))}
      </select>
      <label htmlFor={`${id}command`}>Build or test command</label>
      <input
        id={`${id}command`}
        required
        maxLength={4096}
        placeholder="make test"
        autoComplete="off"
        autoCapitalize="off"
        spellCheck={false}
        value={command}
        onChange={(e) => setCommand(e.target.value)}
      />
      <PendingButton type="submit" pending={starting} busyLabel={`Checking ${alias}…`}>
        Start the test
      </PendingButton>
    </form>
  );
}

// Rounds are the numbers of copies a test ran, each with how long it took and the memory in use meanwhile.
function Rounds({ test }: { test: Test }) {
  if (test.rounds.length === 0) return null;
  const result = (i: number) => (test.rounds[i]!.passed ? "Passed" : live(test) && test.phase === "running" ? "Running" : "Stopped");
  return (
    <table className="capacity-rounds">
      <thead>
        <tr>
          <th scope="col">Copies at once</th>
          <th scope="col">Time</th>
          <th scope="col">Memory in use</th>
          <th scope="col">Result</th>
        </tr>
      </thead>
      <tbody>
        {test.rounds.map((r, i) => (
          <tr key={r.copies}>
            <th scope="row">{r.copies}</th>
            <td>{secondsText(r.seconds)}</td>
            <td>{r.memoryTotal ? `${formatBytes(r.memoryUsed ?? 0)} of ${formatBytes(r.memoryTotal)}` : "–"}</td>
            <td>{result(i)}</td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}
