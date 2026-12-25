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

// LoginCalls are the calls a sign-in makes: start (or rejoin) it, read it, and cancel it.
export interface LoginCalls {
  start: () => Promise<LoginState>;
  read: () => Promise<LoginState>;
  cancel: () => Promise<LoginState>;
}

// useLogin is a sign-in the server runs, which is read again until it ends; onSignedIn runs once it ends signed in.
// problem is why it failed, or a call did. follow takes on the sign-in another call starts. key says which sign-in it is.
// onWorker says it is beside a problem on a worker, which its row goes with once it is fixed. So one under way is taken on
// again when the row is made anew (the problem moved between those that stop jobs and the warnings), and a row that is still
// there after onSignedIn (a login that can't push either, say) offers the sign-in again.
export function useLogin(key: string, calls: LoginCalls, onSignedIn?: () => Promise<void> | void, onWorker = false) {
  const [login, setLogin] = useState<LoginState | null>(null);
  const [problem, setProblem] = useState<string | null>(null);
  const latest = useRef({ calls, onSignedIn });
  latest.current = { calls, onSignedIn };

  useEffect(() => {
    if (!onWorker) return;
    let stop = false;
    latest.current.calls.read().then(
      (l) => {
        if (!stop && polled(l)) setLogin((cur) => cur ?? l);
      },
      () => {}, // Sign in still starts or rejoins it
    );
    return () => {
      stop = true;
    };
  }, [onWorker, key]);

  const poll = polled(login);
  useEffect(() => {
    if (!poll) return;
    let stop = false;
    const tick = window.setInterval(() => {
      latest.current.calls.read().then(
        (l) => {
          if (stop) return;
          setLogin(l);
          if (l.phase !== "done") return;
          const read = Promise.resolve(latest.current.onSignedIn?.());
          if (onWorker) {
            const again = () => setLogin((cur) => (cur === l ? null : cur));
            read.then(again, again);
          }
        },
        (err: unknown) => !stop && setProblem(errorMessage(err)),
      );
    }, loginPoll.ms);
    return () => {
      stop = true;
      window.clearInterval(tick);
    };
  }, [poll, key, onWorker]);

  const follow = async (call: () => Promise<LoginState>) => {
    setProblem(null);
    try {
      setLogin(await call());
    } catch (err: unknown) {
      setProblem(errorMessage(err));
    }
  };
  const run = (what: "start" | "cancel") => () => follow(latest.current.calls[what]);
  const failed = login?.phase === "failed" ? login.error : null;
  return { login, live: running(login), problem: problem ?? failed, setProblem, start: run("start"), cancel: run("cancel"), follow };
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
  const [code, setCode] = useState("");
  const { login, live, problem, setProblem, start, cancel } = useLogin(
    JSON.stringify([worker, configDir]),
    {
      start: () => startLogin(configDir, worker),
      read: () => getLogin(configDir, worker),
      cancel: () => cancelLogin(configDir, worker),
    },
    onSignedIn,
    worker !== undefined,
  );
  const started = useRef(false);
  useEffect(() => {
    if (!autoStart || started.current) return;
    started.current = true;
    void start();
    // once, as it first shows: not again when configDir or start change
  }, [autoStart]);
  const [sending, onSubmit] = usePendingSubmit(async () => {
    await sendLoginCode(configDir, code.trim(), worker);
    setCode("");
  }, setProblem);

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
      {problem && <p role="alert">{problem}</p>}
    </div>
  );
}
