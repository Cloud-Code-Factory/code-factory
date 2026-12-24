import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";
import type { BlankTerminal } from "./api";
import { App } from "./App";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { resetTerminals, sizeTheDesk } from "./test/fakeTerminal";
import { refusals } from "./test/refusals";
import { screenWidth } from "./test/screen";
import { repo, terminal } from "./test/builders";

// Merge in a review terminal's window: while the server says it can be clicked, and "merged" once its pull request is.

const reviewTerm = (more: Partial<BlankTerminal> = {}) => terminal({ id: "t7", kind: "claude", pullRequest: 52, ...more });

async function openWindow(phone: boolean) {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
  if (phone) screenWidth(390);
  render(<App />);
  if (phone) {
    fireEvent.click(await screen.findByRole("tab", { name: /Windows/ }));
    fireEvent.click(await screen.findByRole("button", { name: /widgets-review-52/ }));
  }
  return screen.findByRole("article", { name: "widgets-review-52" });
}

beforeEach(() => {
  window.localStorage.clear();
  resetTerminals();
  sizeTheDesk(1200, 800);
});

describe.each([
  ["a desktop", false],
  ["a phone", true],
])("a review terminal's window on %s", (_, phone) => {
  it("has Merge while it can be clicked, and the click starts the merge", async () => {
    const api = installFakeApi({ repos: [repo("acme/widgets")], terminals: [reviewTerm({ canMerge: true })] });
    const win = await openWindow(phone);
    const merge = within(win).getByRole("button", { name: "Merge widgets-review-52" });
    expect(merge).toHaveClass("primary");
    expect(merge).toHaveAttribute("title", expect.stringMatching(/#52.*deletes its branch on GitHub.*long-lived/));
    fireEvent.click(merge);
    await waitFor(() => expect(within(win).queryByRole("button", { name: /^Merge/ })).not.toBeInTheDocument());
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/merge", token: FAKE_TOKEN, body: { terminal: "t7" } });
  });

  it("has no Merge while the session works or its pull request can't be merged", async () => {
    installFakeApi({ repos: [repo("acme/widgets")], terminals: [reviewTerm()] });
    const win = await openWindow(phone);
    expect(within(win).queryByRole("button", { name: /^Merge/ })).not.toBeInTheDocument();
    expect(within(win).queryByText("merged")).not.toBeInTheDocument();
  });

  it("is marked merged, with no Merge, and keeps Close", async () => {
    installFakeApi({ repos: [repo("acme/widgets")], terminals: [reviewTerm({ merged: true })] });
    const win = await openWindow(phone);
    expect(within(win).getByText("merged")).toHaveAttribute("data-status", "merged");
    expect(within(win).queryByRole("button", { name: /^Merge/ })).not.toBeInTheDocument();
    expect(within(win).getByRole("button", { name: "Close widgets-review-52" })).toBeInTheDocument();
  });
});

it("says why the server refused the click", async () => {
  const api = installFakeApi({ repos: [repo("acme/widgets")], terminals: [reviewTerm({ canMerge: true })] });
  api.mergeRefusal = refusals.mergeReviewBusy;
  const win = await openWindow(false);
  fireEvent.click(within(win).getByRole("button", { name: "Merge widgets-review-52" }));
  expect(await screen.findByRole("alert")).toHaveTextContent(refusals.mergeReviewBusy.error);
});
