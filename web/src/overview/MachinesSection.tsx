import type { MachineUse, State } from "../api";
import { MachineName } from "../MachineName";
import { thisMonth } from "../money";
import { memoryUsed } from "../Resources";
import { healthWords, machineUse } from "../sharedWords";

// MachinesSection is a line for the Mac and one for each worker, with its CPU and memory now, as the header's chip has
// them, how it is (a dot, and a word for a worker that isn't OK), and what a cloud worker has used this month. A worker with
// no current figures keeps its line, with placeholders; a usage that isn't known has none. The Mac's dot is grey while it is
// slow, which the banner over the page puts in words.
export function MachinesSection({ state }: { state: State }) {
  return (
    <section aria-labelledby="overview-machines">
      <h2 id="overview-machines">Machines</h2>
      <ul className="overview-lines">
        <li data-health={state.macSlow ? "slow" : "ok"}>
          <strong>
            <MachineName />
          </strong>{" "}
          <Figures machine={state.machine} />
        </li>
        {state.workerHealth?.map((w) => (
          <li key={w.worker} data-health={w.health} data-attention={w.health === "problem" || undefined}>
            <strong>
              <MachineName worker={w.worker} kind={w.kind} health={w.health} />
            </strong>{" "}
            {w.health !== "ok" && (
              <>
                <span>{healthWords[w.health]}</span>{" "}
              </>
            )}
            <Figures machine={state.workerMachines?.find((m) => m.worker === w.worker)?.machine} />
            {w.usageCents !== undefined && (
              <>
                {" "}
                <span className="overview-usage">{thisMonth(w.usageCents)}</span>
              </>
            )}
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
