import { type FormEvent, useContext, useEffect, useRef, useState } from "react";
import { cancelLogin, getLogin, type LoginState, sendLoginCode, startLogin } from "./api";
import { useFollow } from "./follow";
import { PendingButton, usePendingSubmit } from "./Pending";
import { TerminalAllowed } from "./Terminal";

// SIGN_IN_ELSEWHERE is what a remote device without the live terminal shows in place of Sign in: the server refuses
// it a sign-in, which can switch an account to another Claude login (ADR 0009).
export const SIGN_IN_ELSEWHERE =
  "Sign in on the Mac, the computer that runs Code Factory, or allow the live terminal for other devices to sign in from here.";

// live is whether the sign-in can still be finished or canceled.
function live(l: LoginState | null): boolean {
  return l?.phase === "starting" || l?.phase === "waiting";
}

// running is whether the login is still read again: live, or checking the account once claude signed in.
function running(l: LoginState): boolean {
  return live(l) || l.phase === "checking";
}

// LoginCalls are the calls a sign-in makes: start (or rejoin) it, read it, and cancel it.
export interface LoginCalls {
  start: () => Promise<LoginState>;
  read: () => Promise<LoginState>;
  cancel: () => Promise<LoginState>;
}

// useLogin is a sign-in the server runs, followed until it ends; onSignedIn runs once it ends signed in, before that shows.
// problem is why it failed, or a call did. ending is while onSignedIn runs, with nothing left to send or cancel. act takes
// on the sign-in another call starts. key says which sign-in it is.
// onWorker says it is beside a problem on a worker, which its row goes with once it is fixed. So one under way is taken on
// again when the row is made anew (the problem moved between those that stop jobs and the warnings), and a row that is still
// there after onSignedIn (a login that can't push either, say) offers the sign-in again.
export function useLogin(key: string, calls: LoginCalls, onSignedIn?: () => Promise<void> | void, onWorker = false) {
  const { state: login, ending, problem, act, setProblem, forget } = useFollow<LoginState>(key, {
    read: calls.read,
    running,
    takesOn: onWorker ? running : undefined,
    onEnd: async (l) => {
      if (l.phase !== "done") return;
      try {
        await onSignedIn?.();
      } finally {
        if (onWorker) forget(); // also when the workers couldn't be read again: the row is still there then
      }
    },
  });
  const failed = login?.phase === "failed" ? login.error : null;
  return { login, live: live(login), ending, problem: problem ?? failed, setProblem, start: () => act(calls.start), cancel: () => act(calls.cancel), act };
}

// PARTIAL_CODE is what is said of a code that can't be the whole one: claude would only ask for it again, unseen here.
const PARTIAL_CODE = "That isn't the full code. Copy all of it, including the # in the middle.";

