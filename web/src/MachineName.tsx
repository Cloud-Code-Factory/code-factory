import type { WorkerHealth } from "./generated/server";
import { MachineIcon, type WorkerKind } from "./MachineIcon";
import { healthWords } from "./sharedWords";

// MachineName is a machine's name behind a dot for how it is and the icon of its kind, in a phone's Overview and on the
// wall display. No worker says the Mac. The dot's colour is the stylesheet's (console.css, display.css), by the
// data-health of the element it is in. A worker that is OK has only its dot to say so, so a screen reader hears it there;
// the caller has a word for any other health. kind is as MachineIcon's.
//
// It goes in an element of its own that is a flex row, whose name alone is cut or wraps.
export function MachineName({ worker, kind, health }: { worker?: string; kind?: WorkerKind; health?: WorkerHealth["health"] }) {
  return (
    <>
      <span className="dot" {...(worker && health === "ok" ? { role: "img", "aria-label": healthWords.ok } : { "aria-hidden": true })} />
      <MachineIcon worker={worker} kind={kind} tooltip={false} />
      <span className="machine-label">{worker || "The Mac"}</span>
    </>
  );
}
