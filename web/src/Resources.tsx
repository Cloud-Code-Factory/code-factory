import { useEffect, useId, useRef, useState } from "react";
import type { MachineUse, TreeUse, WorkerMachine } from "./api";
import { useNarrow } from "./desktop/narrow";

// Resource use as the console shows it: the machines' figures in the header (with workers, a Machines chip that opens
// to each machine's), and
// each job's or blank terminal's on its row, a job on a worker with its worker's name. Current values only; the server reads them when the page asks for the state.

// formatBytes is a size in GB, or in MB under one GB.
export function formatBytes(n: number): string {
  const gb = n / 1024 ** 3;
  if (gb >= 10) return `${Math.round(gb)} GB`;
  if (gb >= 1) return `${gb.toFixed(1)} GB`;
  const mb = n / 1024 ** 2;
  return mb >= 10 ? `${Math.round(mb)} MB` : `${mb.toFixed(1)} MB`;
}

// formatCPU is a CPU figure, or a placeholder (not 0%) when there is none yet: it needs two readings.
function formatCPU(cpu?: number): string {
  return cpu === undefined ? "–" : `${Math.round(cpu)}%`;
}

// formatUse is a process tree's figures, compactly: "CPU 140% · 2.1 GB", or "CPU – · 2.1 GB" before its second reading.
export function formatUse(u: TreeUse): string {
  return `CPU ${formatCPU(u.cpuPercent)} · ${formatBytes(u.memoryBytes)}`;
}

// UseFigures is a job's or blank terminal's figures on its row; nothing when it has none (no live process).
export function UseFigures({ use }: { use?: TreeUse }) {
  if (!use) return null;
  return <span className="use"> {formatUse(use)}</span>;
}

// MachineFigures is the header's: a machine's CPU over all cores (a placeholder until the second reading), memory
// used of the total, and memory pressure (left out when it can't be read), amber or red as the server's level says.
// With no workers it is this machine's figures, unnamed. With workers it is one Machines chip, as wide however many
// there are: this machine's CPU and memory, then the count of workers, coloured by the worst level of any machine and
// naming that machine. The chip opens a popover listing every machine's figures, this one first; a worker whose figures
// can't be read is listed and says so.
// On a narrow screen (a phone), with or without workers, it is one compact chip: CPU and memory used as percents,
// and "+N" for N workers, opening to the same popover (with no workers, this machine's figures alone).
export function MachineFigures({
  machine,
  workers = [],
}: {
  machine?: MachineUse;
  workers?: WorkerMachine[];
}) {
  const narrow = useNarrow();
  if (narrow && (machine || workers.length > 0))
    return <MachinesChip machine={machine} workers={workers} compact />;
  if (workers.length === 0)
    return machine ? <Figures label="Resource use" machine={machine} /> : null;
  return <MachinesChip machine={machine} workers={workers} />;
}

const levels: Record<string, number> = { warn: 1, critical: 2 };

// worst is the worst level of any machine and the machines at it, this one first; none while every machine is normal.
function worst(
  machine: MachineUse | undefined,
  workers: WorkerMachine[],
): { level?: "warn" | "critical"; names: string[] } {
  const all = [
    { name: "The Mac", level: machine?.level },
    ...workers.map((w) => ({ name: w.worker, level: w.machine?.level })),
  ];
  const top = Math.max(0, ...all.map((m) => levels[m.level ?? ""] ?? 0));
  if (top === 0) return { names: [] };
  const at = all.filter((m) => (levels[m.level ?? ""] ?? 0) === top);
  return {
    level: top === 2 ? "critical" : "warn",
    names: at.map((m) => m.name),
  };
}

// memoryPercent is the share of memory used, rounded: "66%".
function memoryPercent(m: MachineUse): string {
  if (m.memoryTotalBytes <= 0) return "–";
  return `${Math.round((m.memoryUsedBytes / m.memoryTotalBytes) * 100)}%`;
}

