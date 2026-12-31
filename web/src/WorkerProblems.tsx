import { type ReactNode, useId, useState } from "react";
import type { Login, Problem, WorkerAccount } from "./api";
import { CopyButton } from "./CopyButton";
import { FirstRun } from "./FirstRun";
import { GitHubSignIn } from "./GitHubSignIn";
import { SignIn } from "./SignIn";
import { WORKER_TROUBLESHOOTING_DOCS } from "./workersDocs";

// accountName is an account as a worker's details name it.
export function accountName(name: string): string {
  return name === "" ? "Default account" : name;
}

// loginText is a login, or the part of one that differs: " as <email>", with its organization in brackets, or " to
// <organization>".
function loginText({ email, organization }: Login): string {
  if (!email) return ` to ${organization}`;
  return organization ? ` as ${email} (${organization})` : ` as ${email}`;
}

const macLoginText = ({ email, organization }: Login) => (email && organization ? `${email} (${organization})` : email || organization);

export const and = (items: string[]) => (items.length < 2 ? items.join("") : `${items.slice(0, -1).join(", ")} and ${items.at(-1)}`);

const or = (items: string[]) => (items.length < 2 ? items.join("") : `${items.slice(0, -1).join(", ")} or ${items.at(-1)}`);

// holdsBack is the repos an account that isn't ready keeps off the worker, after what is wrong with it.
const holdsBack = ({ repos = [] }: Problem) => (repos.length > 0 ? `, which holds back ${and(repos)}` : "");

const TOOL_NAMES: Record<string, string> = { claude: "Claude Code", node: "Node" };

// toolName is a command as a sentence names it.
export const toolName = (tool: string) => TOOL_NAMES[tool] ?? tool;

const DOCKER_WHY = {
  missing: ", which isn't installed",
  stopped: ", and its daemon doesn't answer: it isn't running, or docker looks for it elsewhere",
  denied: ", and its daemon refuses the user Code Factory connects as",
  silent: ", and its daemon didn't answer within 10 seconds",
};

// problemText is a worker's problem as one short sentence, written from its kind and parts. A kind this page doesn't
// know, from a newer server, is the server's own text.
export function problemText(p: Problem): string {
  const account = accountName(p.account ?? "");
  const tools = (p.tools ?? []).map(toolName);
  const are = tools.length > 1 ? "are" : "is";
  switch (p.kind) {
    case "check-failed":
      return `The check couldn't run: ${p.error}`;
    case "os":
      return `Workers run macOS or Linux, and this is ${p.found}`;
    case "cpu":
      return `Workers have an amd64 or arm64 CPU, and this is ${p.found}`;
    case "tool":
      return `${and(tools)} ${tools.length > 1 ? "aren't" : "isn't"} installed`;
    case "node":
      if (p.broken) return `Node is installed but doesn't run: jobs need ${p.need} or later`;
      return p.found ? `Node is ${p.found}: jobs need ${p.need} or later` : `Node isn't installed: jobs need ${p.need} or later`;
    case "github-sign-in":
      return "gh isn't signed in to GitHub";
    case "github-push": {
      const repos = p.repos ?? [];
      return `The GitHub sign-in can't push to ${or(repos)}: none of ${repos.length > 1 ? "their" : "its"} jobs run here`;
    }
    case "keychain":
      return "The login Keychain is locked, so Claude's sign-ins can't be read";
    case "sign-in":
      return `${account}: not signed in${holdsBack(p)}`;
    case "first-run":
      return `${account}: Claude's first-run setup isn't finished${holdsBack(p)}`;
    case "other-login":
      // A remote device isn't told either login.
      if (!p.login || !p.macLogin) return `${account}: signed in to another login than on the Mac`;
      return `${account}: signed in${loginText(p.login)}, the Mac uses ${macLoginText(p.macLogin)}`;
    case "repo-tools":
      return `${and(p.repos ?? [])} needs ${and(tools)}: none of its jobs run here until ${tools.length > 1 ? "they" : "it"} ${are} installed`;
    case "repo-go":
      return `Go is ${p.found}: the go.mod of ${and(p.repos ?? [])} asks for ${p.need}`;
    case "repo-docker": {
      const repos = p.repos ?? [];
      return `${and(repos)} ${repos.length > 1 ? "need" : "needs"} docker${DOCKER_WHY[p.docker ?? "stopped"]}: none of ${repos.length > 1 ? "their" : "its"} jobs run here until it works`;
    }
    case "encryption":
      return `The SSH connection uses an outdated ${and(p.outdated ?? [])}`;
    case "reads":
      return `What its jobs do can't be read, so one may end or need you with nothing here to say so${p.error ? `: ${p.error}` : ""}`;
  }
  return (p as Problem).text;
}

// HELP is where the site says how to fix a kind that takes more than a sentence.
const HELP: Partial<Record<Problem["kind"], string>> = {
  keychain: "#keychain-locked-macos-workers",
  encryption: "#outdated-encryption",
  reads: "#jobs-that-cant-be-read",
};

