import { type ReactNode, useEffect, useId, useRef, useState } from "react";
import { cancelInstall, getInstall, type Install, type InstallCommand, type InstallPlan, startInstall } from "./api";
import { errorMessage, PendingButton } from "./Pending";
import { followPoll } from "./follow";
import { and } from "./WorkerProblems";

const live = (i: Install | null) => i?.phase === "starting" || i?.phase === "running" || i?.phase === "checking";

// failedStill says whether install failed at something plan still has, to run or by hand, under whatever command: once a check
// found that there, its failure says nothing.
function failedStill(install: Install | null, plan?: InstallPlan): boolean {
  if (install?.phase !== "failed" || !plan) return false;
  const at = install.runs.find((r) => r.state !== "done");
  return !at || plan.commands.some((c) => c.tools.some((t) => at.tools.includes(t)));
}

const RUN_WORDS = { waiting: "Waiting", running: "Running", done: "Done", failed: "Failed" };
const RUN_TONES = { waiting: "idle", running: "idle", done: "ok", failed: "attention" };

// InstallTools is the tools step's Install: it shows the plan's commands, runs them on a second click, and shows each
// one's output as it comes, with Cancel. Only the plan's ID goes to the server, which refuses one the machine changed
// under. An install under way, or one that failed, is taken on again when Settings opens again; one that failed shows until
// what it failed at is there (failedStill). reload reads the workers again once it ended: what is still missing is then
// planned anew. docker: plan is the one with Docker, which the operator chose; choice is where they do, above the button,
// and onStarted takes it back, as it is for one install.
export function InstallTools({
  worker,
  plan,
  docker = false,
  choice,
  onStarted,
  reload,
}: {
  worker: string;
  plan?: InstallPlan;
  docker?: boolean;
  choice?: ReactNode;
  onStarted?: () => void;
  reload: () => Promise<unknown>;
}) {
  const [install, setInstall] = useState<Install | null>(null);
  const [shown, setShown] = useState<{ id: string; docker: boolean } | null>(null); // the plan whose commands were asked for
  const [problem, setProblem] = useState<string | null>(null);
  const id = useId();
  const latest = useRef(reload);
  latest.current = reload;

  useEffect(() => {
    let stop = false;
    getInstall(worker).then(
      (i) => !stop && (live(i) || i.phase === "failed") && setInstall((cur) => cur ?? i),
      () => {}, // Install still starts or rejoins one
    );
    return () => {
      stop = true;
    };
  }, [worker]);

  const polled = live(install);
  useEffect(() => {
    if (!polled) return;
    let stop = false;
    const tick = window.setInterval(() => {
      getInstall(worker).then(
        async (i) => {
          if (stop) return;
          setProblem(null);
          // The step's new state comes with the install's end.
          if (!live(i)) await latest.current().catch(() => {});
          if (!stop) setInstall(i);
        },
        (err: unknown) => !stop && setProblem(errorMessage(err)),
      );
    }, followPoll.ms);
    return () => {
      stop = true;
      window.clearInterval(tick);
    };
  }, [polled, worker]);

  const run = async (planID: string) => {
    setProblem(null);
    try {
      setInstall(await startInstall(worker, planID, docker));
      setShown(null);
      onStarted?.();
    } catch (err: unknown) {
      setProblem(errorMessage(err));
      await reload().catch(() => {}); // the plan for the machine as it is now
    }
  };
  const cancel = async () => {
    try {
      const i = await cancelInstall(worker);
      if (!live(i)) await reload().catch(() => {});
      setInstall(i);
    } catch (err: unknown) {
      setProblem(errorMessage(err));
    }
  };

  if (live(install)) {
    return (
      <div className="install">
        <p role="status">{install?.phase === "checking" ? `Checking ${worker} again…` : `Installing on ${worker}…`}</p>
        <Runs install={install!} />
        {install?.phase !== "checking" && (
          <PendingButton busyLabel="Canceling…" onClick={cancel}>
            Cancel the install
          </PendingButton>
        )}
        {problem && <p role="alert">{problem}</p>}
      </div>
    );
  }
  const failed = failedStill(install, plan);
  const planID = plan?.id;
  const asked = shown?.docker === docker; // not once the choice changed
  const open = planID !== undefined && asked && shown.id === planID;
  return (
    <div className="install">
      {install && failed && (
        <>
          <p role="alert">{install.error}</p>
          <Runs install={install} />
        </>
      )}
      {plan?.needsCurl && <p>Node, Claude Code and Go are downloaded with curl, which isn't there: install it, then press Check again.</p>}
      {choice}
      {planID && (
        <>
          {asked && !open && !problem && <p role="status">What {worker} needs has changed: look at the commands again.</p>}
          <button type="button" aria-expanded={open} aria-controls={id} onClick={() => (setProblem(null), setShown(open ? null : { id: planID, docker }))}>
            {failed ? "Install again" : "Install"} <span aria-hidden="true">{open ? "▾" : "▸"}</span>
          </button>
          <div id={id} hidden={!open}>
            {open && <Commands worker={worker} root={plan!.root} go={plan!.go} commands={plan!.commands.filter((c) => !c.byOperator)} onRun={() => run(planID)} />}
          </div>
        </>
      )}
      {problem && <p role="alert">{problem}</p>}
    </div>
  );
}

// goText says which version of Go an install installs, and why that one.
function goText({ version, repos = [], unread = [] }: NonNullable<InstallPlan["go"]>): string {
  const none = unread.length > 0 ? `no version could be read in a go.mod of ${and(unread)}` : "";
  if (repos.length === 0) return `Go is version ${version}: ${none}.`;
  return `Go is version ${version}, the highest your repos ask for, in the go.mod of ${and(repos)}${none && `; ${none}`}.`;
}

// Commands are what an install would run, before anything does.
function Commands({ worker, root, go, commands, onRun }: { worker: string; root?: boolean; go?: InstallPlan["go"]; commands: InstallCommand[]; onRun: () => Promise<void> }) {
  return (
    <>
      <p>
        These run on {worker}, one after the other, in a folder of their own there (<code>~/.code-factory/install</code>) that is
        removed afterwards.{" "}
        {root ? "You sign in there as root, so all of them run as root." : commands.some((c) => c.sudo) ? "Those marked sudo run as root." : "None runs as root."}
      </p>
      {go && <p>{goText(go)}</p>}
      <ol aria-label="Commands to run" className="install-runs">
        {commands.map((c) => (
          <li key={c.command}>
            {c.sudo && <span className="worker-warning">sudo</span>} <code className="worker-command">{c.command}</code>
          </li>
        ))}
      </ol>
      <PendingButton busyLabel={`Checking ${worker}…`} onClick={onRun}>
        Run these commands
      </PendingButton>
    </>
  );
}

// Runs are an install's commands, each with its state, and the output of the one that runs or failed.
export function Runs({ install, label = "Install" }: { install: Install; label?: string }) {
  return (
    <ol aria-label={label} className="install-runs">
      {install.runs.map((r) => (
        <li key={r.command}>
          <span className={`machine-state machine-${RUN_TONES[r.state]}`}>{RUN_WORDS[r.state]}</span> <code className="worker-command">{r.command}</code>
          {(r.state === "running" || r.state === "failed") && r.output && <Output text={r.output} />}
        </li>
      ))}
    </ol>
  );
}

// Output is a command's output, kept scrolled to its end as more comes.
export function Output({ text }: { text: string }) {
  const box = useRef<HTMLPreElement>(null);
  useEffect(() => {
    if (box.current) box.current.scrollTop = box.current.scrollHeight;
  }, [text]);
  return (
    <pre ref={box} aria-label="Output" tabIndex={0} className="install-output">
      {text}
    </pre>
  );
}
