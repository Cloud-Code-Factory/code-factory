// The taskbar: a button per window, minimized or not, and one per tmux window code-factory doesn't own that isn't
// open yet, in one A to Z order by name (Desktop.tsx sorts them, with order.ts). A click shows a window (or minimizes the one in front); a window waiting on you shows a badge, and
// flashes when it starts waiting. Written fresh after the console's Taskbar (SOURCE.md), cut down: no spaces, laptop
// marks, tints or reordering tmux windows by dragging.

export interface TaskItem {
  key: string;
  label: string;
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
      {items.map((it) => (
        <button
          key={it.key}
          type="button"
          className="task"
          aria-label={`${it.label}${it.attention ? ", needs you" : ""}${it.min ? ", minimized" : ""}${it.open ? "" : ", not open"}`}
          aria-current={it.front || undefined}
          title={it.open ? `${it.label}: show or minimize` : `${it.label}: open (a tmux window Code Factory doesn't own)`}
          data-min={it.min || undefined}
          data-open={it.open}
          data-attention={it.attention || undefined}
          data-flash={it.flash || undefined}
          onClick={() => onActivate(it.key)}
        >
          <span className="task-label">{it.label}</span>
          {it.attention && (
            <span className="badge" data-badge title="Needs you" aria-hidden>
              !
            </span>
          )}
        </button>
      ))}
    </div>
  );
}
