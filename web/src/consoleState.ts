import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from "react";
import { getState, NoAnswer, NoToken, type State } from "./api";
import { errorMessage } from "./Pending";
import { reloadPage } from "./reload";

// How the console's state stands: what the page draws.
export type Load =
  | { kind: "loading" }
  | { kind: "ok"; state: State }
  | { kind: "noToken"; signIn?: string }
  | { kind: "noAnswer" } // Code Factory isn't running, or can't be reached
  | { kind: "error"; message: string }; // Code Factory answered with an error

const TICK_MS = 5000; // how often the page asks for the state again
const RESTART_GRACE_MS = 2 * 60_000; // how long the page waits for code-factory to come back from an upgrade's restart

// ConsoleActions is how the console does something. They stay the same for as long as the page is open.
export interface ConsoleActions {
  // act is for a button: it clears the problem line, makes the call, shows a refusal on that line, and reads the state
  // again whether the call worked or not. It never throws, and settles once that read has ended, so the button stays
  // busy till then. next, if given, runs last, and only when the call worked: showing the terminal just opened.
  act: <T>(call: () => Promise<T>, next?: (result: T) => void) => Promise<void>;
  // submit is for a form: it makes the call, and reads the state again if it worked. A refusal is thrown to the form,
  // which shows it; the problem line isn't touched.
  submit: (call: () => Promise<unknown>) => Promise<void>;
  // setProblem sets the problem line where no call was refused, such as Open at login not turning on.
  setProblem: (problem: string | null) => void;
  // refresh reads the state again, after something that made its own call. It never throws.
  refresh: () => Promise<void>;
}

const ConsoleContext = createContext<ConsoleActions | null>(null);
export const ConsoleProvider = ConsoleContext.Provider;

// useConsole is the console's actions, for anything drawn on the page.
export function useConsole(): ConsoleActions {
  const actions = useContext(ConsoleContext);
  if (!actions) throw new Error("useConsole needs a ConsoleProvider around it");
  return actions;
}

// actionsOn is the actions that read the state with read, and whose problem line is the one setProblem sets.
function actionsOn(read: () => Promise<void>, setProblem: (problem: string | null) => void): ConsoleActions {
  return {
    act: async (call, next) => {
      setProblem(null);
      let done: (() => void) | undefined;
      try {
        const result = await call();
        done = () => next?.(result);
      } catch (err: unknown) {
        setProblem(errorMessage(err));
      }
      await read();
      done?.();
    },
    submit: async (call) => {
      await call();
      await read();
    },
    setProblem,
    refresh: read,
  };
}

// reportingTo is the console's actions with setProblem in place of the page's problem line, for a part of the page that
// lies over that line and shows a refusal itself: provided to the buttons in it, they act there as they do elsewhere.
export function reportingTo(actions: ConsoleActions, setProblem: (problem: string | null) => void): ConsoleActions {
  return actionsOn(actions.refresh, setProblem);
}

// useConsoleState holds the console's state, for the page (App), which draws it and provides its actions: the reads
// every five seconds, the problem line, and following an update's restart.
export function useConsoleState(): { load: Load; problem: string | null; actions: ConsoleActions } {
  const [load, setLoad] = useState<Load>({ kind: "loading" });
  const [problem, setProblem] = useState<string | null>(null);

  // Reads are numbered as they are made. Once a read's answer is taken, good or bad, those to earlier reads are dropped
  // and change nothing. A later read merely on its way drops nothing, so a slow connection shows each answer as it comes.
  const asked = useRef(0);
  const taken = useRef(0);

  // restarting: the last state said an upgrade is running or code-factory is restarting after one. The restarting
  // state lasts well under one poll, so a running upgrade counts too. While it's away the console stays as it was;
  // once it's back (a fresh server: no upgrade, idle), the page loads again, for the new version's page. A failed
  // upgrade (running, then failed) doesn't reload. Away for longer than RESTART_GRACE_MS, the restart didn't come
  // back, and the page says code-factory doesn't answer as usual (still reloading if it does come back).
  const restarting = useRef(false);
  const awaySince = useRef<number | null>(null);
  // unanswered: the last read taken got no answer, so the page says that in place of everything else.
  const unanswered = useRef(false);

  const read = useCallback(async (signal?: AbortSignal) => {
    const n = ++asked.current;
    // take says whether this read's answer counts, and if so makes it the latest taken.
    const take = () => {
      if (signal?.aborted || n < taken.current) return false;
      taken.current = n;
      return true;
    };
    try {
      const state = await getState(signal);
      if (!take()) return;
      const upgrade = state.update.upgrade.state;
      if (restarting.current && upgrade === "idle") {
        reloadPage();
        return;
      }
      restarting.current = upgrade === "running" || upgrade === "restarting";
      awaySince.current = null;
      if (unanswered.current) setProblem(null); // from before or during the outage, which is over
      unanswered.current = false;
      setLoad({ kind: "ok", state });
    } catch (err: unknown) {
      if (!take()) return;
      if (restarting.current) {
        const now = Date.now();
        awaySince.current ??= now;
        if (now - awaySince.current < RESTART_GRACE_MS) return;
      }
      unanswered.current = err instanceof NoAnswer;
      setLoad(
        err instanceof NoToken
          ? { kind: "noToken", signIn: err.signIn }
          : err instanceof NoAnswer
            ? { kind: "noAnswer" }
            : { kind: "error", message: String(err) },
      );
    }
  }, []);

  useEffect(() => {
    const ctl = new AbortController();
    void read(ctl.signal);
    const tick = window.setInterval(() => void read(ctl.signal), TICK_MS);
    return () => {
      ctl.abort();
      window.clearInterval(tick);
    };
  }, [read]);

  const actions = useMemo(() => actionsOn(() => read(), setProblem), [read]);

  // Beside the message that Code Factory doesn't answer, a button's own word that it didn't would say it twice.
  return { load, problem: load.kind === "noAnswer" ? null : problem, actions };
}
