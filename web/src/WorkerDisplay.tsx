import { type ReactNode, useCallback, useEffect, useRef, useState } from "react";
import {
  cancelDisplay,
  checkDisplay,
  type DisplayCheck,
  type DisplayProblem,
  type DisplayState,
  type DisplayTheme,
  getDisplay,
  getDisplayState,
  type Install,
  type InstallPlan,
  setDisplayTheme,
  startDisplay,
  type Worker,
} from "./api";
import { DOCS } from "./docs";
import { Field } from "./Field";
import { useFollow } from "./follow";
import { installing, Runs } from "./InstallTools";
import { errorMessage, PendingButton, usePending } from "./Pending";
import { SettingsTabLink } from "./SettingsTabLink";

const BROWSER = {
  open: "Its browser is open.",
  waiting: "It is waiting for the Mac to answer, and opens then.",
  closed: "Its browser isn't running: Repair opens it.",
};

// stateText is how the worker's wall display is now, and when that machine last read what it shows.
const stateText = (s: DisplayState) =>
  `${BROWSER[s.browser]} ${s.lastRead ? `It last read what it shows at ${new Date(s.lastRead).toLocaleString()}.` : "It hasn't read what it shows since Code Factory started."}`;

const THEMES: Record<DisplayTheme, string> = { device: "Match the device", light: "Light", dark: "Dark" };

// WorkerDisplay is the wall display on a worker's own screen (ADR 0020), by the rules an install has: Set up looks at the
// machine and names what is missing, or shows the commands, which a second click runs by their plan's ID. Once set up it
// says how the display is, with Repair, the same again, and Remove. askRemove is set when the worker's own Remove asks for
// the display to go first: its commands then open here, once, and onAsked clears it.
export function WorkerDisplay({ worker, reload, askRemove, onAsked }: { worker: Worker; reload: () => Promise<unknown>; askRemove: boolean; onAsked: () => void }) {
  const { alias, wallDisplay } = worker;
  const { state: run, running, ending, problem, act, setProblem } = useFollow<Install>(alias, {
    read: async () => (await getDisplay(alias)).install,
    running: installing,
    takesOn: (i) => installing(i) || i.phase === "failed",
    onEnd: () => reload(),
  });
  const [check, setCheck] = useState<DisplayCheck | null>(null); // what a click on Set up or Repair found
  const [remove, setRemove] = useState<InstallPlan | null>(null); // the commands a click on Remove showed
  const [state, setState] = useState<DisplayState | null>(null);
  const [firstTheme, setFirstTheme] = useState<DisplayTheme>("device"); // the one to set it up with, while there is no display
  const heading = useRef<HTMLHeadingElement>(null);
  const asked = useRef(onAsked);
  asked.current = onAsked;

  const readState = useCallback(async () => {
    setState(null);
    setState(await getDisplayState(alias));
  }, [alias]);

  const set = wallDisplay !== undefined;
  useEffect(() => {
    if (set) setFirstTheme("device"); // a Remove forgets the choice: the next Set up starts anew
  }, [set]);

  // How it is, asked once the details open and after each run.
  useEffect(() => {
    if (set && !running) readState().catch(() => {}); // Check the display says why
  }, [set, running, readState]);

  const showRemove = useCallback(async () => {
    setProblem(null);
    setCheck(null);
    try {
      setRemove((await getDisplay(alias)).remove);
    } catch (err: unknown) {
      setProblem(errorMessage(err));
    }
  }, [alias, setProblem]);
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
    let unsaved: string | undefined;
    await act(async () => {
      const r = await startDisplay(alias, plan.id ?? "", choice, choice === "set-up" && !set ? firstTheme : undefined);
      unsaved = r.unsaved;
      return r.install;
    });
    if (unsaved) setProblem(unsaved);
    // Either way what was shown is done with: refused, the machine changed, and is looked at anew.
    setCheck(null);
    setRemove(null);
  };

  return (
    <section aria-label={`Wall display on ${alias}`} className="install">
      <h4 ref={heading} tabIndex={-1}>
        Wall display
      </h4>
      {!set && !running && (
        <p className="field-hint">
          Optional. {alias}&apos;s own screen can show what needs you, what is running and what is up next.{" "}
          <a href={`${DOCS}wall-display/`} target="_blank" rel="noopener noreferrer">
            Learn more about the wall display
          </a>
        </p>
      )}
      {set && !(running && run?.choice === "remove") && <SavedTheme alias={alias} value={worker.wallDisplayTheme ?? "device"} reload={reload} />}
      {running ? (
        <>
          <p role="status">{run?.choice === "remove" ? `Removing the wall display from ${alias}…` : `Setting up the wall display on ${alias}…`}</p>
          <Runs install={run!} label="Wall display" />
          {run?.phase !== "checking" && (
            <PendingButton busyLabel="Canceling…" disabled={ending} onClick={() => act(() => cancelDisplay(alias))}>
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
          {check && (
            <Found alias={alias} check={check} onRun={(plan) => start(plan, "set-up")}>
              {!set && <ThemeField value={firstTheme} onChange={setFirstTheme} />}
            </Found>
          )}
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

// SavedTheme is the theme of a wall display that is set up. It saves as it is picked; a refusal shows in place.
function SavedTheme({ alias, value, reload }: { alias: string; value: DisplayTheme; reload: () => Promise<unknown> }) {
  const [saving, run] = usePending();
  const [problem, setProblem] = useState<string | null>(null);
  const [picked, setPicked] = useState<DisplayTheme | null>(null); // the one being saved
  const pick = (theme: DisplayTheme) =>
    void run(async () => {
      setProblem(null);
      setPicked(theme);
      try {
        await setDisplayTheme(alias, theme);
        await reload();
      } catch (err: unknown) {
        setProblem(errorMessage(err));
      } finally {
        setPicked(null);
      }
    });
  return (
    <>
      <ThemeField value={picked ?? value} disabled={saving} onChange={pick} />
      {problem && <p role="alert">{problem}</p>}
    </>
  );
}

function ThemeField({ value, disabled, onChange }: { value: DisplayTheme; disabled?: boolean; onChange: (theme: DisplayTheme) => void }) {
  return (
    <Field label="Light or dark" hint="In night hours it still dims. You can change this at any time, and the screen follows within seconds.">
      {(id) => (
        <select id={id} value={value} disabled={disabled} onChange={(e) => onChange(e.target.value as DisplayTheme)}>
          {Object.entries(THEMES).map(([theme, name]) => (
            <option key={theme} value={theme}>
              {name}
            </option>
          ))}
        </select>
      )}
    </Field>
  );
}

// Found is what a look at the worker found: what is missing, each with its fix, or the commands that set the display up, with
// children, what is chosen for it, before the button that runs them.
function Found({ alias, check, onRun, children }: { alias: string; check: DisplayCheck; onRun: (plan: InstallPlan) => Promise<void>; children?: ReactNode }) {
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
          {children}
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
