import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";
import { App } from "./App";
import type { Readiness } from "./api";
import { loginPoll } from "./SignIn";
import {
  FAKE_LOGIN_URL,
  FAKE_TOKEN,
  type FakeApi,
  installFakeApi,
} from "./test/fakeApi";
import { state, worker, workers } from "./test/builders";
import { refusals } from "./test/refusals";

const noRepos = state({ accounts: [] });
const checked = "2026-12-18T12:00:00Z";
const ready: Readiness = {
  status: "ready",
  os: "darwin",
  arch: "arm64",
  cpus: 10,
  checked,
};

beforeEach(() => {
  window.localStorage.clear();
  loginPoll.ms = 10;
});

async function openWorkers() {
  window.history.replaceState(
    null,
    "",
    `/#token=${FAKE_TOKEN}&/settings/workers`,
  );
  render(<App />);
  const dialog = await screen.findByRole("dialog", { name: "Settings" });
  const section = await within(dialog).findByRole("region", {
    name: "Workers",
  });
  await within(section).findByRole("list", { name: "Machines" });
  return section;
}

const lineOf = (section: HTMLElement, name: string) => {
  const row = within(section).getByRole("listitem", { name });
  return within(row).getByRole("button", { name: new RegExp(`^${name}`) });
};

// openMachine opens a machine's details and returns its row.
function openMachine(section: HTMLElement, name: string) {
  fireEvent.click(lineOf(section, name));
  return within(section).getByRole("listitem", { name });
}

const openAdd = (section: HTMLElement) =>
  fireEvent.click(within(section).getByRole("button", { name: "Add a machine" }));

const posts = (api: FakeApi, path: string) =>
  api.calls.filter((c) => c.method === "POST" && c.path === path);

