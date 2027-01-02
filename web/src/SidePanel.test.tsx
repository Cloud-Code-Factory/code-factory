import { fireEvent, render, screen, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { RepoState } from "./api";
import { App } from "./App";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { resetTerminals, sizeTheDesk } from "./test/fakeTerminal";
import { needsYouList, repoCard, showView } from "./test/views";
import { job, remote as remoteOf, repo as repoOf } from "./test/builders";
import { terminal } from "./test/builders";

const widgets: RepoState = repoOf("acme/widgets");
const gadgets: RepoState = repoOf("acme/gadgets");
const idle: RepoState = repoOf("acme/idle");

const waiting = job({ id: "b", numbers: [4], status: "needs-you", waiting: "Claude needs your permission to use Bash" });
const shell = terminal({ id: "t1", repo: "acme/gadgets" });

function openLink() {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
}

function rail() {
  return screen.findByRole("navigation", { name: "Side panel views" });
}

async function railButton(name: "Overview" | "Repos" | "Terminals") {
  return within(await rail()).getByRole("button", { name });
}

beforeEach(() => {
  resetTerminals();
  sizeTheDesk(1200, 800);
});

describe("the side panel's rail", () => {
  it("has no « / » toggle, and opens on Overview on a first visit; Repos has the repo cards and Add repo, no Accounts, no Jobs card", async () => {
    installFakeApi({ repos: [widgets], jobs: [waiting] });
    openLink();
    render(<App />);
    const side = await screen.findByRole("complementary", { name: "Side panel" });
    expect(within(side).queryByRole("button", { name: /side panel/ })).not.toBeInTheDocument();
    expect(side).not.toHaveTextContent("«");
    expect(await railButton("Overview")).toHaveAttribute("aria-pressed", "true");
    expect(await railButton("Repos")).toHaveAttribute("aria-pressed", "false");
    expect(await railButton("Terminals")).toHaveAttribute("aria-pressed", "false");
    expect(within(side).getByRole("region", { name: "Overview" })).toBeVisible();
    expect(within(side).queryByRole("region", { name: "Repos" })).not.toBeInTheDocument();
    const repos = await showView("Repos");
    expect(within(side).queryByRole("region", { name: "Overview" })).not.toBeInTheDocument();
    expect(within(repos).getByRole("region", { name: "acme/widgets" })).toBeInTheDocument();
    expect(within(repos).getByRole("button", { name: "Add repo" })).toBeInTheDocument();
    expect(within(side).queryByRole("region", { name: "Accounts" })).not.toBeInTheDocument();
    expect(screen.queryByRole("region", { name: "Jobs" })).not.toBeInTheDocument();
    expect(within(side).queryByRole("region", { name: "Terminals" })).not.toBeInTheDocument();
    expect(within(side).queryByRole("region", { name: "Desktop" })).not.toBeInTheDocument();
  });

  it("has Overview, Repos and Terminals, in that order, each with an icon and a tooltip", async () => {
    installFakeApi({ repos: [widgets] });
    openLink();
    render(<App />);
    const buttons = within(await rail()).getAllByRole("button");
    expect(buttons.map((b) => b.getAttribute("aria-label"))).toEqual(["Overview", "Repos", "Terminals"]);
    expect(buttons.map((b) => b.title)).toEqual(["Hide Overview", "Repos", "Terminals"]);
    for (const b of buttons) expect(b.querySelector("svg")).not.toBeNull();
    fireEvent.click(buttons[1]!);
    expect(buttons.map((b) => b.title)).toEqual(["Overview", "Hide Repos", "Terminals"]);
  });

  it("switches views, hides the panel on the active button, and opens it again on any", async () => {
    installFakeApi({ repos: [widgets], jobs: [waiting], needsYou: [{ job: "b", name: "widgets-spec-4", repo: "acme/widgets", why: "Claude needs your permission to use Bash" }] });
    openLink();
    render(<App />);
    const side = await screen.findByRole("complementary", { name: "Side panel" });
    fireEvent.click(await railButton("Terminals"));
    expect(within(side).getByRole("region", { name: "Terminals" })).toBeVisible();
    expect(within(side).queryByRole("region", { name: "Repos" })).not.toBeInTheDocument();
    expect(await railButton("Terminals")).toHaveAttribute("aria-pressed", "true");

    fireEvent.click(await railButton("Terminals"));
    expect(side).toHaveAttribute("data-open", "false");
    expect(within(side).queryByRole("region", { name: "Terminals" })).not.toBeInTheDocument();
    expect(within(side).queryByRole("region", { name: "Repos" })).not.toBeInTheDocument();
    expect(await railButton("Repos")).toHaveAttribute("aria-pressed", "false");
    expect(await railButton("Terminals")).toHaveAttribute("aria-pressed", "false");
    expect(await needsYouList()).toBeVisible();
    expect(screen.getByRole("region", { name: "Desktop" })).toBeVisible();

    fireEvent.click(await railButton("Repos"));
    expect(side).toHaveAttribute("data-open", "true");
    expect(within(side).getByRole("region", { name: "Repos" })).toBeVisible();

    fireEvent.click(await railButton("Overview"));
    expect(within(side).getByRole("region", { name: "Overview" })).toBeVisible();
    expect(within(side).queryByRole("region", { name: "Repos" })).not.toBeInTheDocument();
    fireEvent.click(await railButton("Overview"));
    expect(side).toHaveAttribute("data-open", "false");
    expect(within(side).queryByRole("region", { name: "Overview" })).not.toBeInTheDocument();
    expect(await railButton("Overview")).toHaveAttribute("aria-pressed", "false");
  });

  it("keeps a hidden view's content mounted, so a half-filled form survives", async () => {
    installFakeApi({ repos: [widgets] });
    openLink();
    render(<App />);
    const repos = await showView("Repos");
    fireEvent.click(within(repos).getByRole("button", { name: "Add repo" }));
    const field = within(screen.getByRole("dialog", { name: "Add repo" })).getAllByRole("spinbutton")[0]!;
    fireEvent.change(field, { target: { value: "7" } });
    fireEvent.click(await railButton("Overview"));
    expect(repos).not.toBeVisible();
    fireEvent.click(await railButton("Terminals"));
    expect(repos).not.toBeVisible();
    fireEvent.click(await railButton("Terminals"));
    fireEvent.click(await railButton("Repos"));
    expect(field).toBeInTheDocument();
    expect(field).toHaveValue(7);
  });

  it("remembers the view, and that the panel is hidden, across a reload", async () => {
    installFakeApi({ repos: [widgets] });
    openLink();
    const first = render(<App />);
    fireEvent.click(await railButton("Terminals"));
    first.unmount();
    const second = render(<App />);
    expect(await railButton("Terminals")).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByRole("region", { name: "Terminals" })).toBeVisible();

    fireEvent.click(await railButton("Terminals"));
    second.unmount();
    render(<App />);
    const side = await screen.findByRole("complementary", { name: "Side panel" });
    await rail();
    expect(side).toHaveAttribute("data-open", "false");
    expect(within(side).queryByRole("region", { name: "Repos" })).not.toBeInTheDocument();
  });

  it("remembers Overview across a reload", async () => {
    installFakeApi({ repos: [widgets] });
    openLink();
    const first = render(<App />);
    await showView("Repos");
    await showView("Overview");
    first.unmount();
    render(<App />);
    expect(await railButton("Overview")).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByRole("region", { name: "Overview" })).toBeVisible();
  });

  it.each([
    ["overview", "Overview"],
    ["repos", "Repos"],
    ["open", "Repos"],
    ["terminals", "Terminals"],
    ["hidden", null],
    ["closed", null],
    ["something else", "Overview"],
    ["", "Overview"],
  ] as const)("takes a kept %j, the old words too, as %s", async (kept, view) => {
    window.localStorage.setItem("code-factory.side.v1", kept);
    installFakeApi({ repos: [widgets] });
    openLink();
    render(<App />);
    await rail();
    const side = screen.getByRole("complementary", { name: "Side panel" });
    expect(side).toHaveAttribute("data-open", String(view !== null));
    for (const name of ["Overview", "Repos", "Terminals"] as const) expect(await railButton(name)).toHaveAttribute("aria-pressed", String(name === view));
  });

  it("opens on Overview where the kept view can't be read", async () => {
    const real = Storage.prototype.getItem;
    vi.spyOn(Storage.prototype, "getItem").mockImplementation(function (this: Storage, key) {
      if (key === "code-factory.side.v1") throw new DOMException("denied", "SecurityError");
      return real.call(this, key);
    });
    installFakeApi({ repos: [widgets] });
    openLink();
    render(<App />);
    expect(await railButton("Overview")).toHaveAttribute("aria-pressed", "true");
  });

  it("counts live jobs and open blank terminals on the Terminals button, the needs-you dot being on Overview while a job waits on you", async () => {
    installFakeApi({
      repos: [widgets, gadgets],
      jobs: [waiting, job({ id: "c", numbers: [5] }), job({ id: "d", numbers: [6], status: "merged" })],
      terminals: [shell],
    });
    openLink();
    render(<App />);
    const b = await railButton("Terminals");
    expect(await within(b).findByText("3")).toHaveClass("rail-count");
    expect(within(b).queryByRole("img", { name: "Needs you" })).not.toBeInTheDocument();
    expect(b).toHaveAccessibleName("Terminals");
    expect(b).toHaveAccessibleDescription("3 running");
    const overview = await railButton("Overview");
    expect(within(overview).getByRole("img", { name: "Needs you" })).toBeInTheDocument();
    expect(overview).toHaveAccessibleName("Overview");
    expect(overview).toHaveAccessibleDescription("a job needs you");
  });

  it("leaves the count out at zero, and the dot out when nothing waits", async () => {
    installFakeApi({ repos: [widgets], jobs: [job({ id: "j", numbers: [4], status: "merged" })] });
    openLink();
    render(<App />);
    const b = await railButton("Terminals");
    expect(b.querySelector(".rail-count")).toBeNull();
    expect(b).not.toHaveAttribute("aria-describedby");
    const overview = await railButton("Overview");
    expect(within(overview).queryByRole("img", { name: "Needs you" })).not.toBeInTheDocument();
    expect(overview).not.toHaveAttribute("aria-describedby");
  });
});

