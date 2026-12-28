import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";
import type { State } from "./api";
import { App } from "./App";
import { account, job, repo, terminal } from "./test/builders";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { resetTerminals, sizeTheDesk } from "./test/fakeTerminal";
import { screenWidth } from "./test/screen";
import { needsYouList, showView } from "./test/views";

// What every button that acts on a job, a terminal or a repo does alike when its call is refused, wherever it is: it
// stays busy until the state was read again, and why shows at the top of the page.

const merging = job({ id: "j1", status: "waiting-for-merge", waiting: "ready to merge", canMerge: true, pr: 30 });
const nothing = job({ id: "j2", status: "nothing-to-build", waiting: "built already", nothingToBuild: true, built: [2] });
const working = job({ id: "j3" });
const failed = job({ id: "j4", status: "failed", error: "tests failed", canResume: true });
const review = terminal({ id: "t7", name: "widgets-review-52", kind: "claude", pullRequest: 52, canMerge: true });

const state: Partial<State> = {
  repos: [repo("acme/widgets")],
  accounts: [account({ name: "" }), account({ name: "work" })],
  jobs: [merging, nothing, working, failed],
  terminals: [review],
  needsYou: [merging, nothing].map((j) => ({ job: j.id, name: j.name, repo: j.repo, why: j.waiting! })),
};

type Place = () => Promise<HTMLElement>;
const inWindow = (name: string): Place => () => screen.findByRole("article", { name });
const inTerminals: Place = () => showView("Terminals");
const inRepos: Place = () => showView("Repos");
const onTab = (tab: string | RegExp): Place => async () => {
  fireEvent.click(await screen.findByRole("tab", { name: tab }));
  return screen.getByRole("main");
};
const inPhoneWindow = (name: string): Place => async () => {
  const main = await onTab(/Windows/)();
  fireEvent.click(within(main).getByRole("button", { name: new RegExp(name) }));
  return screen.findByRole("article", { name });
};

interface Button {
  name: string;
  busy: string; // what it says while busy, in its text or its tooltip
  path: string;
  confirm?: string; // the button of the dialog it asks in first
}
const merge: Button = { name: `Merge ${merging.name}`, busy: "Merging…", path: "/api/merge" };
const mergeReview: Button = { name: `Merge ${review.name}`, busy: "Merging…", path: "/api/merge" };
const close: Button = { name: `Close #2 and end ${nothing.name}`, busy: "Closing…", path: "/api/close-built" };
const end: Button = { name: `End job ${nothing.name}`, busy: "Ending…", path: "/api/end-job" };
const stop: Button = { name: `Stop ${working.name}`, busy: "Stopping…", path: "/api/stop" };
const dismiss: Button = { name: `Dismiss ${failed.name}`, busy: "Dismissing…", path: "/api/dismiss" };
const resume: Button = { name: `Resume ${failed.name}`, busy: "Resuming…", path: "/api/resume" };
const clear: Button = { name: "Clear finished", busy: "Clearing…", path: "/api/clear-finished" };
const closeTerminal: Button = { name: `Close ${review.name}`, busy: "Closing…", path: "/api/terminal/close", confirm: "Close terminal" };
const refresh: Button = { name: "Refresh from GitHub", busy: "Reading from GitHub…", path: "/api/refresh" };

