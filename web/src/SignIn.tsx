import { type FormEvent, useContext, useEffect, useRef, useState } from "react";
import { cancelLogin, getLogin, type LoginState, sendLoginCode, startLogin } from "./api";
import { errorMessage, PendingButton, usePendingSubmit } from "./Pending";
import { TerminalAllowed } from "./Terminal";

// SIGN_IN_ELSEWHERE is what a remote device without the live terminal shows in place of Sign in: the server refuses
// it a sign-in, which can switch an account to another Claude login (ADR 0009).
export const SIGN_IN_ELSEWHERE =
  "Sign in on the Mac, the computer that runs Code Factory, or allow the live terminal for other devices to sign in from here.";

// loginPoll is how often a running sign-in is read again (tests make it quicker).
export const loginPoll = { ms: 1000 };

function running(l: LoginState | null): boolean {
  return l !== null && (l.phase === "starting" || l.phase === "waiting");
}

// polled is whether the login is still read again: running, or checking the account once claude signed in.
function polled(l: LoginState | null): boolean {
  return running(l) || l?.phase === "checking";
}

// SignIn is an account's Sign in: it runs claude auth login for configDir ("" or ~/.claude: the default account) on
// the server, with no command for the user to type. While it runs it shows the claude.ai sign-in link (opened in a new
// tab), a box for the code claude.ai shows when the sign-in is finished on another device, and Cancel. It ends signed
// in (onSignedIn runs, so the page reads the account again) or failed, with why, and Sign in again. A second Sign in
// for the same folder, here or elsewhere in the page, rejoins the login already running. With a worker, the login runs
// on that worker, for the account's folder there, and onSignedIn runs once the worker has been checked again.
// autoStart starts it as it first shows, with no click: Add account's sign-in of a new account.
// Where TerminalAllowed is false (a remote device without the live terminal), it is SIGN_IN_ELSEWHERE instead.
export function SignIn(props: Parameters<typeof SignInHere>[0]) {
  if (!useContext(TerminalAllowed)) return <p className="sign-in">{SIGN_IN_ELSEWHERE}</p>;
  return <SignInHere {...props} />;
}

function SignInHere({
  configDir,
  worker,
  onSignedIn,
  autoStart,
}: {
  configDir: string;
  worker?: string;
  onSignedIn?: () => Promise<void> | void;
  autoStart?: boolean;
}) {
  const [login, setLogin] = useState<LoginState | null>(null);
  const [problem, setProblem] = useState<string | null>(null);
  const [code, setCode] = useState("");
  const signedIn = useRef(onSignedIn);
  signedIn.current = onSignedIn;

  const live = running(login);
  const poll = polled(login);
  useEffect(() => {
    if (!poll) return;
    let stop = false;
    const tick = window.setInterval(() => {
      getLogin(configDir, worker).then(
        (l) => {
          if (stop) return;
          setLogin(l);
          if (l.phase === "done") void signedIn.current?.();
        },
        (err: unknown) => !stop && setProblem(errorMessage(err)),
      );
    }, loginPoll.ms);
    return () => {
      stop = true;
      window.clearInterval(tick);
    };
  }, [poll, configDir, worker]);

  const start = async () => {
    setProblem(null);
    try {
      setLogin(await startLogin(configDir, worker));
    } catch (err: unknown) {
      setProblem(errorMessage(err));
    }
  };
  const started = useRef(false);
  useEffect(() => {
    if (!autoStart || started.current) return;
    started.current = true;
    void start();
    // once, as it first shows: not again when configDir or start change
  }, [autoStart]);
  const cancel = async () => {
    setProblem(null);
    try {
      setLogin(await cancelLogin(configDir, worker));
    } catch (err: unknown) {
      setProblem(errorMessage(err));
    }
  };
  const [sending, onSubmit] = usePendingSubmit(async () => {
    await sendLoginCode(configDir, code.trim(), worker);
    setCode("");
  }, setProblem);

  const failed = login?.phase === "failed" ? login.error : null;
  return (
    <div className="sign-in">
      {login?.phase === "done" ? (
        <p role="status">Signed in.</p>
      ) : login?.phase === "checking" ? (
        <p role="status">Signed in. Checking {worker ? `${worker} again` : "the account"}…</p>
      ) : live ? (
        <>
          {login?.url ? (
            <p>
              <a href={login.url} target="_blank" rel="noopener noreferrer">
                Open the claude.ai sign-in page
              </a>{" "}
              {worker
                ? `and sign in there. claude.ai then shows a code: paste it here, and it goes to claude on ${worker}.`
                : "and sign in there. On the Mac that finishes it by itself; elsewhere, claude.ai shows a code to paste here."}
            </p>
          ) : (
            <p role="status">Starting the sign-in…</p>
          )}
          {login?.url && (
            <form aria-label="Sign-in code" onSubmit={(e: FormEvent) => onSubmit(e)}>
              <label>
                Code <input type="text" autoComplete="off" value={code} onChange={(e) => setCode(e.target.value)} />
              </label>{" "}
              <PendingButton type="submit" pending={sending} busyLabel="Sending…" disabled={code.trim() === ""}>
                Send code
              </PendingButton>
            </form>
          )}
          <p>
            <PendingButton busyLabel="Canceling…" onClick={cancel}>
              Cancel sign-in
            </PendingButton>
          </p>
        </>
      ) : (
        <PendingButton busyLabel="Starting…" onClick={start}>
          Sign in
        </PendingButton>
      )}
      {(problem || failed) && <p role="alert">{problem ?? failed}</p>}
    </div>
  );
}
