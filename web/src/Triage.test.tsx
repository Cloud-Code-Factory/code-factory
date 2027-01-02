import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { RepoState, ListedIssue } from "./api";
import { App } from "./App";
import { forgetMine } from "./Mine";
import { forgetSections } from "./QueueSections";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { resetTerminals, sizeTheDesk } from "./test/fakeTerminal";
import { repoCard, showView } from "./test/views";
import { remote as remoteOf, repo, terminal } from "./test/builders";

// The triage queue: a repo's open issues with its triage label, in a Triage section of its panel, each with
// Start triage (a triage terminal running /triage <n>) or, while one is open, Open its terminal.

const widgets: RepoState = repo("acme/widgets", {
  queue: [{ kind: "spec", number: 3, title: "Spec: gears" }],
  triage: [
    { number: 9, title: "Crash on save" },
    { number: 12, title: "Dark mode?" },
  ],
});

const triageTerm = terminal({ id: "t7", kind: "claude", issue: 9 });

function show() {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
  return render(<App />);
}

async function panel() {
  return repoCard("acme/widgets");
}

async function openTriage() {
  const p = await panel();
  const head = within(p).getByRole("button", { name: "Triage (2)" });
  expect(head).toHaveAttribute("aria-expanded", "false");
  fireEvent.click(head);
  return within(p).getByRole("list", { name: "Triage" });
}

beforeEach(() => {
  window.localStorage.clear();
  resetTerminals();
  sizeTheDesk(1200, 800);
});
afterEach(() => vi.restoreAllMocks());