const desktop: [string, Button, Place][] = [
  ["a job's window", merge, inWindow(merging.name)],
  ["a job's window", close, inWindow(nothing.name)],
  ["a job's window", end, inWindow(nothing.name)],
  ["a job's window", stop, inWindow(working.name)],
  ["a review terminal's window", mergeReview, inWindow(review.name)],
  ["a review terminal's window", closeTerminal, inWindow(review.name)],
  ["Terminals", merge, inTerminals],
  ["Terminals", close, inTerminals],
  ["Terminals", end, inTerminals],
  ["Terminals", stop, inTerminals],
  ["Terminals", resume, inTerminals],
  ["Terminals", dismiss, inTerminals],
  ["Terminals", clear, inTerminals],
  ["Terminals", closeTerminal, inTerminals],
  ["Repos", refresh, inRepos],
];
const phone: [string, Button, Place][] = [
  ["Overview", merge, onTab(/Overview/)],
  ["Overview", close, onTab(/Overview/)],
  ["Overview", end, onTab(/Overview/)],
  ["Overview", resume, onTab(/Overview/)],
  ["Overview", dismiss, onTab(/Overview/)],
  ["a job's window", stop, inPhoneWindow(working.name)],
  ["a review terminal's window", mergeReview, inPhoneWindow(review.name)],
  ["a review terminal's window", closeTerminal, inPhoneWindow(review.name)],
  ["Windows", resume, onTab(/Windows/)],
  ["Windows", dismiss, onTab(/Windows/)],
  ["Windows", clear, onTab(/Windows/)],
  ["Repos", refresh, onTab(/Repos/)],
];

const LOST = "Code Factory didn't answer. Try again in a moment.";

// open shows the console, with the call to path on its way until refuse, and the read after it until its answer.
function open(path: string) {
  const api = installFakeApi(state);
  let refuse = () => {};
  api.hold[path] = new Promise<void>((_, reject) => {
    refuse = () => reject(new TypeError("Failed to fetch"));
  });
  render(<App />);
  return { api, refuse: () => act(async () => refuse()) };
}

async function refusedClick({ name, busy, path, confirm }: Button, place: Place, says: () => HTMLElement) {
  const { api, refuse } = open(path);
  const button = within(await place()).getByRole("button", { name });
  const isBusy = () => {
    expect(button).toBeDisabled();
    expect(`${button.textContent} ${button.title}`).toContain(busy);
  };
  fireEvent.click(button);
  if (confirm) fireEvent.click(screen.getByRole("button", { name: confirm }));
  isBusy();
  const read = api.holdNextRead();
  await refuse();
  expect(within(says()).getByRole("alert")).toHaveTextContent(LOST);
  await waitFor(() => expect(read.asked).toBe(true)); // read again, though it was refused
  isBusy();
  await act(async () => read.answer());
  await waitFor(() => expect(button).toBeEnabled());
  expect(within(says()).getByRole("alert")).toHaveTextContent(LOST);
}

const page = () => screen.getByRole("main");

beforeEach(() => {
  window.localStorage.clear();
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
  resetTerminals();
  sizeTheDesk(1200, 800);
});

describe("a refused click says why at the top of the page, and is busy until the state was read again", () => {
  it.each(desktop)("on the desktop, in %s: $name", (_, button, place) => refusedClick(button, place, page));

  it.each(phone)("on a phone, in %s: $name", (_, button, place) => {
    screenWidth(390);
    return refusedClick(button, place, page);
  });

  it.each([merge, close, end])("but in the Needs you list while that is open: $name", (button) =>
    refusedClick(button, needsYouList, () => screen.getByRole("region", { name: "Needs you" })),
  );
});

describe.each([
  ["the desktop", undefined],
  ["a phone", 390],
])("a repo panel's Account, on %s", (_, width) => {
  it("is disabled until the state was read again, and says why it was refused at the top of the page", async () => {
    if (width) screenWidth(width);
    const { api, refuse } = open("/api/repo");
    const place = width ? onTab(/Repos/) : inRepos;
    const startOn = within(await place()).getByRole("combobox", { name: "Account" });
    fireEvent.change(startOn, { target: { value: "work" } });
    expect(startOn).toBeDisabled();
    expect(startOn).toHaveValue("work");
    const read = api.holdNextRead();
    await refuse();
    expect(within(page()).getByRole("alert")).toHaveTextContent(LOST);
    await waitFor(() => expect(read.asked).toBe(true));
    expect(startOn).toBeDisabled();
    await act(async () => read.answer());
    await waitFor(() => expect(startOn).toBeEnabled());
    expect(startOn).toHaveValue("");
    expect(within(page()).getByRole("alert")).toHaveTextContent(LOST);
  });
});
