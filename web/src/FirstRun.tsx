import { useState } from "react";
import { checkWorker } from "./api";
import { JobTerminal } from "./Terminal";

const UNREAD = "The terminal closed, but whether the setup is finished couldn't be read. Press Check again.";

// FirstRun finishes an account's first-run setup on a worker, on the Mac's console: claude runs there in a terminal in
// the account's row (internal/firstrun). The server ends it once the setup is finished and the worker was checked again,
// and onEnded shows what that found. Closing it, or Settings, ends claude there; it can be opened again.
export function FirstRun({ worker, dir, account, onEnded }: { worker: string; dir: string; account: string; onEnded: () => Promise<unknown> }) {
  const [open, setOpen] = useState(false);
  const [note, setNote] = useState(""); // why the button is still here after the terminal
  const start = () => {
    setNote("");
    setOpen(true);
  };
  const ended = async () => {
    setOpen(false);
    try {
      await onEnded();
      setNote("The terminal ended before the setup was finished.");
    } catch {
      setNote(UNREAD);
    }
  };
  // Closed here, no end is heard from the server, and the setup may be finished already: the worker is checked for it.
  const close = () => {
    setOpen(false);
    checkWorker(worker).then(onEnded).catch(() => setNote(UNREAD));
  };
  if (!open) {
    return (
      <>
        <button type="button" onClick={start}>
          First run
        </button>
        {note && <p role="status">{note}</p>}
      </>
    );
  }
  return (
    <div className="first-run">
      <p>Finish Claude's setup here. The terminal closes by itself once it's done.</p>
      <JobTerminal
        jobId={`first-run ${worker} ${dir}`}
        name={`Claude's setup, ${account} on ${worker}`}
        firstRun={{ worker, dir }}
        focusTick={1}
        onEnded={() => void ended()}
      />
      <button type="button" onClick={close}>
        Close terminal
      </button>
    </div>
  );
}
