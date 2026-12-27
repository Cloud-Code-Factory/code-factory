import { readFileSync } from "node:fs";
import { join } from "node:path";
import { act, fireEvent, render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import type { Job } from "./api";
import { App } from "./App";
import { FAKE_TOKEN, type FakeApi, installFakeApi } from "./test/fakeApi";
import { refusals } from "./test/refusals";
import { jobRows, needsYouList } from "./test/views";
import { job } from "./test/builders";

const awaiting = job({
  id: "j1",
  numbers: [3],
  status: "awaiting-merge",
  canMerge: true,
  waiting: "its pull request waits for your Merge click",
  pr: 12,
  prUrl: "https://github.com/acme/widgets/pull/12",
});

function openLink() {
  window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
}

// hold keeps POSTs to path open until the returned release is called.
function hold(api: FakeApi, path: string): () => Promise<void> {
  let release!: () => void;
  api.hold[path] = new Promise<void>((r) => (release = r));
  return async () => {
    await act(async () => release());
  };
}

describe("merging a job's pull request", () => {
  it("shows a Merge button on a job awaiting its merge, and the click starts the merge", async () => {
    const api = installFakeApi({
      repos: [],
      jobs: [awaiting],
      needsYou: [{ job: "j1", name: "widgets-spec-3", repo: "acme/widgets", why: awaiting.waiting! }],
    });
    openLink();
    render(<App />);
    const needs = await needsYouList();
    expect(within(needs).getByRole("button", { name: "Merge widgets-spec-3" })).toBeInTheDocument();
    const row = (await jobRows())[0]!;
    expect(within(row).getByText("awaiting merge")).toBeInTheDocument();
    const prLink = within(row).getByRole("link", { name: "Pull request #12" });
    expect(prLink).toHaveAttribute("href", awaiting.prUrl);
    expect(prLink).toHaveTextContent("#12");
    expect(prLink.querySelector("svg.pr-icon")).toHaveAttribute("aria-hidden", "true");

    fireEvent.click(within(row).getByRole("button", { name: "Merge widgets-spec-3" }));
    expect(await within(row).findByText("merging")).toBeInTheDocument();
    expect(api.calls).toContainEqual({ method: "POST", path: "/api/merge", token: FAKE_TOKEN, body: { id: "j1" } });
    expect(within(row).queryByRole("button", { name: /Merge/ })).not.toBeInTheDocument();
  });

  it("greys the icon of a draft in the job's link, and says it is one, until it is ready", async () => {
    const working = job({ id: "j1", numbers: [3], status: "working", pr: 12, prUrl: awaiting.prUrl });
    installFakeApi({ repos: [], jobs: [{ ...working, prDraft: true }, { ...working, id: "j2", numbers: [4], name: "widgets-spec-4" }] });
    openLink();
    render(<App />);
    const rows = await jobRows();
    const links = rows.map((r) => within(r).getByRole("link", { name: /Pull request/ }));
    expect(links.map((l) => l.getAttribute("aria-label")).sort()).toEqual(["Pull request #12", "Pull request #12 (draft)"]);
    for (const l of links) expect(l.matches("[data-draft]")).toBe(l.getAttribute("aria-label")!.includes("draft"));
    const css = readFileSync(join(import.meta.dirname, "console.css"), "utf8");
    expect(css).toMatch(/\.pr-link\[data-draft\] svg\.pr-icon \{\s*color: var\(--muted\);/);
    expect(screen.queryByRole("button", { name: /^Merge/ })).not.toBeInTheDocument();
  });

  it("offers Merge again on a stuck merge, and says why it is stuck", async () => {
    const stuck: Job = { ...awaiting, status: "merge-stuck", failed: true, canMerge: true, error: "CI still fails after 3 rounds" };
    installFakeApi({ repos: [], jobs: [stuck] });
    openLink();
    render(<App />);
    const row = (await jobRows())[0]!;
    expect(within(row).getByText("merge stuck")).toBeInTheDocument();
    expect(within(row).getByText(/CI still fails/)).toBeInTheDocument();
    expect(within(row).getByRole("button", { name: "Merge widgets-spec-3" })).toBeInTheDocument();
  });

  it("says why a Merge click was refused", async () => {
    const api = installFakeApi({ repos: [], jobs: [awaiting] });
    api.mergeRefusal = refusals.mergeNotWaiting;
    openLink();
    render(<App />);
    const row = (await jobRows())[0]!;
    fireEvent.click(within(row).getByRole("button", { name: "Merge widgets-spec-3" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(refusals.mergeNotWaiting.error);
  });

  it("shows Merge as the primary button, in Needs you and in the Jobs list", async () => {
    installFakeApi({
      repos: [],
      jobs: [awaiting],
      needsYou: [{ job: "j1", name: "widgets-spec-3", repo: "acme/widgets", why: awaiting.waiting! }],
    });
    openLink();
    render(<App />);
    const needs = await needsYouList();
    expect(within(needs).getByRole("button", { name: "Merge widgets-spec-3" })).toHaveClass("primary");
    expect(within(needs).getByRole("button", { name: "Show window widgets-spec-3" })).not.toHaveClass("primary");
    const row = (await jobRows())[0]!;
    expect(within(row).getByRole("button", { name: "Merge widgets-spec-3" })).toHaveClass("primary");
  });
  it("keeps Merge the primary button while its merge is pending, disabled as every button is", async () => {
    const api = installFakeApi({ repos: [], jobs: [awaiting] });
    const release = hold(api, "/api/merge");
    openLink();
    render(<App />);
    const row = (await jobRows())[0]!;
    const merge = within(row).getByRole("button", { name: "Merge widgets-spec-3" });
    fireEvent.click(merge);
    expect(merge).toBeDisabled();
    expect(merge).toHaveAttribute("aria-busy", "true");
    expect(merge).toHaveTextContent("Merging…");
    expect(merge).toHaveClass("primary");
    await release();
  });
});

describe("the primary button style", () => {
  const css = readFileSync(join(import.meta.dirname, "console.css"), "utf8");
  const rule = (selector: RegExp) => css.match(new RegExp(`\\n${selector.source}\\s*\\{([^}]*)\\}`))?.[1];

  it("fills a primary button with the theme's accent, in both themes (the theme sets the variables)", () => {
    const fill = rule(/button\[type="submit"\],\s*button\.primary/);
    expect(fill).toMatch(/background:\s*var\(--accent\)/);
    expect(fill).toMatch(/border-color:\s*var\(--accent\)/);
    expect(fill).toMatch(/color:\s*var\(--accent-text\)/);
  });

  it("sets its accent focus ring off the accent fill, and leaves its dimmed disabled look to every button's", () => {
    const ring = rule(/button:focus-visible,\s*input:focus-visible,\s*select:focus-visible/);
    expect(ring).toMatch(/outline:\s*2px solid var\(--accent\)/);
    const primaryRing = rule(/button\[type="submit"\]:focus-visible,\s*button\.primary:focus-visible/);
    expect(primaryRing).toMatch(/outline-offset:\s*2px/);
    expect(rule(/button:disabled,\s*input:disabled/)).toMatch(/opacity:\s*0\.5/);
    expect(rule(/button\[type="submit"\],\s*button\.primary/)).not.toMatch(/opacity|outline/);
  });

  it("gives it a hover that shows on the accent fill", () => {
    expect(rule(/button\[type="submit"\]:not\(:disabled\):hover,\s*button\.primary:not\(:disabled\):hover/)).toMatch(/background:/);
  });
});
