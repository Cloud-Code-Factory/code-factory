import { type ReactNode, useEffect, useId, useRef, useState } from "react";
import type { InstallCommand, Numbers, SetupAccount, SetupStep, Worker, WorkerRepo } from "./api";
import { numbersText, Suggested } from "./CapacityTest";
import { CopyButton } from "./CopyButton";
import { InstallTools, ownText } from "./InstallTools";
import { MachinePanel, platformText, stepName } from "./MachineRow";
import { PendingButton, usePending } from "./Pending";
import { formatBytes } from "./Resources";
import { takesOwnInstall } from "./ToolInstalls";
import { type WhereJobsRun, WhereJobsRunOptions } from "./WhereJobsRun";
import { statusText } from "./WorkerReadiness";
import { accountName, and, Fix, problemText, toolName, WorkerProblems } from "./WorkerProblems";

export type StepName = SetupStep["step"];

const STATE_WORDS: Record<SetupStep["state"], string> = { done: "Done", "needs-you": "Needs you", waiting: "Waiting" };
const STATE_TONES: Record<SetupStep["state"], string> = { done: "ok", "needs-you": "attention", waiting: "idle" };

const nextStep = (steps: SetupStep[]) => steps.find((s) => s.state === "needs-you")?.step;

// SetupChecklist is a worker's setup: its steps in order, each with its state, which the server decides, and what it needs
// inside. The step that needs the operator first is open, and so is the next one once that is done; a step stays open
// until it is closed. start is the step it was opened at, for a worker to repair. While the worker is being set up,
// Finish ends the setup once it is ready. A remote device sees the states and changes nothing.
export function SetupChecklist({
  worker,
  repos,
  start,
  readOnly,
  numbers,
  saveNumbers,
  reload,
  setWhereJobsRun,
  onFinish,
}: {
  worker: Worker;
  repos: WorkerRepo[];
  start?: StepName;
  readOnly: boolean;
  numbers: ReactNode; // its two numbers and Test capacity, for the Capacity step
  saveNumbers: (n: Numbers) => Promise<boolean>;
  reload: () => Promise<unknown>;
  setWhereJobsRun: (repo: string, where: WhereJobsRun) => Promise<unknown>;
  onFinish: () => Promise<boolean>;
}) {
  const { alias, setup } = worker;
  const next = nextStep(setup);
  const [open, setOpen] = useState<StepName[]>(() => [start ?? next].filter((s) => s !== undefined));
  const last = useRef(next);
  useEffect(() => {
    if (next === last.current) return;
    last.current = next;
    if (next) setOpen((o) => (o.includes(next) ? o : [...o, next]));
  }, [next]);
  const body = (step: SetupStep) => {
    switch (step.step) {
      case "connect":
        return <Connect worker={worker} step={step} />;
      case "repos":
        return <Repos repos={repos} readOnly={readOnly} setWhereJobsRun={setWhereJobsRun} />;
      case "tools":
        return <Tools worker={worker} step={step} readOnly={readOnly} reload={reload} />;
      case "github":
        return <GitHub worker={worker} step={step} readOnly={readOnly} reload={reload} />;
      case "accounts":
        return <Accounts worker={worker} step={step} readOnly={readOnly} reload={reload} />;
      case "capacity":
        return <Capacity worker={worker} step={step} numbers={numbers} save={readOnly ? undefined : saveNumbers} />;
    }
  };
  return (
    <>
      <ol aria-label={`Setup of ${alias}`} className="setup-steps">
        {setup.map((step) => (
          <Step
            key={step.step}
            step={step}
            summary={summary(step.step, worker)}
            open={open.includes(step.step)}
            focus={step.step === start}
            onToggle={() => setOpen((o) => (o.includes(step.step) ? o.filter((s) => s !== step.step) : [...o, step.step]))}
          >
            {body(step)}
          </Step>
        ))}
      </ol>
      {worker.settingUp && (
        <div className="setup-finish">
          <p>{worker.canFinish ? "It is ready, and takes jobs once its setup is finished." : "It takes no jobs until its setup is finished."}</p>
          {worker.canFinish && !readOnly && <FinishButton onFinish={onFinish} />}
        </div>
      )}
    </>
  );
}

