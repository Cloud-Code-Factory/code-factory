import { fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { App } from "./App";
import { formatBytes, formatUse } from "./Resources";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { jobRows, showView } from "./test/views";
import { screenWidth } from "./test/screen";
import { resetTerminals, sizeTheDesk } from "./test/fakeTerminal";
import { job, repo, terminal, workerMachine } from "./test/builders";

const GB = 1024 ** 3;
// worker is a worker machine's figures at normal pressure: CPU, and memory used of the total in GB.
const worker = (cpuPercent: number, used: number, total: number) => ({
  cpuPercent,
  memoryUsedBytes: Math.round(used * GB),
  memoryTotalBytes: Math.round(total * GB),
  pressure: "normal" as const,
});
const widgets = repo("acme/widgets", { folder: "/repos/widgets" });

const working = job({ id: "j1", numbers: [3], name: "widgets-3", started: "2026-12-18T12:00:00Z" });

const shell = terminal({ id: "t1", created: "2026-12-18T12:00:00Z" });

beforeEach(() => {
  window.localStorage.clear();
  resetTerminals();
  sizeTheDesk(1200, 800);
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
});
afterEach(() => vi.restoreAllMocks());

describe("formatting", () => {
  it("shows a process tree's CPU in core-percent and its memory compactly", () => {
    expect(formatUse({ cpuPercent: 140.4, memoryBytes: 2.1 * GB })).toBe(
      "CPU 140% · 2.1 GB",
    );
    expect(formatUse({ cpuPercent: 0, memoryBytes: 300 * 1024 ** 2 })).toBe(
      "CPU 0% · 300 MB",
    );
  });
  it("shows a placeholder, not 0%, for a process tree's CPU before its second reading", () => {
    expect(formatUse({ memoryBytes: 300 * 1024 ** 2 })).toBe("CPU – · 300 MB");
  });
  it("formats bytes", () => {
    expect(formatBytes(16 * GB)).toBe("16 GB");
    expect(formatBytes(512 * 1024)).toBe("0.5 MB");
  });
});

describe("resource use", () => {
  it("shows the machine's CPU, memory and memory pressure in the header", async () => {
    installFakeApi({
      repos: [widgets],
      machine: {
        cpuPercent: 37.4,
        memoryUsedBytes: 6 * GB,
        memoryTotalBytes: 16 * GB,
        pressure: "normal",
      },
    });
    render(<App />);
    const use = await screen.findByRole("status", { name: "Resource use" });
    expect(use.closest("header")).not.toBeNull();
    expect(use).toHaveTextContent("CPU 37%");
    expect(use).toHaveTextContent("6.0 GB / 16 GB");
    expect(use).toHaveTextContent("pressure normal");
    expect(use).not.toHaveAttribute("data-level");
  });

  it("shows a placeholder, not 0%, before the second reading", async () => {
    installFakeApi({
      repos: [widgets],
      machine: {
        memoryUsedBytes: 6 * GB,
        memoryTotalBytes: 16 * GB,
        pressure: "normal",
      },
    });
    render(<App />);
    const use = await screen.findByRole("status", { name: "Resource use" });
    expect(use).toHaveTextContent("CPU –");
    expect(use).not.toHaveTextContent("0%");
  });

  it("leaves the memory pressure out when it is unknown", async () => {
    installFakeApi({
      repos: [widgets],
      machine: {
        cpuPercent: 10,
        memoryUsedBytes: 6 * GB,
        memoryTotalBytes: 16 * GB,
      },
    });
    render(<App />);
    const use = await screen.findByRole("status", { name: "Resource use" });
    expect(use).toHaveTextContent("6.0 GB / 16 GB");
    expect(use).not.toHaveTextContent("pressure");
  });

  it("shows the machine's figures in the header on the setup screen too", async () => {
    installFakeApi({
      config: { status: "missing" },
      repos: [],
      machine: {
        cpuPercent: 12,
        memoryUsedBytes: 6 * GB,
        memoryTotalBytes: 16 * GB,
        pressure: "normal",
      },
    });
    render(<App />);
    const use = await screen.findByRole("status", { name: "Resource use" });
    expect(use.closest("header")).not.toBeNull();
    expect(use).toHaveTextContent("CPU 12%");
  });

  it("turns amber or red at the level the server gives", async () => {
    installFakeApi({
      repos: [widgets],
      machine: {
        cpuPercent: 95,
        memoryUsedBytes: 15 * GB,
        memoryTotalBytes: 16 * GB,
        pressure: "critical",
        level: "critical",
      },
    });
    render(<App />);
    const use = await screen.findByRole("status", { name: "Resource use" });
    expect(use).toHaveAttribute("data-level", "critical");
    expect(use).toHaveTextContent("pressure critical");
  });

  it("shows nothing in the header when the machine's figures can't be read", async () => {
    installFakeApi({ repos: [widgets] });
    render(<App />);
    await screen.findByRole("region", { name: "acme/widgets" });
    expect(
      screen.queryByRole("status", { name: "Resource use" }),
    ).not.toBeInTheDocument();
  });

  it("shows each job's and blank terminal's figures on its row, and none without a live process", async () => {
    installFakeApi({
      repos: [widgets],
      jobs: [
        { ...working, resources: { cpuPercent: 140, memoryBytes: 2.1 * GB } },
        {
          ...working,
          id: "j2",
          name: "widgets-4",
          numbers: [4],
          status: "stopped",
          live: false,
        },
        {
          ...working,
          id: "j3",
          name: "widgets-5",
          numbers: [5],
          resources: { memoryBytes: 300 * 1024 ** 2 },
        },
      ],
      terminals: [
        {
          ...shell,
          resources: { cpuPercent: 99.6, memoryBytes: 20 * 1024 ** 2 },
        },
      ],
    });
    render(<App />);
    const [running, stopped, fresh] = await jobRows();
    expect(running).toHaveTextContent("CPU 140% · 2.1 GB");
    expect(stopped).not.toHaveTextContent("CPU");
    expect(fresh).toHaveTextContent("CPU – · 300 MB");
    const terms = within(await showView("Terminals")).getByRole("list", {
      name: "Terminals",
    });
    expect(within(terms).getByRole("listitem")).toHaveTextContent(
      "CPU 100% · 20 MB",
    );
  });

  it("shows one Machines chip with the Mac's figures and a count of workers, and no worker's figures until it opens", async () => {
    installFakeApi({
      repos: [widgets],
      machine: {
        cpuPercent: 20,
        memoryUsedBytes: 6 * GB,
        memoryTotalBytes: 16 * GB,
        pressure: "normal",
      },
      workerMachines: [
        workerMachine({ worker: "cf-linux", machine: worker(80, 3, 4) }),
        workerMachine({ worker: "cf-sprite", machine: worker(1, 7, 8) }),
        workerMachine({ worker: "mini" }),
      ],
      jobs: [
        {
          ...working,
          worker: "cf-linux",
          resources: { cpuPercent: 60, memoryBytes: 1.5 * GB },
        },
      ],
    });
    render(<App />);
    const chip = await screen.findByRole("button", { name: "Machines" });
    expect(chip.closest("header")).not.toBeNull();
    expect(chip).toHaveTextContent("CPU 20%");
    expect(chip).toHaveTextContent("6.0 GB / 16 GB");
    expect(chip).toHaveTextContent("3 workers");
    expect(chip).toHaveAttribute("aria-expanded", "false");
    expect(chip).not.toHaveAttribute("data-level");
    const header = chip.closest("header")!;
    expect(header).not.toHaveTextContent("cf-linux");
    expect(header).not.toHaveTextContent("CPU 80%");
    expect(
      screen.queryByRole("status", { name: "Resource use on cf-linux" }),
    ).not.toBeInTheDocument();
    // A worker job's share still shows on its row.
    const [row] = await jobRows();
    expect(row).toHaveTextContent("cf-linux");
    expect(row).toHaveTextContent("CPU 60% · 1.5 GB");
  });

  it("says 1 worker for one", async () => {
    installFakeApi({
      repos: [widgets],
      machine: {
        cpuPercent: 20,
        memoryUsedBytes: 6 * GB,
        memoryTotalBytes: 16 * GB,
      },
      workerMachines: [workerMachine({ worker: "mini" })],
    });
    render(<App />);
    const chip = await screen.findByRole("button", { name: "Machines" });
    expect(chip).toHaveTextContent("1 worker");
    expect(chip).not.toHaveTextContent("1 workers");
  });

  it("opens to every machine's figures, the Mac first, and an unreadable worker marked so", async () => {
    installFakeApi({
      repos: [widgets],
      machine: {
        cpuPercent: 20,
        memoryUsedBytes: 6 * GB,
        memoryTotalBytes: 16 * GB,
        pressure: "normal",
      },
      workerMachines: [
        workerMachine({
          worker: "cf-linux",
          machine: {
            ...worker(80, 3, 4),
            pressure: "critical",
            level: "critical",
          },
        }),
        workerMachine({ worker: "mini" }),
      ],
    });
    render(<App />);
    const chip = await screen.findByRole("button", { name: "Machines" });
    fireEvent.click(chip);
    expect(chip).toHaveAttribute("aria-expanded", "true");
    const popover = document.getElementById(
      chip.getAttribute("aria-controls")!,
    )!;
    expect(popover).toBeInTheDocument();
    const rows = within(popover).getAllByRole("status");
    expect(rows.map((r) => r.getAttribute("aria-label"))).toEqual([
      "Resource use",
      "Resource use on cf-linux",
      "Resource use on mini",
    ]);
    expect(rows[0]).toHaveTextContent("The Mac");
    expect(rows[0]).toHaveTextContent("CPU 20%");
    expect(rows[0]).toHaveTextContent("6.0 GB / 16 GB");
    expect(rows[0]).toHaveTextContent("pressure normal");
    expect(rows[1]).toHaveTextContent("cf-linux");
    expect(rows[1]).toHaveTextContent("CPU 80%");
    expect(rows[1]).toHaveTextContent("3.0 GB / 4.0 GB");
    expect(rows[1]).toHaveTextContent("pressure critical");
    expect(rows[1]).toHaveAttribute("data-level", "critical");
    expect(rows[0]).not.toHaveAttribute("data-level");
    expect(rows[2]).toHaveTextContent("mini");
    expect(rows[2]).toHaveTextContent("figures can't be read");
  });

  it("closes on Escape, returning focus to the chip, and on a click outside", async () => {
    installFakeApi({
      repos: [widgets],
      machine: {
        cpuPercent: 20,
        memoryUsedBytes: 6 * GB,
        memoryTotalBytes: 16 * GB,
      },
      workerMachines: [workerMachine({ worker: "mini", machine: worker(5, 1, 8) })],
    });
    render(<App />);
    const chip = await screen.findByRole("button", { name: "Machines" });
    fireEvent.click(chip);
    expect(
      screen.getByRole("status", { name: "Resource use on mini" }),
    ).toBeInTheDocument();
    fireEvent.keyDown(document, { key: "Escape" });
    expect(
      screen.queryByRole("status", { name: "Resource use on mini" }),
    ).not.toBeInTheDocument();
    expect(chip).toHaveFocus();
    expect(chip).toHaveAttribute("aria-expanded", "false");
    fireEvent.click(chip);
    expect(
      screen.getByRole("status", { name: "Resource use on mini" }),
    ).toBeInTheDocument();
    fireEvent.mouseDown(screen.getByRole("main"));
    expect(
      screen.queryByRole("status", { name: "Resource use on mini" }),
    ).not.toBeInTheDocument();
  });

  it("turns the chip amber when a worker is at warn, naming it", async () => {
    installFakeApi({
      repos: [widgets],
      machine: {
        cpuPercent: 20,
        memoryUsedBytes: 6 * GB,
        memoryTotalBytes: 16 * GB,
        pressure: "normal",
      },
      workerMachines: [
        workerMachine({ worker: "cf-linux", machine: worker(5, 1, 8) }),
        workerMachine({
          worker: "cf-sprite",
          machine: { ...worker(1, 7.1, 7.8), pressure: "warn", level: "warn" },
        }),
      ],
    });
    render(<App />);
    const chip = await screen.findByRole("button", { name: "Machines" });
    expect(chip).toHaveAttribute("data-level", "warn");
    expect(chip).toHaveTextContent("cf-sprite");
    expect(chip).toHaveAttribute("title", expect.stringContaining("cf-sprite"));
    expect(chip.title).toContain("warn");
    expect(screen.getByRole("status", { name: "Machines" })).toHaveTextContent(
      "cf-sprite: warn",
    );
  });

  it("turns the chip red when any machine is at critical, naming the worst one over one at warn", async () => {
    installFakeApi({
      repos: [widgets],
      machine: {
        cpuPercent: 90,
        memoryUsedBytes: 15 * GB,
        memoryTotalBytes: 16 * GB,
        pressure: "warn",
        level: "warn",
      },
      workerMachines: [
        workerMachine({ worker: "cf-linux", machine: worker(5, 1, 8) }),
        workerMachine({
          worker: "box",
          machine: {
            ...worker(71, 7.7, 8),
            pressure: "critical",
            level: "critical",
          },
        }),
      ],
    });
    render(<App />);
    const chip = await screen.findByRole("button", { name: "Machines" });
    expect(chip).toHaveAttribute("data-level", "critical");
    expect(chip).toHaveTextContent("box");
    expect(chip.title).toContain("box: critical");
    expect(chip.title).not.toContain("The Mac");
  });

  it("names the Mac on the chip's title when it is the worst", async () => {
    installFakeApi({
      repos: [widgets],
      machine: {
        cpuPercent: 90,
        memoryUsedBytes: 15 * GB,
        memoryTotalBytes: 16 * GB,
        pressure: "critical",
        level: "critical",
      },
      workerMachines: [workerMachine({ worker: "cf-linux", machine: worker(5, 1, 8) })],
    });
    render(<App />);
    const chip = await screen.findByRole("button", { name: "Machines" });
    expect(chip).toHaveAttribute("data-level", "critical");
    expect(chip.title).toContain("The Mac: critical");
    expect(chip).not.toHaveTextContent("cf-linux");
  });

  it("keeps the memory-pause message in the header with the chip closed", async () => {
    installFakeApi({
      repos: [widgets],
      memoryPausedOn: ["box"],
      machine: {
        cpuPercent: 20,
        memoryUsedBytes: 6 * GB,
        memoryTotalBytes: 16 * GB,
      },
      workerMachines: [
        workerMachine({
          worker: "box",
          machine: { ...worker(71, 7.7, 8), level: "critical" },
        }),
      ],
    });
    render(<App />);
    const chip = await screen.findByRole("button", { name: "Machines" });
    expect(chip).toHaveAttribute("aria-expanded", "false");
    const header = chip.closest("header")!;
    expect(header).toHaveTextContent(/Auto places nothing new on box/);
  });

  it("doesn't name the Mac with no workers", async () => {
    installFakeApi({
      repos: [widgets],
      machine: {
        cpuPercent: 20,
        memoryUsedBytes: 6 * GB,
        memoryTotalBytes: 16 * GB,
      },
    });
    render(<App />);
    expect(
      await screen.findByRole("status", { name: "Resource use" }),
    ).not.toHaveTextContent("The Mac");
  });
});

// On a phone (900px and below), the header's figures condense to one chip of CPU and memory percent.
describe("resource use on a phone", () => {
  const mac = {
    cpuPercent: 23,
    memoryUsedBytes: 21 * GB,
    memoryTotalBytes: 32 * GB,
    pressure: "normal" as const,
  };

  it("shows a chip of CPU and memory percent with no workers, opening to the Mac's full figures", async () => {
    screenWidth(375);
    installFakeApi({ repos: [widgets], machine: mac });
    render(<App />);
    const chip = await screen.findByRole("button", { name: /^Machines:/ });
    expect(chip.closest("header")).not.toBeNull();
    expect(chip).toHaveTextContent(/^23% · 66%$/);
    expect(chip).toHaveAccessibleName("Machines: CPU 23%, memory 66%");
    expect(chip).toHaveAttribute("aria-expanded", "false");
    expect(chip.closest("header")).not.toHaveTextContent("GB");
    expect(chip.closest("header")).not.toHaveTextContent("pressure");
    fireEvent.click(chip);
    expect(chip).toHaveAttribute("aria-expanded", "true");
    const popover = document.getElementById(
      chip.getAttribute("aria-controls")!,
    )!;
    const rows = within(popover).getAllByRole("status");
    expect(rows).toHaveLength(1);
    expect(rows[0]).toHaveTextContent("The Mac");
    expect(rows[0]).toHaveTextContent("CPU 23%");
    expect(rows[0]).toHaveTextContent("21 GB / 32 GB");
    expect(rows[0]).toHaveTextContent("pressure normal");
  });

  it("adds a count of workers, and opens to the Mac and every worker, an unreadable one marked so", async () => {
    screenWidth(900);
    installFakeApi({
      repos: [widgets],
      machine: mac,
      workerMachines: [
        workerMachine({ worker: "cf-linux", machine: worker(80, 3, 4) }),
        workerMachine({ worker: "cf-sprite", machine: worker(1, 7, 8) }),
        workerMachine({ worker: "mini" }),
      ],
    });
    render(<App />);
    const chip = await screen.findByRole("button", { name: /^Machines:/ });
    expect(chip).toHaveTextContent(/^23% · 66% · \+3$/);
    expect(chip).toHaveAccessibleName(
      "Machines: CPU 23%, memory 66%, 3 workers",
    );
    fireEvent.click(chip);
    const popover = document.getElementById(
      chip.getAttribute("aria-controls")!,
    )!;
    const rows = within(popover).getAllByRole("status");
    expect(rows.map((r) => r.getAttribute("aria-label"))).toEqual([
      "Resource use",
      "Resource use on cf-linux",
      "Resource use on cf-sprite",
      "Resource use on mini",
    ]);
    expect(rows[0]).toHaveTextContent("The Mac");
    expect(rows[1]).toHaveTextContent("3.0 GB / 4.0 GB");
    expect(rows[3]).toHaveTextContent("figures can't be read");
  });

  it("shows a placeholder for CPU before the second reading", async () => {
    screenWidth(375);
    installFakeApi({
      repos: [widgets],
      machine: { memoryUsedBytes: 8 * GB, memoryTotalBytes: 16 * GB },
    });
    render(<App />);
    const chip = await screen.findByRole("button", { name: /^Machines:/ });
    expect(chip).toHaveTextContent(/^– · 50%$/);
    expect(chip).toHaveAccessibleName("Machines: CPU –, memory 50%");
  });

  it("turns amber or red by the worst level, naming the worst worker in its name and title", async () => {
    screenWidth(375);
    installFakeApi({
      repos: [widgets],
      machine: { ...mac, pressure: "warn", level: "warn" },
      workerMachines: [
        workerMachine({ worker: "cf-linux", machine: worker(5, 1, 8) }),
        workerMachine({
          worker: "box",
          machine: {
            ...worker(71, 7.7, 8),
            pressure: "critical",
            level: "critical",
          },
        }),
      ],
    });
    render(<App />);
    const chip = await screen.findByRole("button", { name: /^Machines:/ });
    expect(chip).toHaveAttribute("data-level", "critical");
    expect(chip).toHaveAccessibleName(
      "Machines: CPU 23%, memory 66%, 2 workers, box: critical",
    );
    expect(chip.title).toContain("box: critical");
    expect(screen.getByRole("status", { name: "Machines" })).toHaveTextContent(
      "box: critical",
    );
  });

  it("turns amber when the Mac is at warn, with no workers", async () => {
    screenWidth(375);
    installFakeApi({
      repos: [widgets],
      machine: { ...mac, pressure: "warn", level: "warn" },
    });
    render(<App />);
    const chip = await screen.findByRole("button", { name: /^Machines:/ });
    expect(chip).toHaveAttribute("data-level", "warn");
    expect(chip.title).toContain("The Mac: warn");
  });

  it("closes on Escape, returning focus to the chip, and on a tap outside", async () => {
    screenWidth(375);
    installFakeApi({ repos: [widgets], machine: mac });
    render(<App />);
    const chip = await screen.findByRole("button", { name: /^Machines:/ });
    fireEvent.click(chip);
    expect(chip).toHaveAttribute("aria-expanded", "true");
    fireEvent.keyDown(document, { key: "Escape" });
    expect(chip).toHaveAttribute("aria-expanded", "false");
    expect(chip).toHaveFocus();
    fireEvent.click(chip);
    expect(chip).toHaveAttribute("aria-expanded", "true");
    fireEvent.mouseDown(document.body);
    expect(chip).toHaveAttribute("aria-expanded", "false");
  });

  it("goes back to the full figures when the screen widens", async () => {
    const widen = screenWidth(375);
    installFakeApi({ repos: [widgets], machine: mac });
    render(<App />);
    await screen.findByRole("button", { name: /^Machines:/ });
    widen(1200);
    expect(
      screen.queryByRole("button", { name: /^Machines/ }),
    ).not.toBeInTheDocument();
    expect(
      screen.getByRole("status", { name: "Resource use" }),
    ).toHaveTextContent("21 GB / 32 GB");
  });
});
