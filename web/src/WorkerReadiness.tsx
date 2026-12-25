import type { Problem, Readiness, WorkerAccount } from "./api";
import { platformText } from "./MachineRow";
import { accountName, WorkerProblems } from "./WorkerProblems";

// statusText is what a check's status adds to its problems: why an asleep Fly Sprite isn't checked, and what ssh said of
// a worker that can't be reached. "" for the rest, which the machine's line and the problems say.
export function statusText(r: Readiness): string {
  if (r.status === "unreachable") return r.error ? `Unreachable: ${r.error}` : "Unreachable";
  if (r.status !== "asleep") return "";
  const asleep = "Asleep: no jobs, so it isn't checked until one starts.";
  // Nothing checks it on a timer, which would keep it awake, so a fix there shows only once Check again checks it.
  return r.lastStatus === "not-ready" ? `${asleep} Press Check again once it is fixed.` : asleep;
}

// WorkerReadiness is what a worker's last check found: what needs the operator, then its accounts. With onSignedIn (a
// worker in the list), an account's problem has its Sign in, and onSignedIn reads the workers again once it ends.
// Without, it is a machine checked before it is added, which has no line of its own: Ready is said here. readOnly: seen
// from a remote device, which isn't told the GitHub login.
export function WorkerReadiness({
  r,
  alias,
  onSignedIn,
  readOnly,
}: {
  r: Readiness;
  alias: string;
  onSignedIn?: () => Promise<unknown>;
  readOnly?: boolean;
}) {
  const status = !onSignedIn && r.status === "ready" ? `Ready: ${platformText(r)}` : statusText(r);
  const problems = r.problems ?? [];
  return (
    <>
      {status && <p className={`worker-${r.status}`}>{status}</p>}
      <WorkerProblems alias={alias} problems={problems} accounts={r.accounts ?? []} onSignedIn={onSignedIn} readOnly={readOnly} />
      {(r.notes ?? []).map((n) => (
        <p key={n} className="machine-text">
          {n}
        </p>
      ))}
      {r.githubLogin && <p className="machine-text">GitHub: signed in as {r.githubLogin}</p>}
      <WorkerAccounts alias={alias} accounts={(r.accounts ?? []).filter((a) => a.unchecked || isFine(a, problems))} />
    </>
  );
}

// isFine says whether an account is signed in there with nothing to do. One that isn't is in the problems, with its
// button, or behind a locked Keychain, which is a problem of its own.
function isFine(a: WorkerAccount, problems: Problem[]): boolean {
  const about: Problem["kind"][] = ["sign-in", "first-run", "other-login"];
  return a.signedIn && !problems.some((p) => about.includes(p.kind) && (p.account ?? "") === a.name);
}

// WorkerAccounts is a line for each account that is fine, or that no check has looked at since a repo needs it. A remote device isn't told the login.
function WorkerAccounts({ alias, accounts }: { alias: string; accounts: WorkerAccount[] }) {
  if (accounts.length === 0) return null;
  return (
    <ul aria-label={`Accounts on ${alias}`} className="worker-accounts">
      {accounts.map((a) => (
        <li key={a.name}>
          {accountName(a.name)}: {a.unchecked ? "not checked yet" : `signed in${a.login ? ` as ${a.login}` : ""}`}
        </li>
      ))}
    </ul>
  );
}
