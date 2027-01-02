import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";
import type { ListedIssue, RepoState } from "./api";
import { App } from "./App";
import { forgetMine, useMine } from "./Mine";
import { forgetSections, setShown } from "./QueueSections";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { resetTerminals, sizeTheDesk } from "./test/fakeTerminal";
import { repoCard, showView } from "./test/views";
import { remote as remoteOf, repo, terminal } from "./test/builders";

// A repo's human and waiting issues: a section of its card each, after Triage, that works as Triage does.

const human: ListedIssue[] = [
  { number: 9, title: "Sign up for the mail service", mine: true },
  { number: 12, title: "Test on a real phone" },
  { number: 14, title: "Renew the mail domain" },
];
const waiting: ListedIssue[] = [
  { number: 20, title: "Announce the launch", mine: true },
  { number: 21, title: "Mail the customers after the launch" },
];
const widgets: RepoState = repo("acme/widgets", { triage: [{ number: 3, title: "Crash on save" }], human, waiting });
const pulls = [{ number: 52, title: "Add gears", author: "sam", branch: "b52" }];
const long = Array.from({ length: 10 }, (_, i) => ({ kind: "spec" as const, number: 100 + i, title: `Spec ${i}` }));

// Each list, its switch's name, and the heading and rows it has on All and on Mine.
const lists = [
  { name: "Human", which: "Which human issues", all: ["#9", "#12", "#14"], mine: ["#9"], other: "Waiting (2)" },
  { name: "Waiting", which: "Which waiting issues", all: ["#20", "#21"], mine: ["#20"], other: "Human (3)" },
];

function show() {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
  return render(<App />);
}

const heading = (p: HTMLElement, name: string) => within(p).getByRole("button", { name });
const pick = (p: HTMLElement, which: string, name: "All" | "Mine") => fireEvent.click(within(within(p).getByRole("group", { name: which })).getByRole("button", { name }));
const links = (p: HTMLElement, name: string) => within(within(p).getByRole("list", { name })).getAllByRole("link").map((a) => a.textContent);

beforeEach(() => {
  resetTerminals();
  sizeTheDesk(1200, 800);
});

