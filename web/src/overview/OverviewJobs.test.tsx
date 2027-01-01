import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";
import type { State } from "../api";
import { App } from "../App";
import { job, repo, terminal } from "../test/builders";
import { FAKE_TOKEN, installFakeApi } from "../test/fakeApi";
import { resetTerminals, sizeTheDesk, sockets } from "../test/fakeTerminal";
import { facts } from "../test/overviewFacts";
import { refusals } from "../test/refusals";
import { screenWidth } from "../test/screen";

// The jobs in a phone's Overview below Needs you: those running, those that failed, and the line for when all is quiet.

const ago = (minutes: number) => new Date(Date.now() - minutes * 60_000 - 5_000).toISOString();

const here = job({ id: "j1", numbers: [1, 4], title: "Gift cards at checkout", started: ago(125) });
const away = job({ id: "j2", title: "Saved carts", worker: "mini", status: "pr-open", started: ago(7), pr: 12, prUrl: "https://github.com/acme/widgets/pull/12" });
const asking = job({ id: "j3", title: "Gears squeak", status: "needs-you", waitsOnYou: true });
const failed = job({
  id: "j5",
  title: "Loyalty points",
  status: "failed",
  error: "tests failed",
  pr: 30,
  prUrl: "https://github.com/acme/widgets/pull/30",
});
const needsAsking = [{ job: "j3", name: asking.name, repo: asking.repo, why: "asks a question" }];

function open(state: Partial<State>) {
  const api = installFakeApi({ repos: [repo("acme/widgets")], jobs: [], ...state });
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
  render(<App />);
  return api;
}

const section = (name: string) => screen.findByRole("region", { name });
const items = async (name: string) => within(await section(name)).getAllByRole("listitem");
const quiet = /all quiet/i;

beforeEach(() => {
  resetTerminals();
  sizeTheDesk(1200, 800);
  screenWidth(390);
});

describe("Running now in Overview", () => {
  it("lists each running job by title, with its repo, issues, machine, how long and status", async () => {
    open({ jobs: [here, away] });
    const [first, second, ...rest] = await items("Running now");
    expect(rest).toEqual([]);
    expect(first).toHaveTextContent(/Gift cards at checkout.*acme\/widgets.*working.*on the Mac.*for 2 h 5 min/);
    expect(within(first!).getAllByRole("link").map((a) => a.textContent)).toEqual(["#1", "#4"]);
    expect(second).toHaveTextContent(/Saved carts.*acme\/widgets.*PR open.*on mini.*for 7 min/);
    expect(within(second!).getByRole("link", { name: "Pull request #12" })).toHaveAttribute("href", away.prUrl);
    expect(screen.queryByText(quiet)).not.toBeInTheDocument();
  });

  it("has the repo on a line of its own, then the machine, time, issues and pull request together", async () => {
    open({ jobs: [here, away] });
    const [first, second] = await items("Running now");
    expect(first!.querySelector(".win-row-meta")!.textContent).toBe("acme/widgets");
    expect(facts(first!)).toBe("on the Mac · for 2 h 5 min · #1 #4");
    expect(facts(second!)).toBe("on mini · for 7 min · #2 · #12");
  });

  it("gives a screen reader the machine and time with the button, without separators", async () => {
    open({ jobs: [here] });
    const button = within(await section("Running now")).getByRole("button", { name: /Gift cards/ });
    expect(button).toHaveAccessibleDescription("on the Mac for 2 h 5 min");
    expect(within(button).queryByRole("link")).toBeNull();
  });

  it("links a working job's pull request, and says while it is a draft", async () => {
    open({ jobs: [{ ...here, pr: 14, prUrl: "https://github.com/acme/widgets/pull/14", prDraft: true }] });
    const [item] = await items("Running now");
    expect(item).toHaveTextContent("working");
    expect(within(item!).getByRole("link", { name: "Pull request #14 (draft)" })).toHaveAttribute("href", "https://github.com/acme/widgets/pull/14");
  });

  it("says a job's worker can't be reached in place of its status", async () => {
    open({ jobs: [{ ...away, unreachable: ago(1) }] });
    const [item] = await items("Running now");
    expect(item).toHaveTextContent("worker unreachable");
    expect(item).not.toHaveTextContent("PR open");
  });

  it("opens a job's window full screen at a tap, one that closed included, and Back returns to Overview", async () => {
    open({ jobs: [here] });
    const tap = async () => {
      fireEvent.click(within(await section("Running now")).getByRole("button", { name: /Gift cards/ }));
      const win = await screen.findByRole("article", { name: here.name });
      await waitFor(() => expect(win).toHaveAttribute("data-full", "true"));
    };
    await tap();
    await waitFor(() => expect(sockets).toHaveLength(1));
    act(() => sockets[0]!.socket.onclose?.({ code: 4000 }));
    // its window closed, the job runs on: its row stays, and opens it again
    await tap();
    await waitFor(() => expect(sockets).toHaveLength(2));
    fireEvent.click(screen.getByRole("button", { name: "Back to Overview" }));
    await section("Running now");
    expect(screen.getByRole("tab", { name: /^Overview/ })).toHaveAttribute("aria-selected", "true");
    expect(screen.queryByRole("article")).not.toBeInTheDocument();
  });

  it("shows every job, once, and no terminal that doesn't wait on you", async () => {
    const many = Array.from({ length: 9 }, (_, i) => job({ id: `j${20 + i}`, title: `Job ${i}` }));
    const shell = terminal({ id: "t1", title: "A blank shell" });
    const claude = terminal({ id: "t2", kind: "claude", issue: 9, title: "Triage at work" });
    const stuck = job({ id: "j6", title: "Stuck merge", status: "merge-stuck", failed: true, live: false, waitsOnYou: true });
    open({
      jobs: [...many, asking, failed, stuck, job({ id: "j7", title: "Was stopped", status: "stopped" }), job({ id: "j8", title: "Was merged", status: "merged" })],
      terminals: [shell, claude],
      needsYou: [...needsAsking, { job: "j6", name: stuck.name, repo: stuck.repo, why: "its merge is stuck" }],
    });
    expect(await items("Running now")).toHaveLength(9);
    expect(await items("Failed")).toHaveLength(1);
    expect(await items("Needs you")).toHaveLength(2);
    expect(screen.getAllByRole("region").map((r) => within(r).queryByRole("heading", { level: 2 })?.textContent).filter((h) => /^(Needs|Running|Failed)/.test(h ?? ""))).toEqual([
      "Needs you",
      "Running now",
      "Failed",
    ]);
    for (const title of ["Gears squeak", "Stuck merge", "Loyalty points"]) expect(screen.getAllByText(title)).toHaveLength(1);
    for (const title of ["A blank shell", "Triage at work", "Was stopped", "Was merged"]) expect(screen.queryByText(title)).not.toBeInTheDocument();
    expect(screen.queryByText(/\+\d+ more/)).not.toBeInTheDocument();
  });
});

