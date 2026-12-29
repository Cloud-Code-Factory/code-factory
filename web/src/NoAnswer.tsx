import { useState } from "react";
import { useConsole } from "./consoleState";
import { PendingButton } from "./Pending";
import { page } from "./token";

// CHECKING_MS is how long Refresh says "Checking…" at least: a stopped Code Factory refuses the connection at once, and
// the click would seem to do nothing.
const CHECKING_MS = 500;

// NoAnswer is what the console shows in place of everything else when Code Factory doesn't answer: on the Mac's own
// console (a loopback address), that it isn't running; on another device, that it can't be reached, and what may be why,
// as the page can't tell. Refresh reads the state again at once, and doesn't reload the page: where there is no service
// worker, that would give the browser's own error page. The service worker (web/public/sw.js) says the same, in the same
// words, when the console's page itself can't be loaded.
export function NoAnswer() {
  const { refresh } = useConsole();
  const [still, setStill] = useState(false);
  const check = async () => {
    setStill(false);
    await Promise.all([refresh(), new Promise((done) => setTimeout(done, CHECKING_MS))]);
    setStill(true); // an answer has taken this message down by now
  };
  return (
    <div className="no-answer">
      <div role="status">
        {onLoopback() ? (
          <p>Code Factory isn&apos;t running. Open it from Applications to continue.</p>
        ) : (
          <>
            <h2>Can&apos;t reach Code Factory</h2>
            <p>The Mac may be asleep or offline, Code Factory may not be running there, or this device may be offline.</p>
          </>
        )}
      </div>
      <p>This page checks again every few seconds.</p>
      <div className="no-answer-refresh">
        <PendingButton busyLabel="Checking…" onClick={check}>
          Refresh
        </PendingButton>
        <span aria-live="polite">{still && "Still no answer."}</span>
      </div>
    </div>
  );
}

const onLoopback = () => /^(localhost|127(\.\d+){3}|\[::1\])$/.test(page.hostname());