// problemKey keeps a problem's row, and a sign-in under way in it, while the server's answer changes: an account's
// sign-in is the same row whether it is signed out or signed in to another login, and GitHub's whichever repos it can't
// push to. Which repos an account holds back changes with their settings, so they aren't in its key.
function problemKey(p: Problem): string {
  if (p.kind === "github-push") return p.kind;
  if (p.kind === "sign-in" || p.kind === "other-login") return `sign-in ${p.account ?? ""}`;
  if (p.kind === "first-run") return `first-run ${p.account ?? ""}`;
  if (p.kind === "repo-docker") return p.kind;
  return [p.kind, ...(p.repos ?? []), ...(p.tools ?? [])].join(" ");
}

// WorkerProblems is what needs the operator on a worker, each problem once with what fixes it: first those that stop its
// jobs, under a line that says so, then the others, each marked Warning. They are one list, so a row that goes from one kind
// to the other, as when another account becomes usable, keeps the sign-in or first-run terminal open in it. onSignedIn reads the workers again once a
// sign-in ends; without it (a machine checked before it is added) there is no Sign in. readOnly: a remote device, which signs
// no worker in to GitHub. step: the step of the setup checklist they are shown in, whose line says already that it needs
// the operator.
export function WorkerProblems({
  alias,
  step,
  problems,
  accounts,
  onSignedIn,
  readOnly,
}: {
  alias: string;
  step?: string;
  problems: Problem[];
  accounts: WorkerAccount[];
  onSignedIn?: () => Promise<unknown>;
  readOnly?: boolean;
}) {
  const heading = useId();
  const row = (p: Problem) => (
    <li key={problemKey(p)}>
      <span>
        {!p.blocks && <span className="worker-warning">Warning</span>} {problemText(p)}
      </span>
      <Fix alias={alias} problem={p} account={accounts.find((a) => a.name === (p.account ?? ""))} onSignedIn={onSignedIn} readOnly={readOnly} />
    </li>
  );
  const blocking = problems.filter((p) => p.blocks);
  const warnings = problems.filter((p) => !p.blocks);
  // With no usable account the worker takes no jobs, and any one of them fixed is enough for its repos' jobs.
  const anyOne = blocking.every((p) => p.kind === "sign-in" || p.kind === "first-run");
  const until = blocking.length < 2 ? "this is" : anyOne ? "one of these is" : "these are";
  return (
    <>
      {!step && blocking.length > 0 && (
        <p id={heading} className="worker-blocked">
          Takes no jobs until {until} fixed:
        </p>
      )}
      {problems.length > 0 && (
        <ul aria-label={step ? `${step} problems on ${alias}` : `Problems on ${alias}`} aria-describedby={!step && blocking.length > 0 ? heading : undefined} className="worker-problems">
          {[...blocking, ...warnings].map(row)}
        </ul>
      )}
    </>
  );
}

// Fix is what fixes a problem from here: an account's Sign in or First run, and its command behind Show command, or where the site
// says how. Nothing for a problem that is fixed on the worker.
export function Fix({
  alias,
  problem,
  account,
  onSignedIn,
  readOnly,
}: {
  alias: string;
  problem: Problem;
  account?: WorkerAccount;
  onSignedIn?: () => Promise<unknown>;
  readOnly?: boolean;
}) {
  switch (problem.kind) {
    case "sign-in":
    case "other-login":
      if (!account) return null;
      return (
        <>
          {onSignedIn && <SignIn configDir={account.dir} worker={alias} onSignedIn={async () => void (await onSignedIn())} />}
          {account.signIn && <ShowCommand alias={alias} dir={account.dir} command={account.signIn} />}
        </>
      );
    case "github-sign-in":
    case "github-push":
      if (!onSignedIn) return null;
      return readOnly ? <p className="sign-in">Sign in from the Mac's console.</p> : <GitHubSignIn worker={alias} onSignedIn={onSignedIn} />;
    case "first-run":
      if (!account) return null;
      if (readOnly) return <p className="sign-in">Finish it from the Mac's console.</p>;
      return (
        <>
          {onSignedIn && <FirstRun worker={alias} dir={account.dir} account={accountName(account.name)} onEnded={onSignedIn} />}
          {account.setup && (
            <ShowCommand alias={alias} dir={account.dir} command={account.setup}>
              Finish the setup there, then type <code>/exit</code>.
            </ShowCommand>
          )}
        </>
      );
  }
  const help = HELP[problem.kind];
  return help ? (
    <a href={WORKER_TROUBLESHOOTING_DOCS + help} target="_blank" rel="noopener noreferrer">
      How to fix it
    </a>
  ) : null;
}

// ShowCommand keeps an account's folder on the worker, and the command that does by hand what is beside it, out of sight
// until asked for. children is what to do once it runs. The server sends a remote device no command.
function ShowCommand({ alias, dir, command, children }: { alias: string; dir: string; command: string; children?: ReactNode }) {
  const [open, setOpen] = useState(false);
  const id = useId();
  return (
    <>
      <button type="button" aria-expanded={open} aria-controls={id} onClick={() => setOpen(!open)}>
        Show command <span aria-hidden="true">{open ? "▾" : "▸"}</span>
      </button>
      <div id={id} className="worker-by-hand" hidden={!open}>
        <p>
          For <code>{dir}</code> on {alias}, in a terminal on the Mac:
        </p>
        <p>
          <code className="worker-command">{command}</code> <CopyButton text={command} />
        </p>
        {children && <p>{children}</p>}
      </div>
    </>
  );
}
