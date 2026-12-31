import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { beforeEach, describe, expect, it, onTestFinished, vi } from "vitest";
import { App } from "./App";
import type { Readiness, Worker } from "./api";
import { followPoll } from "./follow";
import {
  FAKE_GITHUB_CODE,
  FAKE_HOST_KEY,
  FAKE_LOGIN_URL,
  FAKE_TOKEN,
  type FakeApi,
  installFakeApi,
} from "./test/fakeApi";
import { problem, state, worker, workers } from "./test/builders";
import { sockets, terms } from "./test/fakeTerminal";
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
  followPoll.ms = 10;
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

// confirmRemove presses Remove in a worker's details, then Remove in the question it opens.
const confirmRemove = (row: HTMLElement, name: string) => {
  fireEvent.click(within(row).getByRole("button", { name: "Remove" }));
  fireEvent.click(within(within(row).getByRole("alertdialog", { name: `Remove ${name}?` })).getByRole("button", { name: "Remove" }));
};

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

const openAddByAlias = (section: HTMLElement) => {
  openAdd(section);
  fireEvent.click(within(section).getByRole("button", { name: "Use an SSH alias instead" }));
};

// rows are a list's items, each as its text.
const rows = (list: HTMLElement) => within(list).getAllByRole("listitem").map((li) => li.textContent?.trim());

const posts = (api: FakeApi, path: string) =>
  api.calls.filter((c) => c.method === "POST" && c.path === path);