describe("the Human and Waiting sections", () => {
  it("come after Triage and before Open pull requests, closed, with their counts", async () => {
    installFakeApi({ repos: [{ ...widgets, pullRequests: pulls }] });
    show();
    const p = await repoCard("acme/widgets");
    const heads = within(p).getAllByRole("button", { name: /^(Triage|Human|Waiting|Open pull requests) \(/ });
    expect(heads.map((h) => h.textContent)).toEqual(["▸Triage (1)", "▸Human (3)", "▸Waiting (2)", "▸Open pull requests (1)"]);
    for (const h of heads) expect(h).toHaveAttribute("aria-expanded", "false");
  });

  it("aren't there when they have no issue", async () => {
    installFakeApi({ repos: [{ ...widgets, human: [], waiting: [] }] });
    show();
    const p = await repoCard("acme/widgets");
    expect(heading(p, "Triage (1)")).toBeInTheDocument();
    expect(within(p).queryByRole("button", { name: /^(Human|Waiting)/ })).not.toBeInTheDocument();
  });

  // A device that may not open terminals has them too, with nothing to click but the links.
  it.each([true, false])("list each issue with its link, oldest first (terminals allowed: %s)", async (terminal) => {
    installFakeApi({ repos: [widgets], remote: remoteOf({ level: "lan", remote: !terminal, terminal }) });
    show();
    const p = await repoCard("acme/widgets");
    for (const { name, all } of lists) {
      fireEvent.click(heading(p, `${name} (${all.length})`));
      expect(links(p, name)).toEqual(all);
      const buttons = within(within(p).getByRole("list", { name })).queryAllByRole("button");
      expect(buttons.map((b) => b.getAttribute("aria-label"))).toEqual(terminal ? all.map((n) => `Explain ${n}`) : []);
    }
    const row = within(within(p).getByRole("list", { name: "Human" })).getAllByRole("listitem")[0]!;
    expect(row).toHaveTextContent(/#9\s*Sign up for the mail service/);
    expect(within(row).getByRole("link", { name: "#9" })).toHaveAttribute("href", "https://github.com/acme/widgets/issues/9");
  });

  it("stay as left until the page is reloaded", async () => {
    installFakeApi({ repos: [widgets] });
    const first = show();
    fireEvent.click(heading(await repoCard("acme/widgets"), "Human (3)"));
    first.unmount();
    const second = show();
    const p = await repoCard("acme/widgets");
    expect(heading(p, "Human (3)")).toHaveAttribute("aria-expanded", "true");
    expect(heading(p, "Waiting (2)")).toHaveAttribute("aria-expanded", "false");
    second.unmount();
    forgetSections(); // as a page load does
    show();
    expect(heading(await repoCard("acme/widgets"), "Human (3)")).toHaveAttribute("aria-expanded", "false");
  });

  it("open from outside the card", async () => {
    installFakeApi({ repos: [widgets] });
    show();
    const p = await repoCard("acme/widgets");
    act(() => setShown("acme/widgets", "human", true));
    expect(links(p, "Human")).toEqual(["#9", "#12", "#14"]);
  });
});

describe.each([
  { name: "Human", heads: "Human (3)", list: "human", n: 9 },
  { name: "Waiting", heads: "Waiting (2)", list: "waiting", n: 20 },
])("Explain in the $name section", ({ name, heads, list, n }) => {
  const rows = (p: HTMLElement) => within(within(p).getByRole("list", { name }));

  it("opens an explain terminal for the issue, shows its window, and then offers it on the row", async () => {
    const api = installFakeApi({ repos: [widgets] });
    show();
    const p = await repoCard("acme/widgets");
    fireEvent.click(heading(p, heads));
    fireEvent.click(rows(p).getByRole("button", { name: `Explain #${n}` }));
    await waitFor(() =>
      expect(api.calls).toContainEqual({ method: "POST", path: "/api/terminal", token: FAKE_TOKEN, body: { repo: "acme/widgets", kind: "claude", issue: n, explain: list } }),
    );
    expect(await screen.findByRole("article", { name: `widgets-explain-${n}` })).toBeInTheDocument();
    expect(await rows(p).findByRole("button", { name: `Open its terminal #${n}` })).toBeInTheDocument();
    expect(rows(p).queryByRole("button", { name: `Explain #${n}` })).not.toBeInTheDocument();
    expect(within(await showView("Terminals")).getByRole("list", { name: "Terminals" })).toHaveTextContent(`widgets-explain-${n}`);
  });


  // The server lists only the open ones then, by number.
  it("keeps Open its terminal, and needs you, while the queue can't be read, under Mine too", async () => {
    const open = terminal({ id: "t7", kind: "claude", issue: n, name: `widgets-explain-${n}` });
    installFakeApi({ repos: [repo("acme/widgets", { error: "HTTP 502: Bad Gateway", [list]: [{ number: n, title: "", terminal: "t7", needsYou: true }] })], terminals: [open] });
    show();
    const p = await repoCard("acme/widgets");
    fireEvent.click(heading(p, `${name} (1)`));
    pick(p, `Which ${list} issues`, "Mine");
    expect(heading(p, `${name} (1 of 1)`)).toBeInTheDocument();
    expect(rows(p).getByRole("listitem")).toHaveTextContent("needs you");
    fireEvent.click(rows(p).getByRole("button", { name: `Open its terminal #${n}` }));
    expect(await screen.findByRole("article", { name: open.name })).toBeInTheDocument();
  });
});

describe("an issue in both Triage and Human", () => {
  it("has Open its terminal on both rows while either terminal is open", async () => {
    const both = { number: 9, title: "Sign up for the mail service" };
    installFakeApi({ repos: [{ ...widgets, triage: [both], human: [both] }] });
    show();
    const p = await repoCard("acme/widgets");
    fireEvent.click(heading(p, "Triage (1)"));
    fireEvent.click(heading(p, "Human (1)"));
    fireEvent.click(within(p).getByRole("button", { name: "Explain #9" }));
    await waitFor(() => expect(within(p).getAllByRole("button", { name: "Open its terminal #9" })).toHaveLength(2));
    expect(within(p).queryByRole("button", { name: /^(Explain|Start triage) #9$/ })).not.toBeInTheDocument();
  });
});

describe.each(lists)("the $name section's All / Mine switch", ({ name, which, all, mine, other }) => {
  it("starts on All, and Mine leaves only yours, in that section alone", async () => {
    installFakeApi({ repos: [widgets] });
    show();
    const p = await repoCard("acme/widgets");
    fireEvent.click(heading(p, `${name} (${all.length})`));
    expect(links(p, name)).toEqual(all);
    pick(p, which, "Mine");
    expect(heading(p, `${name} (1 of ${all.length})`)).toBeInTheDocument();
    expect(links(p, name)).toEqual(mine);
    expect(heading(p, other)).toBeInTheDocument();
    expect(heading(p, "Triage (1)")).toBeInTheDocument();
    pick(p, which, "All");
    expect(links(p, name)).toEqual(all);
  });

  it("is remembered for each repo across page loads", async () => {
    installFakeApi({ repos: [widgets, repo("acme/cogs", { human, waiting })] });
    const first = show();
    const p = await repoCard("acme/widgets");
    fireEvent.click(heading(p, `${name} (${all.length})`));
    pick(p, which, "Mine");
    first.unmount();
    forgetMine(); // as a page load does
    forgetSections();
    show();
    expect(heading(await repoCard("acme/widgets"), `${name} (1 of ${all.length})`)).toBeInTheDocument();
    const cogs = screen.getByRole("region", { name: "acme/cogs" });
    expect(within(cogs).getByRole("button", { name: `${name} (${all.length})`, hidden: true })).toBeInTheDocument();
  });
});

describe("the filter over the Human and Waiting sections", () => {
  it("opens each with a match, and shows only what matches", async () => {
    installFakeApi({ repos: [{ ...widgets, queue: long }] });
    show();
    const p = await repoCard("acme/widgets");
    const filter = (value: string) => fireEvent.change(within(p).getByRole("searchbox"), { target: { value } });
    filter("#12");
    expect(heading(p, "Human (1 of 3)")).toHaveAttribute("aria-expanded", "true");
    expect(links(p, "Human")).toEqual(["#12"]);
    expect(heading(p, "Waiting (0 of 2)")).toHaveAttribute("aria-expanded", "false");
    filter("mail");
    expect(links(p, "Human")).toEqual(["#9", "#14"]);
    expect(links(p, "Waiting")).toEqual(["#21"]);
  });

  it("shows past 10 issues, theirs counted", async () => {
    const api = installFakeApi({ repos: [{ ...widgets, queue: long.slice(0, 4) }] }); // 4 + 1 + 3 + 2
    const first = show();
    expect(within(await repoCard("acme/widgets")).queryByRole("searchbox")).not.toBeInTheDocument();
    first.unmount();
    api.state = { ...api.state, repos: [{ ...widgets, queue: long.slice(0, 5) }] };
    show();
    expect(within(await repoCard("acme/widgets")).getByRole("searchbox")).toBeInTheDocument();
  });
});

describe("a list's All / Mine switch read outside its card", () => {
  it("follows the card's at once", async () => {
    function Elsewhere() {
      const [mine] = useMine("human", "acme/widgets");
      return <p data-testid="elsewhere">{mine ? "Mine" : "All"}</p>;
    }
    installFakeApi({ repos: [widgets] });
    show();
    render(<Elsewhere />);
    const p = await repoCard("acme/widgets");
    fireEvent.click(heading(p, "Human (3)"));
    expect(screen.getByTestId("elsewhere")).toHaveTextContent("All");
    pick(p, "Which human issues", "Mine");
    expect(screen.getByTestId("elsewhere")).toHaveTextContent("Mine");
  });
});
