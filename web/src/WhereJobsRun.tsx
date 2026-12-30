import { type MouseEvent, useId, useRef, useState } from "react";
import { flushSync } from "react-dom";
import type { RepoState } from "./api";
import { MAC_DETAILS, parseSettings, settingsTabId, showMacDetails } from "./hash";
import { MACHINE_KINDS, type MachineKind, kindNamed, orderSaid } from "./machineKinds";
import { usePending } from "./Pending";

// KindsList is a repo's Where jobs run: a row for each kind of machine, with a box that turns it on and buttons that move
// it. The kinds that are on come first, in the order Auto tries them, then those that are off, which have no order. One
// with no machines (present lists the kinds that have some) shows only while it is on. The only kind that is on stays on,
// and with never (the repo's Never use workers is on) the kinds of worker can't be turned on; both say why. It
// says when the Mac leaves the kinds below it next to nothing (MacNote), for which macUncapped is that the Mac has no
// sessions at once of its own. It keeps nothing: onChange gets the whole new order, and value shows it once the host takes it. busy says it is being saved,
// and disables nothing, which would lose the focus.
export function KindsList({
  label,
  value,
  present,
  macUncapped,
  never = false,
  readOnly = false,
  busy = false,
  onLeave,
  onChange,
}: {
  label: string; // its accessible name
  value: MachineKind[];
  present: MachineKind[];
  macUncapped: boolean;
  never?: boolean;
  readOnly?: boolean;
  busy?: boolean;
  onLeave?: () => void; // the note's link was followed to Settings: a popover closes
  onChange: (kinds: MachineKind[]) => void;
}) {
  const id = useId();
  const [changed, setChanged] = useState(false); // a screen reader hears the order after a change, not as the list opens
  const change = (kinds: MachineKind[]) => {
    setChanged(true);
    onChange(kinds);
  };
  const move = (i: number, to: number) => {
    const kinds = [...value];
    kinds.splice(to, 0, ...kinds.splice(i, 1));
    change(kinds);
  };
  const off = MACHINE_KINDS.map((k) => k.kind).filter((k) => !value.includes(k) && present.includes(k));
  return (
    <div className="kinds">
      <ul aria-label={label} aria-busy={busy || undefined}>
        {[...value, ...off].map((kind) => {
          const { name } = kindNamed(kind);
          const i = value.indexOf(kind);
          const on = i >= 0;
          const only = on && value.length === 1;
          const barred = !on && never && kind !== "mac";
          const why = barred ? "Never use workers is on" : only && !readOnly ? "The only one on: turn on another to turn it off" : undefined;
          const arrow = (does: "up" | "down", to: number) => {
            const end = to < 0 || to >= value.length;
            // aria-disabled at an end, not disabled: a kind moved there keeps the focus on the button that moved it.
            return (
              <button
                type="button"
                className="icon-button"
                aria-label={`Move ${name} ${does}`}
                title={`Move ${does}`}
                disabled={readOnly}
                aria-disabled={end || undefined}
                onClick={() => !end && move(i, to)}
              >
                <span aria-hidden="true">{does === "up" ? "↑" : "↓"}</span>
              </button>
            );
          };
          return (
            <li key={kind}>
              <label>
                <input
                  type="checkbox"
                  checked={on}
                  disabled={readOnly || barred}
                  aria-disabled={only || undefined}
                  aria-describedby={why && `${id}-${kind}`}
                  onChange={(e) => {
                    if (only) return;
                    // Its row goes with it when it has no machines: the focus moves to a row beside it.
                    if (on && !present.includes(kind)) {
                      const row = e.currentTarget.closest("li");
                      (row?.nextElementSibling ?? row?.previousElementSibling)?.querySelector("input")?.focus();
                    }
                    change(on ? value.filter((k) => k !== kind) : [...value, kind]);
                  }}
                />
                {name}
              </label>
              {why && (
                <span id={`${id}-${kind}`} className="kind-why">
                  {why}
                </span>
              )}
              {on && value.length > 1 && (
                <span className="kind-moves">
                  {arrow("up", i - 1)}
                  {arrow("down", i + 1)}
                </span>
              )}
            </li>
          );
        })}
      </ul>
      {macUncapped && value.includes("mac") && <MacNote below={value.slice(value.indexOf("mac") + 1)} onLeave={onLeave} />}
      <span role="status" aria-label={`${label}: the order`} className="visually-hidden">
        {changed && `Auto runs on ${orderSaid(value)}`}
      </span>
    </div>
  );
}

// MacNote says that the kinds below the Mac are seldom used, as it takes every job while it has no limit, and links to
// where one is set.
function MacNote({ below, onLeave }: { below: MachineKind[]; onLeave?: () => void }) {
  if (below.length === 0) return null;
  const show = (e: MouseEvent) => {
    if (e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    e.preventDefault();
    onLeave?.();
    const tab = parseSettings(window.location.hash);
    flushSync(showMacDetails); // the link is hidden with what it is in, so the focus can move
    // From another tab the focus goes to the Workers tab, as SettingsTabLink's does; on it, the Mac's line takes it.
    if (tab !== null && tab !== "workers") document.getElementById(settingsTabId("workers"))?.focus();
  };
  return (
    <p role="note" aria-label="The Mac has no limit" className="kinds-note">
      {below.map((k) => kindNamed(k).name).join(" and ")} are used only when the Mac is slow or low on memory, as
      the Mac has no sessions at once of its own.{" "}
      <a href={MAC_DETAILS} onClick={show}>
        Set a limit
      </a>
    </p>
  );
}

// useSavedAtOnce is a KindsList whose every change is saved at once with save. It shows the order chosen while that is
// being saved, then the saved one, which is the old one again when save rejects: save says why itself. One save runs at a time, and a change made
// meanwhile is saved after it, whether or not that one could be: the last one is what stays.
export function useSavedAtOnce(saved: MachineKind[], save: (kinds: MachineKind[]) => Promise<unknown>) {
  const [chosen, setChosen] = useState<MachineKind[] | null>(null);
  const next = useRef<MachineKind[] | null>(null); // chosen, and not sent yet
  const [busy, run] = usePending();
  const onChange = (kinds: MachineKind[]) => {
    setChosen(kinds);
    next.current = kinds;
    void run(async () => {
      while (next.current) {
        const sending = next.current;
        next.current = null;
        try {
          await save(sending);
        } catch {
          // the host has said why
        }
      }
      setChosen(null);
    });
  };
  return { value: chosen ?? saved, busy, onChange };
}

// macUncapped says whether the Mac has no sessions at once of its own, as the repo's machines have it.
export const macUncapped = (repo: RepoState): boolean => repo.machines.some((m) => m.kind === "mac" && m.sessionsAtOnce === 0);

// offersWorkers says whether Where jobs run shows for the repo, in its settings and on its card: there is a worker, or it
// is set to use them.
export function offersWorkers(repo: RepoState): boolean {
  return repo.machines.some((m) => m.worker !== "") || repo.autoRunsOn.some((k) => k !== "mac");
}
