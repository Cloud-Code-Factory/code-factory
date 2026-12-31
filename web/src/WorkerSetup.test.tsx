import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";
import { App } from "./App";
import type { InstallPlan, SetupStep, Worker } from "./api";
import { followPoll } from "./follow";
import { problem, state, worker, workers } from "./test/builders";
import { FAKE_TOKEN, type FakeApi, installFakeApi } from "./test/fakeApi";

type InstallGo = NonNullable<InstallPlan["go"]>;
const checked = "2026-12-18T12:00:00Z";
const NAMES = { connect: "Connect", repos: "Repos", tools: "Tools", github: "GitHub", accounts: "Claude accounts", capacity: "Capacity" };

// steps are a checklist whose steps are done, but for those given.
const steps = (more: Partial<Record<SetupStep["step"], Partial<SetupStep>>> = {}): SetupStep[] =>
  (Object.keys(NAMES) as SetupStep["step"][]).map((step) => ({ step, state: "done", ...more[step] }));

const box = (more: Partial<Worker> = {}): Worker =>
  worker({ alias: "box", settingUp: true, setup: steps(), readiness: { status: "ready", os: "linux", arch: "amd64", cpus: 4, checked }, ...more });

const tmux = problem("tool", { tools: ["tmux"] });
const noTmux: Partial<SetupStep> = {
  state: "needs-you",
  blocks: true,
  problems: [tmux],
  plan: {
    commands: [
      { tools: ["tmux", "gh"], command: "sudo apt-get install -y tmux gh", sudo: true, byOperator: true, guide: "https://github.com/cli/cli#installation" },
      { tools: ["go"], byOperator: true },
    ],
  },
};

function fake(w: Worker, more: Partial<FakeApi["workers"]> = {}) {
  const api = installFakeApi(state({ accounts: [] }));
  api.workers = workers({ workers: [w], repos: [{ name: "acme/web", autoRunsOn: ["mac"] }], ...more });
  return api;
}