describe("Workers settings", () => {
  it("opens at #/settings/workers", async () => {
    installFakeApi(noRepos);
    await openWorkers();
    expect(window.location.hash).toBe("#/settings/workers");
  });

  it("adds a worker: an alias from ~/.ssh/config, checked, with sessions at once suggested from its CPUs", async () => {
    const api = installFakeApi(noRepos);
    api.workers.aliases = ["box", "mini"];
    api.readiness.mini = ready;
    const section = await openWorkers();
    openAdd(section);
    expect(within(section).getByLabelText("SSH alias")).toHaveFocus();
    fireEvent.change(within(section).getByLabelText("SSH alias"), {
      target: { value: "mini" },
    });
    fireEvent.click(within(section).getByRole("button", { name: "Check" }));
    expect(
      await within(section).findByText(/Ready: darwin\/arm64, 10 CPUs/),
    ).toBeInTheDocument();
    expect(within(section).getByLabelText("Sessions at once")).toHaveValue(5);
    fireEvent.click(
      within(section).getByRole("button", { name: "Add worker" }),
    );
    const list = await within(section).findByRole("list", { name: "Machines" });
    const mini = await within(list).findByRole("listitem", { name: "mini" });
    // The machine just added is open, its line focused, and the form is closed.
    await waitFor(() => expect(lineOf(section, "mini")).toHaveFocus());
    expect(lineOf(section, "mini")).toHaveAttribute("aria-expanded", "true");
    expect(within(mini).getByText("Added mini.")).toBeInTheDocument();
    expect(within(section).queryByRole("form", { name: "Add worker" })).not.toBeInTheDocument();
    expect(posts(api, "/api/workers").at(-1)?.body).toEqual({
      alias: "mini",
      sessionsAtOnce: 5,
    });
  });

  it("shows Not ready with each missing item, Unreachable with what ssh said, and the Sprite note", async () => {
    const api = installFakeApi(noRepos);
    api.workers.workers = [
      worker({
        alias: "box",
        sessionsAtOnce: 2,
        jobs: [],
        readiness: {
          status: "not-ready",
          missing: ["tmux", "gh sign-in"],
          checked,
        },
      }),
      worker({
        alias: "down",
        sessionsAtOnce: 1,
        jobs: [],
        readiness: {
          status: "unreachable",
          error: "ssh down: Connection refused",
          checked,
        },
      }),
      worker({
        alias: "sprite",
        sessionsAtOnce: 4,
        jobs: [],
        readiness: {
          ...ready,
          notes: [
            "This worker is a Fly Sprite that can't hold itself awake while it has jobs: while the Mac sleeps, a job there pauses.",
          ],
        },
      }),
    ];
    const section = await openWorkers();
    const list = await within(section).findByRole("list", { name: "Machines" });
    openMachine(section, "box");
    expect(
      within(list).getByText("Not ready: missing tmux, gh sign-in"),
    ).toBeInTheDocument();
    openMachine(section, "down");
    expect(
      within(list).getByText("Unreachable: ssh down: Connection refused"),
    ).toBeInTheDocument();
    openMachine(section, "sprite");
    expect(within(list).getByText(/can't hold itself awake/)).toBeInTheDocument();
  });

  it("says a signed-out account as the account not signed in on the worker, after the other missing items", async () => {
    const api = installFakeApi(noRepos);
    api.workers.workers = [
      worker({
        alias: "cf-sprite",
        sessionsAtOnce: 2,
        jobs: [],
        readiness: {
          status: "not-ready",
          missing: [
            "claude sign-in for the default account (~/.claude on cf-sprite)",
          ],
          accounts: [
            {
              name: "",
              dir: "~/.claude",
              signedIn: false,
              signIn: "ssh -t cf-sprite '~/.local/bin/claude auth login'",
            },
          ],
          checked,
        },
      }),
      worker({
        alias: "box",
        sessionsAtOnce: 2,
        jobs: [],
        readiness: {
          status: "not-ready",
          missing: [
            "gh sign-in",
            "claude sign-in for the default account (~/.claude on box)",
            "claude setup not finished for the work account (~/.claude-work on box)",
          ],
          accounts: [
            {
              name: "",
              dir: "~/.claude",
              signedIn: false,
              signIn: "ssh -t box '~/.local/bin/claude auth login'",
            },
            {
              name: "work",
              dir: "~/.claude-work",
              signedIn: true,
              setup:
                "ssh -t box 'CLAUDE_CONFIG_DIR=~/.claude-work ~/.local/bin/claude'",
            },
          ],
          checked,
        },
      }),
    ];
    const section = await openWorkers();
    const list = await within(section).findByRole("list", { name: "Machines" });
    openMachine(section, "cf-sprite");
    openMachine(section, "box");
    expect(
      within(list).getByText(
        "Not ready: Default account not signed in on cf-sprite",
      ),
    ).toBeInTheDocument();
    expect(
      within(list).getByText(
        "Not ready: missing gh sign-in; Default account not signed in on box; work account's claude setup not finished on box",
      ),
    ).toBeInTheDocument();
  });

  it("shows an asleep Fly Sprite as Asleep, with what its last check found, not Unreachable", async () => {
    const api = installFakeApi(noRepos);
    api.workers.workers = [
      worker({
        alias: "sprite",
        sessionsAtOnce: 4,
        jobs: [],
        readiness: { ...ready, status: "asleep", lastStatus: "ready" },
      }),
      worker({
        alias: "fresh",
        sessionsAtOnce: 4,
        jobs: [],
        readiness: { status: "asleep", checked: "0001-01-01T00:00:00Z" },
      }),
      worker({
        alias: "half",
        sessionsAtOnce: 4,
        jobs: [],
        readiness: {
          status: "asleep",
          lastStatus: "not-ready",
          missing: ["gh sign-in"],
          checked: "0001-01-01T00:00:00Z",
        },
      }),
    ];
    const section = await openWorkers();
    const list = await within(section).findByRole("list", { name: "Machines" });
    for (const name of ["sprite", "fresh", "half"]) openMachine(section, name);
    expect(lineOf(section, "sprite")).toHaveTextContent("Asleep");
    // Nothing checks it again by itself, so it waits on the operator.
    expect(lineOf(section, "half")).toHaveTextContent("Needs you");
    expect(
      within(list).getByText(
        "Asleep: no jobs, so it isn't checked until one starts (last check: Ready: darwin/arm64, 10 CPUs)",
      ),
    ).toBeInTheDocument();
    expect(
      within(list).getByText(
        "Asleep: no jobs, so it isn't checked until one starts",
      ),
    ).toBeInTheDocument();
    expect(
      within(list).getByText(
        "Asleep: no jobs, so it isn't checked until one starts (last check: Not ready: missing gh sign-in). Press Check again once that is fixed",
      ),
    ).toBeInTheDocument();
    expect(within(list).queryByText(/^Unreachable/)).not.toBeInTheDocument();
  });

  it("lists each account on the worker: its folder there, signed in and as which login, or how to sign it in", async () => {
    const api = installFakeApi(noRepos);
    const signIn =
      "ssh -t cf-linux 'CLAUDE_CONFIG_DIR=~/.claude-work claude auth login'";
    const ciSignIn =
      "ssh -t cf-linux 'CLAUDE_CONFIG_DIR=/srv/claude claude auth login'";
    api.workers.workers = [
      worker({
        alias: "cf-linux",
        sessionsAtOnce: 2,
        jobs: [],
        readiness: {
          status: "not-ready",
          missing: [
            "claude sign-in for the work account (~/.claude-work on cf-linux)",
          ],
          warnings: [
            "the ci account is signed in as a@x.com on cf-linux but b@y.com on the Mac: its jobs there run, and count usage, as a@x.com",
          ],
          accounts: [
            {
              name: "",
              dir: "~/.claude",
              signedIn: true,
              login: "me@y.com (Y)",
            },
            { name: "work", dir: "~/.claude-work", signedIn: false, signIn },
            {
              name: "ci",
              dir: "/srv/claude",
              signedIn: true,
              login: "a@x.com",
              differs: "b@y.com",
              signIn: ciSignIn,
            },
            {
              name: "new",
              dir: "~/.claude-new",
              signedIn: true,
              setup: "ssh -t cf-linux 'CLAUDE_CONFIG_DIR=~/.claude-new claude'",
            },
          ],
          checked,
        },
      }),
    ];
    const section = await openWorkers();
    const row = openMachine(section, "cf-linux");
    expect(
      within(row).getByText(
        "Not ready: work account not signed in on cf-linux",
      ),
    ).toBeInTheDocument();
    expect(within(row).getByRole("note")).toHaveTextContent(
      "Warning: the ci account is signed in as a@x.com on cf-linux but b@y.com on the Mac",
    );
    const table = within(row).getByRole("table", {
      name: "Accounts on cf-linux",
    });
    const rows = within(table).getAllByRole("row").slice(1);
    // The Signed in cell is only its status: the sign-in is on a line of its own below the table.
    expect(
      rows.map((r) =>
        within(r)
          .getAllByRole("cell")
          .map((c) => c.textContent),
      ),
    ).toEqual([
      ["Default", "~/.claude", "Yes, as me@y.com (Y)"],
      ["work", "~/.claude-work", "No"],
      ["ci", "/srv/claude", "Yes, as a@x.com (here: b@y.com)"],
      ["new", "~/.claude-new", "Yes"],
    ]);
    expect(
      within(table)
        .getAllByRole("columnheader")
        .map((h) => h.textContent),
    ).toEqual(["Account", "Folder", "Signed in"]);
    expect(within(table).queryByRole("button")).not.toBeInTheDocument();
    const signInLine = within(row).getByRole("group", {
      name: "Sign in the work account on cf-linux",
    });
    expect(signInLine).toHaveTextContent(
      `The work account isn't signed in on cf-linux: Sign in or in a terminal on the Mac: ${signIn}`,
    );
    // The command shows once on the card.
    expect(row.textContent?.split(signIn)).toHaveLength(2);
    // Signed in there as another login than here: its usage there isn't counted and Auto places none of its
    // jobs there, and it has its Sign in too, to sign it in as here.
    const ciLine = within(row).getByRole("group", {
      name: "Sign in the ci account on cf-linux",
    });
    expect(ciLine).toHaveTextContent(
      `The ci account is signed in on cf-linux as another login than on the Mac, so its usage there isn't counted and Auto starts none of its jobs there: Sign in or in a terminal on the Mac: ${ciSignIn}`,
    );
    expect(
      within(row).getAllByRole("group", { name: /^Sign in/ }),
    ).toHaveLength(2);
    // Signed in with claude's first-run setup not finished there: a line of its own too, the command once.
    const setup = "ssh -t cf-linux 'CLAUDE_CONFIG_DIR=~/.claude-new claude'";
    expect(
      within(row).getByRole("group", {
        name: "Finish setup of the new account on cf-linux",
      }),
    ).toHaveTextContent(
      `The new account's setup isn't finished on cf-linux: run ${setup}, finish it, then /exit`,
    );
    expect(row.textContent?.split(setup)).toHaveLength(2);
  });

  it("lists the Mac first, then each worker, a line each: name, state, OS and CPU, and jobs against sessions at once", async () => {
    const api = installFakeApi(noRepos);
    api.workers = workers({
      mac: { os: "darwin", arch: "arm64", cpus: 12, jobs: ["o-r-1", "o-r-2"] },
      workers: [
        worker({ alias: "mini", sessionsAtOnce: 5, jobs: ["o-r-12"], readiness: { ...ready, warnings: ["something to know"] } }),
        worker({ alias: "box", sessionsAtOnce: 2, readiness: { status: "not-ready", missing: ["tmux"], os: "linux", arch: "amd64", cpus: 1, checked } }),
        worker({ alias: "down", readiness: { status: "unreachable", checked } }),
        worker({ alias: "new" }),
      ],
    });
    const section = await openWorkers();
    const lines = within(section).getAllByRole("button", { expanded: false }).slice(1); // after Add a machine
    expect(lines.map((l) => l.textContent)).toEqual([
      "The Mac Ready macOS, arm64, 12 CPUs 2 jobs, no cap ▸",
      "mini Ready macOS, arm64, 10 CPUs 1 job, 5 at once 1 warning▸",
      "box Needs you Linux, amd64, 1 CPU 0 jobs, 2 at once ▸",
      "down Unreachable  0 jobs, 1 at once ▸",
      "new Not checked yet  0 jobs, 1 at once ▸",
    ]);
    // Nothing opens by itself, and the add form is closed.
    expect(within(section).queryByRole("form")).not.toBeInTheDocument();
  });

  it("opens one machine at a time from its line, which says whether it is open, and closes it again", async () => {
    const api = installFakeApi(noRepos);
    api.workers.workers = [worker({ alias: "mini", readiness: ready }), worker({ alias: "box", readiness: ready })];
    const section = await openWorkers();
    const open = () => within(section).queryAllByRole("button", { expanded: true }).map((b) => b.textContent?.split(" ")[0]);
    const mini = lineOf(section, "mini");
    fireEvent.click(mini);
    expect(open()).toEqual(["mini"]);
    expect(document.getElementById(mini.getAttribute("aria-controls") ?? "")).toBeVisible();
    fireEvent.click(lineOf(section, "box"));
    expect(open()).toEqual(["box"]);
    fireEvent.click(lineOf(section, "The Mac"));
    expect(open()).toEqual(["The"]);
    openAdd(section);
    expect(open()).toEqual(["Add"]);
    openAdd(section);
    expect(open()).toEqual([]);
  });

  it("keeps an unsaved number while another machine is open", async () => {
    const api = installFakeApi(noRepos);
    api.workers.workers = [worker({ alias: "mini", readiness: ready })];
    const section = await openWorkers();
    const mini = openMachine(section, "mini");
    fireEvent.change(within(mini).getByLabelText("Sessions at once for mini"), { target: { value: "6" } });
    openMachine(section, "The Mac");
    openMachine(section, "mini");
    expect(within(mini).getByLabelText("Sessions at once for mini")).toHaveValue(6);
    expect(within(mini).getByRole("button", { name: "Save" })).toBeInTheDocument();
  });

  it("with no workers, says what a worker is in one sentence beside Add a machine", async () => {
    const api = installFakeApi(noRepos);
    const section = await openWorkers();
    const sentence = "A worker is another machine that runs jobs' sessions for the Mac.";
    expect(section).toHaveTextContent(sentence);
    expect(within(section).getByRole("link", { name: "How workers work" })).toHaveAttribute("href", "https://codefactory.cloud/docs/workers/");
    api.readiness.mini = ready;
    openAdd(section);
    fireEvent.change(within(section).getByLabelText("SSH alias"), { target: { value: "mini" } });
    fireEvent.click(within(section).getByRole("button", { name: "Add worker" }));
    await within(section).findByText("Added mini.");
    expect(section).not.toHaveTextContent(sentence);
  });

  it("keeps the add form open, with what was typed, when adding is refused", async () => {
    const api = installFakeApi(noRepos);
    api.workerRefusal = refusals.workerImplementersOutOfRange;
    const section = await openWorkers();
    openAdd(section);
    fireEvent.change(within(section).getByLabelText("SSH alias"), { target: { value: "mini" } });
    fireEvent.click(within(section).getByRole("button", { name: "Add worker" }));
    expect(await within(section).findByRole("alert")).toHaveTextContent(refusals.workerImplementersOutOfRange.error);
    expect(within(section).getByLabelText("SSH alias")).toHaveValue("mini");
  });

  it("puts Check again, then Remove apart from it, after everything else in a worker's details", async () => {
    const api = installFakeApi(noRepos);
    api.workers.workers = [worker({ alias: "busy", sessionsAtOnce: 2, jobs: ["o-r-12"], readiness: ready })];
    const section = await openWorkers();
    const row = openMachine(section, "busy");
    const controls = within(row).getByRole("group", { name: "Controls for busy" });
    expect(within(controls).getAllByRole("button").map((b) => b.textContent)).toEqual(["Check again", "Remove"]);
    expect(controls.parentElement?.lastElementChild).toBe(controls);
    expect(within(row).getByText("Jobs: o-r-12")).toBeInTheDocument();
  });

  it("checks and removes a worker; removing one with jobs is refused, naming them", async () => {
    const api = installFakeApi(noRepos);
    api.readiness.mini = ready;
    api.workers.workers = [
      worker({ alias: "mini", sessionsAtOnce: 2 }),
      worker({ alias: "busy", sessionsAtOnce: 2, jobs: ["o-r-12"] }),
    ];
    const section = await openWorkers();
    const mini = openMachine(section, "mini");
    expect(lineOf(section, "mini")).toHaveTextContent("Not checked yet");
    fireEvent.click(within(mini).getByRole("button", { name: "Check again" }));
    expect(await within(mini).findByText("Checked mini.")).toBeInTheDocument();
    expect(lineOf(section, "mini")).toHaveTextContent("Ready");

    const busy = openMachine(section, "busy");
    api.workerRefusal = refusals.workerRemoveWithJobs;
    fireEvent.click(within(busy).getByRole("button", { name: "Remove" }));
    expect(await within(busy).findByRole("alert")).toHaveTextContent(refusals.workerRemoveWithJobs.error);
    api.workerRefusal = undefined;
    openMachine(section, "mini");
    fireEvent.click(within(mini).getByRole("button", { name: "Remove" }));
    await within(section).findByText("Removed mini.");
    expect(within(section).queryByRole("listitem", { name: "mini" })).not.toBeInTheDocument();
    expect(within(section).getByRole("button", { name: "Add a machine" })).toHaveFocus();
  });

  it("saves a worker's two numbers with one Save, shown only after a change", async () => {
    const api = installFakeApi(noRepos);
    api.workers.workers = [worker({ alias: "mini", sessionsAtOnce: 2 })];
    const section = await openWorkers();
    const mini = openMachine(section, "mini");
    const sessions = within(mini).getByLabelText("Sessions at once for mini");
    const implementers = within(mini).getByLabelText("Implementers at once for mini");
    expect(sessions).toHaveValue(2);
    expect(implementers).toHaveValue(5);
    const save = () => within(mini).queryByRole("button", { name: "Save" });
    expect(save()).not.toBeInTheDocument();
    fireEvent.change(sessions, { target: { value: "6" } });
    expect(save()).toBeInTheDocument();
    fireEvent.change(sessions, { target: { value: "2" } }); // back as it was
    expect(save()).not.toBeInTheDocument();
    fireEvent.change(sessions, { target: { value: "6" } });
    fireEvent.change(implementers, { target: { value: "3" } });
    fireEvent.click(save()!);
    await within(mini).findByText("Saved.");
    expect(posts(api, "/api/worker").map((c) => c.body)).toEqual([{ alias: "mini", sessionsAtOnce: 6, implementersAtOnce: 3 }]);
    expect(save()).not.toBeInTheDocument();
    expect(lineOf(section, "mini")).toHaveTextContent("6 at once");
  });

  it("saves the Mac's numbers the same way, sending only what changed, empty as no cap and as the default", async () => {
    const api = installFakeApi(noRepos);
    const section = await openWorkers();
    const mac = openMachine(section, "The Mac");
    const sessions = within(mac).getByLabelText("Sessions at once for the Mac");
    const implementers = within(mac).getByLabelText("Implementers at once for the Mac");
    expect(sessions).toHaveValue(null);
    const save = async (field: HTMLElement, value: string, body: object) => {
      fireEvent.change(field, { target: { value } });
      fireEvent.click(within(mac).getByRole("button", { name: "Save" }));
      await waitFor(() => expect(within(mac).queryByRole("button", { name: /^Sav/ })).not.toBeInTheDocument());
      expect(posts(api, "/api/machine").at(-1)?.body).toEqual(body);
    };
    await save(sessions, "3", { sessionsAtOnce: 3 });
    expect(lineOf(section, "The Mac")).toHaveTextContent("3 at once");
    await save(implementers, "8", { implementersAtOnce: 8 });
    await save(implementers, "", { implementersAtOnce: 0 });
    expect(implementers).toHaveValue(5);
    await save(sessions, "", { sessionsAtOnce: 0 });
    expect(lineOf(section, "The Mac")).toHaveTextContent("no cap");
    expect(within(mac).queryByRole("button", { name: /Check again|Remove/ })).not.toBeInTheDocument();
  });

  it("refuses an invalid number: out of range before it is sent, and the server's refusal in place, what was typed kept", async () => {
    const api = installFakeApi(noRepos);
    api.workers.workers = [worker({ alias: "mini", sessionsAtOnce: 2 })];
    const section = await openWorkers();
    const mini = openMachine(section, "mini");
    const implementers = within(mini).getByLabelText("Implementers at once for mini");
    fireEvent.change(implementers, { target: { value: "11" } });
    fireEvent.click(within(mini).getByRole("button", { name: "Save" }));
    expect(implementers).toBeInvalid();
    expect(posts(api, "/api/worker")).toEqual([]);

    api.workerRefusal = refusals.workerImplementersOutOfRange;
    fireEvent.change(implementers, { target: { value: "9" } });
    fireEvent.click(within(mini).getByRole("button", { name: "Save" }));
    expect(await within(mini).findByRole("alert")).toHaveTextContent(refusals.workerImplementersOutOfRange.error);
    expect(implementers).toHaveValue(9);
    expect(within(mini).getByRole("button", { name: "Save" })).toBeInTheDocument();
  });

  it("explains each number in a tip its button opens and closes", async () => {
    installFakeApi(noRepos);
    const section = await openWorkers();
    const mac = openMachine(section, "The Mac");
    const text = within(mac).getByText(/how many implementer subagents a job on the machine runs together/i);
    expect(text).not.toBeVisible();
    const tip = within(mac).getByRole("button", { name: "About implementers at once", expanded: false });
    fireEvent.click(tip);
    expect(text).toBeVisible();
    expect(tip).toHaveAttribute("aria-expanded", "true");
    expect(tip.nextElementSibling).toBe(text); // read next
    fireEvent.click(tip);
    expect(text).not.toBeVisible();
    fireEvent.click(within(mac).getByRole("button", { name: "About sessions at once" }));
    expect(within(mac).getByText(/how many jobs' sessions the Mac runs together/i)).toBeVisible();
  });

  it("shows a remote device the list and each machine's details, with nothing to change", async () => {
    const api = installFakeApi(noRepos);
    api.workers = workers({ canEdit: false, workers: [worker({ alias: "mini", sessionsAtOnce: 2, implementersAtOnce: 4, readiness: ready })] });
    const section = await openWorkers();
    expect(within(section).getByText(/Only the Mac's console can add, change or remove workers/)).toBeInTheDocument();
    const mini = openMachine(section, "mini");
    expect(within(mini).getByText(/2 sessions at once, 4 implementers at once/)).toBeVisible();
    const mac = openMachine(section, "The Mac");
    expect(within(mac).getByText(/No cap on sessions at once, 5 implementers at once/)).toBeVisible();
    // The lines are its only buttons.
    expect(within(section).getAllByRole("button").map((b) => b.className)).toEqual(["machine-line", "machine-line"]);
    expect(section.querySelector("input")).toBeNull();
  });

  describe("Sign in on a worker", () => {
    const signIn =
      "ssh -t cf-linux 'CLAUDE_CONFIG_DIR=~/.claude-work claude auth login'";
    const signedOut = (): Readiness => ({
      status: "not-ready",
      missing: [
        "claude sign-in for the work account (~/.claude-work on cf-linux)",
      ],
      accounts: [
        { name: "", dir: "~/.claude", signedIn: true },
        { name: "work", dir: "~/.claude-work", signedIn: false, signIn },
      ],
      os: "linux",
      arch: "arm64",
      cpus: 4,
      checked,
    });
    const workLine = (row: HTMLElement) =>
      within(row).getByRole("group", {
        name: "Sign in the work account on cf-linux",
      });

    it("signs a signed-out account in on the worker: Sign in only on its line, the link, a code, then Ready with no reload", async () => {
      const api = installFakeApi(noRepos);
      api.workers.workers = [
        worker({
          alias: "cf-linux",
          sessionsAtOnce: 2,
          jobs: [],
          readiness: signedOut(),
        }),
      ];
      const section = await openWorkers();
      const row = openMachine(section, "cf-linux");
      expect(
        within(row).getAllByRole("button", { name: "Sign in" }),
      ).toHaveLength(1);
      const work = workLine(row);
      fireEvent.click(within(work).getByRole("button", { name: "Sign in" }));

      const link = await within(work).findByRole("link", {
        name: /sign-in page/,
      });
      expect(link).toHaveAttribute("href", FAKE_LOGIN_URL);
      expect(link).toHaveAttribute("target", "_blank");
      expect(posts(api, "/api/login").at(-1)?.body).toEqual({
        worker: "cf-linux",
        configDir: "~/.claude-work",
      });

      fireEvent.change(within(work).getByRole("textbox", { name: "Code" }), {
        target: { value: "abc-123" },
      });
      fireEvent.click(within(work).getByRole("button", { name: "Send code" }));
      await waitFor(() =>
        expect(
          within(row).getByText("Ready: linux/arm64, 4 CPUs"),
        ).toBeInTheDocument(),
      );
      expect(posts(api, "/api/login/code").at(-1)?.body).toEqual({
        worker: "cf-linux",
        configDir: "~/.claude-work",
        code: "abc-123",
      });
      expect(
        within(row).queryByRole("button", { name: "Sign in" }),
      ).not.toBeInTheDocument();
      expect(
        within(row).getByRole("table", { name: "Accounts on cf-linux" }),
      ).toHaveTextContent("work~/.claude-workYes");
    });

    it("cancels a sign-in on the worker, and keeps it apart from the Mac's login for the same folder", async () => {
      const api = installFakeApi(noRepos);
      api.workers.workers = [
        worker({
          alias: "cf-linux",
          sessionsAtOnce: 2,
          jobs: [],
          readiness: signedOut(),
        }),
      ];
      api.logins = {
        "~/.claude-work": {
          configDir: "~/.claude-work",
          phase: "waiting",
          url: "https://claude.ai/here",
        },
      };
      const section = await openWorkers();
      const row = openMachine(section, "cf-linux");
      const work = workLine(row);
      fireEvent.click(within(work).getByRole("button", { name: "Sign in" }));
      await within(work).findByRole("link", { name: /sign-in page/ });
      expect(api.loginRuns).toBe(1);
      fireEvent.click(
        within(work).getByRole("button", { name: "Cancel sign-in" }),
      );
      expect(await within(work).findByRole("alert")).toHaveTextContent(
        "the sign-in was canceled",
      );
      expect(posts(api, "/api/login/cancel").at(-1)?.body).toEqual({
        worker: "cf-linux",
        configDir: "~/.claude-work",
      });
      expect(api.logins["~/.claude-work"]?.phase).toBe("waiting");
    });

    it("offers no Sign in on a worker whose Keychain is locked, nor for a worker checked before it is added", async () => {
      const api = installFakeApi(noRepos);
      api.workers.workers = [
        worker({
          alias: "mac",
          sessionsAtOnce: 2,
          jobs: [],
          readiness: {
            status: "not-ready",
            missing: ["Keychain locked"],
            accounts: [
              { name: "work", dir: "~/.claude-work", signedIn: false },
            ],
            checked,
          },
        }),
      ];
      api.readiness["cf-linux"] = signedOut();
      const section = await openWorkers();
      const row = openMachine(section, "mac");
      expect(
        within(row).getByText("Not ready: missing Keychain locked"),
      ).toBeInTheDocument();
      expect(
        within(row).queryByRole("button", { name: "Sign in" }),
      ).not.toBeInTheDocument();

      openAdd(section);
      fireEvent.change(within(section).getByLabelText("SSH alias"), {
        target: { value: "cf-linux" },
      });
      fireEvent.click(within(section).getByRole("button", { name: "Check" }));
      await within(section).findByRole("table", {
        name: "Accounts on cf-linux",
      });
      expect(
        within(section).getByRole("group", {
          name: "Sign in the work account on cf-linux",
        }),
      ).toHaveTextContent(
        `The work account isn't signed in on cf-linux: in a terminal on the Mac: ${signIn}`,
      );
      expect(
        within(section).queryByRole("button", { name: "Sign in" }),
      ).not.toBeInTheDocument();
      expect(
        within(row).queryByRole("group", { name: /^Sign in/ }),
      ).not.toBeInTheDocument();
    });
  });
});