describe("Failed in Overview", () => {
  it("lists failed jobs, the newest first, with their links, error and Dismiss, and nothing to tap besides", async () => {
    open({ jobs: [failed, job({ id: "j9", title: "Newer", status: "failed", error: "no session" })] });
    const [first, second, ...rest] = await items("Failed");
    expect(rest).toEqual([]);
    expect(first).toHaveTextContent(/Newer.*acme\/widgets.*no session/);
    expect(second).toHaveTextContent(/Loyalty points.*acme\/widgets.*tests failed/);
    expect(within(second!).getByRole("link", { name: "#5" })).toHaveAttribute("href", "https://github.com/acme/widgets/issues/5");
    expect(within(second!).getByRole("link", { name: "Pull request #30" })).toHaveAttribute("href", failed.prUrl);
    expect(within(second!).getAllByRole("button").map((b) => b.getAttribute("aria-label"))).toEqual(["Dismiss widgets-spec-5"]);
  });

  it("has its links together under its repo, apart from its error", async () => {
    open({ jobs: [failed] });
    const [item] = await items("Failed");
    expect(facts(item!)).toBe("#5 · #30");
    expect(item!.querySelector(".overview-details")!.textContent).toBe("tests failed");
  });

  it("dismisses one from its row, and then all is quiet", async () => {
    const api = open({ jobs: [failed] });
    fireEvent.click(within(await section("Failed")).getByRole("button", { name: "Dismiss widgets-spec-5" }));
    expect(await screen.findByText(quiet)).toBeInTheDocument();
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/dismiss", token: FAKE_TOKEN, body: { id: "j5" } });
    expect(screen.queryByRole("region", { name: "Failed" })).not.toBeInTheDocument();
  });

  it("says why a dismiss was refused", async () => {
    const api = open({ jobs: [failed] });
    api.dismissRefusal = refusals.dismissNotFinished;
    fireEvent.click(within(await section("Failed")).getByRole("button", { name: "Dismiss widgets-spec-5" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(refusals.dismissNotFinished.error);
  });
});

describe("Overview with nothing running, waiting or failed", () => {
  it("says all is quiet, whatever finished and whichever terminals are open", async () => {
    open({ jobs: [job({ id: "j8", status: "merged" })], terminals: [terminal({ id: "t1" })] });
    expect(await screen.findByText(quiet)).toBeInTheDocument();
    expect(screen.queryByRole("region", { name: "Running now" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Go to Repos" })).not.toBeInTheDocument();
  });

  it("doesn't while something waits on you", async () => {
    open({ jobs: [asking], needsYou: needsAsking });
    await section("Needs you");
    expect(screen.queryByText(quiet)).not.toBeInTheDocument();
  });

  it("points to Repos instead with no repos, and lists a job with none too", async () => {
    const api = open({ repos: [] });
    expect(await screen.findByRole("button", { name: "Go to Repos" })).toBeInTheDocument();
    expect(screen.queryByText(quiet)).not.toBeInTheDocument();
    api.state = { ...api.state, jobs: [here] };
    fireEvent.click(screen.getByRole("button", { name: "Pause all starting" }));
    expect(await items("Running now")).toHaveLength(1);
    expect(screen.queryByRole("button", { name: "Go to Repos" })).not.toBeInTheDocument();
  });
});