async function openBox() {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}&/settings/workers`);
  render(<App />);
  const line = await screen.findByRole("button", { name: /^box/ });
  fireEvent.click(line);
  return screen.getByRole("listitem", { name: "box" });
}

const step = (row: HTMLElement, name: string) => within(row).getByRole("listitem", { name });
const stepLine = (row: HTMLElement, name: string) => within(step(row, name)).getByRole("button", { name: new RegExp(`^${name} (Done|Needs you|Waiting)`) });
const posts = (api: FakeApi, path: string) => api.calls.filter((c) => c.method === "POST" && c.path === path).map((c) => c.body);
const gets = (api: FakeApi, path: string) => api.calls.filter((c) => c.method === "GET" && c.path === path).length;

beforeEach(() => {
  window.localStorage.clear();
  followPoll.ms = 10;
});

describe("A worker's setup checklist", () => {
  it("shows each step's state as the server decided it, and opens the first that needs the operator", async () => {
    fake(
      box({
        readiness: { status: "not-ready", os: "linux", arch: "amd64", cpus: 4, checked },
        setup: steps({ tools: noTmux, github: { state: "waiting", waitsFor: "tools" }, accounts: { state: "waiting", waitsFor: "tools" } }),
      }),
    );
    const row = await openBox();
    expect(within(row).getByRole("button", { name: /^box/ })).toHaveTextContent("Setting up");
    expect(within(row).getByRole("button", { name: /^box/ })).toHaveTextContent("Tools needs you");
    const list = within(row).getByRole("list", { name: "Setup of box" });
    expect(Object.values(NAMES).map((n) => stepLine(list, n).textContent?.replace(/[▸▾]/, "").trim())).toEqual([
      "Connect Done Linux, amd64, 4 CPUs",
      "Repos Done",
      "Tools Needs you",
      "GitHub Waiting for Tools",
      "Claude accounts Waiting for Tools",
      "Capacity Done 1 session, 5 implementers at once",
    ]);
    expect(within(list).getAllByRole("button", { expanded: true })).toEqual([stepLine(list, "Tools")]);
    // What is missing, and how to install it by hand.
    const tools = step(list, "Tools");
    expect(within(tools).getByRole("list", { name: "Tools problems on box" })).toHaveTextContent("tmux isn't installed");
    const hand = within(within(tools).getByRole("list", { name: "Install by hand" })).getAllByRole("listitem");
    expect(hand[0]).toHaveTextContent("sudo apt-get install -y tmux gh");
    expect(within(hand[0]!).getByRole("button", { name: "Copy" })).toBeVisible();
    expect(within(hand[0]!).getByRole("link", { name: "Install guide" })).toBeVisible();
    expect(tools).toHaveTextContent("sudo needs you there, so its commands are yours to run.");
    expect(hand[1]).toHaveTextContent("Install it where a command run over SSH finds it");
    expect(within(tools).queryByRole("button", { name: /^Install/ })).not.toBeInTheDocument(); // nothing it installs itself
    expect(row).toHaveTextContent("It takes no jobs until its setup is finished.");
    expect(within(row).queryByRole("button", { name: "Finish" })).not.toBeInTheDocument();
  });

  it("opens the next step once the one before is done, and is at the same place when Settings opens again", async () => {
    const api = fake(box({ setup: steps({ tools: noTmux, github: { state: "waiting", waitsFor: "tools" } }) }));
    let row = await openBox();
    api.workers = { ...api.workers, workers: [box({ setup: steps({ github: { state: "needs-you", blocks: true, problems: [problem("github-sign-in")] } }) })] };
    api.readiness.box = { status: "not-ready", checked };
    fireEvent.click(within(row).getByRole("button", { name: "Check again" }));
    await waitFor(() => expect(stepLine(row, "GitHub")).toHaveAttribute("aria-expanded", "true"));
    expect(within(step(row, "GitHub")).getByRole("button", { name: "Sign in" })).toBeVisible();
    cleanup();
    row = await openBox();
    expect(stepLine(row, "GitHub")).toHaveAttribute("aria-expanded", "true");
    expect(stepLine(row, "Tools")).toHaveAttribute("aria-expanded", "false");
  });

  it("sets where each repo's jobs run, says it covers every worker, and checks the worker again", async () => {
    const api = fake(box({ setup: steps({ repos: { state: "needs-you" } }) }));
    api.readiness.box = { status: "ready", checked };
    const row = await openBox();
    const repos = step(row, "Repos");
    expect(repos).toHaveTextContent("covers every worker of it, not only this one");
    const list = within(repos).getByRole("list", { name: "Where jobs run in acme/web" });
    const boxes = () => within(list).getAllByRole("checkbox").map((b) => [(b as HTMLInputElement).labels![0]!.textContent, (b as HTMLInputElement).checked]);
    expect(boxes()).toEqual([["The Mac", true], ["My workers", false]]);
    fireEvent.click(within(list).getByRole("checkbox", { name: "My workers" }));
    expect(await within(row).findByText("Saved.")).toBeInTheDocument();
    expect(posts(api, "/api/repo")).toEqual([{ name: "acme/web", autoRunsOn: ["mac", "my-workers"], neverUseWorkers: false }]);
    expect(posts(api, "/api/worker/check")).toEqual([{ alias: "box" }]);
    expect(boxes()).toEqual([["The Mac", true], ["My workers", true]]);
  });

  it("says that the kinds below the Mac are seldom used while it has no limit, with a link that opens the Mac's details", async () => {
    const api = fake(box({ setup: steps({ repos: { state: "needs-you" } }) }));
    api.readiness.box = { status: "ready", checked };
    const row = await openBox();
    const repos = step(row, "Repos");
    const note = () => within(repos).queryByRole("note", { name: "The Mac has no limit" });
    expect(note()).toBeNull();
    fireEvent.click(within(repos).getByRole("checkbox", { name: "My workers" }));
    expect(note()).toHaveTextContent("My workers are used only when the Mac is slow or low on memory");
    await within(row).findByText("Saved.");
    fireEvent.click(within(note()!).getByRole("link", { name: "Set a limit" }));
    const mac = screen.getByRole("listitem", { name: "The Mac" });
    expect(within(mac).getByRole("button", { name: /^The Mac/ })).toHaveFocus();
    fireEvent.change(within(mac).getByRole("spinbutton", { name: /^Sessions/ }), { target: { value: "2" } });
    fireEvent.click(within(mac).getByRole("button", { name: "Save" }));
    await within(mac).findByText("Saved.");
    fireEvent.click(within(row).getByRole("button", { name: /^box/ }));
    expect(note()).toBeNull();
  });

  it("saves every change of a repo's order, one after the other, when they come fast", async () => {
    const api = fake(box({ setup: steps({ repos: { state: "needs-you" } }) }));
    api.readiness.box = { status: "ready", checked };
    const row = await openBox();
    const list = within(step(row, "Repos")).getByRole("list", { name: "Where jobs run in acme/web" });
    fireEvent.click(within(list).getByRole("checkbox", { name: "My workers" }));
    fireEvent.click(within(list).getByRole("button", { name: "Move My workers up" }));
    fireEvent.click(within(list).getByRole("checkbox", { name: "The Mac" }));
    await waitFor(() => expect(list).not.toHaveAttribute("aria-busy"));
    const sent = posts(api, "/api/repo");
    expect(sent[0]).toEqual({ name: "acme/web", autoRunsOn: ["mac", "my-workers"], neverUseWorkers: false });
    expect(sent.at(-1)).toEqual({ name: "acme/web", autoRunsOn: ["my-workers"], neverUseWorkers: false });
    expect(within(list).getByRole("checkbox", { name: "My workers" })).toBeChecked();
    expect(within(list).getByRole("checkbox", { name: "The Mac" })).not.toBeChecked();
  });

  it("has a row for each account, with what it needs next: Sign in, First run, Ready", async () => {
    fake(
      box({
        readiness: {
          status: "ready",
          checked,
          accounts: [
            { name: "", dir: "~/.claude", signedIn: true, login: "sam@example.com" },
            { name: "work", dir: "~/.claude-work", signedIn: false },
            { name: "ci", dir: "~/.claude-ci", signedIn: true },
          ],
        },
        setup: steps({
          accounts: {
            state: "needs-you",
            problems: [problem("sign-in", { account: "work", blocks: false }), problem("first-run", { account: "ci", blocks: false })],
            accounts: [
              { name: "", repos: ["acme/web"], state: "ready" },
              { name: "work", repos: ["acme/api", "acme/infra"], state: "sign-in" },
              { name: "ci", repos: ["acme/ci"], state: "first-run" },
              { name: "new", repos: ["acme/new"], state: "waiting" },
            ],
          },
        }),
      }),
    );
    const row = await openBox();
    const list = within(row).getByRole("list", { name: "Accounts for box" });
    const account = (name: string) => within(list).getByRole("listitem", { name });
    expect(account("Default account")).toHaveTextContent("Default account: signed in as sam@example.comReadyfor acme/web");
    expect(within(account("work")).getByRole("button", { name: "Sign in" })).toBeVisible();
    expect(account("work")).toHaveTextContent("for acme/api and acme/infra");
    expect(within(account("ci")).getByRole("button", { name: "First run" })).toBeVisible();
    expect(account("new")).toHaveTextContent("Waiting");
  });

  it("holds the two numbers, and Finish once it is ready, after which its details show", async () => {
    const api = fake(box({ canFinish: true }));
    const row = await openBox();
    expect(within(row).getByRole("button", { name: /^box/ })).toHaveTextContent("Ready to finish");
    fireEvent.click(stepLine(row, "Capacity"));
    fireEvent.change(within(row).getByLabelText("Sessions at once for box"), { target: { value: "3" } });
    fireEvent.click(within(row).getByRole("button", { name: "Save" }));
    expect(await within(row).findByText("Saved.")).toBeInTheDocument();
    fireEvent.click(within(row).getByRole("button", { name: "Finish" }));
    expect(await within(row).findByText("box is set up, and takes jobs now.")).toBeInTheDocument();
    expect(posts(api, "/api/worker/finish")).toEqual([{ alias: "box" }]);
    expect(within(row).queryByRole("list", { name: "Setup of box" })).not.toBeInTheDocument();
    const line = within(row).getByRole("button", { name: /^box/ });
    expect(line).toHaveTextContent("box Ready");
    expect(line).toHaveFocus();
  });

  it("says what the two numbers suggested for the machine are based on, beside the worker's own", async () => {
    const capacity = async (readiness: Partial<Worker["readiness"]>, suggested?: SetupStep["suggested"], canEdit = true) => {
      cleanup();
      fake(box({ sessionsAtOnce: 4, readiness: { status: "ready", os: "linux", arch: "arm64", checked, ...readiness }, setup: steps({ capacity: { suggested } }) }), { canEdit });
      const row = await openBox();
      fireEvent.click(stepLine(row, "Capacity"));
      return step(row, "Capacity");
    };
    const pi = { cpus: 4, memory: 8251584 * 1024 };
    const editable = await capacity(pi, { sessions: 1, implementers: 4 });
    expect(editable).toHaveTextContent("Suggested from its 4 CPUs and 7.9 GB of memory: 1 session, 4 implementers at once.");
    expect(within(editable).getByLabelText("Sessions at once for box")).toHaveValue(4);
    expect(await capacity(pi, { sessions: 1, implementers: 4 }, false)).toHaveTextContent("Suggested from its 4 CPUs and 7.9 GB of memory");
    expect(await capacity({ cpus: 1 }, { sessions: 1, implementers: 1 })).toHaveTextContent(
      "Suggested from its 1 CPU alone, as its memory couldn't be read: 1 session, 1 implementer at once.",
    );
    expect(await capacity({})).not.toHaveTextContent("Suggested");
  });

  it("saves the suggested numbers on a click, which only the Mac's console offers", async () => {
    const small = box({ sessionsAtOnce: 1, implementersAtOnce: 2, setup: steps({ capacity: { suggested: { sessions: 1, implementers: 4 } } }) });
    const use = { name: "Use the suggested numbers" };
    const api = fake(small);
    let row = await openBox();
    fireEvent.click(stepLine(row, "Capacity"));
    fireEvent.click(within(row).getByRole("button", use));
    await waitFor(() => expect(step(row, "Capacity")).toHaveTextContent("These are its numbers now."));
    expect(posts(api, "/api/worker")).toEqual([{ alias: "box", sessionsAtOnce: 1, implementersAtOnce: 4 }]);
    expect(within(row).queryByRole("button", use)).not.toBeInTheDocument();

    cleanup();
    fake(small, { canEdit: false });
    row = await openBox();
    fireEvent.click(stepLine(row, "Capacity"));
    expect(within(row).queryByRole("button", use)).not.toBeInTheDocument();
    expect(step(row, "Capacity")).toHaveTextContent("To change them or test capacity, open the console on the Mac.");
  });

  it("removes a half-finished machine", async () => {
    const api = fake(box({ setup: steps({ tools: noTmux }) }));
    const row = await openBox();
    fireEvent.click(within(row).getByRole("button", { name: "Remove" }));
    expect(posts(api, "/api/worker/remove")).toEqual([]);
    fireEvent.click(within(within(row).getByRole("alertdialog", { name: "Remove box?" })).getByRole("button", { name: "Remove" }));
    expect(await screen.findByText("Removed box.")).toBeInTheDocument();
    expect(posts(api, "/api/worker/remove")).toEqual([{ alias: "box" }]);
  });

  it("repairs a worker that isn't ready from the step it names, and closes again", async () => {
    fake(
      box({
        settingUp: undefined,
        readiness: { status: "not-ready", problems: [tmux], checked },
        // The step that keeps it from being ready, not the first that needs the operator.
        setup: steps({ repos: { state: "needs-you" }, tools: noTmux }),
      }),
    );
    const row = await openBox();
    expect(within(row).getByRole("button", { name: /^box/ })).toHaveTextContent("Needs you");
    expect(row).toHaveTextContent("Its setup needs you at Tools.");
    fireEvent.click(within(row).getByRole("button", { name: "Open Tools" }));
    expect(stepLine(row, "Tools")).toHaveFocus();
    expect(stepLine(row, "Tools")).toHaveAttribute("aria-expanded", "true");
    expect(within(row).getAllByText("tmux isn't installed")).toHaveLength(1);
    expect(within(row).queryByRole("button", { name: "Finish" })).not.toBeInTheDocument();
    fireEvent.click(within(row).getByRole("button", { name: "Close the setup checklist" }));
    expect(within(row).queryByRole("list", { name: "Setup of box" })).not.toBeInTheDocument();
    expect(row).toHaveTextContent("Takes no jobs until this is fixed");
  });

  it("opens the same checklist for a worker that is ready", async () => {
    fake(box({ settingUp: undefined }));
    const row = await openBox();
    expect(row).not.toHaveTextContent("Its setup needs you");
    fireEvent.click(within(row).getByRole("button", { name: "Open the setup checklist" }));
    expect(within(within(row).getByRole("list", { name: "Setup of box" })).queryAllByRole("button", { expanded: true })).toEqual([]);
  });

  it("shows a remote device each step's state, with nothing to change", async () => {
    fake(box({ canFinish: true, setup: steps({ repos: { state: "needs-you" }, tools: { ...noTmux, plan: undefined } }) }), { canEdit: false });
    const row = await openBox();
    expect(stepLine(row, "Tools")).toHaveTextContent("Needs you");
    for (const b of within(within(row).getByRole("list", { name: "Where jobs run in acme/web" })).getAllByRole("checkbox")) expect(b).toBeDisabled();
    fireEvent.click(stepLine(row, "Capacity"));
    expect(row).toHaveTextContent("Set now: 1 session at once, 5 implementers at once. To change them or test capacity, open the console on the Mac.");
    for (const name of ["Finish", "Remove", "Check again", "Save"]) expect(within(row).queryByRole("button", { name })).not.toBeInTheDocument();
  });

  it("follows a worker with no check yet until its check is in", async () => {
    const api = fake(box({ readiness: undefined, setup: steps({ connect: { state: "waiting" }, tools: { state: "waiting", waitsFor: "connect" } }) }));
    const row = await openBox();
    expect(stepLine(row, "Connect")).toHaveTextContent("Connect Waiting");
    api.workers = { ...api.workers, workers: [box()] };
    await waitFor(() => expect(stepLine(row, "Connect")).toHaveTextContent("Connect Done"), { timeout: 3000 });
  });
});

describe("Installing a worker's tools", () => {
  const download = "curl -O https://nodejs.org/node.tar.gz";
  const claude = "bash claude-install.sh";
  const lacking = (id: string, commands = [download, claude]): Partial<SetupStep> => ({
    ...noTmux,
    plan: { id, commands: [...noTmux.plan!.commands, ...commands.map((command) => ({ tools: ["node"], command }))] },
  });
  const tools = (row: HTMLElement) => within(step(row, "Tools"));
  const put = (api: FakeApi, more: Partial<SetupStep>) => {
    api.workers = { ...api.workers, workers: [box({ setup: steps({ tools: more }) })] };
  };

  it("shows the commands first, runs the plan by its ID, shows the output as it comes, and reads the worker again", async () => {
    const api = fake(box({ setup: steps({ tools: lacking("p1") }) }));
    const row = await openBox();
    fireEvent.click(tools(row).getByRole("button", { name: "Install" }));
    const shown = tools(row).getByRole("list", { name: "Commands to run" });
    expect(within(shown).getAllByRole("listitem").map((li) => li.textContent?.trim())).toEqual([download, claude]);
    expect(tools(row).getByRole("list", { name: "Install by hand" })).toHaveTextContent("sudo apt-get install -y tmux gh");
    expect(posts(api, "/api/worker/install")).toEqual([]);

    fireEvent.click(tools(row).getByRole("button", { name: "Run these commands" }));
    expect(await tools(row).findByText("Installing on box…")).toBeInTheDocument();
    expect(posts(api, "/api/worker/install")).toEqual([{ alias: "box", plan: "p1" }]);
    api.installs.box = { phase: "running", runs: [{ tools: ["node"], command: download, state: "running", output: "### 40%" }, { tools: ["node"], command: claude, state: "waiting" }] };
    expect(await tools(row).findByLabelText("Output")).toHaveTextContent("### 40%");
    api.installs.box = { phase: "checking", runs: [{ tools: ["node"], command: download, state: "done" }, { tools: ["node"], command: claude, state: "done" }] };
    expect(await tools(row).findByText("Checking box again…")).toBeInTheDocument();
    expect(tools(row).queryByRole("button", { name: "Cancel the install" })).not.toBeInTheDocument();
    put(api, { state: "done" });
    api.installs.box = { ...api.installs.box, phase: "done" };
    expect(await tools(row).findByText("Everything its jobs need is installed.")).toBeInTheDocument();
    expect(tools(row).queryByRole("list", { name: "Install" })).not.toBeInTheDocument();
  });

  it("marks the commands that use sudo before anything runs, and says when every one runs as root", async () => {
    const packages = "sudo -n apt-get install -y tmux";
    const plan = { id: "p1", commands: [{ tools: ["tmux"], command: packages, sudo: true }, { tools: ["claude"], command: claude }] };
    fake(box({ setup: steps({ tools: { ...noTmux, plan } }) }));
    let row = await openBox();
    fireEvent.click(tools(row).getByRole("button", { name: "Install" }));
    const shown = within(tools(row).getByRole("list", { name: "Commands to run" })).getAllByRole("listitem");
    expect(shown.map((li) => within(li).queryByText("sudo") !== null)).toEqual([true, false]);
    expect(step(row, "Tools")).toHaveTextContent("Those marked sudo run as root.");
    expect(tools(row).queryByRole("list", { name: "Install by hand" })).not.toBeInTheDocument();
    cleanup();
    fake(box({ setup: steps({ tools: { ...noTmux, plan: { ...plan, root: true, commands: [{ tools: ["claude"], command: claude }] } } }) }));
    row = await openBox();
    fireEvent.click(tools(row).getByRole("button", { name: "Install" }));
    expect(step(row, "Tools")).toHaveTextContent("You sign in there as root, so all of them run as root.");
  });

  it("says which Go it installs and why, and names the repos of the tools left to the operator", async () => {
    const plan = (go: InstallGo) => ({ id: "p1", go, commands: [{ tools: ["go"], command: download }, { tools: ["cargo"], repos: ["acme/api", "acme/web"], byOperator: true }] });
    const old = problem("repo-go", { blocks: false, repos: ["acme/api"], found: "1.22.4", need: "1.25.3" });
    const said = async (go: InstallGo) => {
      cleanup();
      fake(box({ setup: steps({ tools: { state: "needs-you", problems: [old], plan: plan(go) } }) }));
      const row = await openBox();
      fireEvent.click(tools(row).getByRole("button", { name: "Install" }));
      return step(row, "Tools");
    };
    let shown = await said({ version: "1.25.3", repos: ["acme/api"], unread: ["acme/web"] });
    expect(shown).toHaveTextContent("Go is 1.22.4: the go.mod of acme/api asks for 1.25.3");
    expect(shown).toHaveTextContent("Go is version 1.25.3, the highest your repos ask for, in the go.mod of acme/api; no version could be read in a go.mod of acme/web.");
    expect(within(shown).getByRole("list", { name: "Install by hand" })).toHaveTextContent("cargo, for acme/api and acme/web");
    shown = await said({ version: "1.27.5", unread: ["acme/web"] });
    expect(shown).toHaveTextContent("Go is version 1.27.5: no version could be read in a go.mod of acme/web.");
  });

  it("says which commands are the operator's own, and whose settings give different ones for a tool", async () => {
    const plan = {
      id: "p1",
      commands: [
        { tools: ["cargo", "rustc"], repos: ["acme/api"], own: ["acme/api", "acme/web"], command: "get rust\nget more" },
        { tools: ["just"], repos: ["acme/api"], own: ["acme/api"], command: "sudo get just", sudo: true, byOperator: true },
        { tools: ["jq"], repos: ["acme/api", "acme/web"], differ: ["acme/api", "acme/web"], byOperator: true },
        { tools: ["terraform"], repos: ["acme/api"], byOperator: true },
      ],
    };
    fake(box({ setup: steps({ tools: { ...noTmux, plan } }) }));
    const row = await openBox();
    fireEvent.click(tools(row).getByRole("button", { name: "Install" }));
    expect(tools(row).getByRole("list", { name: "Commands to run" })).toHaveTextContent("Your own command for cargo and rustc, from the settings of acme/api and acme/web");
    const hand = within(tools(row).getByRole("list", { name: "Install by hand" })).getAllByRole("listitem");
    expect(hand[0]).toHaveTextContent("sudo get just");
    expect(hand[0]).toHaveTextContent("Your own command for just, from the settings of acme/api");
    expect(hand[1]).toHaveTextContent("The settings of acme/api and acme/web give different install commands for it, so none is run.");
    expect(hand[2]).toHaveTextContent("Or give an install command in the repo's settings, and Install runs it.");
  });

  it("says when a command ran and its tool still isn't found, until it is or has another command", async () => {
    const lacksJust = (command: string): Partial<SetupStep> => ({
      state: "needs-you",
      problems: [problem("repo-tools", { blocks: false, repos: ["acme/api"], tools: ["just", "jq"] })],
      plan: { id: command, commands: [{ tools: ["just"], repos: ["acme/api"], own: ["acme/api"], command }, { tools: ["jq"], repos: ["acme/api"], command: "get jq" }] },
    });
    const api = fake(box({ setup: steps({ tools: lacksJust("get just") }) }));
    api.installs.box = { phase: "running", runs: [{ tools: ["just"], command: "get just", state: "running" }] };
    let row = await openBox();
    expect(await tools(row).findByText("Installing on box…")).toBeInTheDocument();
    api.installs.box = { phase: "failed", missing: ["just", "jq"], error: "get jq failed (exit 1)", runs: [{ tools: ["just"], command: "get just", state: "done" }, { tools: ["jq"], command: "get jq", state: "failed" }] };
    const said = "The commands for just ran without failing, but just isn't on the PATH that Code Factory uses on box.";
    expect(await tools(row).findByText(said, { exact: false })).toBeInTheDocument();
    expect(step(row, "Tools")).not.toHaveTextContent("The commands for jq");
    api.installs.box = { phase: "done", missing: ["just"], runs: [{ tools: ["just"], command: "get just", state: "done" }] };
    cleanup();
    row = await openBox(); // still said when Settings opens again
    expect(await tools(row).findByText(said, { exact: false })).toBeInTheDocument();
    expect(tools(row).getByRole("button", { name: "Install again" })).toBeVisible();
    put(api, lacksJust("get just 2"));
    fireEvent.click(within(row).getByRole("button", { name: "Check again" }));
    await waitFor(() => expect(step(row, "Tools")).not.toHaveTextContent("ran without failing"));
  });

  it.each([
    ["the check right after it found the tool, which went missing since", [], { own: ["acme/api"], command: "get just" }],
    ["the operator took their command away", ["just"], { byOperator: true }],
  ])("doesn't blame an old install when %s", async (_, missing, now) => {
    const problems = [problem("repo-tools", { blocks: false, repos: ["acme/api"], tools: ["just"] })];
    const api = fake(box({ setup: steps({ tools: { state: "needs-you", problems, plan: { id: "p1", commands: [{ tools: ["just"], repos: ["acme/api"], ...now }] } } }) }));
    api.installs.box = { phase: "done", missing, runs: [{ tools: ["just"], command: "get just", state: "done", output: "" }] };
    const row = await openBox();
    await act(async () => {}); // the old install is read
    await waitFor(() => expect(api.calls.some((c) => c.path.startsWith("/api/worker/install"))).toBe(true));
    expect(step(row, "Tools")).not.toHaveTextContent("ran without failing");
    expect(step(row, "Tools")).not.toHaveTextContent("Install again");
  });

  it("says which command failed, with its output, and then plans only what is still missing", async () => {
    const api = fake(box({ setup: steps({ tools: lacking("p1") }) }));
    api.installs.box = { phase: "running", runs: [{ tools: ["node"], command: download, state: "done" }, { tools: ["node"], command: claude, state: "running" }] };
    let row = await openBox(); // under way already, from another page
    expect(await tools(row).findByText("Installing on box…")).toBeInTheDocument();
    put(api, lacking("p2", [claude]));
    api.installs.box = {
      phase: "failed",
      error: `${claude} failed (exit 1)`,
      runs: [{ tools: ["node"], command: download, state: "done" }, { tools: ["node"], command: claude, state: "failed", output: "no space left" }],
    };
    expect(await tools(row).findByRole("alert")).toHaveTextContent(`${claude} failed (exit 1)`);
    expect(tools(row).getByLabelText("Output")).toHaveTextContent("no space left");
    // Still said when Settings opens again.
    cleanup();
    row = await openBox();
    expect(await tools(row).findByRole("alert")).toHaveTextContent("failed (exit 1)");
    fireEvent.click(tools(row).getByRole("button", { name: "Install again" }));
    expect(within(tools(row).getByRole("list", { name: "Commands to run" })).getAllByRole("listitem")).toHaveLength(1);
  });

  it("no longer shows a failed install once what failed is there, whatever else is left", async () => {
    const api = fake(box({ setup: steps({ tools: lacking("p1") }) }));
    api.installs.box = {
      phase: "failed",
      error: `${download} failed (exit 22)`,
      runs: [{ tools: ["node"], command: download, state: "failed", output: "no route" }, { tools: ["claude"], command: claude, state: "waiting" }],
    };
    const row = await openBox();
    expect(await tools(row).findByRole("alert")).toHaveTextContent("failed (exit 22)");
    // Node is installed by hand; tmux and gh are still the operator's, and Claude Code is still planned.
    put(api, { ...noTmux, plan: { id: "p2", commands: [...noTmux.plan!.commands, { tools: ["claude"], command: claude }] } });
    fireEvent.click(within(row).getByRole("button", { name: "Check again" }));
    await waitFor(() => expect(tools(row).queryByRole("alert")).not.toBeInTheDocument());
    expect(tools(row).queryByRole("list", { name: "Install" })).not.toBeInTheDocument();
    expect(tools(row).getByRole("button", { name: "Install" })).toBeVisible();
  });

  it("cancels an install", async () => {
    const api = fake(box({ setup: steps({ tools: lacking("p1") }) }));
    const row = await openBox();
    fireEvent.click(tools(row).getByRole("button", { name: "Install" }));
    fireEvent.click(tools(row).getByRole("button", { name: "Run these commands" }));
    fireEvent.click(await tools(row).findByRole("button", { name: "Cancel the install" }));
    expect(await tools(row).findByRole("alert")).toHaveTextContent("the install was canceled");
    expect(posts(api, "/api/worker/install/cancel")).toEqual([{ alias: "box" }]);
    expect(tools(row).getByRole("button", { name: "Install again" })).toBeVisible();
  });

  it("reads the workers once when it ends, however slow that is, and shows the end with the new plan", async () => {
    const api = fake(box({ setup: steps({ tools: lacking("p1") }) }));
    api.installs.box = { phase: "running", runs: [{ tools: ["node"], command: download, state: "running" }] };
    const row = await openBox();
    expect(await tools(row).findByText("Installing on box…")).toBeInTheDocument();
    const before = gets(api, "/api/workers");
    let answer = () => {};
    api.holdWorkers = new Promise((resolve) => (answer = resolve));
    put(api, lacking("p2", [claude]));
    api.installs.box = { phase: "failed", error: "it failed", runs: [{ tools: ["node"], command: download, state: "failed" }] };
    await waitFor(() => expect(gets(api, "/api/workers")).toBe(before + 1));
    await act(() => new Promise((resolve) => setTimeout(resolve, 20 * followPoll.ms)));
    expect(gets(api, "/api/workers")).toBe(before + 1);
    expect(tools(row).getByText("Installing on box…")).toBeInTheDocument();
    answer();
    expect(await tools(row).findByRole("alert")).toHaveTextContent("it failed");
    fireEvent.click(tools(row).getByRole("button", { name: "Install again" }));
    expect(tools(row).getByRole("list", { name: "Commands to run" })).toHaveTextContent(claude);
    expect(gets(api, "/api/workers")).toBe(before + 1);
  });

  it("keeps saying why a Cancel was refused until the operator acts again, but a failed read only until one works", async () => {
    const api = fake(box({ setup: steps({ tools: lacking("p1") }) }));
    api.installs.box = { phase: "running", runs: [{ tools: ["node"], command: download, state: "running" }] };
    const row = await openBox();
    await tools(row).findByText("Installing on box…");
    api.fail = { status: 502, error: "the connection dropped" };
    expect(await tools(row).findByRole("alert")).toHaveTextContent("the connection dropped");
    api.fail = undefined;
    await waitFor(() => expect(tools(row).queryByRole("alert")).not.toBeInTheDocument());
    expect(tools(row).getByText("Installing on box…")).toBeInTheDocument();
    api.fail = { status: 409, error: "not now" };
    fireEvent.click(tools(row).getByRole("button", { name: "Cancel the install" }));
    await waitFor(() => expect(tools(row).getByRole("button", { name: "Cancel the install" })).toBeEnabled());
    api.fail = undefined;
    const refused = gets(api, "/api/worker/install");
    await waitFor(() => expect(gets(api, "/api/worker/install")).toBeGreaterThan(refused + 3));
    expect(tools(row).getByRole("alert")).toHaveTextContent("not now");
    fireEvent.click(tools(row).getByRole("button", { name: "Cancel the install" }));
    expect(tools(row).queryByText("not now")).not.toBeInTheDocument();
    expect(await tools(row).findByRole("alert")).toHaveTextContent("the install was canceled");
  });

  it("runs nothing the machine has changed under, and has the new commands looked at first", async () => {
    const api = fake(box({ setup: steps({ tools: lacking("p1") }) }));
    const row = await openBox();
    fireEvent.click(tools(row).getByRole("button", { name: "Install" }));
    put(api, lacking("p2", [claude]));
    fireEvent.click(tools(row).getByRole("button", { name: "Run these commands" }));
    expect(await tools(row).findByRole("alert")).toHaveTextContent("nothing was run");
    await waitFor(() => expect(tools(row).queryByRole("button", { name: "Run these commands" })).not.toBeInTheDocument());
    fireEvent.click(tools(row).getByRole("button", { name: "Install" }));
    fireEvent.click(tools(row).getByRole("button", { name: "Run these commands" }));
    expect(await tools(row).findByText("Installing on box…")).toBeInTheDocument();
    expect(posts(api, "/api/worker/install").at(-1)).toEqual({ alias: "box", plan: "p2" });
  });

  describe("with Docker", () => {
    const engine = "sudo -n apt-get install -y docker-ce";
    const needs = problem("repo-docker", { blocks: false, repos: ["acme/api"], tools: ["docker"], docker: "missing" });
    const byHand = { tools: ["docker"], repos: ["acme/api"], command: "(cd x && sudo apt-get install -y docker-ce)", sudo: true, byOperator: true, guide: "https://docs.docker.com/" };
    const offered = (commands: string[] = []): Partial<SetupStep> => {
      const others = commands.map((command) => ({ tools: ["node"], command }));
      return {
        state: "needs-you",
        problems: [needs],
        plan: { ...(commands.length > 0 && { id: "p1" }), commands: [...others, byHand] },
        dockerPlan: { id: "p1-docker", commands: [...others, { tools: ["docker"], repos: ["acme/api"], command: engine, sudo: true }] },
      };
    };
    const commands = (row: HTMLElement) =>
      within(tools(row).getByRole("list", { name: "Commands to run" })).getAllByRole("listitem").map((li) => li.querySelector("code")?.textContent);

    it("installs it only once chosen, apart from the other tools, and says what it lets jobs do", async () => {
      const api = fake(box({ setup: steps({ tools: offered([download]) }) }));
      const row = await openBox();
      const choice = tools(row).getByRole("checkbox", { name: "Install Docker too" });
      expect(choice).not.toBeChecked();
      expect(choice).toHaveAccessibleDescription(/jobs on box can build and run any container.*read, change and delete every file the user you connect as can.*rootless mode/);
      expect(step(row, "Tools")).toHaveTextContent("acme/api needs docker, which isn't installed: none of its jobs run here until it works");
      const hand = tools(row).getByRole("list", { name: "Install by hand" });
      expect(hand).toHaveTextContent("docker, as rootless Docker Engine, for acme/api");
      expect(step(row, "Tools")).not.toHaveTextContent("sudo needs you there");
      fireEvent.click(tools(row).getByRole("button", { name: "Install" }));
      expect(commands(row)).toEqual([download]);

      fireEvent.click(choice);
      expect(tools(row).queryByRole("list", { name: "Commands to run" })).not.toBeInTheDocument(); // the new ones are looked at first
      expect(step(row, "Tools")).not.toHaveTextContent("has changed");
      expect(tools(row).queryByRole("list", { name: "Install by hand" })).not.toBeInTheDocument();
      fireEvent.click(tools(row).getByRole("button", { name: "Install" }));
      expect(commands(row)).toEqual([download, engine]);
      fireEvent.click(tools(row).getByRole("button", { name: "Run these commands" }));
      expect(await tools(row).findByText("Installing on box…")).toBeInTheDocument();
      expect(posts(api, "/api/worker/install")).toEqual([{ alias: "box", plan: "p1-docker", docker: true }]);
      // The next install has to be chosen again.
      fireEvent.click(tools(row).getByRole("button", { name: "Cancel the install" }));
      expect(await tools(row).findByRole("checkbox", { name: "Install Docker too" })).not.toBeChecked();
    });

    it("offers nothing to run until it is chosen, when Docker is all that is missing", async () => {
      fake(box({ setup: steps({ tools: offered() }) }));
      const row = await openBox();
      expect(tools(row).queryByRole("button", { name: "Install" })).not.toBeInTheDocument();
      fireEvent.click(tools(row).getByRole("checkbox", { name: "Install Docker too" }));
      expect(tools(row).getByRole("button", { name: "Install" })).toBeVisible();
    });

    it("names Colima on macOS", async () => {
      const mac = box({ setup: steps({ tools: offered() }) });
      fake({ ...mac, readiness: { ...mac.readiness!, os: "darwin" } });
      const row = await openBox();
      expect(tools(row).getByRole("list", { name: "Install by hand" })).toHaveTextContent("docker, through Colima, for acme/api");
      expect(tools(row).getByRole("checkbox", { name: "Install Docker too" })).toHaveAccessibleDescription(/your home folder there.*Colima.*starts again when you sign in/);
    });

    it("says why a docker that is there can't be used, and offers no install of it", async () => {
      for (const [docker, why] of [
        ["stopped", "its daemon doesn't answer"],
        ["denied", "its daemon refuses the user"],
        ["silent", "its daemon didn't answer within 10 seconds"],
      ] as const) {
        cleanup();
        const plan = { commands: [{ tools: ["docker"], repos: ["acme/api", "acme/web"], byOperator: true }] };
        const tool = { ...needs, docker, repos: ["acme/api", "acme/web"] };
        const api = fake(box({ setup: steps({ tools: { state: "needs-you", problems: [tool], plan } }) }));
        api.installs.box = { phase: "failed", error: "its setup failed (exit 1)", runs: [{ tools: ["docker"], command: engine, state: "failed", output: "no" }] };
        const row = await openBox();
        expect(step(row, "Tools")).toHaveTextContent(`acme/api and acme/web need docker, and ${why}`);
        expect(step(row, "Tools")).toHaveTextContent("none of their jobs run here until it works");
        expect(tools(row).getByRole("list", { name: "Install by hand" })).toHaveTextContent("Get docker version to work over SSH there");
        expect(tools(row).queryByRole("checkbox")).not.toBeInTheDocument();
        expect(await tools(row).findByRole("alert")).toHaveTextContent("its setup failed (exit 1)"); // the install that left it so
      }
    });
  });

  it("offers a remote device no install, and says curl comes first where it is missing", async () => {
    fake(box({ setup: steps({ tools: { ...noTmux, plan: undefined } }) }), { canEdit: false });
    expect(tools(await openBox()).queryByRole("button", { name: /^Install/ })).not.toBeInTheDocument();
    cleanup();
    fake(box({ setup: steps({ tools: { ...noTmux, plan: { needsCurl: true, commands: [{ tools: ["curl"], command: "sudo apt-get install -y curl", byOperator: true }] } } }) }));
    const row = await openBox();
    expect(step(row, "Tools")).toHaveTextContent("downloaded with curl, which isn't there");
    expect(tools(row).queryByRole("button", { name: /^Install/ })).not.toBeInTheDocument();
  });
});
