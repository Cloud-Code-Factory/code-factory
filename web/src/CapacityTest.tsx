import { type ReactNode, useEffect, useRef, useState } from "react";
import {
  cancelCapacityTest,
  type CapacityTest as Test,
  dismissCapacityTest,
  getCapacityTest,
  type MacSuggestion,
  type Numbers,
  startCapacityTest,
  type Worker,
} from "./api";
import { Output } from "./InstallTools";
import { errorMessage, PendingButton } from "./Pending";
import { formatBytes } from "./Resources";
import { followPoll } from "./follow";

// testable is whether a worker's capacity can be tested: not a cloud worker's or a Fly Sprite's, which are billed by use.
export const testable = (w: Worker) => !w.cloud && !w.readiness?.sprite;

const live = (t: Test | null) => !!t && t.phase !== "" && t.phase !== "done";

export const numbersText = ({ sessions, implementers }: Numbers) =>
  `${sessions} ${sessions === 1 ? "session" : "sessions"}, ${implementers} ${implementers === 1 ? "implementer" : "implementers"}`;

const THE_MAC = "the Mac";

// sentence is the machine's name at the start of a sentence: a worker's alias stays as it is.
const sentence = (machine: string) => (machine === THE_MAC ? "The Mac" : machine);

const copiesText = (n: number) => (n === 1 ? "1 copy" : `${n} copies`);

const secondsText = (s: number) => {
  const all = Math.round(s);
  return s < 10 ? `${s.toFixed(1)} s` : all < 60 ? `${all} s` : `${Math.floor(all / 60)} min ${all % 60} s`;
};

// phaseText is what a running test is doing.
function phaseText(t: Test, machine: string): string {
  switch (t.phase) {
    case "starting":
      return `Checking ${machine}…`;
    case "ending":
      return `Removing the test's files from ${machine}…`;
  }
  return `Running ${copiesText(t.rounds.at(-1)?.copies ?? 1)} at once…`;
}

// killed is the exit code of a copy ended by a kill, as a machine out of memory does.
const killed = 137;

// keepsUpWith is the most copies that passed at once.
const keepsUpWith = (t: Test) => t.rounds.findLast((r) => r.passed)?.copies ?? 0;

const keepsUpText = (copies: number, machine: string) =>
  copies === 1 ? `${sentence(machine)} keeps up with 1 copy, as busy as one implementer.` : `${sentence(machine)} keeps up with ${copies} copies at once, each as busy as one implementer.`;

// stopText is why a test ended. Only a stop for memory blames memory; a copy that was killed may have been for it.
function stopText(t: Test, machine: string): string {
  const copies = t.rounds.at(-1)?.copies ?? 1;
  const passed = keepsUpWith(t);
  switch (t.stopped) {
    case "most":
      return `All ${copiesText(copies)} passed, the most a test tries.`;
    case "memory":
      if (t.notStarted === 1) return `${sentence(machine)} has too little memory available for even one copy beside a session, so nothing is suggested.`;
      return t.notStarted
        ? `It stopped before ${copiesText(t.notStarted)}: they wouldn't have fit in the memory available beside the sessions.`
        : `It stopped at ${copiesText(copies)}: too little memory was left available.`;
    case "pressure":
      return `It stopped ${t.notStarted ? "before" : "at"} ${copiesText(t.notStarted || copies)}: ${machine} came under memory pressure.`;
    case "slow":
      return `It stopped at ${copiesText(copies)}: they took over 1.5 times as long as one alone.`;
    case "failed":
      if (t.exitCode === killed) {
        const maybe = `${sentence(machine)} may have run out of memory faster than the test could see, or something else ended it.`;
        return passed === 0
          ? `Even one copy was killed, with exit code ${killed}, so nothing is suggested. ${maybe}`
          : `A copy was killed, with exit code ${killed}, at ${copiesText(copies)} at once. ${maybe}`;
      }
      return passed === 0
        ? `The test's own workload failed on ${machine}${t.exitCode ? `, with exit code ${t.exitCode}` : ""}, so nothing is suggested. Its output says why.`
        : `It stopped at ${copiesText(copies)}: one of them failed. Its output says why.`;
    case "time":
      return `It ended at its time limit of 10 minutes${passed > 0 ? `, so ${machine} may manage more` : ""}.`;
    case "canceled":
      return "The test was canceled.";
  }
  return `The test couldn't go on: ${t.error ?? "no reason was given"}`;
}

