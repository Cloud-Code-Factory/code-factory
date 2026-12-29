import { readFileSync } from "node:fs";
import { join } from "node:path";
import { act, render, renderHook, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { App } from "./App";
import { countIcon, PLAIN_ICON, useFavicon } from "./favicon";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";

const jobWait = (n: number) => ({ job: `b${n}`, name: `widgets-spec-${n}`, repo: "acme/widgets", why: "Claude needs your permission to use Bash" });
const jobWaits = (count: number) => Array.from({ length: count }, (_, i) => jobWait(i + 1));
const terminalWait = { terminal: "t7", name: "widgets-triage-9", repo: "acme/widgets", why: "Claude asked you a question" };
// badge is the number an icon's badge holds, or undefined when it has none.
const badge = (href: string | null | undefined) => />([^<🤖]+)<\/text>/u.exec(decodeURIComponent(href ?? ""))?.[1];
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

  it("holds the number of jobs and Claude terminals that need you, as it goes up and down, and is plain at none", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const api = installFakeApi({ repos: [], needsYou: [...jobWaits(1), terminalWait] });
    window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
    render(<App />);
    expect(icon() ?? PLAIN_ICON).toBe(PLAIN_ICON); // still loading
    await waitFor(() => expect(badge(icon())).toBe("2"));
    expect(screen.getByRole("button", { name: /^2 need you/ })).toBeInTheDocument();

    const becomes = async (needsYou: typeof api.state.needsYou, want: string | undefined) => {
      api.state = { ...api.state, needsYou };
      await act(() => vi.advanceTimersByTimeAsync(5000));
      await waitFor(() => expect(badge(icon())).toBe(want));
    };
    await becomes([...jobWaits(2), terminalWait], "3");
    await becomes(jobWaits(1), "1");
    await becomes([], undefined);
    expect(icon()).toBe(PLAIN_ICON);
  });

  it("is plain without a token", async () => {
    installFakeApi({ repos: [], needsYou: jobWaits(1) });
    window.history.replaceState(null, "", "/");
    render(<App />);
    await act(async () => {});
    expect(icon()).toBe(PLAIN_ICON);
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
      needsYou: jobWaits(1),
    });
    api.fail = { status: 500, error: "tmux is gone" };
    window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}`);
    render(<App />);
    await screen.findByRole("alert");
    expect(icon()).toBe(PLAIN_ICON);
  });

  it("shows each count to 9 exactly, then 9+, on an amber badge over the robot", () => {
    expect(countIcon(0)).toBe(PLAIN_ICON);
    for (let n = 1; n <= 9; n++) expect(badge(countIcon(n))).toBe(String(n));
    expect(badge(countIcon(10))).toBe("9+");
    expect(countIcon(11)).toBe(countIcon(10));
    for (const n of [1, 10]) {
      const svg = decodeURIComponent(countIcon(n));
      expect(svg).toContain("🤖");
      expect(svg).toMatch(/<rect[^>]*fill='#f5a623'/);
      expect(svg).toMatch(/<rect[^>]*stroke=/);
      expect(svg).not.toContain("<circle");
    }
  });

  it("changes the link only when the icon it shows changes", () => {
    const { rerender } = renderHook(({ n }) => useFavicon(n), { initialProps: { n: 9 } });
    const set = vi.spyOn(document.head.querySelector('link[rel="icon"]')!, "setAttribute");
    rerender({ n: 10 });
    expect(set).toHaveBeenCalledTimes(1);
    rerender({ n: 11 });
    expect(set).toHaveBeenCalledTimes(1);
  });
});
