import { readFileSync } from "node:fs";
import { join } from "node:path";
import { act, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { App } from "./App";
import { DOTTED_ICON, PLAIN_ICON } from "./favicon";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";

const icon = () => document.head.querySelector<HTMLLinkElement>('link[rel="icon"]')?.getAttribute("href");

afterEach(() => {
  vi.useRealTimers();
  document.head.querySelectorAll('link[rel="icon"]').forEach((l) => l.remove());
});

describe("the tab's icon", () => {
  it("is the plain robot in the page's head, before the app loads", () => {
    const html = readFileSync(join(process.cwd(), "index.html"), "utf8");
    const doc = new DOMParser().parseFromString(html, "text/html");
    expect(doc.head.querySelector('link[rel="icon"]')?.getAttribute("href")).toBe(PLAIN_ICON);
    expect(decodeURIComponent(PLAIN_ICON)).toContain("🤖");
  });

  it("carries a dot while something needs you, and loses it once nothing does", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const api = installFakeApi({
      repos: [],
      needsYou: [{ job: "b", name: "widgets-spec-4", repo: "acme/widgets", why: "Claude needs your permission to use Bash" }],
    });
    window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
    render(<App />);
    await screen.findByRole("region", { name: "Needs you" });
    await waitFor(() => expect(icon()).toBe(DOTTED_ICON));

    api.state = { ...api.state, needsYou: [] };
    await act(() => vi.advanceTimersByTimeAsync(5000));
    await waitFor(() => expect(screen.queryByRole("region", { name: "Needs you" })).not.toBeInTheDocument());
    await waitFor(() => expect(icon()).toBe(PLAIN_ICON));
  });

  it("is the plain robot when nothing needs you", async () => {
    installFakeApi({ repos: [] });
    window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
    render(<App />);
    await screen.findByText("No repos in the config yet.");
    expect(icon()).toBe(PLAIN_ICON);
  });

  it("is the plain robot while the page shows an error", async () => {
    const api = installFakeApi({
      repos: [],
      needsYou: [{ job: "b", name: "widgets-spec-4", repo: "acme/widgets", why: "Claude needs your permission to use Bash" }],
    });
    api.fail = { status: 500, error: "tmux is gone" };
    window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
    render(<App />);
    await screen.findByRole("alert");
    expect(icon()).toBe(PLAIN_ICON);
  });

  it("is the dotted icon a dot in the corner of the robot", () => {
    const svg = decodeURIComponent(DOTTED_ICON);
    expect(svg).toContain("🤖");
    expect(svg).toMatch(/<circle[^>]*fill='#f5a623'/);
    expect(svg).toMatch(/<circle[^>]*stroke=/);
  });
});