// CapacityTest is Test capacity: one click runs copies of Code Factory's own workload on the worker, or on the Mac with no
// worker, more each time, and
// suggests the two numbers from the most it kept up with. The operator uses them, sets others in the
// fields beside it, or ignores them: nothing is saved without a click. save saves the two numbers. A test under way, or the
// last one, shows again when Settings opens again. Nothing on a cloud worker or a Fly Sprite, which are billed by use, and which the server refuses too.
export function CapacityTest({ worker, save }: { worker?: Worker; save: (n: Numbers) => Promise<boolean> }) {
  const alias = worker?.alias ?? "";
  const machine = alias || THE_MAC;
  const offered = !worker || testable(worker);
  const [test, setTest] = useState<Test | null>(null);
  const [problem, setProblem] = useState<string | null>(null);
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
    }, followPoll.ms);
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
  const start = () => attempt(async () => setTest(await startCapacityTest(alias)));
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
      <section aria-label={`Capacity test on ${machine}`} className="capacity-test">
        <p role="status">{phaseText(test!, machine)}</p>
        <Rounds test={test!} />
        <p className="machine-text">
          {worker ? `${alias} takes no jobs until it ends.` : "The Mac may be slow, and no job or terminal starts on it until this ends. Jobs on workers carry on."}
        </p>
        {test!.phase !== "ending" && (
          <PendingButton busyLabel="Canceling…" onClick={cancel}>
            Cancel the test
          </PendingButton>
        )}
        {problem && <p role="alert">{problem}</p>}
      </section>
    );
  }
  const { suggested } = test ?? {};
  return (
    <section aria-label={`Capacity test on ${machine}`} className="capacity-test">
      {test && (
        <>
          <p role="status">
            {suggested && `${keepsUpText(keepsUpWith(test), machine)} `}
            {stopText(test, machine)}
          </p>
          <Rounds test={test} />
          {test.stopped === "failed" && <Output text={test.output || "It printed nothing."} />}
          {test.left && (
            <p className="machine-text">
              The test's folder is still on {machine}, at <code>{test.left}</code>: Code Factory tries to
              remove it once it reaches the machine, and each time it starts. If it stays, delete it there yourself.
            </p>
          )}
          {!worker && test.rounds.length > 0 && (
            <p className="machine-text">It was measured with the apps you had open at the time: closing some may change the result.</p>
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
      <p className="machine-text">
        Optional. It runs a workload of Code Factory's own on {machine}, as busy as one implementer, then more copies of it at once until the machine
        can't keep up. It takes 10 minutes at most and uses no Claude usage.{" "}
        {worker ? (
          `${alias} must have no jobs, and takes none until it ends.`
        ) : (
          <>
            <strong>The Mac will be slow for a few minutes.</strong> It must have no jobs or open terminals, and none starts on it until the test ends;
            jobs on workers carry on.
          </>
        )}
      </p>
      <PendingButton ref={button} busyLabel={`Checking ${machine}…`} onClick={start}>
        {test ? "Test again" : "Test capacity"}
      </PendingButton>
      {problem && <p role="alert">{problem}</p>}
    </section>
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

// MacSuggested is what the Mac's CPUs and memory suggest for it, saved only on a click; nothing when they couldn't be read.
export function MacSuggested({ mac, saved, save }: { mac: MacSuggestion; saved: Numbers; save: (n: Numbers) => Promise<boolean> }) {
  const n = mac.suggested;
  if (!n) return null;
  return (
    <Suggested suggested={n} saved={saved} save={save}>
      Suggested from its {mac.suggestedFrom}, half of the memory left for your apps: {numbersText(n)} at once.
    </Suggested>
  );
}

// Suggested is what a machine's CPUs and memory suggest for it, said by children, with a button that saves it unless it
// is what the machine has. No save, as on a remote device, is no button.
export function Suggested({
  suggested: n,
  saved,
  save,
  children,
}: {
  suggested: Numbers;
  saved: Numbers;
  save?: (n: Numbers) => Promise<boolean>;
  children: ReactNode;
}) {
  const inUse = n.sessions === saved.sessions && n.implementers === saved.implementers;
  return (
    <div className="mac-suggested">
      <p>
        {children}
        {inUse && " These are its numbers now."}
      </p>
      {!inUse && save && (
        <PendingButton busyLabel="Saving…" onClick={() => save(n)}>
          Use the suggested numbers
        </PendingButton>
      )}
    </div>
  );
}