describe("the Terminals view", () => {
  it("groups jobs, then blank terminals, under a heading per repo, Clear finished on top and Other windows at the bottom", async () => {
    installFakeApi({
      repos: [widgets, idle, gadgets],
      jobs: [
        job({ id: "a", numbers: [4] }),
        job({ id: "g", repo: "acme/gadgets", numbers: [9], status: "failed", account: "work" }),
        job({ id: "x", repo: "acme/gone", numbers: [1] }),
      ],
      terminals: [shell, { ...shell, id: "t2", repo: "acme/widgets", kind: "claude", name: "widgets-claude-t2" }],
      unknownWindows: [{ id: "@7", name: "by-hand", dead: false }],
    });
    openLink();
    render(<App />);
    const view = await showView("Terminals");
    await within(view).findAllByRole("list", { name: "Jobs" });
    const headings = within(view).getAllByRole("heading").map((h) => h.textContent);
    // The state's order, a repo with nothing left out, a repo no longer in the config after them, Other windows last.
    expect(headings).toEqual(["acme/widgets", "acme/gadgets", "acme/gone", "Other windows"]);

    const clear = within(view).getByRole("button", { name: "Clear finished" });
    const first = within(view).getByRole("region", { name: "Running in acme/widgets" });
    expect(clear.compareDocumentPosition(first) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();

    const lists = within(first).getAllByRole("list").filter((l) => l.parentElement === first);
    expect(lists.map((l) => l.getAttribute("aria-label"))).toEqual(["Jobs", "Terminals"]);
    const row = within(within(first).getByRole("list", { name: "Jobs" })).getByRole("listitem");
    expect(row).toHaveTextContent("widgets-spec-4");
    // A job row doesn't name the account, default or named.
    expect(row).not.toHaveTextContent(/on the/);
    expect(row).not.toHaveTextContent(/account/);
    const gadgetsRegion = within(view).getByRole("region", { name: "Running in acme/gadgets" });
    const named = within(within(gadgetsRegion).getByRole("list", { name: "Jobs" })).getByRole("listitem");
    expect(named).toHaveTextContent("gadgets-spec-9");
    expect(named).not.toHaveTextContent(/on the|work/);
    expect(within(row).getByRole("link", { name: "#4" })).toBeInTheDocument();
    expect(within(row).getByRole("button", { name: "Show window widgets-spec-4" })).toBeInTheDocument();
    expect(within(row).getByRole("button", { name: "Stop widgets-spec-4" })).toBeInTheDocument();
    const term = within(within(first).getByRole("list", { name: "Terminals" })).getByRole("listitem");
    expect(term).toHaveTextContent("widgets-claude-t2");
    expect(term).toHaveTextContent("Claude");
    expect(within(term).getByRole("button", { name: "Show window widgets-claude-t2" })).toBeInTheDocument();
    expect(within(term).getByRole("button", { name: "Close widgets-claude-t2" })).toBeInTheDocument();

    const gadgetsGroup = within(view).getByRole("region", { name: "Running in acme/gadgets" });
    expect(within(gadgetsGroup).getByRole("button", { name: "Dismiss gadgets-spec-9" })).toBeInTheDocument();
    expect(within(within(gadgetsGroup).getByRole("list", { name: "Terminals" })).getByRole("listitem")).toHaveTextContent("gadgets-shell-t1");

    const other = within(view).getByRole("region", { name: "Other windows" });
    expect(within(other).getByRole("listitem")).toHaveTextContent("by-hand");
  });

  it("says which worker a job runs on, and nothing of the machine for a job on this one", async () => {
    installFakeApi({ repos: [widgets], jobs: [job({ id: "w", numbers: [4], worker: "cf-linux" }), job({ id: "l", numbers: [5] })] });
    openLink();
    render(<App />);
    const view = await showView("Terminals");
    const [onWorker, here] = within(await within(view).findByRole("list", { name: "Jobs" })).getAllByRole("listitem");
    expect(onWorker).toHaveTextContent("widgets-spec-4");
    expect(within(onWorker!).getByText("on cf-linux")).toHaveAttribute("title", "Runs on the worker cf-linux");
    expect(here).not.toHaveTextContent(/ on /);
  });

  it("marks a job whose worker can't be reached, and keeps it out of Needs you", async () => {
    installFakeApi({
      repos: [widgets],
      jobs: [job({ id: "w", numbers: [4], worker: "cf-linux", unreachable: "2026-12-19T10:00:00Z" }), job({ id: "l", numbers: [5], worker: "cf-linux" })],
    });
    openLink();
    render(<App />);
    const view = await showView("Terminals");
    const [down, up] = within(await within(view).findByRole("list", { name: "Jobs" })).getAllByRole("listitem");
    expect(within(down!).getByText("worker unreachable")).toHaveAttribute("title", expect.stringMatching(/cf-linux can't be reached.*kept/));
    expect(down).toHaveTextContent("working");
    expect(up).not.toHaveTextContent("unreachable");
  });

  it("has no Clear finished while nothing has finished", async () => {
    installFakeApi({ repos: [widgets], jobs: [job({ id: "j", numbers: [4] })] });
    openLink();
    render(<App />);
    const view = await showView("Terminals");
    await within(view).findAllByRole("list", { name: "Jobs" });
    expect(within(view).queryByRole("button", { name: "Clear finished" })).not.toBeInTheDocument();
  });

  it("says so in one line when nothing is running", async () => {
    installFakeApi({ repos: [widgets] });
    openLink();
    render(<App />);
    const view = await showView("Terminals");
    expect(view).toHaveTextContent(/^Nothing is running\.$/);
  });

  it("still lists jobs and blank terminals where the live terminal isn't allowed, with no Open terminal in the repo card", async () => {
    installFakeApi({ repos: [gadgets], jobs: [job({ id: "j", repo: "acme/gadgets", numbers: [4], name: "widgets-spec-4" })], terminals: [shell], remote: remoteOf({ level: "LAN", remote: true, terminal: false }) });
    openLink();
    render(<App />);
    const card = await repoCard("acme/gadgets");
    expect(within(card).queryByRole("button", { name: "Open a shell in acme/gadgets" })).not.toBeInTheDocument();
    const view = await showView("Terminals");
    expect(await within(view).findByRole("list", { name: "Jobs" })).toBeInTheDocument();
    expect(within(view).getByRole("list", { name: "Terminals" })).toHaveTextContent("gadgets-shell-t1");
  });
});
