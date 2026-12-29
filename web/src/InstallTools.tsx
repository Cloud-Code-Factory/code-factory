import { type ReactNode, useEffect, useId, useRef, useState } from "react";
import { cancelInstall, getInstall, type Install, type InstallCommand, type InstallPlan, type Problem, startInstall } from "./api";
import { useFollow } from "./follow";
import { PendingButton } from "./Pending";
import { and, toolName } from "./WorkerProblems";

// installing is whether an install, or a change to a wall display, still runs.
export const installing = (i: Install) => i.phase === "starting" || i.phase === "running" || i.phase === "checking";

// failedStill says whether install failed at something plan still has, to run or by hand, under whatever command: once a check
// found that there, its failure says nothing.
function failedStill(install: Install | null, plan?: InstallPlan): boolean {
  if (install?.phase !== "failed" || !plan) return false;
  const at = install.runs.find((r) => r.state !== "done");
  return !at || plan.commands.some((c) => c.tools.some((t) => at.tools.includes(t)));
}

// NotFound is a tool whose commands all ran well in the last install and that the check after it still found missing, or, for
// Go, older than the repos ask for: which it found.
interface NotFound {
  tool: string;
  found?: string;
}

// notFound are those tools, by what the last check found, problems. One the check right after the install did find went
// missing since, for which its commands aren't to blame. A tool is left out too once the operator gave another command for it
// than the one that ran, or took theirs away, so that it is theirs to install.
function notFound(install: Install | null, problems: Problem[], plan?: InstallPlan): NotFound[] {
  if (!install || (install.phase !== "done" && install.phase !== "failed")) return [];
  const missing = new Map<string, NotFound>();
  for (const p of problems) {
    if (p.kind === "tool" || p.kind === "repo-tools") for (const tool of p.tools ?? []) missing.set(tool, { tool });
    if (p.kind === "node" && !p.found && !p.broken) missing.set("node", { tool: "node" });
    if (p.kind === "repo-go") missing.set("go", { tool: "go", found: p.found });
  }
  return [...missing.values()].filter(({ tool }) => {
    const runs = install.runs.filter((r) => r.tools.includes(tool));
    const now = plan?.commands.filter((c) => c.tools.includes(tool)) ?? [];
    const own = now.find((c) => c.own);
    const changed = own ? !runs.some((r) => r.command === own.command) : now.length > 0 && now.every((c) => c.byOperator);
    return runs.length > 0 && runs.every((r) => r.state === "done") && !!install.missing?.includes(tool) && !changed;
  });
}

const RUN_WORDS = { waiting: "Waiting", running: "Running", done: "Done", failed: "Failed" };
const RUN_TONES = { waiting: "idle", running: "idle", done: "ok", failed: "attention" };

// InstallTools is the tools step's Install: it shows the plan's commands, runs them on a second click, and shows each
// one's output as it comes, with Cancel. Only the plan's ID goes to the server, which refuses one the machine changed
// under. An install under way, or one that failed, is taken on again when Settings opens again; one that failed shows until
// what it failed at is there (failedStill), and one that ran well says which tools weren't there after it all the same
// (notFound), by problems, the step's. reload reads the workers again once it ended: what is still missing is then
// planned anew. docker: plan is the one with Docker, which the operator chose; choice is where they do, above the button,
// and onStarted takes it back, as it is for one install.
export function InstallTools({
  worker,
  plan,
  problems = [],
  docker = false,
  choice,
  onStarted,
  reload,
}: {
  worker: string;
  plan?: InstallPlan;
  problems?: Problem[];
  docker?: boolean;
  choice?: ReactNode;
  onStarted?: () => void;
  reload: () => Promise<unknown>;
}) {
  const { state: install, running, ending, problem, act, setProblem } = useFollow<Install>(worker, {
    read: () => getInstall(worker),
    running: installing,
    takesOn: (i) => installing(i) || i.phase === "failed" || i.phase === "done",
    onEnd: () => reload(), // the step's new state comes with the install's end
  });
  const [shown, setShown] = useState<{ id: string; docker: boolean } | null>(null); // the plan whose commands were asked for
  const id = useId();

  const run = async (planID: string) => {
    if (await act(() => startInstall(worker, planID, docker))) {
      setShown(null);
      onStarted?.();
    } else {
      await reload().catch(() => {}); // the plan for the machine as it is now
    }
  };

  if (install && running) {
    return (
      <div className="install">
        <p role="status">{install.phase === "checking" ? `Checking ${worker} again…` : `Installing on ${worker}…`}</p>
        <Runs install={install} />
        {install.phase !== "checking" && (
          <PendingButton busyLabel="Canceling…" disabled={ending} onClick={() => act(() => cancelInstall(worker))}>
            Cancel the install
          </PendingButton>
        )}
        {problem && <p role="alert">{problem}</p>}
      </div>
    );
  }
  const failed = failedStill(install, plan);
  const lacking = notFound(install, problems, plan);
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
      {lacking.map(({ tool, found }) => (
        <p key={tool} role="alert">
          {found
            ? `The commands for ${toolName(tool)} ran without failing, but the ${toolName(tool)} that Code Factory finds on ${worker} is still ${found}: an older one may come first on the PATH it uses there.`
            : `The commands for ${toolName(tool)} ran without failing, but ${toolName(tool)} isn't on the PATH that Code Factory uses on ${worker}. Have it installed in ~/.local/bin or linked from there, for one.`}
        </p>
      ))}
      {plan?.needsCurl && <p>Some of what's missing is downloaded with curl, which isn't there: install it, then press Check again.</p>}
      {choice}
      {planID && (
        <>
          {asked && !open && !problem && <p role="status">What {worker} needs has changed: look at the commands again.</p>}
          <button type="button" aria-expanded={open} aria-controls={id} onClick={() => (setProblem(null), setShown(open ? null : { id: planID, docker }))}>
            {failed || lacking.length > 0 ? "Install again" : "Install"} <span aria-hidden="true">{open ? "▾" : "▸"}</span>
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

// ownText says that a command is the operator's own, for which tools and from which repos' settings.
export const ownText = (c: InstallCommand) => `Your own command for ${and(c.tools.map(toolName))}, from the settings of ${and(c.own ?? [])}`;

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
        {commands.map((c, i) => (
          <li key={i}>
            {c.sudo && <span className="worker-warning">sudo</span>} <code className="worker-command">{c.command}</code>
            {c.own && <p className="machine-text">{ownText(c)}</p>}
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
      {install.runs.map((r, i) => (
        <li key={i}>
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