// wholeCode is whether code has the shape of the code claude.ai shows: one #, with text on both sides, and no whitespace.
// What the text may be is claude's to say. The server checks the same (login.Manager.CodeAt).
const wholeCode = (code: string) => /^[^\s#]+#[^\s#]+$/.test(code);

// useSignInTab is the tab a worker's Sign in opens for the claude.ai page. The link comes seconds after the click, when a
// popup blocker would stop a new tab, so open, called in the click itself, opens a blank one, which goes to the link once
// login has it. Each goes there once; one still blank is closed when the sign-in is over (or shows no more). There may be
// none, blocked or closed by the operator: the link on the page does then.
function useSignInTab(login: LoginState | null, ending: boolean) {
  const blank = useRef<Window | null>(null);
  const close = () => {
    blank.current?.close();
    blank.current = null;
  };
  useEffect(() => {
    if (ending || !live(login)) return close();
    if (!login?.url || !blank.current) return;
    if (!blank.current.closed) blank.current.location.replace(login.url);
    blank.current = null;
  }, [login, ending]);
  useEffect(() => close, []);
  const open = () => {
    blank.current = window.open("", "_blank") ?? null; // not with noopener, which gives no tab to send on
    if (blank.current) blank.current.opener = null;
  };
  return { open, close };
}

// SignIn is an account's Sign in: it runs claude auth login for configDir ("" or ~/.claude: the default account) on
// the server, with no command for the user to type. While it runs it shows the claude.ai sign-in link (opened in a new
// tab), a box for the code claude.ai shows when the sign-in is finished on another device (sent only when it can be the
// whole one), and Cancel. It ends signed in (onSignedIn runs, so the page reads the account again) or failed, with why,
// and Sign in again. A second Sign in for the same folder, here or elsewhere in the page, rejoins the login already
// running. With a worker, the login runs on that worker, for the account's folder there, onSignedIn runs once the worker
// has been checked again, and a click on Sign in opens the claude.ai page by itself (useSignInTab): for a login on the
// Mac, claude opens it.
// autoStart starts it as it first shows, with no click: Add account's sign-in of a new account. adding is the name of an
// account just added: the words then say to sign in as that one, not as whichever the browser is signed in to.
// Where TerminalAllowed is false (a remote device without the live terminal), it is SIGN_IN_ELSEWHERE instead.
export function SignIn(props: Parameters<typeof SignInHere>[0]) {
  if (!useContext(TerminalAllowed)) return <p className="sign-in">{SIGN_IN_ELSEWHERE}</p>;
  return <SignInHere {...props} />;
}

function SignInHere({
  configDir,
  worker,
  adding,
  onSignedIn,
  autoStart,
}: {
  configDir: string;
  worker?: string;
  adding?: string;
  onSignedIn?: () => Promise<void> | void;
  autoStart?: boolean;
}) {
  const [code, setCode] = useState("");
  const { login, live, ending, problem, setProblem, start, cancel, act } = useLogin(
    JSON.stringify([worker, configDir]),
    {
      start: () => startLogin(configDir, worker),
      read: () => getLogin(configDir, worker),
      cancel: () => cancelLogin(configDir, worker),
    },
    onSignedIn,
    worker !== undefined,
  );
  const tab = useSignInTab(login, ending);
  const signIn = async () => {
    if (worker !== undefined) tab.open();
    if (!(await start())) tab.close();
  };
  const started = useRef(false);
  useEffect(() => {
    if (!autoStart || started.current) return;
    // Not at once: in development React shows it twice, and a start made for the first is dropped.
    const soon = setTimeout(() => {
      started.current = true;
      void start();
    });
    return () => clearTimeout(soon);
    // once, as it first shows: not again when configDir or start change
  }, [autoStart]);
  const [sending, onSubmit] = usePendingSubmit(async () => {
    const whole = code.trim();
    if (!wholeCode(whole)) throw new Error(PARTIAL_CODE);
    if (await act(() => sendLoginCode(configDir, whole, worker))) setCode("");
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
              {worker && "Sign in on the claude.ai page that opened in a new tab (if it didn't, "}
              <a href={login.url} target="_blank" rel="noopener noreferrer">
                {worker ? "open" : "Open"} the claude.ai sign-in page
              </a>
              {worker
                ? `). claude.ai then shows a code: paste it here, and it goes to claude on ${worker}.`
                : ` and sign in there${adding ? ` as the account you're adding, ${adding}: your browser may still be signed in to claude.ai as another` : ""}. On the Mac that finishes it by itself; elsewhere, claude.ai shows a code to paste here.`}
            </p>
          ) : (
            <p role="status">Starting the sign-in…</p>
          )}
          {login?.url && (
            <form aria-label="Sign-in code" onSubmit={(e: FormEvent) => onSubmit(e)}>
              <label>
                Code <input type="text" autoComplete="off" value={code} onChange={(e) => setCode(e.target.value)} />
              </label>{" "}
              <PendingButton type="submit" pending={sending} busyLabel="Sending…" disabled={ending || code.trim() === ""}>
                Send code
              </PendingButton>
            </form>
          )}
          <p>
            <PendingButton busyLabel="Canceling…" disabled={ending} onClick={cancel}>
              Cancel sign-in
            </PendingButton>
          </p>
        </>
      ) : (
        <PendingButton busyLabel="Starting…" onClick={signIn}>
          Sign in
        </PendingButton>
      )}
      {problem && <p role="alert">{problem}</p>}
    </div>
  );
}
