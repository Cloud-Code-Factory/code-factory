import { useCallback, useEffect, useRef, useState } from "react";
import {
  cancelDisplay,
  checkDisplay,
  type DisplayCheck,
  type DisplayProblem,
  type DisplayState,
  getDisplay,
  getDisplayState,
  type Install,
  type InstallPlan,
  startDisplay,
  type Worker,
} from "./api";
import { DOCS } from "./docs";
import { Runs } from "./InstallTools";
import { errorMessage, PendingButton } from "./Pending";
import { SettingsTabLink } from "./SettingsTabLink";
import { loginPoll } from "./SignIn";

const live = (i: Install | null) => i?.phase === "starting" || i?.phase === "running" || i?.phase === "checking";

const BROWSER = {
  open: "Its browser is open.",
  waiting: "It is waiting for the Mac to answer, and opens then.",
  closed: "Its browser isn't running: Repair opens it.",
};

// stateText is how the worker's wall display is now, and when that machine last read what it shows.
const stateText = (s: DisplayState) =>
  `${BROWSER[s.browser]} ${s.lastRead ? `It last read what it shows at ${new Date(s.lastRead).toLocaleString()}.` : "It hasn't read what it shows since Code Factory started."}`;

// WorkerDisplay is the wall display on a worker's own screen (ADR 0020), by the rules an install has: Set up looks at the
// machine and names what is missing, or shows the commands, which a second click runs by their plan's ID. Once set up it
// says how the display is, with Repair, the same again, and Remove. askRemove is set when the worker's own Remove asks for
// the display to go first: its commands then open here, once, and onAsked clears it.
export function WorkerDisplay({ worker, reload, askRemove, onAsked }: { worker: Worker; reload: () => Promise<unknown>; askRemove: boolean; onAsked: () => void }) {
  const { alias, wallDisplay } = worker;
  const [run, setRun] = useState<Install | null>(null);
  const [check, setCheck] = useState<DisplayCheck | null>(null); // what a click on Set up or Repair found
  const [remove, setRemove] = useState<InstallPlan | null>(null); // the commands a click on Remove showed
  const [state, setState] = useState<DisplayState | null>(null);
  const [problem, setProblem] = useState<string | null>(null);
  const heading = useRef<HTMLHeadingElement>(null);
  const latest = useRef(reload);
  latest.current = reload;
  const asked = useRef(onAsked);
  asked.current = onAsked;

  const readState = useCallback(async () => {
    setState(null);
    setState(await getDisplayState(alias));
  }, [alias]);

  useEffect(() => {
    let stop = false;
    getDisplay(alias).then(
      ({ install }) => !stop && (live(install) || install.phase === "failed") && setRun((cur) => cur ?? install),
      () => {}, // Set up still starts or rejoins one
    );
    return () => {
      stop = true;
    };
  }, [alias]);

  const polled = live(run);
  useEffect(() => {
    if (!polled) return;
    let stop = false;
    const tick = window.setInterval(() => {
      getDisplay(alias).then(
        async ({ install }) => {
          if (stop) return;
          setProblem(null);
          if (!live(install)) await latest.current().catch(() => {});
          if (!stop) setRun(install);
        },
        (err: unknown) => !stop && setProblem(errorMessage(err)),
      );
    }, loginPoll.ms);
    return () => {
      stop = true;
      window.clearInterval(tick);
    };
  }, [polled, alias]);

  // How it is, asked once the details open and after each run.
  const set = wallDisplay !== undefined;
  useEffect(() => {
    if (set && !polled) readState().catch(() => {}); // Check the display says why
  }, [set, polled, readState]);

  const showRemove = useCallback(async () => {
    setProblem(null);
    setCheck(null);
    try {
      setRemove((await getDisplay(alias)).remove);
    } catch (err: unknown) {
      setProblem(errorMessage(err));
    }
  }, [alias]);
  useEffect(() => {
    if (!askRemove) return;
    heading.current?.focus();
    void showRemove();
    asked.current();
  }, [askRemove, showRemove]);

  const look = async () => {
    setProblem(null);
    setRemove(null);
    try {
      setCheck(await checkDisplay(alias));
    } catch (err: unknown) {
      setCheck(null);
      setProblem(errorMessage(err));
    }
  };
  const start = async (plan: InstallPlan, choice: "set-up" | "remove") => {
    setProblem(null);
    try {
      setRun(await startDisplay(alias, plan.id ?? "", choice));
    } catch (err: unknown) {
      setProblem(errorMessage(err));
    }
    // Either way what was shown is done with: refused, the machine changed, and is looked at anew.
    setCheck(null);
    setRemove(null);
  };
  const cancel = async () => {
    try {
      const i = await cancelDisplay(alias);
      if (!live(i)) await reload().catch(() => {});
      setRun(i);
    } catch (err: unknown) {
      setProblem(errorMessage(err));
    }
  };

  return (
    <section aria-label={`Wall display on ${alias}`} className="install">
      <h4 ref={heading} tabIndex={-1}>
        Wall display
      </h4>
      {!set && !polled && (
        <p className="field-hint">
          Optional. {alias}&apos;s own screen can show what needs you, what is running and what is up next.{" "}
          <a href={`${DOCS}remote-access/#a-wall-display`} target="_blank" rel="noopener noreferrer">
            Learn more about the wall display
          </a>
        </p>
      )}
      {polled ? (
        <>
          <p role="status">{run?.choice === "remove" ? `Removing the wall display from ${alias}…` : `Setting up the wall display on ${alias}…`}</p>
          <Runs install={run!} label="Wall display" />
          {run?.phase !== "checking" && (
            <PendingButton busyLabel="Canceling…" onClick={cancel}>
              Cancel
            </PendingButton>
          )}
        </>
      ) : (
        <>
          {run?.phase === "failed" && (
            <>
              <p role="alert">{run.error}</p>
              <Runs install={run} label="Wall display" />
            </>
          )}
          {wallDisplay === "unfinished" && <p>Its setup didn&apos;t finish: Repair it, or Remove what was written.</p>}
          {wallDisplay === "old-link" && (
            <p>
              Its display link was replaced or revoked, so it shows nothing. Once there is a new one in{" "}
              <SettingsTabLink tab="remote">Remote access</SettingsTabLink>, Repair sends it.
            </p>
          )}
          {set && wallDisplay !== "unfinished" && state && <p role="status">{stateText(state)}</p>}
          <div className="capacity-actions">
            <PendingButton busyLabel={`Checking ${alias}…`} onClick={look}>
              {set ? "Repair" : "Set up"}
              <span className="visually-hidden"> the wall display on {alias}</span>
            </PendingButton>
            {set && (
              <>
                <button type="button" onClick={showRemove}>
                  Remove<span className="visually-hidden"> the wall display from {alias}</span>
                </button>
                <PendingButton busyLabel="Asking…" onClick={readState}>
                  Check the display
                </PendingButton>
              </>
            )}
          </div>
          {check && <Found alias={alias} check={check} onRun={(plan) => start(plan, "set-up")} />}
          {remove && (
            <div role="group" aria-label={`Remove the wall display from ${alias}`}>
              <p>These close its browser and delete its files and that browser&apos;s profile, and nothing else.</p>
              <Commands plan={remove} />
              <PendingButton className="danger" busyLabel="Starting…" onClick={() => start(remove, "remove")}>
                Run these commands
              </PendingButton>
            </div>
          )}
        </>
      )}
      {problem && <p role="alert">{problem}</p>}
    </section>
  );
}

