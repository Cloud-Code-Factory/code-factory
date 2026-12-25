import { cancelGitHubSignIn, getGitHubSignIn, startGitHubSignIn } from "./api";
import { CopyButton } from "./CopyButton";
import { PendingButton } from "./Pending";
import { useLogin } from "./SignIn";

// GitHubSignIn is a worker's sign-in to GitHub, on the Mac's console: gh auth login runs on the worker, and its one-time
// code is entered at GitHub in this browser. It says first what that gives the worker. It ends signed in (onSignedIn
// runs, once the worker was checked again) or failed, with why, and Sign in again.
export function GitHubSignIn({ worker, onSignedIn }: { worker: string; onSignedIn: () => Promise<unknown> }) {
  const { login, live, problem, start, cancel } = useLogin(
    worker,
    { start: () => startGitHubSignIn(worker), read: () => getGitHubSignIn(worker), cancel: () => cancelGitHubSignIn(worker) },
    async () => void (await onSignedIn()),
  );
  if (login?.phase === "done" || login?.phase === "checking") {
    return (
      <div className="sign-in">
        <p role="status">Signed in.{login.phase === "checking" && ` Checking ${worker} again…`}</p>
      </div>
    );
  }
  return (
    <div className="sign-in">
      {!live && (
        <PendingButton busyLabel="Starting…" onClick={start}>
          Sign in
        </PendingButton>
      )}
      <p className="machine-text">Signing in gives {worker} everything your GitHub account can reach.</p>
      {live && (
        <>
          {login?.code ? (
            <>
              <p>
                Your one-time code: <code className="worker-command">{login.code}</code> <CopyButton text={login.code} />
              </p>
              <p>
                <a href={login.url} target="_blank" rel="noopener noreferrer">
                  Open GitHub's sign-in page
                </a>{" "}
                and enter it there. {worker} is checked again once GitHub approves.
              </p>
            </>
          ) : (
            <p role="status">Starting the sign-in…</p>
          )}
          <p>
            <PendingButton busyLabel="Canceling…" onClick={cancel}>
              Cancel sign-in
            </PendingButton>
          </p>
        </>
      )}
      {problem && <p role="alert">{problem}</p>}
    </div>
  );
}
