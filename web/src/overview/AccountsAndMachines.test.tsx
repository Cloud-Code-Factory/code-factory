import { render, screen, within } from "@testing-library/react";
import { readFileSync } from "node:fs";
import { beforeEach, describe, expect, it } from "vitest";
import type { MachineUse, State } from "../api";
import { App } from "../App";
import { account, repo, workerMachine } from "../test/builders";
import { FAKE_TOKEN, installFakeApi } from "../test/fakeApi";
import { screenWidth } from "../test/screen";

// The foot of a phone's Overview: what is left of each account's usage, and how each machine is.

const GB = 1024 ** 3;
const use = (more: Partial<MachineUse> = {}): MachineUse => ({ cpuPercent: 12.4, memoryUsedBytes: 8 * GB, memoryTotalBytes: 32 * GB, ...more });
const window5h = (usedPercentage: number) => ({ window: "five_hour", usedPercentage, resetsAt: "2026-12-17T15:00:00Z" });
const window7d = (usedPercentage: number) => ({ window: "seven_day", usedPercentage, resetsAt: "2026-12-20T15:00:00Z" });

function open(state: Partial<State>) {
  installFakeApi({ repos: [repo("acme/widgets")], jobs: [], ...state });
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
  render(<App />);
}

const section = (name: string) => screen.findByRole("region", { name });
const lines = async (name: string) => within(await section(name)).getAllByRole("listitem");
// marks are what a line's name is made of, in the page's order.
const marks = (li: HTMLElement) => {
  const [dot, icon, name] = li.querySelector("strong")!.children;
  return [dot!.className, icon!.getAttribute("data-icon"), name!.textContent];
};
const texts = async (name: string) => (await lines(name)).map((li) => li.textContent);

beforeEach(() => {
  screenWidth(390);
});

describe("Overview's Accounts", () => {
  it("lists every account with what is left of each usage window, or that its usage isn't known", async () => {
    open({
      accounts: [
        account({ usage: [window5h(29.6), window7d(104)], noCap: false }),
        account({ name: "work", usage: [window5h(0)], noCap: false }),
        account({ name: "spare" }),
      ],
    });
    expect(await texts("Accounts")).toEqual(["Default account 5 h 70%, 7 d 0% left", "work 5 h 100% left", "spare usage not known"]);
    for (const li of await lines("Accounts")) expect(li).not.toHaveAttribute("data-attention");
  });

  it("has an account at its usage cap, or that can't start jobs, stand out and say why", async () => {
    const ended = "the work account isn't signed in";
    open({
      accounts: [
        account({ usage: [window5h(80)], noCap: false, capped: "the 5-hour window is at 80%" }),
        account({ name: "work", loggedIn: false, loginEnded: ended, signIn: ended }),
        account({ name: "key", signIn: "not a claude.ai login" }),
        account({ name: "new", setup: "claude setup not finished" }),
        account({ name: "well" }),
      ],
    });
    const [capped, work, key, fresh, well] = await lines("Accounts");
    expect(capped).toHaveTextContent(/5 h 20% left.*the 5-hour window is at 80%/);
    expect(within(work!).getAllByText(ended)).toHaveLength(1);
    expect(key).toHaveTextContent("not a claude.ai login");
    expect(fresh).toHaveTextContent("claude setup not finished");
    for (const li of [capped, work, key, fresh]) expect(li).toHaveAttribute("data-attention", "true");
    expect(well).not.toHaveAttribute("data-attention");
  });
});

