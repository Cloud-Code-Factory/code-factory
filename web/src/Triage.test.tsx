import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { RepoState } from "./api";
import { App } from "./App";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { resetTerminals, sizeTheDesk } from "./test/fakeTerminal";
import { showView } from "./test/views";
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
  return screen.findByRole("region", { name: "acme/widgets" });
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
    expect(await within(list).findByRole("button", { name: "Open its terminal #9" })).toBeInTheDocument();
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