// FinishButton is gone once the setup is finished: the focus then goes to the machine's line.
function FinishButton({ onFinish }: { onFinish: () => Promise<boolean> }) {
  const at = useRef<HTMLSpanElement>(null);
  const finish = async () => {
    const line = at.current?.closest(".machine")?.querySelector<HTMLElement>(".machine-line");
    if (await onFinish()) line?.focus();
  };
  return (
    <span ref={at}>
      <PendingButton busyLabel="Finishing…" onClick={finish}>
        Finish
      </PendingButton>
    </span>
  );
}

// summary is what a step's line says beside its state, known without opening it.
function summary(step: StepName, w: Worker): string {
  switch (step) {
    case "connect":
      return platformText(w.readiness ?? {});
    case "github":
      return w.readiness?.githubLogin ? `Signed in as ${w.readiness.githubLogin}` : "";
    case "capacity":
      return `${numbersText({ sessions: w.sessionsAtOnce, implementers: w.implementersAtOnce })} at once`;
  }
  return "";
}

function Step({
  step,
  summary,
  open,
  focus,
  onToggle,
  children,
}: {
  step: SetupStep;
  summary: string;
  open: boolean;
  focus: boolean; // it takes the focus when the checklist opens
  onToggle: () => void;
  children: ReactNode;
}) {
  const id = useId();
  const line = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (focus) line.current?.focus();
  }, [focus]);
  return (
    <li aria-label={stepName(step.step)}>
      <button ref={line} type="button" className="setup-line" aria-expanded={open} aria-controls={id} onClick={onToggle}>
        <span className="machine-name">{stepName(step.step)}</span>{" "}
        <span className={`machine-state machine-${STATE_TONES[step.state]}`}>
          {STATE_WORDS[step.state]}
          {step.waitsFor && ` for ${stepName(step.waitsFor)}`}
        </span>{" "}
        <span className="setup-summary">{summary}</span>
        <span className="machine-chevron" aria-hidden="true">
          {open ? "▾" : "▸"}
        </span>
      </button>
      <MachinePanel id={id} open={open}>
        {children}
      </MachinePanel>
    </li>
  );
}

// connectText is what stands between the worker and a check that reached it, or "" once one has.
function connectText(w: Worker, step: SetupStep): string {
  // How making a cloud worker goes is said above the checklist.
  if (w.state === "failed") return "Code Factory Cloud has no machine to connect to.";
  if (w.state) return "Code Factory connects once Code Factory Cloud has made it.";
  if (step.state === "waiting") return "Its first check is running…";
  if (w.readiness?.status === "asleep") return w.readiness.lastStatus ? "" : "It is asleep, and hasn't been checked yet: press Check again.";
  return w.readiness ? statusText(w.readiness) : "";
}

function Connect({ worker, step }: { worker: Worker; step: SetupStep }) {
  const text = connectText(worker, step);
  return (
    <>
      {text ? <p className={step.blocks ? "worker-unreachable" : undefined}>{text}</p> : step.state === "done" && <p>Code Factory reaches it over SSH.</p>}
      <WorkerProblems alias={worker.alias} step="Connect" problems={step.problems ?? []} accounts={[]} />
      {(step.notes ?? []).map((n) => (
        <p key={n} className="machine-text">
          {n}
        </p>
      ))}
    </>
  );
}

function Repos({
  repos,
  readOnly,
  setWhereJobsRun,
}: {
  repos: WorkerRepo[];
  readOnly: boolean;
  setWhereJobsRun: (repo: string, where: WhereJobsRun) => Promise<unknown>;
}) {
  if (repos.length === 0) return <p>There are no repos yet: add one in the Repos tab first.</p>;
  return (
    <>
      <p>
        Where Auto starts each repo's jobs. It covers every worker, not only this one. A worker needs the tools and accounts of the
        repos that may use workers: choosing workers here turns a repo's Never use workers off.
      </p>
      <ul aria-label="Repos" className="setup-repos">
        {repos.map((r) => (
          <RepoRow key={r.name} repo={r} readOnly={readOnly} save={(where) => setWhereJobsRun(r.name, where)} />
        ))}
      </ul>
    </>
  );
}