describe("Workers settings", () => {
  it("opens at #/settings/workers", async () => {
    installFakeApi(noRepos);
    await openWorkers();
    expect(window.location.hash).toBe("#/settings/workers");
  });

  it("adds a worker: an alias from ~/.ssh/config, checked, its numbers left to the server", async () => {
    const api = installFakeApi(noRepos);
    api.workers.aliases = ["box", "mini"];
    api.readiness.mini = ready;
    const section = await openWorkers();
    openAddByAlias(section);
    expect(within(section).getByLabelText("SSH alias")).toHaveFocus();
    fireEvent.change(within(section).getByLabelText("SSH alias"), {
      target: { value: "mini" },
    });
    fireEvent.click(within(section).getByRole("button", { name: "Check" }));
    expect(
      await within(section).findByText("Ready: macOS, arm64, 10 CPUs"),
    ).toBeInTheDocument();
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
    expect(posts(api, "/api/workers").at(-1)?.body).toEqual({ alias: "mini" });
  });

  describe("a machine added by its address", () => {
    const type = (section: HTMLElement, values: Record<string, string>) => {
      for (const [label, value] of Object.entries(values))
        fireEvent.change(within(section).getByLabelText(label), { target: { value } });
    };
    const press = async (section: HTMLElement, name: string) => {
      const button = await within(section).findByRole("button", { name });
      await waitFor(() => expect(button).toBeEnabled());
      fireEvent.click(button);
    };
    const machine = { Name: "pi", Address: "pi.local", User: "me" };
    const target = { name: "pi", address: "pi.local", user: "me" };

    it("shows its host key to confirm, then connects and opens the new worker", async () => {
      const api = installFakeApi(noRepos);
      api.readiness.pi = ready;
      const section = await openWorkers();
      openAdd(section);
      expect(within(section).getByLabelText("Name")).toHaveFocus();
      expect(within(section).getByRole("button", { name: "Connect" })).toBeDisabled();
      expect(within(section).queryByLabelText(/password/i)).not.toBeInTheDocument();
      type(section, { ...machine, Port: "2222" });
      await press(section, "Connect");
      const confirm = await within(section).findByRole("group", { name: "Confirm its host key" });
      expect(confirm).toHaveTextContent(FAKE_HOST_KEY.fingerprint);
      expect(posts(api, "/api/worker/connect").map((c) => c.body)).toEqual([{ ...target, port: 2222 }]);

      await press(section, "Yes, connect");
      await waitFor(() => expect(lineOf(section, "pi")).toHaveFocus());
      expect(lineOf(section, "pi")).toHaveAttribute("aria-expanded", "true");
      expect(within(section).getByText("Added pi.")).toBeInTheDocument();
      expect(posts(api, "/api/worker/connect").at(-1)?.body).toEqual({ ...target, port: 2222, hostKey: FAKE_HOST_KEY.hostKey });
      openAdd(section);
      expect(within(section).getByLabelText("Name")).toHaveValue("");
    });

    it("sends nothing more when the host key isn't confirmed, and asks again once the address changes", async () => {
      const api = installFakeApi(noRepos);
      const section = await openWorkers();
      openAdd(section);
      type(section, machine);
      await press(section, "Connect");
      await press(section, "Cancel");
      expect(within(section).queryByRole("group", { name: "Confirm its host key" })).not.toBeInTheDocument();
      await press(section, "Connect");
      await within(section).findByRole("group", { name: "Confirm its host key" });
      type(section, { Address: "other.local" });
      expect(within(section).queryByRole("group", { name: "Confirm its host key" })).not.toBeInTheDocument();
      await press(section, "Connect");
      await within(section).findByRole("group", { name: "Confirm its host key" });
      expect(posts(api, "/api/worker/connect").some((c) => "hostKey" in (c.body as object))).toBe(false);
    });

    it("shows the commands for a refused key, and tries again with the host key already confirmed", async () => {
      const api = installFakeApi(noRepos);
      const commands = ["ssh-keygen -t ed25519", "ssh-copy-id -F /x/ssh_config pi"];
      api.connects = { outcome: "key-refused", text: "pi.local refused your SSH key for the user me.", commands };
      const section = await openWorkers();
      openAdd(section);
      type(section, machine);
      await press(section, "Connect");
      await press(section, "Yes, connect");
      expect(await within(section).findByRole("alert")).toHaveTextContent("refused your SSH key");
      for (const c of commands) expect(within(section).getByText(c)).toBeVisible();
      expect(within(section).getAllByRole("button", { name: "Copy" })).toHaveLength(2);
      api.connects = undefined;
      await press(section, "Try again");
      await within(section).findByText("Added pi.");
      expect(posts(api, "/api/worker/connect").at(-1)?.body).toEqual({ ...target, hostKey: FAKE_HOST_KEY.hostKey });
    });

    it("shows the host key again after it changed", async () => {
      const api = installFakeApi(noRepos);
      api.connects = { outcome: "host-key-changed", text: "The host key isn't the one you confirmed." };
      const section = await openWorkers();
      openAdd(section);
      type(section, machine);
      await press(section, "Connect");
      await press(section, "Yes, connect");
      expect(await within(section).findByRole("alert")).toHaveTextContent("isn't the one you confirmed");
      await press(section, "Try again");
      await within(section).findByRole("group", { name: "Confirm its host key" });
      expect(posts(api, "/api/worker/connect").at(-1)?.body).toEqual(target);
    });

    it("offers the alias when the name is one in ~/.ssh/config", async () => {
      const api = installFakeApi(noRepos);
      api.workers.aliases = ["pi"];
      const section = await openWorkers();
      openAdd(section);
      type(section, machine);
      await press(section, "Connect");
      await press(section, "Use the alias pi");
      expect(within(section).getByLabelText("SSH alias")).toHaveValue("pi");
      await press(section, "Add worker");
      await within(section).findByText("Added pi.");
      expect(posts(api, "/api/workers").at(-1)?.body).toEqual({ alias: "pi" });
    });

    it("says why an address is refused, keeping what was typed", async () => {
      const api = installFakeApi(noRepos);
      api.workerRefusal = refusals.workerAddressInvalid;
      const section = await openWorkers();
      openAdd(section);
      type(section, { ...machine, Address: "me@mini.local" });
      await press(section, "Connect");
      expect(await within(section).findByRole("alert")).toHaveTextContent(refusals.workerAddressInvalid.error);
      expect(within(section).getByLabelText("Address")).toHaveValue("me@mini.local");
    });
  });

  it("says each problem that stops a worker's jobs once, in a sentence, Unreachable with what ssh said and its note, and the Sprite note", async () => {
    const api = installFakeApi(noRepos);
    api.workers.workers = [
      worker({
        alias: "box",
        readiness: {
          status: "not-ready",
          problems: [
            problem("tool", { tools: ["tmux"] }),
            problem("github-sign-in"),
            problem("node", { need: "26.15.1", found: "v20.11.1" }),
            problem("tool", { tools: ["claude"] }),
          ],
          checked,
        },
      }),
      worker({ alias: "down", readiness: { status: "unreachable", error: "ssh down: Connection refused", notes: ["macOS may be blocking Code Factory"], checked } }),
      worker({
        alias: "sprite",
        readiness: { ...ready, notes: ["This worker is a Fly Sprite that can't hold itself awake while it has jobs."] },
      }),
    ];
    const section = await openWorkers();
    const box = openMachine(section, "box");
    const items = within(within(box).getByRole("list", { name: "Problems on box" })).getAllByRole("listitem");
    expect(items.map((li) => li.firstElementChild?.textContent?.trim())).toEqual([
      "tmux isn't installed",
      "gh isn't signed in to GitHub",
      "Node is v20.11.1: jobs need 26.15.1 or later",
      "Claude Code isn't installed",
    ]);
    expect(lineOf(section, "box")).toHaveTextContent("Needs you");
    expect(lineOf(section, "box")).toHaveTextContent("4 problems stop its jobs");
    const down = openMachine(section, "down");
    expect(down).toHaveTextContent("Unreachable: ssh down: Connection refused");
    expect(within(down).getByText("macOS may be blocking Code Factory")).toBeVisible();
    expect(openMachine(section, "sprite")).toHaveTextContent("can't hold itself awake");
  });

  it("marks a problem that doesn't stop the worker's jobs as a warning, apart from those that do", async () => {
    const api = installFakeApi(noRepos);
    const warnings = [
      problem("repo-tools", { blocks: false, repos: ["acme/api"], tools: ["go", "make"] }),
      problem("encryption", { blocks: false, outdated: ["key exchange (diffie-hellman-group14-sha256)", "cipher (aes128-cbc)"] }),
    ];
    const reads = problem("reads", { blocks: false, error: "on sprite: exit status 1" });
    api.workers.workers = [
      worker({ alias: "sprite", readiness: { ...ready, problems: [reads] } }),
      worker({ alias: "remote", readiness: { ...ready, problems: [{ ...reads, error: undefined }] } }),
      worker({ alias: "mini", readiness: { ...ready, problems: warnings } }),
      worker({ alias: "box", readiness: { status: "not-ready", problems: [problem("tool", { tools: ["git"] }), warnings[0]!], checked } }),
    ];
    const section = await openWorkers();
    expect(lineOf(section, "mini")).toHaveTextContent("Ready");
    expect(lineOf(section, "mini")).toHaveTextContent("2 warnings");
    expect(lineOf(section, "box")).toHaveTextContent("Needs you");
    expect(lineOf(section, "box")).toHaveTextContent("1 problem stops its jobs · 1 warning");
    const mini = openMachine(section, "mini");
    expect(mini).not.toHaveTextContent("Takes no jobs");
    const list = within(mini).getByRole("list", { name: "Problems on mini" });
    expect(rows(list)).toEqual([
      "Warning acme/api needs go and make: none of its jobs run here until they are installed",
      "Warning The SSH connection uses an outdated key exchange (diffie-hellman-group14-sha256) and cipher (aes128-cbc)How to fix it",
    ]);
    expect(within(list).getByRole("link", { name: "How to fix it" })).toHaveAttribute("href", "https://codefactory.cloud/docs/worker-troubleshooting/#outdated-encryption");
    const unread = "Warning What its jobs do can't be read, so one may end or need you with nothing here to say so";
    const sprite = within(openMachine(section, "sprite")).getByRole("list", { name: "Problems on sprite" });
    expect(rows(sprite)).toEqual([`${unread}: on sprite: exit status 1How to fix it`]);
    expect(within(sprite).getByRole("link", { name: "How to fix it" })).toHaveAttribute("href", "https://codefactory.cloud/docs/worker-troubleshooting/#jobs-that-cant-be-read");
    expect(rows(within(openMachine(section, "remote")).getByRole("list", { name: "Problems on remote" }))).toEqual([`${unread}How to fix it`]);
    const box = openMachine(section, "box");
    const both = within(box).getByRole("list", { name: "Problems on box" });
    expect(both).toHaveAccessibleDescription("Takes no jobs until this is fixed:");
    expect(rows(both)).toEqual(["git isn't installed", expect.stringMatching(/^Warning acme\/api needs go and make/)]);
  });

  it("shows a kind of problem it doesn't know as the server's own text", async () => {
    const api = installFakeApi(noRepos);
    api.workers.workers = [
      worker({ alias: "box", readiness: { status: "not-ready", problems: [problem("newer" as "tool", { text: "a flux capacitor" })], checked } }),
    ];
    expect(openMachine(await openWorkers(), "box")).toHaveTextContent("a flux capacitor");
  });

  it("shows an asleep Fly Sprite as Asleep, with what its last check found", async () => {
    const api = installFakeApi(noRepos);
    api.workers.workers = [
      worker({ alias: "sprite", readiness: { ...ready, status: "asleep", lastStatus: "ready" } }),
      worker({ alias: "half", readiness: { status: "asleep", lastStatus: "not-ready", problems: [problem("github-sign-in")], checked } }),
    ];
    const section = await openWorkers();
    expect(lineOf(section, "sprite")).toHaveTextContent("Asleep");
    // Nothing checks it again by itself, so it waits on the operator.
    expect(lineOf(section, "half")).toHaveTextContent("Needs you");
    const asleep = "Asleep: no jobs, so it isn't checked until one starts.";
    expect(within(openMachine(section, "sprite")).getByText(asleep)).toBeInTheDocument();
    const half = openMachine(section, "half");
    expect(within(half).getByText(`${asleep} Press Check again once it is fixed.`)).toBeInTheDocument();
    expect(half).toHaveTextContent("gh isn't signed in to GitHub");
  });

  describe("accounts on a worker", () => {
    const signIn = "ssh -t cf-linux 'CLAUDE_CONFIG_DIR=~/.claude-work claude auth login'";
    const setup = "ssh -t cf-linux 'CLAUDE_CONFIG_DIR=~/.claude-new claude'";

    it("says each account's problem once, with its button, when none is usable", async () => {
      const api = installFakeApi(noRepos);
      api.workers.workers = [
        worker({
          alias: "cf-linux",
          readiness: {
            status: "not-ready",
            problems: [problem("sign-in", { account: "work" }), problem("first-run", { account: "new" })],
            accounts: [
              { name: "work", dir: "~/.claude-work", signedIn: false, signIn },
              { name: "new", dir: "~/.claude-new", signedIn: true, login: "new@y.com", setup },
            ],
            checked,
          },
        }),
      ];
      const row = openMachine(await openWorkers(), "cf-linux");
      expect(within(row).queryByRole("list", { name: "Accounts on cf-linux" })).not.toBeInTheDocument();
      const [work, first] = within(within(row).getByRole("list", { name: "Problems on cf-linux" })).getAllByRole("listitem") as [HTMLElement, HTMLElement];
      expect(row).toHaveTextContent("Takes no jobs until one of these is fixed:");
      expect(work).toHaveTextContent("work: not signed in");
      expect(within(work).getByRole("button", { name: "Sign in" })).toBeInTheDocument();
      expect(first).toHaveTextContent("new: Claude's first-run setup isn't finished");
      expect(within(first).queryByRole("button", { name: "Sign in" })).not.toBeInTheDocument();
      expect(row.textContent?.match(/not signed in/g)).toHaveLength(1);
      expect(row.textContent?.match(/first-run/g)).toHaveLength(1);
    });

    it("names the repos an account holds back while the worker is ready for the others", async () => {
      const api = installFakeApi(noRepos);
      api.workers.workers = [
        worker({
          alias: "cf-linux",
          readiness: {
            ...ready,
            problems: [
              problem("sign-in", { blocks: false, account: "work", repos: ["acme/api", "acme/web"] }),
              problem("first-run", { blocks: false, repos: ["acme/docs"] }),
            ],
            accounts: [
              { name: "work", dir: "~/.claude-work", signedIn: false, signIn },
              { name: "", dir: "~/.claude", signedIn: true, setup },
              { name: "ok", dir: "~/.claude-ok", signedIn: true, login: "ok@y.com" },
              { name: "ci", dir: "~/.claude-ci", signedIn: false, unchecked: true },
            ],
          },
        }),
      ];
      const section = await openWorkers();
      expect(lineOf(section, "cf-linux")).toHaveTextContent("Ready");
      expect(lineOf(section, "cf-linux")).toHaveTextContent("2 warnings");
      const row = openMachine(section, "cf-linux");
      expect(row).not.toHaveTextContent("Takes no jobs");
      const [work, first] = within(within(row).getByRole("list", { name: "Problems on cf-linux" })).getAllByRole("listitem") as [HTMLElement, HTMLElement];
      expect(work).toHaveTextContent("work: not signed in, which holds back acme/api and acme/web");
      expect(within(work).getByRole("button", { name: "Sign in" })).toBeInTheDocument();
      expect(first).toHaveTextContent("Default account: Claude's first-run setup isn't finished, which holds back acme/docs");
      expect(rows(within(row).getByRole("list", { name: "Accounts on cf-linux" }))).toEqual(["ok: signed in as ok@y.com", "ci: not checked yet"]);
    });

    describe("Claude's first-run setup", () => {
      const firstRun: Readiness = {
        status: "not-ready",
        problems: [problem("first-run", { account: "new" })],
        accounts: [{ name: "new", dir: "~/.claude-new", signedIn: true, setup }],
        checked,
      };
      const unfinished = worker({ alias: "cf-linux", readiness: firstRun });

      it("runs in a terminal in the account's row, which goes once the setup is finished", async () => {
        const api = installFakeApi(noRepos);
        api.workers.workers = [unfinished];
        const section = await openWorkers();
        const row = openMachine(section, "cf-linux");
        expect(sockets).toHaveLength(0);
        fireEvent.click(within(row).getByRole("button", { name: "First run" }));
        expect(sockets.map((s) => s.url)).toEqual(["/api/term/first-run?worker=cf-linux&configDir=~/.claude-new&cols=100&rows=30"]);
        expect(within(row).getByRole("region", { name: "Terminal: Claude's setup, new on cf-linux" })).toBeInTheDocument();
        expect(within(row).queryByRole("button", { name: "First run" })).not.toBeInTheDocument();
        expect(terms[0]?.focused).toBeGreaterThan(0);

        api.workers.workers = [worker({ alias: "cf-linux", readiness: ready })];
        act(() => sockets[0]?.socket.onclose?.({ code: 4000 }));
        await waitFor(() => expect(lineOf(section, "cf-linux")).toHaveTextContent("Ready"));
        expect(within(section).queryByRole("region", { name: /^Terminal/ })).not.toBeInTheDocument();
        expect(within(section).queryByText(/first-run setup/)).not.toBeInTheDocument();
      });

      it("checks the worker when it is closed, as the setup may be finished", async () => {
        const api = installFakeApi(noRepos);
        api.workers.workers = [unfinished];
        const section = await openWorkers();
        const row = openMachine(section, "cf-linux");
        fireEvent.click(within(row).getByRole("button", { name: "First run" }));
        api.readiness = { "cf-linux": ready };
        fireEvent.click(within(row).getByRole("button", { name: "Close terminal" }));
        await waitFor(() => expect(lineOf(section, "cf-linux")).toHaveTextContent("Ready"));
        expect(posts(api, "/api/worker/check").map((p) => p.body)).toEqual([{ alias: "cf-linux" }]);
      });

      it("stays open when its account no longer stops the worker's jobs", async () => {
        const api = installFakeApi(noRepos);
        api.workers.workers = [unfinished];
        const row = openMachine(await openWorkers(), "cf-linux");
        fireEvent.click(within(row).getByRole("button", { name: "First run" }));
        api.readiness = {
          "cf-linux": { ...firstRun, status: "ready", problems: firstRun.problems!.map((p) => ({ ...p, blocks: false })) },
        };
        fireEvent.click(within(row).getByRole("button", { name: "Check again" }));
        await waitFor(() => expect(lineOf(row.parentElement!, "cf-linux")).toHaveTextContent("1 warning"));
        expect(within(row).getByRole("button", { name: "Close terminal" })).toBeInTheDocument();
      });

      it("ends when it is closed, and opens again", async () => {
        const api = installFakeApi(noRepos);
        api.workers.workers = [unfinished];
        api.readiness = { "cf-linux": firstRun };
        const row = openMachine(await openWorkers(), "cf-linux");
        fireEvent.click(within(row).getByRole("button", { name: "First run" }));
        fireEvent.click(within(row).getByRole("button", { name: "Close terminal" }));
        expect(sockets[0]?.socket.closed).toBe(true);
        fireEvent.click(within(row).getByRole("button", { name: "First run" }));
        expect(sockets).toHaveLength(2);
        // Claude quit before it was finished: the button is back, and says so.
        act(() => sockets[1]?.socket.onclose?.({ code: 4000 }));
        expect(await within(row).findByText("The terminal ended before the setup was finished.")).toBeInTheDocument();
        expect(within(row).getByRole("button", { name: "First run" })).toBeInTheDocument();
        fireEvent.click(within(row).getByRole("button", { name: "First run" }));
        cleanup(); // Settings closed
        expect(sockets[2]?.socket.closed).toBe(true);
      });

      it("says to check again when the workers can't be read once it ends", async () => {
        const api = installFakeApi(noRepos);
        api.workers.workers = [unfinished];
        api.readiness = { "cf-linux": firstRun };
        const row = openMachine(await openWorkers(), "cf-linux");
        fireEvent.click(within(row).getByRole("button", { name: "First run" }));
        api.fail = { status: 500, error: "gone" };
        act(() => sockets[0]?.socket.onclose?.({ code: 4000 }));
        expect(await within(row).findByText(/couldn't be read. Press Check again/)).toBeInTheDocument();
      });

      it("isn't offered on a remote device", async () => {
        const api = installFakeApi(noRepos);
        const readiness: Readiness = { ...firstRun, accounts: [{ name: "new", dir: "~/.claude-new", signedIn: true }] };
        api.workers = workers({ canEdit: false, workers: [worker({ alias: "cf-linux", readiness })] });
        const row = openMachine(await openWorkers(), "cf-linux");
        expect(row).toHaveTextContent("Finish it from the Mac's console.");
        expect(within(row).queryByRole("button", { name: "First run" })).not.toBeInTheDocument();
        expect(within(row).queryByRole("button", { name: /Show command/ })).not.toBeInTheDocument();
      });
    });

    it("keeps an account's folder and command behind Show command, with a button that copies it", async () => {
      const writeText = vi.fn(async () => {});
      vi.stubGlobal("navigator", { ...navigator, clipboard: { writeText } });
      onTestFinished(() => void vi.unstubAllGlobals());
      const api = installFakeApi(noRepos);
      api.workers.workers = [
        worker({
          alias: "cf-linux",
          readiness: {
            status: "not-ready",
            problems: [problem("first-run", { account: "new" })],
            accounts: [{ name: "new", dir: "~/.claude-new", signedIn: true, setup }],
            checked,
          },
        }),
      ];
      const row = openMachine(await openWorkers(), "cf-linux");
      const show = within(row).getByRole("button", { name: "Show command" });
      expect(show).toHaveAttribute("aria-expanded", "false");
      expect(within(row).getByText(setup)).not.toBeVisible();
      expect(within(row).getByText("~/.claude-new")).not.toBeVisible();
      fireEvent.click(show);
      expect(show).toHaveAttribute("aria-expanded", "true");
      expect(within(row).getByText(setup)).toBeVisible();
      expect(within(row).getByText("~/.claude-new")).toBeVisible();
      fireEvent.click(within(row).getByRole("button", { name: "Copy" }));
      expect(await within(row).findByText("Copied")).toBeInTheDocument();
      expect(writeText).toHaveBeenCalledWith(setup);
      fireEvent.click(show);
      expect(within(row).getByText(setup)).not.toBeVisible();
    });

    it.each([
      ["the organization, the email being the same", { organization: "Acme" }, { organization: "Globex" }, "work: signed in to Acme, the Mac uses Globex"],
      ["the email, the organization being the same", { email: "a@x.com" }, { email: "b@y.com" }, "work: signed in as a@x.com, the Mac uses b@y.com"],
      ["both", { email: "a@x.com", organization: "Acme" }, { email: "b@y.com", organization: "Globex" }, "work: signed in as a@x.com (Acme), the Mac uses b@y.com (Globex)"],
      ["neither, on a remote device", undefined, undefined, "work: signed in to another login than on the Mac"],
    ])("says of another login only what differs: %s", async (_, login, macLogin, text) => {
      const api = installFakeApi(noRepos);
      api.workers.workers = [
        worker({
          alias: "cf-linux",
          readiness: {
            ...ready,
            problems: [problem("other-login", { blocks: false, account: "work", login, macLogin })],
            accounts: [{ name: "work", dir: "~/.claude-work", signedIn: true, login: "a@x.com (Acme)", differs: "a@x.com (Globex)", signIn }],
          },
        }),
      ];
      const row = openMachine(await openWorkers(), "cf-linux");
      const list = within(row).getByRole("list", { name: "Problems on cf-linux" });
      expect(within(list).getByText(text)).toBeInTheDocument();
      expect(within(list).getByRole("button", { name: "Sign in" })).toBeInTheDocument();
      expect(within(row).queryByRole("list", { name: "Accounts on cf-linux" })).not.toBeInTheDocument();
    });
  });

  it("lists the Mac first, then each worker, a line each: name, state, OS and CPU, and jobs against sessions at once", async () => {
    const api = installFakeApi(noRepos);
    api.workers = workers({
      mac: { os: "darwin", arch: "arm64", cpus: 12, jobs: ["o-r-1", "o-r-2"] },
      workers: [
        worker({ alias: "mini", sessionsAtOnce: 5, jobs: ["o-r-12"], readiness: { ...ready, problems: [problem("encryption", { blocks: false, outdated: ["cipher (aes128-cbc)"] })] } }),
        worker({ alias: "box", sessionsAtOnce: 2, readiness: { status: "not-ready", problems: [problem("tool", { tools: ["tmux"] })], os: "linux", arch: "amd64", cpus: 1, checked } }),
        worker({ alias: "down", readiness: { status: "unreachable", checked } }),
        worker({ alias: "new" }),
      ],
    });
    const section = await openWorkers();
    const lines = within(section).getAllByRole("button", { expanded: false }).slice(1); // after Add a machine
    expect(lines.map((l) => l.textContent)).toEqual([
      "The Mac Ready macOS, arm64, 12 CPUs 2 jobs, no cap ▸",
      "mini Ready macOS, arm64, 10 CPUs 1 job, 5 at once 1 warning▸",
      "box Needs you Linux, amd64, 1 CPU 0 jobs, 2 at once 1 problem stops its jobs▸",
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
    openAddByAlias(section);
    fireEvent.change(within(section).getByLabelText("SSH alias"), { target: { value: "mini" } });
    fireEvent.click(within(section).getByRole("button", { name: "Add worker" }));
    await within(section).findByText("Added mini.");
    expect(section).not.toHaveTextContent(sentence);
  });

  it("keeps the add form open, with what was typed, when adding is refused", async () => {
    const api = installFakeApi(noRepos);
    api.workerRefusal = refusals.workerImplementersOutOfRange;
    const section = await openWorkers();
    openAddByAlias(section);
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
    confirmRemove(busy, "busy");
    expect(await within(busy).findByRole("alert")).toHaveTextContent(refusals.workerRemoveWithJobs.error);
    expect(within(section).getByRole("listitem", { name: "busy" })).toBeInTheDocument();
    api.workerRefusal = undefined;
    openMachine(section, "mini");
    confirmRemove(mini, "mini");
    expect(await within(mini).findByRole("button", { name: "Removing…" })).toBeDisabled();
    expect(within(mini).getByRole("button", { name: "Cancel" })).toBeDisabled(); // it can't be called off any more
    await within(section).findByText("Removed mini.");
    expect(within(section).queryByRole("listitem", { name: "mini" })).not.toBeInTheDocument();
    expect(within(section).getByRole("button", { name: "Add a machine" })).toHaveFocus();
    expect(posts(api, "/api/worker/remove").map((c) => c.body)).toEqual([{ alias: "busy" }, { alias: "mini" }]);
  });

  it("asks before removing a worker, and Cancel sends nothing", async () => {
    const api = installFakeApi(noRepos);
    api.workers.workers = [worker({ alias: "mini", readiness: ready })];
    const section = await openWorkers();
    const mini = openMachine(section, "mini");
    fireEvent.click(within(mini).getByRole("button", { name: "Remove" }));
    const ask = within(mini).getByRole("alertdialog", { name: "Remove mini?" });
    expect(ask).toHaveAccessibleDescription("Code Factory stops using this machine. You can add it again.");
    expect(within(mini).getAllByRole("button", { name: "Remove" })).toHaveLength(1); // the question takes the button's place
    const cancel = within(ask).getByRole("button", { name: "Cancel" });
    expect(cancel).toHaveFocus();
    fireEvent.click(cancel);
    expect(within(mini).queryByRole("alertdialog")).not.toBeInTheDocument();
    expect(within(mini).getByRole("button", { name: "Remove" })).toHaveFocus();
    expect(posts(api, "/api/worker/remove")).toEqual([]);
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
    api.workers.workers = [worker({ alias: "mini", sessionsAtOnce: 4 })]; // the CLI's change shows, as nothing is being edited
    fireEvent.click(within(mini).getByRole("button", { name: "Check again" }));
    await waitFor(() => expect(sessions).toHaveValue(4));
    expect(save()).not.toBeInTheDocument();
    fireEvent.change(sessions, { target: { value: "6" } });
    fireEvent.change(implementers, { target: { value: "3" } });
    fireEvent.click(save()!);
    await within(mini).findByText("Saved.");
    expect(posts(api, "/api/worker").map((c) => c.body)).toEqual([{ alias: "mini", sessionsAtOnce: 6, implementersAtOnce: 3 }]);
    expect(save()).not.toBeInTheDocument();
    expect(lineOf(section, "mini")).toHaveTextContent("6 at once");
  });

  it("saves only the worker's number that was changed, keeping one the server has set since", async () => {
    const api = installFakeApi(noRepos);
    api.workers.workers = [worker({ alias: "mini", sessionsAtOnce: 1, implementersAtOnce: 1 })];
    const mini = openMachine(await openWorkers(), "mini");
    api.workers.workers = [worker({ alias: "mini", sessionsAtOnce: 3, implementersAtOnce: 3 })]; // suggested by a check meanwhile
    fireEvent.change(within(mini).getByLabelText("Implementers at once for mini"), { target: { value: "4" } });
    fireEvent.click(within(mini).getByRole("button", { name: "Save" }));
    await within(mini).findByText("Saved.");
    expect(posts(api, "/api/worker").map((c) => c.body)).toEqual([{ alias: "mini", implementersAtOnce: 4 }]);
    expect(within(mini).getByLabelText("Sessions at once for mini")).toHaveValue(3);
  });

  describe("a change its jobs suggest", () => {
    const suggesting = (afterJobs: Worker["afterJobs"]) => worker({ alias: "mini", sessionsAtOnce: 2, implementersAtOnce: 2, afterJobs });

    it("is saved once accepted, its sessions kept", async () => {
      const api = installFakeApi(noRepos);
      api.workers.workers = [suggesting({ implementers: 3, peak: 55 })];
      const mini = openMachine(await openWorkers(), "mini");
      expect(within(mini).getByText("Memory peaked at 55%: try 3 implementers.")).toBeVisible();
      expect(posts(api, "/api/worker")).toEqual([]);
      const accept = within(mini).getByRole("button", { name: "Use 3 implementers" });
      accept.focus();
      fireEvent.click(accept);
      await within(mini).findByText("Saved.");
      expect(posts(api, "/api/worker").map((c) => c.body)).toEqual([{ alias: "mini", implementersAtOnce: 3 }]);
      expect(within(mini).queryByText(/Memory peaked/)).not.toBeInTheDocument();
      expect(within(mini).getByLabelText("Implementers at once for mini")).toHaveValue(3);
      expect(within(mini).getByLabelText("Implementers at once for mini")).toHaveFocus();
      expect(within(mini).getByLabelText("Sessions at once for mini")).toHaveValue(2);
    });

    it("goes once dismissed, with nothing changed", async () => {
      const api = installFakeApi(noRepos);
      api.workers.workers = [suggesting({ implementers: 1, peak: 95 })];
      const mini = openMachine(await openWorkers(), "mini");
      expect(within(mini).getByText("Memory peaked at 95%: try 1 implementer.")).toBeVisible();
      fireEvent.click(within(mini).getByRole("button", { name: "Dismiss" }));
      await within(mini).findByText("Dismissed until its numbers change.");
      expect(posts(api, "/api/worker/suggestion/dismiss").map((c) => c.body)).toEqual([{ alias: "mini", implementers: 1 }]);
      expect(posts(api, "/api/worker")).toEqual([]);
      expect(within(mini).queryByText(/Memory peaked/)).not.toBeInTheDocument();
      expect(within(mini).getByLabelText("Implementers at once for mini")).toHaveValue(2);
    });

    it("stays, with why, when it is refused", async () => {
      const api = installFakeApi(noRepos);
      api.workers.workers = [suggesting({ implementers: 1, peak: 70, memoryPaused: true })];
      api.workerRefusal = refusals.workerImplementersOutOfRange;
      const mini = openMachine(await openWorkers(), "mini");
      fireEvent.click(within(mini).getByRole("button", { name: "Use 1 implementer" }));
      expect(await within(mini).findByRole("alert")).toHaveTextContent(refusals.workerImplementersOutOfRange.error);
      expect(within(mini).getByText("It was memory-paused while jobs ran: try 1 implementer.")).toBeVisible();
    });

    it("isn't there without one", async () => {
      const api = installFakeApi(noRepos);
      api.workers.workers = [suggesting(undefined)];
      const mini = openMachine(await openWorkers(), "mini");
      expect(within(mini).queryByRole("button", { name: "Dismiss" })).not.toBeInTheDocument();
    });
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

  describe("a worker's GitHub sign-in", () => {
    const signedOut: Readiness = { status: "not-ready", problems: [problem("github-sign-in")], os: "linux", arch: "arm64", cpus: 4, checked };
    const line = (row: HTMLElement) => within(row).getByText("gh isn't signed in to GitHub").closest("li")!;

    it("shows the code to copy, GitHub's page and what it gives the worker, then the login once GitHub approves", async () => {
      const api = installFakeApi(noRepos);
      api.workers.workers = [worker({ alias: "box", readiness: signedOut })];
      const writeText = vi.fn().mockResolvedValue(undefined);
      vi.stubGlobal("navigator", { ...navigator, clipboard: { writeText } });
      onTestFinished(() => void vi.unstubAllGlobals());
      const section = await openWorkers();
      const row = openMachine(section, "box");
      expect(within(line(row)).getByText("Signing in gives box everything your GitHub account can reach.")).toBeVisible();
      fireEvent.click(within(line(row)).getByRole("button", { name: "Sign in" }));

      expect(await within(line(row)).findByText(FAKE_GITHUB_CODE)).toBeVisible();
      expect(within(line(row)).getByText("Signing in gives box everything your GitHub account can reach.")).toBeVisible();
      expect(posts(api, "/api/worker/github").at(-1)?.body).toEqual({ alias: "box" });
      const link = within(line(row)).getByRole("link", { name: "Open GitHub's sign-in page" });
      expect(link).toHaveAttribute("href", "https://github.com/login/device");
      expect(link).toHaveAttribute("target", "_blank");
      fireEvent.click(within(line(row)).getByRole("button", { name: "Copy" }));
      expect(await within(line(row)).findByText("Copied")).toBeInTheDocument();
      expect(writeText).toHaveBeenCalledWith(FAKE_GITHUB_CODE);

      api.githubApproves = "octocat";
      expect(await within(row).findByText("GitHub: signed in as octocat")).toBeVisible();
      expect(lineOf(section, "box")).toHaveTextContent("Ready");
      expect(within(row).queryByRole("button", { name: "Sign in" })).not.toBeInTheDocument();
    });

    it("cancels, says why it ended, and can start again", async () => {
      const api = installFakeApi(noRepos);
      api.workers.workers = [worker({ alias: "box", readiness: signedOut })];
      const row = openMachine(await openWorkers(), "box");
      fireEvent.click(within(row).getByRole("button", { name: "Sign in" }));
      fireEvent.click(await within(row).findByRole("button", { name: "Cancel sign-in" }));
      expect(await within(row).findByRole("alert")).toHaveTextContent("the sign-in was canceled");
      expect(posts(api, "/api/worker/github/cancel").at(-1)?.body).toEqual({ alias: "box" });
      expect(within(row).queryByText(FAKE_GITHUB_CODE)).not.toBeInTheDocument();
      expect(within(row).getByRole("button", { name: "Sign in" })).toBeEnabled();
    });

    it("signs in with a pasted token, which it shows and keeps nowhere", async () => {
      const api = installFakeApi(noRepos);
      api.workers.workers = [worker({ alias: "box", readiness: signedOut })];
      const section = await openWorkers();
      const row = openMachine(section, "box");
      expect(within(row).queryByLabelText("Token")).not.toBeInTheDocument();
      const open = within(line(row)).getByRole("button", { name: "Use a token instead", expanded: false });
      fireEvent.click(open);
      expect(open).toHaveAttribute("aria-expanded", "true");
      const box = within(line(row)).getByLabelText("Token");
      expect(box).toHaveAttribute("type", "password");
      expect(within(line(row)).getByRole("link", { name: "Which permissions it needs" })).toHaveAttribute(
        "href",
        "https://codefactory.cloud/docs/worker-sign-ins/#sign-in-with-a-token",
      );
      const send = within(line(row)).getByRole("button", { name: "Sign in with the token" });
      expect(send).toBeDisabled();
      fireEvent.change(box, { target: { value: " made-up-token " } });
      fireEvent.click(send);

      expect(await within(line(row)).findByText("Signing in with the token…")).toBeVisible();
      expect(posts(api, "/api/worker/github/token").map((p) => p.body)).toEqual([{ alias: "box", token: "made-up-token" }]);
      expect(document.body.innerHTML).not.toContain("made-up-token");
      api.githubApproves = "octocat";
      expect(await within(row).findByText("GitHub: signed in as octocat")).toBeVisible();
      expect(lineOf(section, "box")).toHaveTextContent("Ready");
    });

    it("says why GitHub refused a token, and takes another", async () => {
      const api = installFakeApi(noRepos);
      api.githubRefuses = "GitHub refused the token: error validating token: HTTP 401: Bad credentials";
      api.workers.workers = [worker({ alias: "box", readiness: signedOut })];
      const row = openMachine(await openWorkers(), "box");
      fireEvent.click(within(row).getByRole("button", { name: "Use a token instead" }));
      fireEvent.change(within(row).getByLabelText("Token"), { target: { value: "made-up-token" } });
      fireEvent.click(within(row).getByRole("button", { name: "Sign in with the token" }));
      expect(await within(row).findByRole("alert")).toHaveTextContent("GitHub refused the token");
      expect(within(row).getByLabelText("Token")).toHaveValue("");
      expect(within(row).getByRole("button", { name: "Sign in" })).toBeEnabled();
    });

    it("names the repos it can't push to, with the same sign-in, until one that can", async () => {
      const api = installFakeApi(noRepos);
      const readiness: Readiness = {
        ...signedOut,
        status: "ready",
        githubLogin: "narrow",
        problems: [problem("github-push", { blocks: false, repos: ["acme/api", "acme/web"] })],
      };
      api.workers.workers = [worker({ alias: "box", readiness })];
      const section = await openWorkers();
      expect(lineOf(section, "box")).toHaveTextContent("1 warning");
      const row = openMachine(section, "box");
      const text = "The GitHub sign-in can't push to acme/api or acme/web: none of their jobs run here";
      const held = within(row).getByText(text).closest("li")!;
      expect(held).toHaveTextContent("Warning");
      fireEvent.click(within(held).getByRole("button", { name: "Sign in" }));
      api.githubApproves = "octocat";
      expect(await within(row).findByText("GitHub: signed in as octocat")).toBeVisible();
      expect(within(row).queryByText(text)).not.toBeInTheDocument();
    });

    it("offers the sign-in again after a login that can't push either", async () => {
      const api = installFakeApi(noRepos);
      const readiness: Readiness = { ...signedOut, status: "ready", problems: [problem("github-push", { blocks: false, repos: ["acme/api"] })] };
      const box = worker({ alias: "box", readiness });
      api.workers.workers = [box];
      const row = openMachine(await openWorkers(), "box");
      fireEvent.click(within(row).getByRole("button", { name: "Sign in" }));
      await within(row).findByRole("button", { name: "Cancel sign-in" });
      api.githubSignIns = { box: { worker: "box", configDir: "", phase: "done" } }; // the readiness stays as it was
      expect(await within(row).findByRole("button", { name: "Sign in" })).toBeEnabled();
      expect(within(row).getByText(/can't push to acme\/api/)).toBeVisible();
    });

    it("offers the sign-in again when the workers can't be read once it ends", async () => {
      const api = installFakeApi(noRepos);
      api.workers.workers = [worker({ alias: "box", readiness: signedOut })];
      const row = openMachine(await openWorkers(), "box");
      fireEvent.click(within(row).getByRole("button", { name: "Sign in" }));
      await within(row).findByRole("button", { name: "Cancel sign-in" });
      const dropped = Promise.reject(new Error("the connection dropped"));
      dropped.catch(() => {});
      api.holdWorkers = dropped;
      api.githubSignIns = { box: { worker: "box", configDir: "", phase: "done" } };
      expect(await within(row).findByRole("button", { name: "Sign in" })).toBeEnabled();
    });

    it("has nothing left to cancel while the workers are read once it ends", async () => {
      const api = installFakeApi(noRepos);
      api.workers.workers = [worker({ alias: "box", readiness: signedOut })];
      const row = openMachine(await openWorkers(), "box");
      fireEvent.click(within(row).getByRole("button", { name: "Sign in" }));
      expect(await within(row).findByRole("button", { name: "Cancel sign-in" })).toBeEnabled();
      let read = () => {};
      api.holdWorkers = new Promise((resolve) => (read = resolve));
      api.githubSignIns = { box: { worker: "box", configDir: "", phase: "done" } };
      await waitFor(() => expect(within(row).getByRole("button", { name: "Cancel sign-in" })).toBeDisabled());
      read();
      expect(await within(row).findByRole("button", { name: "Sign in" })).toBeEnabled();
    });

    it("shows a sign-in already under way", async () => {
      const api = installFakeApi(noRepos);
      api.githubSignIns = { box: { worker: "box", configDir: "", phase: "waiting", url: "https://github.com/login/device", code: "ABCD-1234" } };
      api.workers.workers = [worker({ alias: "box", readiness: signedOut })];
      const row = openMachine(await openWorkers(), "box");
      expect(await within(row).findByText("ABCD-1234")).toBeVisible();
    });

    it("sends a remote device to the Mac's console", async () => {
      const api = installFakeApi(noRepos);
      api.workers = workers({ canEdit: false, workers: [worker({ alias: "box", readiness: signedOut })] });
      const row = openMachine(await openWorkers(), "box");
      expect(within(line(row)).getByText("Sign in from the Mac's console.")).toBeVisible();
      expect(within(row).queryByRole("button", { name: "Sign in" })).not.toBeInTheDocument();
    });
  });

  describe("Sign in on a worker", () => {
    const signIn =
      "ssh -t cf-linux 'CLAUDE_CONFIG_DIR=~/.claude-work claude auth login'";
    const signedOut = (): Readiness => ({
      status: "not-ready",
      problems: [problem("sign-in", { account: "work" })],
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
      within(row).getByText("work: not signed in").closest("li")!;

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
          lineOf(section, "cf-linux"),
        ).toHaveTextContent("Ready"),
      );
      expect(posts(api, "/api/login/code").at(-1)?.body).toEqual({
        worker: "cf-linux",
        configDir: "~/.claude-work",
        code: "abc-123",
      });
      expect(
        within(row).queryByRole("button", { name: "Sign in" }),
      ).not.toBeInTheDocument();
      expect(rows(within(row).getByRole("list", { name: "Accounts on cf-linux" }))).toEqual([
        "Default account: signed in",
        "work: signed in",
      ]);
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
            problems: [problem("keychain")],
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
        within(row).getByText("The login Keychain is locked, so Claude's sign-ins can't be read"),
      ).toBeInTheDocument();
      expect(within(row).getByRole("link", { name: "How to fix it" })).toHaveAttribute(
        "href",
        "https://codefactory.cloud/docs/worker-troubleshooting/#keychain-locked-macos-workers",
      );
      expect(
        within(row).queryByRole("button", { name: "Sign in" }),
      ).not.toBeInTheDocument();

      openAddByAlias(section);
      fireEvent.change(within(section).getByLabelText("SSH alias"), {
        target: { value: "cf-linux" },
      });
      fireEvent.click(within(section).getByRole("button", { name: "Check" }));
      expect(await within(section).findByText("work: not signed in")).toBeInTheDocument();
      fireEvent.click(within(section).getByRole("button", { name: "Show command" }));
      expect(within(section).getByText(signIn)).toBeVisible();
      expect(
        within(section).queryByRole("button", { name: "Sign in" }),
      ).not.toBeInTheDocument();
    });
  });
});