function MachinesChip({
  machine,
  workers,
  compact = false,
}: {
  machine?: MachineUse;
  workers: WorkerMachine[];
  // compact is the phone's chip: percents and a count of workers, no GB figures, the worst worker named only in its
  // accessible name and title.
  compact?: boolean;
}) {
  const [open, setOpen] = useState(false);
  const wrap = useRef<HTMLDivElement>(null);
  const button = useRef<HTMLButtonElement>(null);
  const id = useId();

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      setOpen(false);
      button.current?.focus();
    };
    // pointerdown as well as mousedown: iOS Safari sends no mousedown for a tap on plain content, so a phone's tap
    // outside the compact chip's popover would not close it.
    const onDown = (e: Event) => {
      if (wrap.current && !wrap.current.contains(e.target as Node))
        setOpen(false);
    };
    document.addEventListener("keydown", onKey);
    document.addEventListener("pointerdown", onDown);
    document.addEventListener("mousedown", onDown);
    return () => {
      document.removeEventListener("keydown", onKey);
      document.removeEventListener("pointerdown", onDown);
      document.removeEventListener("mousedown", onDown);
    };
  }, [open]);

  const { level, names } = worst(machine, workers);
  const count = `${workers.length} ${workers.length === 1 ? "worker" : "workers"}`;
  const summary = level
    ? `${names.join(", ")}: ${level}`
    : "every machine normal";
  // The chip names the worst machine when it is a worker: this machine's figures are on the chip already.
  const shown = level && names[0] !== "The Mac" ? names : [];
  const compactText = [
    ...(machine ? [formatCPU(machine.cpuPercent), memoryPercent(machine)] : []),
    ...(workers.length > 0 ? [`+${workers.length}`] : []),
  ].join(" · ");
  const compactLabel = [
    ...(machine
      ? [
          `CPU ${formatCPU(machine.cpuPercent)}`,
          `memory ${memoryPercent(machine)}`,
        ]
      : []),
    ...(workers.length > 0 ? [count] : []),
    ...(shown.length > 0 ? [`${shown.join(", ")}: ${level}`] : []),
  ].join(", ");

  return (
    <div className="machines-wrap" ref={wrap}>
      <button
        ref={button}
        type="button"
        className={`machine-use machines-chip${compact ? " compact" : ""}`}
        data-level={level}
        aria-label={compact ? `Machines: ${compactLabel}` : "Machines"}
        title={`Machines: ${summary}. ${compact ? "Tap" : "Click"} for every machine's figures.`}
        aria-expanded={open}
        aria-controls={`${id}-popover`}
        onClick={() => setOpen((o) => !o)}
      >
        {compact ? (
          compactText
        ) : (
          <>
            {shown.length > 0 && (
              <strong>
                {shown[0]}
                {shown.length > 1 && ` +${shown.length - 1}`}: {level} ·
              </strong>
            )}
            {machine && (
              <>
                <span>CPU {formatCPU(machine.cpuPercent)}</span>
                <span>
                  {formatBytes(machine.memoryUsedBytes)} /{" "}
                  {formatBytes(machine.memoryTotalBytes)}
                </span>
              </>
            )}
            <span>· {count}</span>
          </>
        )}
      </button>
      {/* Screen readers hear a change of the worst level without opening the chip. */}
      <span role="status" aria-label="Machines" className="visually-hidden">
        {summary}
      </span>
      {open && (
        <div
          id={`${id}-popover`}
          className={`machines-popover${compact ? " compact" : ""}`}
        >
          {machine ? (
            <Figures label="Resource use" name="The Mac" machine={machine} />
          ) : (
            <Unread label="Resource use" name="The Mac" />
          )}
          {workers.map((w) =>
            w.machine ? (
              <Figures
                key={w.worker}
                label={`Resource use on ${w.worker}`}
                name={w.worker}
                machine={w.machine}
              />
            ) : (
              <Unread
                key={w.worker}
                label={`Resource use on ${w.worker}`}
                name={w.worker}
              />
            ),
          )}
        </div>
      )}
    </div>
  );
}

function Unread({ label, name }: { label: string; name: string }) {
  return (
    <p className="machine-use" role="status" aria-label={label}>
      <strong>{name}</strong> <span>figures can't be read</span>
    </p>
  );
}

function Figures({
  label,
  name,
  machine,
}: {
  label: string;
  name?: string;
  machine: MachineUse;
}) {
  return (
    <p
      className="machine-use"
      role="status"
      aria-label={label}
      data-level={machine.level}
    >
      {name && <strong>{name}</strong>}{" "}
      <span>CPU {formatCPU(machine.cpuPercent)}</span>{" "}
      <span>
        {formatBytes(machine.memoryUsedBytes)} /{" "}
        {formatBytes(machine.memoryTotalBytes)}
      </span>{" "}
      {machine.pressure && <span>pressure {machine.pressure}</span>}
    </p>
  );
}