// Found is what a look at the worker found: what is missing, each with its fix, or the commands that set the display up.
function Found({ alias, check, onRun }: { alias: string; check: DisplayCheck; onRun: (plan: InstallPlan) => Promise<void> }) {
  const { plan } = check;
  return (
    <div role="group" aria-label={`A wall display on ${alias}`}>
      {check.missing.length > 0 && (
        <>
          <p role="status">Not yet: {alias} needs this first. Nothing was changed.</p>
          <Problems label="Missing" problems={check.missing} />
        </>
      )}
      {check.warnings.length > 0 && <Problems label="Warnings" problems={check.warnings} />}
      {plan && (
        <>
          <p>
            <strong>Sessions on {alias} can read the display token</strong>, as the display runs as the same user. It opens the wall display and
            nothing else, but that shows the titles of all your repos&apos; work, also of repos not allowed on workers.
          </p>
          <p>
            These run on {alias} as the user you sign in as there, none of them as root, and open the display on its screen at once. Sessions go
            on. The display link for {check.address} is written with its token, which isn&apos;t shown here.
          </p>
          <Commands plan={plan} />
          <PendingButton busyLabel={`Checking ${alias}…`} onClick={() => onRun(plan)}>
            Run these commands
          </PendingButton>
        </>
      )}
    </div>
  );
}

function Problems({ label, problems }: { label: string; problems: DisplayProblem[] }) {
  return (
    <ul aria-label={label}>
      {problems.map((p) => (
        <li key={p.kind + p.text}>
          {label === "Warnings" && (
            <>
              <span className="worker-warning">Warning</span>{" "}
            </>
          )}
          {p.text} {p.fix}
          {(p.kind === "lan" || p.kind === "token") && (
            <>
              {" "}
              <SettingsTabLink tab="remote">Open Remote access</SettingsTabLink>
            </>
          )}
        </li>
      ))}
    </ul>
  );
}

function Commands({ plan }: { plan: InstallPlan }) {
  return (
    <ol aria-label="Commands to run" className="install-runs">
      {plan.commands.map((c) => (
        <li key={c.command}>
          {c.tools.join(", ")}: <code className="worker-command">{c.command}</code>
        </li>
      ))}
    </ol>
  );
}
