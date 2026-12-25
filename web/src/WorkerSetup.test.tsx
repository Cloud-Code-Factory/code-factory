import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";
import { App } from "./App";
import type { SetupStep, Worker } from "./api";
import { loginPoll } from "./SignIn";
import { problem, state, worker, workers } from "./test/builders";
import { FAKE_TOKEN, type FakeApi, installFakeApi } from "./test/fakeApi";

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
  byHand: [
    { tools: ["tmux", "gh"], command: "sudo apt install tmux gh", guide: "https://github.com/cli/cli#installation" },
    { tools: ["go"] },
  ],
};

function fake(w: Worker, more: Partial<FakeApi["workers"]> = {}) {
  const api = installFakeApi(state({ accounts: [] }));
  api.workers = workers({ workers: [w], repos: [{ name: "acme/web", whereJobsRun: "mac" }], ...more });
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

beforeEach(() => {
  window.localStorage.clear();
  loginPoll.ms = 10;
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
    expect(hand[0]).toHaveTextContent("sudo apt install tmux gh");
    expect(within(hand[0]!).getByRole("button", { name: "Copy" })).toBeVisible();
    expect(within(hand[0]!).getByRole("link", { name: "Install guide" })).toBeVisible();
    expect(hand[1]).toHaveTextContent("Install it where a command run over SSH finds it");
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
    expect(repos).toHaveTextContent("covers every worker, not only this one");
    fireEvent.change(within(repos).getByLabelText("acme/web"), { target: { value: "workers-first" } });
    expect(await within(row).findByText("Saved.")).toBeInTheDocument();
    expect(posts(api, "/api/repo")).toEqual([{ name: "acme/web", whereJobsRun: "workers-first" }]);
    expect(posts(api, "/api/worker/check")).toEqual([{ alias: "box" }]);
    expect(within(repos).getByLabelText("acme/web")).toHaveValue("workers-first");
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

  it("removes a half-finished machine", async () => {
    const api = fake(box({ setup: steps({ tools: noTmux }) }));
    const row = await openBox();
    fireEvent.click(within(row).getByRole("button", { name: "Remove" }));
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
    fake(box({ canFinish: true, setup: steps({ repos: { state: "needs-you" }, tools: { ...noTmux, byHand: undefined } }) }), { canEdit: false });
    const row = await openBox();
    expect(stepLine(row, "Tools")).toHaveTextContent("Needs you");
    expect(within(row).getByLabelText("acme/web")).toBeDisabled();
    fireEvent.click(stepLine(row, "Capacity"));
    expect(row).toHaveTextContent("1 sessions at once, 5 implementers at once");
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