// RepoRow saves its repo's Where jobs run as soon as it is changed. While it is being saved it shows the new choice.
function RepoRow({ repo, readOnly, save }: { repo: WorkerRepo; readOnly: boolean; save: (where: WhereJobsRun) => Promise<unknown> }) {
  const id = useId();
  const [saving, run] = usePending();
  const [chosen, setChosen] = useState<WhereJobsRun | null>(null);
  const choose = (where: WhereJobsRun) => {
    setChosen(where);
    void run(async () => {
      await save(where);
      setChosen(null);
    });
  };
  return (
    <li>
      <label htmlFor={id}>{repo.name}</label>
      {/* Not disabled while it saves, which would lose the focus. */}
      <select id={id} disabled={readOnly} aria-busy={saving} value={chosen ?? repo.whereJobsRun} onChange={(e) => !saving && choose(e.target.value as WhereJobsRun)}>
        <WhereJobsRunOptions />
      </select>
      {saving && <span role="status">Saving…</span>}
    </li>
  );
}

// Tools has the one Install, for what Code Factory installs, and under it what is left to the operator: Docker among it,
// unless they choose to have it installed, which is for one install only.
function Tools({ worker, step, readOnly, reload }: { worker: Worker; step: SetupStep; readOnly: boolean; reload: () => Promise<unknown> }) {
  const [chosen, setChosen] = useState(false);
  const docker = chosen && step.dockerPlan !== undefined;
  const plan = docker ? step.dockerPlan : step.plan;
  const byHand = (plan?.commands ?? []).filter((c) => c.byOperator);
  const noDocker = step.problems?.some((p) => p.kind === "repo-docker" && p.docker === "missing");
  if (step.state === "waiting") return <Waiting step={step} />;
  return (
    <>
      {step.state === "done" && <p>Everything its jobs need is installed.</p>}
      <WorkerProblems alias={worker.alias} step="Tools" problems={step.problems ?? []} accounts={[]} />
      {!readOnly && (
        <InstallTools
          worker={worker.alias}
          plan={plan}
          problems={step.problems}
          docker={docker}
          choice={step.dockerPlan && <DockerChoice worker={worker} chosen={docker} choose={setChosen} />}
          onStarted={() => setChosen(false)}
          reload={reload}
        />
      )}
      {byHand.length > 0 && (
        <>
          <p>
            {byHand.some((h) => h.sudo && !isDocker(h)) && "sudo needs you there, so its commands are yours to run. "}
            Install by hand, in a terminal on {worker.alias} itself, then press Check again:
          </p>
          <ul aria-label="Install by hand" className="setup-by-hand">
            {byHand.map((h) => (
              <li key={h.tools.join(" ")}>
                <span>
                  {and(h.tools.map(toolName))}
                  {isDocker(h) && noDocker && (worker.readiness?.os === "darwin" ? ", through Colima" : ", as rootless Docker Engine")}
                  {h.repos && `, for ${and(h.repos)}`}
                </span>
                {h.command ? (
                  <>
                    <code className="worker-command">{h.command}</code> <CopyButton text={h.command} />
                    {h.own && <span className="machine-text">{ownText(h)}</span>}
                  </>
                ) : isDocker(h) ? (
                  <span className="machine-text">
                    Get <code>docker version</code> to work over SSH there, for the user Code Factory connects as.
                  </span>
                ) : h.differ ? (
                  <span className="machine-text">
                    The settings of {and(h.differ)} give different install commands for it, so none is run. Give the same one in each, or
                    install it where a command run over SSH finds it.
                  </span>
                ) : (
                  <span className="machine-text">
                    Install {h.tools.length > 1 ? "them" : "it"} where a command run over SSH finds {h.tools.length > 1 ? "them" : "it"}.
                    {h.repos && h.tools.some(takesOwnInstall) && " Or give an install command in the repo's settings, and Install runs it."}
                  </span>
                )}
                {h.guide && (
                  <a href={h.guide} target="_blank" rel="noopener noreferrer">
                    Install guide
                  </a>
                )}
              </li>
            ))}
          </ul>
        </>
      )}
    </>
  );
}

const isDocker = (c: InstallCommand) => c.tools.includes("docker");

