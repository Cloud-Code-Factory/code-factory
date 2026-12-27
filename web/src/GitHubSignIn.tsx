import { type FormEvent, useId, useState } from "react";
import { cancelGitHubSignIn, getGitHubSignIn, startGitHubSignIn, startGitHubTokenSignIn } from "./api";
import { CopyButton } from "./CopyButton";
import { PendingButton, usePendingSubmit } from "./Pending";
import { useLogin } from "./SignIn";
import { WORKER_SIGN_INS_DOCS } from "./workersDocs";

// GitHubSignIn is a worker's sign-in to GitHub, on the Mac's console: gh auth login runs on the worker, and its one-time
// code is entered at GitHub in this browser, or a token pasted here goes to it instead. It says first what the code gives
// the worker. It ends signed in (onSignedIn runs, once the worker was checked again) or failed, with why, and Sign in
// again.
export function GitHubSignIn({ worker, onSignedIn }: { worker: string; onSignedIn: () => Promise<unknown> }) {
  const { login, live, ending, problem, setProblem, start, cancel, act } = useLogin(
    worker,
    { start: () => startGitHubSignIn(worker), read: () => getGitHubSignIn(worker), cancel: () => cancelGitHubSignIn(worker) },
    async () => void (await onSignedIn()),
    true,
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
      {!(live && login?.token) && <p className="machine-text">Signing in gives {worker} everything your GitHub account can reach.</p>}
      {!live && <TokenForm worker={worker} onToken={(token) => act(() => startGitHubTokenSignIn(worker, token))} onProblem={setProblem} />}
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
            <p role="status">{login?.token ? "Signing in with the token…" : "Starting the sign-in…"}</p>
          )}
          <p>
            <PendingButton busyLabel="Canceling…" disabled={ending} onClick={cancel}>
              Cancel sign-in
            </PendingButton>
          </p>
        </>
      )}
      {problem && <p role="alert">{problem}</p>}
    </div>
  );
}

// TokenForm takes a token to sign in with, for a worker that should reach fewer repos, once asked for. The token leaves
// the page as it is sent.
function TokenForm({ worker, onToken, onProblem }: { worker: string; onToken: (token: string) => Promise<unknown>; onProblem: (problem: string | null) => void }) {
  const [open, setOpen] = useState(false);
  const [token, setToken] = useState("");
  const id = useId();
  const [sending, onSubmit] = usePendingSubmit(async () => {
    const sent = token.trim();
    setToken("");
    await onToken(sent);
  }, onProblem);
  return (
    <>
      <button type="button" aria-expanded={open} aria-controls={id} onClick={() => setOpen(!open)}>
        Use a token instead <span aria-hidden="true">{open ? "▾" : "▸"}</span>
      </button>
      <div id={id} hidden={!open}>
        {open && (
          <>
            <p className="machine-text">
              A fine-grained token lets {worker} reach only the repos you choose for it.{" "}
              <a href={`${WORKER_SIGN_INS_DOCS}#sign-in-with-a-token`} target="_blank" rel="noopener noreferrer">
                Which permissions it needs
              </a>
            </p>
            <form aria-label="GitHub token" onSubmit={(e: FormEvent) => onSubmit(e)}>
              <label>
                Token <input type="password" autoComplete="off" spellCheck={false} value={token} onChange={(e) => setToken(e.target.value)} />
              </label>{" "}
              <PendingButton type="submit" pending={sending} busyLabel="Signing in…" disabled={token.trim() === ""}>
                Sign in with the token
              </PendingButton>
            </form>
          </>
        )}
      </div>
    </>
  );
}
