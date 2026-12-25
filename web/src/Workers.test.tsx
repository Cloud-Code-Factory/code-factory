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
import { state, worker } from "./test/builders";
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
  await within(section).findByText(/Other machines that run/);
  return section;
}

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
    expect(within(section).getByText(/No workers yet/)).toBeInTheDocument();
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
    const list = await within(section).findByRole("list", { name: "Workers" });
    expect(within(list).getByText("mini")).toBeInTheDocument();
    expect(within(list).getByText(/Ready/)).toBeInTheDocument();
    expect(posts(api, "/api/workers").at(-1)?.body).toEqual({
      alias: "mini",
      sessionsAtOnce: 5,
    });
  });

  it("shows Not ready with each missing item, Unreachable with what ssh said and its note, and the Sprite note", async () => {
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
          notes: ["macOS may be blocking Code Factory"],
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
    const list = await within(section).findByRole("list", { name: "Workers" });
    expect(
      within(list).getByText("Not ready: missing tmux, gh sign-in"),
    ).toBeInTheDocument();
    expect(
      within(list).getByText("Unreachable: ssh down: Connection refused"),
    ).toBeInTheDocument();
    expect(
      within(list).getByText("macOS may be blocking Code Factory"),
    ).toBeInTheDocument();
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
    const list = await within(section).findByRole("list", { name: "Workers" });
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
    const list = await within(section).findByRole("list", { name: "Workers" });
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
        "Asleep: no jobs, so it isn't checked until one starts (last check: Not ready: missing gh sign-in). Press Test once that is fixed",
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
    const row = within(
      await within(section).findByRole("list", { name: "Workers" }),
    ).getByRole("listitem", { name: "cf-linux" });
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

  it("puts a worker's controls on a row of their own, below everything else on its card", async () => {
    const api = installFakeApi(noRepos);
    api.workers.workers = [
      worker({ alias: "busy", sessionsAtOnce: 2, jobs: ["o-r-12"], readiness: ready }),
    ];
    const section = await openWorkers();
    const row = within(
      await within(section).findByRole("list", { name: "Workers" }),
    ).getByRole("listitem", { name: "busy" });
    const controls = within(row).getByRole("group", {
      name: "Controls for busy",
    });
    expect(
      within(controls).getByLabelText("Sessions at once for busy"),
    ).toBeInTheDocument();
    expect(
      within(controls)
        .getAllByRole("button")
        .map((b) => b.textContent),
    ).toEqual(["Save", "Test", "Remove"]);
    expect(row.lastElementChild).toBe(controls);
  });

  it("tests, changes and removes a worker; removing one with jobs is refused, naming them", async () => {
    const api = installFakeApi(noRepos);
    api.readiness.mini = ready;
    api.workers.workers = [
      worker({ alias: "mini", sessionsAtOnce: 2 }),
      worker({ alias: "busy", sessionsAtOnce: 2, jobs: ["o-r-12"] }),
    ];
    const section = await openWorkers();
    const list = await within(section).findByRole("list", { name: "Workers" });
    const mini = within(list).getByRole("listitem", { name: "mini" });
    expect(within(mini).getByText("Not checked yet")).toBeInTheDocument();
    fireEvent.click(within(mini).getByRole("button", { name: "Test" }));
    expect(await within(mini).findByText(/Ready/)).toBeInTheDocument();
    fireEvent.change(within(mini).getByLabelText("Sessions at once for mini"), {
      target: { value: "6" },
    });
    fireEvent.click(within(mini).getByRole("button", { name: "Save" }));
    await within(section).findByText("Saved.");
    expect(api.workers.workers[0]?.sessionsAtOnce).toBe(6);

    const busy = within(list).getByRole("listitem", { name: "busy" });
    expect(within(busy).getByText(/Jobs: o-r-12/)).toBeInTheDocument();
    api.workerRefusal = refusals.workerRemoveWithJobs;
    fireEvent.click(within(busy).getByRole("button", { name: "Remove" }));
    expect(await within(section).findByRole("alert")).toHaveTextContent(refusals.workerRemoveWithJobs.error);
    api.workerRefusal = undefined;
    fireEvent.click(within(mini).getByRole("button", { name: "Remove" }));
    await within(section).findByText("Removed mini.");
    expect(
      within(list).queryByRole("listitem", { name: "mini" }),
    ).not.toBeInTheDocument();
  });

  it("sets the Mac's sessions at once, empty for no cap", async () => {
    const api = installFakeApi(noRepos);
    const section = await openWorkers();
    const field = within(within(section).getByRole("group", { name: "The Mac" })).getByLabelText("The Mac's sessions at once");
    expect(field).toHaveValue(null);
    fireEvent.change(field, { target: { value: "3" } });
    fireEvent.click(
      within(section).getByRole("button", {
        name: "Save the Mac's sessions at once",
      }),
    );
    await within(section).findByText("Saved.");
    expect(api.workers.machineSessionsAtOnce).toBe(3);
  });

  it("sets each worker's and the Mac's implementers at once, 5 until set, with a hint saying what it caps", async () => {
    const api = installFakeApi(noRepos);
    api.workers.workers = [worker({ alias: "mini", sessionsAtOnce: 2 })];
    const section = await openWorkers();
    const list = await within(section).findByRole("list", { name: "Workers" });
    const mini = within(list).getByRole("listitem", { name: "mini" });
    expect(within(mini).getByLabelText("Implementers at once for mini")).toHaveValue(5);
    // Each field has its own hint under it.
    expect(within(mini).getByText(/how many implementer subagents a job on the machine runs together/)).toBeInTheDocument();
    expect(within(mini).getByText(/how many jobs' sessions the worker runs together/)).toBeInTheDocument();
    expect(within(mini).getByLabelText("Implementers at once for mini")).toHaveAttribute(
      "aria-describedby",
      within(mini).getByText(/how many implementer subagents/).id,
    );
    fireEvent.change(within(mini).getByLabelText("Implementers at once for mini"), { target: { value: "3" } });
    fireEvent.click(within(mini).getByRole("button", { name: "Save" }));
    await within(section).findByText("Saved.");
    expect(posts(api, "/api/worker").at(-1)?.body).toEqual({ alias: "mini", sessionsAtOnce: 2, implementersAtOnce: 3 });
    expect(api.workers.workers[0]?.implementersAtOnce).toBe(3);

    const field = within(section).getByLabelText("The Mac's implementers at once");
    expect(field).toHaveValue(5);
    fireEvent.change(field, { target: { value: "8" } });
    fireEvent.click(within(section).getByRole("button", { name: "Save the Mac's implementers at once" }));
    await waitFor(() => expect(api.workers.machineImplementersAtOnce).toBe(8));
    expect(posts(api, "/api/machine").at(-1)?.body).toEqual({ implementersAtOnce: 8 });
  });

  it("saves each of the Mac's fields on its own, never the other's unsaved edit, and empty as the default", async () => {
    const api = installFakeApi(noRepos);
    api.workers.machineSessionsAtOnce = 4;
    const section = await openWorkers();
    const sessions = within(section).getByLabelText("The Mac's sessions at once");
    const implementers = within(section).getByLabelText("The Mac's implementers at once");
    await waitFor(() => expect(sessions).toHaveValue(4));
    fireEvent.change(sessions, { target: { value: "" } });
    fireEvent.change(implementers, { target: { value: "7" } });
    fireEvent.click(within(section).getByRole("button", { name: "Save the Mac's implementers at once" }));
    await waitFor(() => expect(api.workers.machineImplementersAtOnce).toBe(7));
    expect(posts(api, "/api/machine").at(-1)?.body).toEqual({ implementersAtOnce: 7 });
    expect(api.workers.machineSessionsAtOnce).toBe(4);

    fireEvent.change(implementers, { target: { value: "" } });
    fireEvent.click(within(section).getByRole("button", { name: "Save the Mac's implementers at once" }));
    await waitFor(() => expect(posts(api, "/api/machine").at(-1)?.body).toEqual({ implementersAtOnce: 0 }));
    await waitFor(() => expect(api.workers.machineImplementersAtOnce).toBe(5));

    fireEvent.click(within(section).getByRole("button", { name: "Save the Mac's sessions at once" }));
    await waitFor(() => expect(posts(api, "/api/machine").at(-1)?.body).toEqual({ sessionsAtOnce: 0 }));
    await waitFor(() => expect(api.workers.machineSessionsAtOnce).toBe(0));
    expect(api.workers.machineImplementersAtOnce).toBe(5);
  });

  it("is read-only on a remote device", async () => {
    const api = installFakeApi(noRepos);
    api.workers = { canEdit: false, machineSessionsAtOnce: 0, machineImplementersAtOnce: 5, aliases: [], workers: [worker({ alias: "mini", sessionsAtOnce: 2, implementersAtOnce: 4, readiness: ready })] };
    const section = await openWorkers();
    await within(section).findByRole("list", { name: "Workers" });
    expect(within(section).getByText(/2 sessions at once, 4 implementers at once/)).toBeInTheDocument();
    expect(within(section).getByText(/Only the Mac's console can add, change or remove workers/)).toBeInTheDocument();
    expect(within(section).queryByRole("button")).not.toBeInTheDocument();
    expect(
      within(section).queryByLabelText("SSH alias"),
    ).not.toBeInTheDocument();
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
      const row = within(
        await within(section).findByRole("list", { name: "Workers" }),
      ).getByRole("listitem", { name: "cf-linux" });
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
      const row = within(
        await within(section).findByRole("list", { name: "Workers" }),
      ).getByRole("listitem", { name: "cf-linux" });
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
      const row = within(
        await within(section).findByRole("list", { name: "Workers" }),
      ).getByRole("listitem", { name: "mac" });
      expect(
        within(row).getByText("Not ready: missing Keychain locked"),
      ).toBeInTheDocument();
      expect(
        within(row).queryByRole("button", { name: "Sign in" }),
      ).not.toBeInTheDocument();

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