// DockerChoice is the opt-in to have Docker installed, off until ticked, with what that lets jobs do on the machine.
function DockerChoice({ worker, chosen, choose }: { worker: Worker; chosen: boolean; choose: (docker: boolean) => void }) {
  const id = useId();
  return (
    <div className="setup-docker">
      <label>
        <input type="checkbox" checked={chosen} aria-describedby={id} onChange={(e) => choose(e.target.checked)} /> Install Docker too
      </label>
      <p id={id}>
        With Docker, jobs on {worker.alias} can build and run any container, with nobody watching: programs from the internet that
        can read, change and delete {worker.readiness?.os === "darwin" ? "the files in your home folder there" : "every file the user you connect as can"}, use its network, and keep running after the job.{" "}
        {worker.readiness?.os === "darwin"
          ? "It runs in Colima, a Linux virtual machine, which starts again when you sign in there."
          : "It is Docker Engine in rootless mode: neither it nor a container runs as root. It keeps running with nobody signed in, and starts with the machine."}
      </p>
    </div>
  );
}

// Capacity is the worker's two numbers, under what the server suggests for its machine and what that is based on. The
// suggestion is saved on a click, with save.
function Capacity({
  worker,
  step,
  numbers,
  save,
}: {
  worker: Worker;
  step: SetupStep;
  numbers: ReactNode;
  save?: (n: Numbers) => Promise<boolean>;
}) {
  const { cpus = 0, memory } = worker.readiness ?? {};
  return (
    <>
      {step.suggested && (
        <Suggested suggested={step.suggested} saved={{ sessions: worker.sessionsAtOnce, implementers: worker.implementersAtOnce }} save={save}>
          Suggested from its {cpus} {cpus === 1 ? "CPU" : "CPUs"}
          {memory ? ` and ${formatBytes(memory)} of memory` : " alone, as its memory couldn't be read"}: {numbersText(step.suggested)} at once.
        </Suggested>
      )}
      {numbers}
    </>
  );
}

function Waiting({ step }: { step: SetupStep }) {
  return <p>{step.waitsFor ? `It waits until ${stepName(step.waitsFor)} is done.` : "It waits for the next check."}</p>;
}

function GitHub({ worker, step, readOnly, reload }: { worker: Worker; step: SetupStep; readOnly: boolean; reload: () => Promise<unknown> }) {
  if (step.state === "waiting") return <Waiting step={step} />;
  if (step.state === "done") return <p>gh is signed in to GitHub there.</p>;
  return <WorkerProblems alias={worker.alias} step="GitHub" problems={step.problems ?? []} accounts={[]} onSignedIn={reload} readOnly={readOnly} />;
}

// Accounts has a row for each account of the repos that may run on workers. What it needs next is its button, Sign in and
// then First run, until it is Ready.
function Accounts({ worker, step, readOnly, reload }: { worker: Worker; step: SetupStep; readOnly: boolean; reload: () => Promise<unknown> }) {
  const problems = step.problems ?? [];
  const accounts = step.accounts ?? [];
  const about = (a: SetupAccount) => problems.filter((p) => p.kind !== "keychain" && (p.account ?? "") === a.name);
  return (
    <>
      {step.state === "waiting" && <Waiting step={step} />}
      <WorkerProblems alias={worker.alias} step="Claude accounts" problems={problems.filter((p) => p.kind === "keychain")} accounts={[]} />
      {accounts.length > 0 && (
        <ul aria-label={`Accounts for ${worker.alias}`} className="worker-problems">
          {accounts.map((a) => {
            const found = worker.readiness?.accounts?.find((c) => c.name === a.name);
            // One at a time: signing in, as the right login, comes before the first run.
            const problem = about(a).find((p) => (a.state === "first-run") === (p.kind === "first-run"));
            return (
              <li key={a.name} aria-label={accountName(a.name)}>
                <span>
                  {problem?.kind === "other-login" ? problemText(problem) : accountName(a.name)}
                  {a.state === "ready" && found?.login && `: signed in as ${found.login}`}
                </span>
                {a.state === "ready" && <span className="machine-ok">Ready</span>}
                {a.state === "waiting" && <span className="machine-idle">Waiting</span>}
                {a.repos.length > 0 && <span className="machine-text">for {and(a.repos)}</span>}
                {problem && <Fix alias={worker.alias} problem={problem} account={found} onSignedIn={reload} readOnly={readOnly} />}
              </li>
            );
          })}
        </ul>
      )}
    </>
  );
}
