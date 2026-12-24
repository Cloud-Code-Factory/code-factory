import { useContext } from "react";
import type { Readiness, WorkerAccount } from "./api";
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
      // Nothing checks it on a timer, which would keep it awake, so a fix there shows only once Check again checks it.
      return r.lastStatus === "not-ready"
        ? `${last}. Press Check again once that is fixed`
        : last;
    }
  }
  return r.error ? `Unreachable: ${r.error}` : "Unreachable";
}

// ReadinessLine is a worker's readiness. With onSignedIn (a worker in the list, not one being checked before it is
// added), each account signed out there has its Sign in, and onSignedIn reads the workers again once it ends.
export function ReadinessLine({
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
