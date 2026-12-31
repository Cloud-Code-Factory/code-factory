import { MachineIcon } from "../MachineIcon";

// The taskbar: a button per window, minimized or not, and one per tmux window code-factory doesn't own that isn't
// open yet, in one A to Z order by name (Desktop.tsx sorts them, with order.ts). A click shows a window (or minimizes the one in front); a window waiting on you shows a badge, and
// flashes when it starts waiting. A window has its machine's icon before its name, and one on a worker the worker in a tag after it; the name is cut short first
// (console.css). Written fresh after the console's Taskbar (SOURCE.md), cut down: no spaces, laptop
// marks, tints or reordering tmux windows by dragging.

export interface TaskItem {
  key: string;
  name: string;
  worker?: string; // the worker it runs on; none on this machine
  min: boolean;
  front: boolean;
  open: boolean; // on the desktop (an unowned tmux window isn't until it's picked)
  attention?: boolean;
  flash?: boolean;
}

export function Taskbar({ items, onActivate }: { items: TaskItem[]; onActivate: (key: string) => void }) {
  if (items.length === 0) return null;
  return (
    <div role="toolbar" aria-label="Windows" className="taskbar">
      {items.map((it) => {
        const full = it.worker ? `${it.name} on ${it.worker}` : it.name;
        return (
          <button
            key={it.key}
            type="button"
            className="task"
            aria-label={`${full}${it.attention ? ", needs you" : ""}${it.min ? ", minimized" : ""}${it.open ? "" : ", not open"}`}
            aria-current={it.front || undefined}
            title={it.open ? `${full}: show or minimize` : `${full}: open (a tmux window Code Factory doesn't own)`}
            data-min={it.min || undefined}
            data-open={it.open}
            data-attention={it.attention || undefined}
            data-flash={it.flash || undefined}
            onClick={() => onActivate(it.key)}
          >
            <MachineIcon worker={it.worker} tooltip={false} />
            <span className="task-label">{it.name}</span>
            {it.worker && <span className="task-worker">{it.worker}</span>}
            {it.attention && (
              <span className="badge" data-badge title="Needs you" aria-hidden>
                !
              </span>
            )}
          </button>
        );
      })}
    </div>
  );
}