describe("Overview's Machines", () => {
  it("has a line for the Mac and each worker, with how each worker is, and a placeholder for what isn't known", async () => {
    open({
      machine: use({ cpuPercent: undefined, level: "warn" }),
      workerHealth: [
        { worker: "forge", kind: "own", health: "ok" },
        { worker: "broken", kind: "own", health: "problem" },
        { worker: "unseen", kind: "own", health: "checking" },
        { worker: "fresh", kind: "own", health: "setting-up" },
      ],
      workerMachines: [workerMachine({ worker: "forge", machine: use({ level: "critical" }) }), workerMachine({ worker: "broken" })],
    });
    expect(await texts("Machines")).toEqual([
      "The Mac CPU – mem 25% warn",
      "forge CPU 12% mem 25% critical",
      "broken problem CPU – mem –",
      "unseen checking CPU – mem –",
      "fresh being set up CPU – mem –",
    ]);
    const [mac, forge, broken] = await lines("Machines");
    expect(within(mac!).getByText(/^CPU/)).toHaveAttribute("data-level", "warn");
    expect(within(forge!).getByText(/^CPU/)).toHaveAttribute("data-level", "critical");
    expect(within(broken!).getByText(/^CPU/)).not.toHaveAttribute("data-level");
    expect(broken).toHaveAttribute("data-attention", "true");
  });

  it("has a dot, an icon and the name of each machine, in this order, and says OK only to assistive technology", async () => {
    open({
      machine: use(),
      workerHealth: [
        { worker: "forge", kind: "own", health: "ok" },
        { worker: "nimbus", kind: "cloud", health: "ok" },
        { worker: "broken", kind: "cloud", health: "problem" },
        { worker: "unseen", kind: "own", health: "checking" },
        { worker: "fresh", kind: "own", health: "setting-up" },
      ],
    });
    const rows = await lines("Machines");
    expect(rows.map((li) => [li.getAttribute("data-health"), ...marks(li)])).toEqual([
      ["ok", "dot", "apple", "The Mac"],
      ["ok", "dot", "server", "forge"],
      ["ok", "dot", "cloud", "nimbus"],
      ["problem", "dot", "cloud", "broken"],
      ["checking", "dot", "server", "unseen"],
      ["setting-up", "dot", "server", "fresh"],
    ]);
    expect(rows.map((li) => within(li).queryAllByRole("img").map((el) => el.getAttribute("aria-label")))).toEqual([[], ["OK"], ["OK"], [], [], []]);
    expect(screen.queryByText("OK")).not.toBeInTheDocument();
  });

  it("has the Mac's dot grey while the Mac is slow, with no word for it on the line", async () => {
    open({ machine: use(), macSlow: true });
    const [mac] = await lines("Machines");
    expect(mac).toHaveAttribute("data-health", "slow");
    expect(mac!.textContent).toBe("The Mac CPU 12% mem 25%");
  });

  it("colours the dots as the wall display does", () => {
    const css = (file: string) => readFileSync(`src/${file}`, "utf8");
    const dot = (file: string, selector: string) => css(file).split(selector)[1]?.match(/background: (.*?);/)?.[1];
    expect(dot("console.css", "\n.dot {")).toBe(dot("display/display.css", "\n.dot {"));
    expect(dot("console.css", '[data-health="problem"] .dot {')).toBe(dot("display/display.css", '[data-health="problem"] .dot {'));
    expect(dot("console.css", '[data-health="slow"]) .dot {')).toBe(dot("display/display.css", ".slow ~ * .mac .dot {"));
  });

  it("says what a cloud worker has used this month, however it is, and nothing for a worker whose usage isn't known", async () => {
    open({
      machine: use(),
      workerHealth: [
        { worker: "forge", kind: "cloud", health: "ok", usageCents: 1840 },
        { worker: "anvil", kind: "cloud", health: "problem", usageCents: 0 },
        { worker: "unread", kind: "cloud", health: "ok" },
        { worker: "mini", kind: "own", health: "ok" },
      ],
      workerMachines: [workerMachine({ worker: "forge", machine: use() })],
    });
    expect(await texts("Machines")).toEqual([
      "The Mac CPU 12% mem 25%",
      "forge CPU 12% mem 25% $18.40 this month",
      "anvil problem CPU – mem – $0.00 this month",
      "unread CPU – mem –",
      "mini CPU – mem –",
    ]);
  });

  it("has only the Mac's line without workers, and says nothing of any", async () => {
    open({ machine: use() });
    expect(await texts("Machines")).toEqual(["The Mac CPU 12% mem 25%"]);
    expect(document.querySelector(".overview")).not.toHaveTextContent(/worker/i);
  });

  it("keeps the Mac's line when its figures can't be read", async () => {
    open({});
    expect(await texts("Machines")).toEqual(["The Mac CPU – mem –"]);
  });
});
