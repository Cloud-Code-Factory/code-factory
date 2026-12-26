import { createContext, useContext, useEffect, useRef, useState } from "react";
import { loadedTerminal, loadTerminal } from "./loadTerminal";
import { reloadPage } from "./reload";

// Every view imports this module, for TerminalAllowed or the terminal, so it holds no xterm: the live terminal itself
// (LiveTerminal.tsx) downloads when one first opens (loadTerminal.ts).

// outcome is how the job stands now, from the page's state: once its session has ended, the terminal says how the
// job ended and why (a failed job's window is closed by code-factory, so the terminal is where you see it go).
export type Outcome = { status: string; error?: string; live: boolean };

export type TerminalProps = {
  jobId: string;
  name: string;
  outcome?: Outcome;
  focusTick?: number;
  onFocused?: () => void;
  fullScreen?: boolean; // its window covers the page, as every window opened on a phone does
  onEnded?: () => void;
  tmuxWindow?: string;
  tmuxWorker?: string; // the worker tmuxWindow is on; none for the Mac's
  blankTerminal?: string;
  firstRun?: { worker: string; dir: string }; // claude on worker, for the account whose config folder there is dir (FirstRun.tsx)
  copyNotice?: boolean; // say what each copy came to: for a shell, since Claude Code says so itself in its own windows
  claude?: boolean; // Claude Code runs in it: on a touch screen, two quick spaces type a full stop (doubleSpace.ts)
};

// TerminalAllowed is whether this device may use the terminal: not a remote device, unless the config allows it.
export const TerminalAllowed = createContext(true);

// JobTerminal is the terminal the page shows: the live terminal (LiveTerminal) where TerminalAllowed, else a note
// in its place saying it isn't available from this device.
export function JobTerminal(props: TerminalProps) {
  const allowed = useContext(TerminalAllowed);
  if (!allowed) {
    return (
      <section aria-label={`Terminal: ${props.name}`} className="terminal">
        <p role="status">The live terminal isn't available from another device. Everything else works here.</p>
      </section>
    );
  }
  return <LoadingTerminal {...props} />;
}

// LoadingTerminal shows the live terminal once its code is here, and until then says it is loading, or that it couldn't
// be loaded. A focusTick that arrives meanwhile isn't reported (onFocused), so it is still pending when the live terminal
// mounts, which then takes the keyboard. But once you go to a field to type meanwhile, the request is dropped: the
// terminal mustn't take the keyboard, and what you type, from it when it turns up.
function LoadingTerminal(props: TerminalProps) {
  const [Live, setLive] = useState(loadedTerminal);
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    if (Live) return;
    let shown = true;
    loadTerminal().then(
      (loaded) => shown && setLive(() => loaded),
      () => shown && setFailed(true),
    );
    return () => {
      shown = false;
    };
  }, [Live]);

  const { focusTick = 0 } = props;
  const dropFocus = useRef(props.onFocused);
  dropFocus.current = props.onFocused;
  useEffect(() => {
    if (Live || focusTick === 0) return;
    const typing = (e: FocusEvent) => {
      if (e.target instanceof Element && e.target.matches("input, select, textarea")) dropFocus.current?.();
    };
    document.addEventListener("focusin", typing);
    return () => document.removeEventListener("focusin", typing);
  }, [Live, focusTick]);

  if (Live) return <Live {...props} />;
  return (
    <section aria-label={`Terminal: ${props.name}`} className="terminal">
      <p role="status">
        {failed
          ? "The terminal couldn't load. Code Factory may have been updated since this page opened, or the connection dropped: reload the page to try again."
          : "Loading the terminal…"}
      </p>
      {failed && (
        <button type="button" className="terminal-reload" onClick={reloadPage}>
          Reload the page
        </button>
      )}
    </section>
  );
}
