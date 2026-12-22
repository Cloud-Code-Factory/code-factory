import { render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { App } from "./App";
import { repo } from "./test/builders";
import { FAKE_TOKEN, installFakeApi } from "./test/fakeApi";
import { page } from "./token";
import { browserPush } from "./webPush";

// The installed app's splash screen is in the page before the script runs (splash.ts; Build.test.ts has what it looks
// like and that a tab never shows it). The console takes it down once it has anything else to show.
const splash = () => document.getElementById("splash");
beforeEach(() => {
  splash()?.remove();
  document.body.insertAdjacentHTML("afterbegin", '<div id="splash" aria-hidden="true"></div>');
});

const widgets = repo("acme/widgets");
const open = (route = "") => window.history.replaceState(null, "", `/#token=${FAKE_TOKEN}${route && `&${route}`}`);

// held is the fake API with its first state held back until arrive().
function held(state: Parameters<typeof installFakeApi>[0]) {
  const api = installFakeApi(state);
  let arrive = () => {};
  api.holdState = new Promise<void>((done) => (arrive = done));
  return { api, arrive };
}

describe("the splash screen", () => {
  it("stays until the first state arrives, with Loading… for screen readers, then gives way to the console", async () => {
    vi.spyOn(browserPush, "standalone").mockReturnValue(true);
    const { arrive } = held({ repos: [widgets] });
    open();
    render(<App />);
    expect(splash()).toBeInTheDocument();
    expect(screen.getByRole("status")).toHaveTextContent("Loading…");
    arrive();
    await screen.findByText("acme/widgets");
    expect(splash()).not.toBeInTheDocument();
    expect(screen.queryByText("Loading…")).not.toBeInTheDocument();
  });

  it.each([
    ["the setup wizard", { status: "missing" }],
    ["the setup screen for a config it can't read", { status: "invalid", error: "bad" }],
  ] as const)("gives way to %s", async (_, config) => {
    const { arrive } = held({ config, repos: [], accounts: [] } as Parameters<typeof installFakeApi>[0]);
    open();
    render(<App />);
    expect(splash()).toBeInTheDocument();
    arrive();
    await waitFor(() => expect(screen.queryByText("Loading…")).not.toBeInTheDocument());
    expect(splash()).not.toBeInTheDocument();
  });

  it("gives way to the no-token message", async () => {
    installFakeApi({ repos: [widgets] });
    render(<App />);
    expect(await screen.findByRole("alert")).toHaveTextContent(/no token/);
    expect(splash()).not.toBeInTheDocument();
  });

  it("gives way to the ended passkey session's message", async () => {
    vi.spyOn(page, "protocol").mockReturnValue("https:");
    installFakeApi({ repos: [widgets] }).signIn = "/login";
    render(<App />);
    expect(await screen.findByRole("alert")).toHaveTextContent(/session ended/);
    expect(splash()).not.toBeInTheDocument();
  });

  it("gives way to an error", async () => {
    installFakeApi({ repos: [widgets] }).fail = { status: 500, error: "disk full" };
    open();
    render(<App />);
    expect(await screen.findByRole("alert")).toHaveTextContent(/disk full/);
    expect(splash()).not.toBeInTheDocument();
  });

  // Settings is a modal dialog, which a browser draws over everything else on the page, the splash screen included.
  it("isn't covered by Settings when the installed app opens at its route", async () => {
    vi.spyOn(browserPush, "standalone").mockReturnValue(true);
    const { arrive } = held({ repos: [widgets] });
    open("/settings/repos");
    render(<App />);
    expect(splash()).toBeInTheDocument();
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    arrive();
    expect(await screen.findByRole("dialog", { name: "Settings" })).toBeInTheDocument();
    expect(splash()).not.toBeInTheDocument();
  });

  it("leaves a tab as it was: Settings opens at its route while the state loads", async () => {
    held({ repos: [widgets] });
    open("/settings/repos");
    render(<App />);
    expect(await screen.findByRole("dialog", { name: "Settings" })).toBeInTheDocument();
  });
});
