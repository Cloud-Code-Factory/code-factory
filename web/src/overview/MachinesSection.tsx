import type { MachineUse, State } from "../api";
import { memoryUsed } from "../Resources";
import { healthWords, machineUse } from "../sharedWords";

// MachinesSection is a line for the Mac and one for each worker, with its CPU and memory now, as the header's chip has
// them, and how a worker is. A worker with no current figures keeps its line, with placeholders.
export function MachinesSection({ state }: { state: State }) {
  return (
    <section aria-labelledby="overview-machines">
      <h2 id="overview-machines">Machines</h2>
      <ul className="overview-lines">
        <li>
          <strong>The Mac</strong> <Figures machine={state.machine} />
        </li>
        {state.workerHealth?.map((w) => (
          <li key={w.worker} data-attention={w.health === "problem" || undefined}>
            <strong>{w.worker}</strong> <span>{healthWords[w.health]}</span>{" "}
            <Figures machine={state.workerMachines?.find((m) => m.worker === w.worker)?.machine} />
          </li>
        ))}
      </ul>
    </section>
  );
}

// Figures are coloured by the server's level, which a screen reader hears.
function Figures({ machine }: { machine?: MachineUse }) {
  const cpu = machine?.cpuPercent;
  return (
    <span className="overview-figures" data-level={machine?.level}>
      {machineUse(cpu === undefined ? undefined : Math.round(cpu), machine && memoryUsed(machine))}
      {machine?.level && <span className="visually-hidden"> {machine.level}</span>}
    </span>
  );
}
