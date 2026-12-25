import { type FormEvent, type Ref, useId, useRef, useState } from "react";
import { PendingButton, usePending } from "./Pending";
import { Tip } from "./Tip";

// MachineChange is the numbers that were changed, each as typed ("" is left empty); one left out wasn't.
export interface MachineChange {
  sessions?: string;
  implementers?: string;
}

const DEFAULT_IMPLEMENTERS = 5; // implementers at once on a machine that has none set

const sessionsText = (n: number) => (n > 0 ? String(n) : ""); // 0, only ever the Mac's, is no cap

const edited = (typed: string, saved: string) => (typed === saved ? undefined : typed);

// MachineNumbers is an open machine's sessions at once and implementers at once, side by side, with one Save that shows
// only while either differs from what is saved. What each means is in its tip. noCap says its sessions may be left
// empty, for no cap: the Mac's. save resolves true once saved; refused, what was typed stays. An edit is kept apart
// from the saved numbers, and dropped once typed back to them, so a change made elsewhere shows in a field that isn't being edited.
export function MachineNumbers({
  machine,
  sessions,
  implementers,
  noCap = false,
  readOnly,
  implementersRef,
  save,
}: {
  machine: string; // as a sentence names it: "mini", "the Mac"
  sessions: number;
  implementers: number;
  noCap?: boolean;
  readOnly: boolean;
  implementersRef?: Ref<HTMLInputElement>;
  save: (change: MachineChange) => Promise<boolean>;
}) {
  const [edit, setEdit] = useState<MachineChange>({});
  const [saving, run] = usePending();
  const first = useRef<HTMLInputElement>(null);
  if (readOnly) {
    return (
      <p className="machine-text">
        {sessions > 0 ? `${sessions} sessions at once` : "No cap on sessions at once"}, {implementers} implementers at once
      </p>
    );
  }
  const change: MachineChange = {
    ...(edit.sessions !== undefined && edit.sessions !== sessionsText(sessions) && { sessions: edit.sessions }),
    ...(edit.implementers !== undefined && edit.implementers !== String(implementers) && { implementers: edit.implementers }),
  };
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (Object.keys(change).length === 0) return;
    // Save goes once this is saved: the focus moves off it first, rather than being lost with it.
    if (document.activeElement instanceof HTMLButtonElement) first.current?.focus();
    void run(async () => {
      if (await save(change)) setEdit({});
    });
  };
  return (
    <form aria-label={`Numbers for ${machine}`} className="machine-numbers" onSubmit={submit}>
      <MachineNumber
        label="Sessions at once"
        machine={machine}
        tip={
          noCap
            ? "How many jobs' sessions the Mac runs together, across every repo. Empty is no cap."
            : "How many jobs' sessions the worker runs together, across every repo."
        }
      >
        {(id) => (
          <input
            ref={first}
            id={id}
            type="number"
            min={1}
            required={!noCap}
            placeholder={noCap ? "No cap" : undefined}
            value={edit.sessions ?? sessionsText(sessions)}
            onChange={(e) => setEdit({ ...edit, sessions: edited(e.target.value, sessionsText(sessions)) })}
          />
        )}
      </MachineNumber>
      <MachineNumber
        label="Implementers at once"
        machine={machine}
        tip={`How many implementer subagents a job on the machine runs together, 1 to 10. Empty is ${DEFAULT_IMPLEMENTERS}.`}
      >
        {(id) => (
          <input
            ref={implementersRef}
            id={id}
            type="number"
            min={1}
            max={10}
            placeholder={String(DEFAULT_IMPLEMENTERS)}
            value={edit.implementers ?? String(implementers)}
            onChange={(e) => setEdit({ ...edit, implementers: edited(e.target.value, String(implementers)) })}
          />
        )}
      </MachineNumber>
      {Object.keys(change).length > 0 && (
        <PendingButton type="submit" pending={saving} busyLabel="Saving…">
          Save
        </PendingButton>
      )}
    </form>
  );
}

function MachineNumber({ label, machine, tip, children }: { label: string; machine: string; tip: string; children: (id: string) => React.ReactNode }) {
  const id = useId();
  return (
    <div className="machine-number">
      <label htmlFor={id}>
        {label}
        <span className="visually-hidden"> for {machine}</span>
      </label>
      <Tip about={label.toLowerCase()} text={tip} />
      {children(id)}
    </div>
  );
}
