import { useState } from "react";
import { checkWorker } from "./api";
import { JobTerminal } from "./Terminal";

// FirstRun finishes an account's first-run setup on a worker, on the Mac's console: claude runs there in a terminal in
// the account's row (internal/firstrun). The server ends it once the setup is finished and the worker was checked again,
// and onEnded shows what that found. Closing it, or Settings, ends claude there; it can be opened again.
export function FirstRun({ worker, dir, account, onEnded }: { worker: string; dir: string; account: string; onEnded: () => Promise<unknown> }) {
  const [open, setOpen] = useState(false);
  const [unfinished, setUnfinished] = useState(false); // it ended, and the problem is still there
  const start = () => {
    setUnfinished(false);
    setOpen(true);
  };
  const ended = async () => {
    setOpen(false);
    await onEnded();
    setUnfinished(true);
  };
  // Closed here, no end is heard from the server, and the setup may be finished already: the worker is checked for it.
  const close = () => {
    setOpen(false);
    checkWorker(worker).then(onEnded).catch(() => {}); // Check again says why it couldn't be
  };
  if (!open) {
    return (
      <>
        <button type="button" onClick={start}>
          First run
        </button>
        {unfinished && <p role="status">The terminal ended before the setup was finished.</p>}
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