describe("the triage queue", () => {
  it("is a collapsed Triage section whose rows link each issue on GitHub", async () => {
    installFakeApi({ repos: [widgets] });
    show();
    const p = await panel();
    expect(within(p).queryByRole("list", { name: "Triage" })).not.toBeInTheDocument();
    const list = await openTriage();
    const rows = within(list).getAllByRole("listitem");
    expect(rows).toHaveLength(2);
    expect(rows[0]).toHaveTextContent(/#9\s*Crash on save/);
    expect(within(rows[0]!).getByRole("link", { name: "#9" })).toHaveAttribute("href", "https://github.com/acme/widgets/issues/9");
  });

  it("has no Triage section when nothing waits for triage", async () => {
    installFakeApi({ repos: [{ ...widgets, triage: [] }] });
    show();
    const p = await panel();
    expect(within(p).queryByRole("button", { name: /^Triage/ })).not.toBeInTheDocument();
  });

  it("Start triage opens a triage terminal for the issue and shows its window", async () => {
    const api = installFakeApi({ repos: [widgets] });
    show();
    const list = await openTriage();
    fireEvent.click(within(list).getByRole("button", { name: "Start triage #9" }));
    await waitFor(() =>
      expect(api.calls).toContainEqual({ method: "POST", path: "/api/terminal", token: FAKE_TOKEN, body: { repo: "acme/widgets", kind: "claude", issue: 9 } }),
    );
    const t = api.state.terminals![0]!;
    expect(await screen.findByRole("article", { name: t.name })).toBeInTheDocument();
    // Its row now offers its terminal instead.
    const open = await within(list).findByRole("button", { name: "Open its terminal #9" });
    expect(open).toHaveClass("icon-button");
    expect(open).toHaveAttribute("title", "Open its terminal");
    expect(within(list).queryByRole("button", { name: "Start triage #9" })).not.toBeInTheDocument();
    expect(within(list).getByRole("button", { name: "Start triage #12" })).toBeInTheDocument();
    // It is in the Terminals view like any blank terminal.
    expect(within(await showView("Terminals")).getByRole("list", { name: "Terminals" })).toHaveTextContent(t.name);
  });

  it("Open its terminal brings the open triage terminal to the front, opening nothing new", async () => {
    const api = installFakeApi({ repos: [{ ...widgets, triage: [{ number: 9, title: "Crash on save", terminal: "t7" }, widgets.triage![1]!] }], terminals: [triageTerm] });
    show();
    const list = await openTriage();
    fireEvent.click(within(list).getByRole("button", { name: "Open its terminal #9" }));
    const win = await screen.findByRole("article", { name: triageTerm.name });
    await waitFor(() => expect(win.querySelector("textarea")).toHaveFocus());
    expect(api.calls.filter((c) => c.path === "/api/terminal")).toHaveLength(0);
  });

  it("keeps an open triage terminal's row, with Open its terminal, while the queue can't be read", async () => {
    installFakeApi({
      repos: [repo("acme/widgets", { error: "HTTP 502: Bad Gateway", triage: [{ number: 9, title: "", terminal: "t7" }] })],
      terminals: [triageTerm],
    });
    show();
    const p = await panel();
    expect(within(p).getByRole("status")).toHaveTextContent("HTTP 502: Bad Gateway");
    expect(within(p).queryByRole("button", { name: /^Queue/ })).not.toBeInTheDocument();
    fireEvent.click(within(p).getByRole("button", { name: "Triage (1)" }));
    const list = within(p).getByRole("list", { name: "Triage" });
    fireEvent.click(within(list).getByRole("button", { name: "Open its terminal #9" }));
    expect(await screen.findByRole("article", { name: triageTerm.name })).toBeInTheDocument();
  });

  it("offers neither button to a device that may not open terminals, only the links", async () => {
    installFakeApi({ repos: [widgets], remote: remoteOf({ level: "lan", remote: true, terminal: false }) });
    show();
    const list = await openTriage();
    expect(within(list).getAllByRole("link")).toHaveLength(2);
    expect(within(list).queryByRole("button")).not.toBeInTheDocument();
  });

  it("is narrowed by the panel's filter, counting X of N", async () => {
    const many: RepoState = {
      ...widgets,
      queue: Array.from({ length: 10 }, (_, i) => ({ kind: "spec" as const, number: 100 + i, title: `Spec ${i}` })),
    };
    installFakeApi({ repos: [many] });
    show();
    const p = await panel();
    fireEvent.change(within(p).getByRole("searchbox"), { target: { value: "dark" } });
    const head = within(p).getByRole("button", { name: "Triage (1 of 2)" });
    expect(head).toHaveAttribute("aria-expanded", "true");
    const rows = within(within(p).getByRole("list", { name: "Triage" })).getAllByRole("listitem");
    expect(rows).toHaveLength(1);
    expect(rows[0]).toHaveTextContent("#12");
  });
});

// Mine is the server's to decide (its mine flag): the page only filters by it.
describe("the triage queue's All / Mine switch", () => {
  const issue = (number: number, title: string, more: Partial<ListedIssue> = {}): ListedIssue => ({ number, title, ...more });
  const some = [issue(9, "Crash on save", { mine: true }), issue(12, "Dark mode?"), issue(14, "Crash on load")];
  const pulls = [
    { number: 52, title: "Add gears", author: "sam", branch: "b52", mine: true },
    { number: 51, title: "Fix a typo", author: "sam", branch: "b51" },
  ];
  const heading = (p: HTMLElement, name: string) => within(p).getByRole("button", { name });
  const button = (p: HTMLElement, name: "All" | "Mine", group = "Which triage issues") => within(within(p).getByRole("group", { name: group })).getByRole("button", { name });
  const numbers = (p: HTMLElement) => within(within(p).getByRole("list", { name: "Triage" })).getAllByRole("link").map((a) => a.textContent);

  it("starts on All, and Mine leaves only yours, counted out of them all", async () => {
    installFakeApi({ repos: [{ ...widgets, triage: some }] });
    show();
    const p = await panel();
    expect(within(p).queryByRole("group", { name: "Which triage issues" })).not.toBeInTheDocument();
    fireEvent.click(heading(p, "Triage (3)"));
    expect(button(p, "All")).toHaveAttribute("aria-pressed", "true");
    expect(numbers(p)).toEqual(["#9", "#12", "#14"]);
    fireEvent.click(button(p, "Mine"));
    expect(button(p, "Mine")).toHaveAttribute("aria-pressed", "true");
    expect(button(p, "All")).toHaveAttribute("aria-pressed", "false");
    expect(numbers(p)).toEqual(["#9"]);
    expect(heading(p, "Triage (1 of 3)")).toBeInTheDocument();
    fireEvent.click(button(p, "All"));
    expect(numbers(p)).toEqual(["#9", "#12", "#14"]);
  });

  it("is remembered per repo across page loads", async () => {
    installFakeApi({ repos: [{ ...widgets, triage: some }, repo("acme/cogs", { triage: some })] });
    const first = show();
    fireEvent.click(heading(await panel(), "Triage (3)"));
    fireEvent.click(button(await panel(), "Mine"));
    first.unmount();
    forgetMine();
    forgetSections(); // as a page load does
    show();
    const p = await panel();
    fireEvent.click(heading(p, "Triage (1 of 3)"));
    expect(button(p, "Mine")).toHaveAttribute("aria-pressed", "true");
    expect(within(screen.getByRole("region", { name: "acme/cogs" })).getByRole("button", { name: "Triage (3)", hidden: true })).toBeInTheDocument();
  });

  it("is apart from the open pull requests' switch, either way", async () => {
    installFakeApi({ repos: [{ ...widgets, triage: some, pullRequests: pulls }] });
    const first = show();
    let p = await panel();
    fireEvent.click(heading(p, "Triage (3)"));
    fireEvent.click(heading(p, "Open pull requests (2)"));
    fireEvent.click(button(p, "Mine"));
    expect(heading(p, "Triage (1 of 3)")).toBeInTheDocument();
    expect(heading(p, "Open pull requests (2)")).toBeInTheDocument();
    fireEvent.click(button(p, "All"));
    fireEvent.click(button(p, "Mine", "Which pull requests"));
    expect(heading(p, "Triage (3)")).toBeInTheDocument();
    expect(heading(p, "Open pull requests (1 of 2)")).toBeInTheDocument();
    first.unmount();
    forgetMine();
    forgetSections();
    show();
    p = await panel();
    expect(heading(p, "Triage (3)")).toBeInTheDocument();
    expect(heading(p, "Open pull requests (1 of 2)")).toBeInTheDocument();
  });

  it("leaves a choice stored for the pull requests before it came as it was", async () => {
    window.localStorage.setItem("code-factory.pulls-mine.v1", JSON.stringify({ "acme/widgets": true }));
    installFakeApi({ repos: [{ ...widgets, triage: some, pullRequests: pulls }] });
    show();
    const p = await panel();
    expect(heading(p, "Triage (3)")).toBeInTheDocument();
    expect(heading(p, "Open pull requests (1 of 2)")).toBeInTheDocument();
  });

  it("stays when none are yours, with a line saying so", async () => {
    installFakeApi({ repos: [{ ...widgets, triage: some.slice(1) }] });
    show();
    const p = await panel();
    fireEvent.click(heading(p, "Triage (2)"));
    fireEvent.click(button(p, "Mine"));
    expect(within(p).getByText("None of these are yours.")).toBeInTheDocument();
    expect(heading(p, "Triage (0 of 2)")).toBeInTheDocument();
    fireEvent.click(button(p, "All"));
    expect(numbers(p)).toEqual(["#12", "#14"]);
  });

  it("has the panel's filter search only yours, and open the section only for a match among them", async () => {
    const queue = Array.from({ length: 10 }, (_, i) => ({ kind: "spec" as const, number: 100 + i, title: `Spec ${i}` }));
    window.localStorage.setItem("code-factory.triage-mine.v1", JSON.stringify({ "acme/widgets": true }));
    installFakeApi({ repos: [{ ...widgets, queue, triage: some }] });
    show();
    const p = await panel();
    const filter = (value: string) => fireEvent.change(within(p).getByRole("searchbox"), { target: { value } });
    filter("dark");
    expect(heading(p, "Triage (0 of 3)")).toHaveAttribute("aria-expanded", "false");
    filter("crash");
    expect(heading(p, "Triage (1 of 3)")).toHaveAttribute("aria-expanded", "true");
    expect(numbers(p)).toEqual(["#9"]);
    filter("dark");
    expect(heading(p, "Triage (0 of 3)")).toHaveAttribute("aria-expanded", "true");
    expect(within(p).queryByText("None of these are yours.")).not.toBeInTheDocument();
  });

  it("keeps an issue listed only for its open terminal under Mine, while the queue can't be read", async () => {
    installFakeApi({ repos: [repo("acme/widgets", { error: "HTTP 502: Bad Gateway", triage: [{ number: 9, title: "", terminal: "t7" }] })], terminals: [triageTerm] });
    show();
    const p = await panel();
    fireEvent.click(heading(p, "Triage (1)"));
    fireEvent.click(button(p, "Mine"));
    expect(heading(p, "Triage (1 of 1)")).toBeInTheDocument();
    expect(within(p).getByRole("button", { name: "Open its terminal #9" })).toBeInTheDocument();
  });

  it("is apart from the repo's Only assigned to me", async () => {
    const api = installFakeApi({ repos: [{ ...widgets, triage: some, onlyAssignedToMe: true }] });
    show();
    const p = await panel();
    fireEvent.click(heading(p, "Triage (3)"));
    expect(button(p, "All")).toHaveAttribute("aria-pressed", "true");
    fireEvent.click(button(p, "Mine"));
    expect(numbers(p)).toEqual(["#9"]);
    expect(api.state.repos[0]!.onlyAssignedToMe).toBe(true);
  });
});
